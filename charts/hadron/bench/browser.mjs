// A headless Chrome that opens pages of Hadron and can only read: every request of the browser stops
// at this process, which lets a read of Hadron through (mayRead) and fails everything else. It speaks
// to Chrome over its own protocol, as test/web/fits.mjs does, and needs no package.
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { AT_ONCE, Unmeasured, mayRead, timeFor } from "./read.mjs";

const PAGE_MS = 30_000;
const CLEAN_UP_MS = 5000;

// What `work` gives, or an error when it takes longer. Chrome can die or stop answering at any point,
// so nothing here waits for it without a limit.
async function within(ms, work, message) {
  let late;
  const limit = new Promise((_done, failed) => {
    late = setTimeout(() => failed(new Unmeasured(message)), ms);
  });
  try {
    return await Promise.race([work, limit]);
  } finally {
    clearTimeout(late);
  }
}
const seconds = (ms) => `within ${Math.ceil(ms / 1000)} seconds`;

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

export async function browser(base, { key = "", left = () => PAGE_MS } = {}) {
  const startTime = timeFor(left, PAGE_MS);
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

  // When this process ends without close(), Chrome ends with it.
  const abandon = () => {
    chrome.kill("SIGKILL");
    try {
      rmSync(profile, { recursive: true, force: true });
    } catch {
      // Chrome's other processes may still be writing there.
    }
  };
  process.once("exit", abandon);

  async function close() {
    const late = setTimeout(() => chrome.kill("SIGKILL"), CLEAN_UP_MS);
    if (socket?.readyState === WebSocket.OPEN) send("Browser.close").catch(() => {});
    else chrome.kill();
    await gone;
    process.off("exit", abandon);
    chrome.stderr?.destroy(); // a process it left behind may hold the other end
    clearTimeout(late);
    try {
      rmSync(profile, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
    } catch {
      // What is left in the temporary folder says nothing about the pages.
    }
  }

  // ---- the protocol ----
  let socket;
  const waiting = new Map();
  let asked = 0;
  // Fails when Chrome is gone, and so does every call that still waits for an answer.
  let lose;
  const lost = new Promise((_done, failed) => (lose = () => failed(new Unmeasured("Chrome ended"))));
  lost.catch(() => {});
  const send = (method, params = {}, sessionId) =>
    new Promise((done, failed) => {
      if (socket?.readyState !== WebSocket.OPEN) return failed(new Unmeasured("Chrome ended"));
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

  async function start() {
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
    socket.onmessage = ({ data }) => {
      const message = JSON.parse(data);
      if (message.method) return events[message.method]?.(message.params);
      const wait = waiting.get(message.id);
      waiting.delete(message.id);
      if (message.error) wait?.failed(new Unmeasured(`Chrome: ${message.error.message}`));
      else wait?.done(message.result);
    };
    socket.onclose = () => {
      lose();
      for (const { failed } of waiting.values()) failed(new Unmeasured("Chrome ended"));
      waiting.clear();
    };
    await new Promise((open, failed) => {
      socket.onopen = open;
      socket.onerror = () => failed(new Unmeasured("Chrome did not answer"));
    });
    // On the browser and not on a page, so that frames, workers and pages a page opens are covered.
    await send("Fetch.enable", { patterns: [{ urlPattern: "*" }] });
  }
  try {
    await within(startTime, start(), `Chrome was not ready ${seconds(startTime)}`);
  } catch (err) {
    await close();
    throw err;
  }

  // Opens a page as on a first visit, with nothing cached, and returns the milliseconds from the
  // start of the navigation until `ready`, an expression, held and the page was drawn.
  async function firstVisit(route, ready, { what, left = () => PAGE_MS, before = "" }) {
    const time = timeFor(left, PAGE_MS);
    let browserContextId;
    const open = async () => {
      ({ browserContextId } = await send("Target.createBrowserContext"));
      const { targetId } = await send("Target.createTarget", { url: "about:blank", browserContextId, width: 1440, height: 900 });
      const { sessionId } = await send("Target.attachToTarget", { targetId, flatten: true });
      const page = (method, params) => send(method, params, sessionId);
      const shown = new Promise((done) => (visit = { queue: [], running: new Set(), ready: done }));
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
      // It answers when the server has, which may be never.
      const { errorText } = await page("Page.navigate", { url: new URL(route, base).href });
      if (errorText) throw new Unmeasured(`the page could not be opened: ${errorText}`);
      return shown;
    };
    try {
      return await within(time, Promise.race([open(), lost]), `${what} ${seconds(time)}`);
    } finally {
      visit = null;
      if (browserContextId) {
        await within(CLEAN_UP_MS, send("Target.disposeBrowserContext", { browserContextId }), "").catch(() => {});
      }
    }
  }

  return { firstVisit, close, refused, most: () => most, pid: chrome.pid };
}
