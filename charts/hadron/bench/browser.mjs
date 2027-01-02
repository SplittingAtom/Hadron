// A headless Chrome that opens pages of Hadron and can only read: every request of the browser stops
// at this process, which lets a read of Hadron through (mayRead) and fails everything else. It speaks
// to Chrome over its own protocol, as test/web/fits.mjs does, and needs no package.
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { AT_ONCE, Unmeasured, mayRead } from "./read.mjs";

const PAGE_MS = 30_000;

// CHROME, or the one in a Playwright image, or the one that is installed.
function chromePath() {
  if (process.env.CHROME) return process.env.CHROME;
  const folder = process.env.PLAYWRIGHT_BROWSERS_PATH;
  for (const build of folder && existsSync(folder) ? readdirSync(folder).filter((name) => /^chromium-\d+$/.test(name)) : []) {
    for (const system of ["chrome-linux64", "chrome-linux"]) {
      const file = path.join(folder, build, system, "chrome");
      if (existsSync(file)) return file;
    }
  }
  return "google-chrome";
}

export async function browser(base, { key = "" } = {}) {
  const host = new URL(base).hostname;
  const profile = mkdtempSync(path.join(tmpdir(), "hadron-bench-"));
  const chrome = spawn(
    chromePath(),
    [
      "--headless=new", "--no-sandbox", "--disable-dev-shm-usage", "--remote-debugging-port=0", `--user-data-dir=${profile}`,
      // Chrome's own traffic, such as its updates, is not a page's: no other host has an address.
      "--disable-background-networking", "--disable-component-update", "--no-first-run",
      `--host-resolver-rules=MAP * ~NOTFOUND , EXCLUDE ${host} , EXCLUDE 127.0.0.1`,
      "about:blank",
    ],
    { stdio: ["ignore", "ignore", "pipe"] },
  );
  const gone = new Promise((done) => {
    chrome.once("exit", done);
    chrome.once("error", done);
  });

  async function close() {
    const late = setTimeout(() => chrome.kill("SIGKILL"), 5000);
    if (socket?.readyState === WebSocket.OPEN) send("Browser.close").catch(() => {});
    else chrome.kill();
    await gone;
    clearTimeout(late);
    rmSync(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
  }

  // ---- the protocol ----
  let socket;
  const waiting = new Map();
  let asked = 0;
  const send = (method, params = {}, sessionId) =>
    new Promise((done, failed) => {
      waiting.set(++asked, { done, failed });
      socket.send(JSON.stringify({ id: asked, method, params, sessionId }));
    });

  // ---- what every request passes ----
  const refused = [];
  let most = 0; // requests at one time, over all visits
  let visit = null;

  const pass = ({ requestId, networkId, request }) => {
    const headers = key && new URL(request.url).pathname.startsWith("/api/")
      ? { headers: [...Object.entries({ ...request.headers, "X-API-Key": key })].map(([name, value]) => ({ name, value: String(value) })) }
      : {};
    visit.running.add(networkId);
    most = Math.max(most, visit.running.size);
    send("Fetch.continueRequest", { requestId, ...headers }).catch(() => visit?.running.delete(networkId));
  };
  const release = () => {
    while (visit?.queue.length && visit.running.size < AT_ONCE) pass(visit.queue.shift());
  };
  const events = {
    "Fetch.requestPaused": (params) => {
      const { method, url } = params.request;
      // A page's own data: and blob: addresses never reach the network.
      if (!visit || !mayRead(method, url, base)) {
        refused.push(method);
        send("Fetch.failRequest", { requestId: params.requestId, errorReason: "BlockedByClient" }).catch(() => {});
        return;
      }
      visit.queue.push(params);
      release();
    },
    "Network.loadingFinished": ({ requestId }) => visit?.running.delete(requestId) && release(),
    "Network.loadingFailed": ({ requestId }) => visit?.running.delete(requestId) && release(),
    "Runtime.bindingCalled": ({ payload }) => visit?.ready(Number(payload)),
  };

  try {
    const address = await new Promise((found, failed) => {
      let said = "";
      chrome.once("error", () => failed(new Unmeasured("Chrome could not be started")));
      chrome.once("exit", () => failed(new Unmeasured("Chrome ended before it was ready")));
      chrome.stderr.on("data", (chunk) => {
        said += chunk;
        const at = said.match(/DevTools listening on (ws:\S+)/);
        if (at) found(at[1]);
      });
    });
    socket = new WebSocket(address);
    await new Promise((open, failed) => {
      socket.onopen = open;
      socket.onerror = () => failed(new Unmeasured("Chrome did not answer"));
    });
    socket.onmessage = ({ data }) => {
      const message = JSON.parse(data);
      if (message.method) return events[message.method]?.(message.params);
      const wait = waiting.get(message.id);
      waiting.delete(message.id);
      if (message.error) wait?.failed(new Unmeasured(`Chrome: ${message.error.message}`));
      else wait?.done(message.result);
    };
    socket.onclose = () => {
      for (const { failed } of waiting.values()) failed(new Unmeasured("Chrome ended"));
      waiting.clear();
    };
    // On the browser and not on a page, so that frames, workers and pages a page opens are covered.
    await send("Fetch.enable", { patterns: [{ urlPattern: "*" }] });
  } catch (err) {
    await close();
    throw err;
  }

  // Opens a page as on a first visit, with nothing cached, and returns the milliseconds from the
  // start of the navigation until `ready`, an expression, held and the page was drawn.
  async function firstVisit(route, ready, { what, left = () => PAGE_MS, before = "" }) {
    const time = Math.min(PAGE_MS, left());
    if (time <= 0) throw new Unmeasured("the 10 minutes for one measurement were used up");
    const { browserContextId } = await send("Target.createBrowserContext");
    let late;
    try {
      const { targetId } = await send("Target.createTarget", { url: "about:blank", browserContextId, width: 1440, height: 900 });
      const { sessionId } = await send("Target.attachToTarget", { targetId, flatten: true });
      const page = (method, params) => send(method, params, sessionId);
      const shown = new Promise((done, failed) => {
        visit = { queue: [], running: new Set(), ready: done };
        late = setTimeout(() => failed(new Unmeasured(`${what} within ${Math.round(time / 1000)} seconds`)), time);
      });
      shown.catch(() => {}); // awaited below, after the page was told where to go
      await page("Page.enable");
      await page("Network.enable");
      await page("Runtime.enable");
      await page("Runtime.addBinding", { name: "benchReady" });
      // A WebSocket is the one way out that does not pass Fetch. Hadron's pages use none.
      await page("Page.addScriptToEvaluateOnNewDocument", {
        source: `delete window.WebSocket; ${before};
          (() => {
            const watch = new MutationObserver(() => {
              if (!(${ready})) return;
              watch.disconnect();
              requestAnimationFrame(() => setTimeout(() => benchReady(String(performance.now()))));
            });
            watch.observe(document, { childList: true, subtree: true, characterData: true });
          })()`,
      });
      const { errorText } = await page("Page.navigate", { url: new URL(route, base).href });
      if (errorText) throw new Unmeasured(`the page could not be opened: ${errorText}`);
      return await shown;
    } finally {
      clearTimeout(late);
      visit = null;
      await send("Target.disposeBrowserContext", { browserContextId }).catch(() => {});
    }
  }

  return { firstVisit, close, refused, most: () => most };
}
