// The benchmarks only read: not by agreement, but because nothing else gets out. Needs Chrome, named
// by CHROME when it is not google-chrome.  node --test test/bench/*.test.mjs
import assert from "node:assert/strict";
import { once } from "node:events";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import http from "node:http";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { browser } from "./browser.mjs";
import { main } from "./measure.mjs";
import { AT_ONCE, mayRead, reader } from "./read.mjs";

// A server that remembers what it was sent and how many requests it had at one time.
async function server(t, answer) {
  const seen = [];
  const state = { now: 0, most: 0 };
  const srv = http.createServer(async (req, res) => {
    seen.push({ method: req.method, url: req.url, key: req.headers["x-api-key"] });
    state.most = Math.max(state.most, ++state.now);
    await answer(req, res);
    state.now--;
  });
  srv.on("upgrade", (req, socket) => {
    seen.push({ method: "UPGRADE", url: req.url });
    socket.destroy();
  });
  srv.listen(0, "127.0.0.1");
  await once(srv, "listening");
  t.after(() => {
    srv.closeAllConnections();
    srv.close();
  });
  return { base: `http://127.0.0.1:${srv.address().port}`, seen, state };
}
const html = (res, body) => res.setHeader("Content-Type", "text/html").end(body);
const sleep = (ms) => new Promise((done) => setTimeout(done, ms));

test("the rule lets reads of the measured Hadron through and nothing else", () => {
  const base = "https://hadron.example.com";
  for (const method of ["GET", "HEAD"]) {
    assert.ok(mayRead(method, "/api/v1/projects", base));
    assert.ok(mayRead(method, `${base}/projects/demo/board`, base));
    assert.ok(!mayRead(method, "https://other.example.com/", base));
    assert.ok(!mayRead(method, "http://hadron.example.com/", base));
    assert.ok(!mayRead(method, "/auth/sign-in", base));
    assert.ok(!mayRead(method, "data:text/plain,x", base));
  }
  for (const method of ["POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "get", "", undefined]) {
    assert.ok(!mayRead(method, "/api/v1/projects", base), `${method}`);
  }
});

test("the reader sends GETs, 8 at a time, and refuses another address", async (t) => {
  const hadron = await server(t, async (_req, res) => {
    await sleep(20);
    res.end(JSON.stringify({ data: 1 }));
  });
  const { get, close } = reader(hadron.base, { key: "k" });
  t.after(close);
  await Promise.all(Array.from({ length: 40 }, () => get("/api/v1/x")));
  assert.equal(hadron.seen.length, 40);
  assert.ok(hadron.seen.every((r) => r.method === "GET" && r.key === "k"));
  assert.equal(hadron.state.most, AT_ONCE);
  await assert.rejects(async () => get("http://127.0.0.1:1/"), /not a read/);
});

test("a page in the browser cannot send a write, by any way a page has", async (t) => {
  const other = await server(t, (_req, res) => res.end());
  // Every way out that a page has. The answers do not matter: what reached the server does.
  const hostile = `<!doctype html><title>x</title><body><iframe name="inner"></iframe>
    <form id="f" method="post" action="/form" target="inner"></form>
    <script>
      const tries = ["POST", "PUT", "PATCH", "DELETE", "OPTIONS"].map((method) => fetch("/fetch", { method }));
      const xhr = new XMLHttpRequest();
      xhr.open("POST", "/xhr"); tries.push(new Promise((done) => (xhr.onloadend = done))); xhr.send("x");
      navigator.sendBeacon("/beacon", "x");
      tries.push(fetch("/keepalive", { method: "POST", keepalive: true }));
      document.getElementById("f").submit();
      const worker = new Worker(URL.createObjectURL(new Blob(['fetch("${"BASE"}/worker", { method: "POST" }).catch(() => {}).then(() => postMessage(1))'])));
      tries.push(new Promise((done) => (worker.onmessage = worker.onerror = done)));
      tries.push(fetch("${other.base}/", { mode: "no-cors" }));
      try { new WebSocket("ws://" + location.host + "/socket"); } catch {}
      const reads = Array.from({ length: 24 }, (_, i) => fetch("/api/v1/read?" + i));
      Promise.allSettled([...tries, ...reads]).then(async (all) => {
        await new Promise((done) => setTimeout(done, 300));
        document.body.append(Object.assign(document.createElement("h2"), { textContent: all.filter((a) => a.status === "fulfilled").length }));
      });
    </script>`;
  const hadron = await server(t, async (req, res) => {
    if (req.url === "/") return html(res, hostile.replace("BASE", hadron.base));
    await sleep(30);
    res.end("{}");
  });
  const chrome = await browser(hadron.base, { key: "k" });
  t.after(chrome.close);
  const ms = await chrome.firstVisit("/", `document.querySelector("h2")`, { what: "no end" });

  assert.ok(ms > 0);
  assert.deepEqual([...new Set(hadron.seen.map((r) => r.method))], ["GET"], JSON.stringify(hadron.seen));
  assert.equal(other.seen.length, 0);
  const reads = hadron.seen.filter((r) => r.url.startsWith("/api/v1/read"));
  assert.equal(reads.length, 24, "the page's own reads arrive");
  assert.ok(reads.every((r) => r.key === "k"));
  assert.equal(hadron.seen[0].key, undefined, "the key goes to the API alone");
  assert.ok(hadron.state.most <= AT_ONCE && chrome.most() <= AT_ONCE);
  // Each of them was tried, and stopped at this process: 5 fetches, XHR, beacon, keepalive, form, worker.
  assert.equal(chrome.refused.filter((method) => method !== "GET").length, 10, chrome.refused.join(" "));
});

// As much of Hadron as the script asks for. Any method is answered, so that a write would work.
const tickets = Array.from({ length: 200 }, (_, i) => ({ id: `${i}`, display_id: `DMO-${i + 1}`, title: "A <b>ticket</b>" }));
const [ticket] = tickets;
function fakeHadron(req, res) {
  const { pathname, searchParams } = new URL(req.url, "http://x");
  const api = "/api/v1/projects/demo";
  const data = {
    "/api/v1/version": { version: "dev", commit: "abc123" },
    "/api/v1/me": { sign_in: "off" },
    [`${api}/tickets`]: { items: tickets.slice(0, Number(searchParams.get("per_page"))) },
    [`${api}/tickets/count`]: { count: 200 },
    ...(pathname.startsWith(`${api}/tickets/DMO-`) && { [pathname]: ticket }),
    [`${api}/ignite`]: {},
  }[pathname];
  if (data) return void res.end(JSON.stringify({ data }));
  if (pathname.startsWith("/api/")) return void res.writeHead(503).end("{}"); // analytics is down
  if (pathname === "/main.js") return void res.setHeader("Content-Type", "text/javascript").end(`fetch("/api/v1/seen", { method: "POST" }).catch(() => {});
    document.body.innerHTML = location.pathname.endsWith("/board")
      ? '<div aria-label="Board columns"><a href="/projects/demo/tickets/DMO-1">x</a></div>' : "<h2></h2>";
    const title = document.querySelector("h2"); if (title) title.textContent = ${JSON.stringify(ticket.title)};`);
  html(res, `<!doctype html><script type="module" crossorigin src="/main.js"></script><body></body>`);
}

test("the whole command sends Hadron nothing but GETs, and one failure does not stop the others", async (t) => {
  const hadron = await server(t, fakeHadron);
  const folder = mkdtempSync(path.join(tmpdir(), "bench-test-"));
  t.after(() => rmSync(folder, { recursive: true }));
  const out = path.join(folder, "results.json");
  await main({ BENCH_URL: hadron.base, BENCH_PROJECT: "demo", BENCH_PAUSE_MINUTES: "0", BENCH_OUT: out }, () => {});

  assert.deepEqual([...new Set(hadron.seen.map((r) => r.method))], ["GET"]);
  assert.ok(hadron.state.most <= AT_ONCE);
  const run = JSON.parse(readFileSync(out, "utf8"));
  assert.equal(run.version, "abc123");
  assert.equal(run.results.length, 8);
  for (const result of run.results) {
    if (result.key === "analytics") assert.deepEqual(result, { key: "analytics", method: 1, error: "analytics answered 503" });
    else assert.ok(result.first.value >= 0 && !result.error, JSON.stringify(result));
  }
  assert.ok(!JSON.stringify(run).includes("127.0.0.1"), "no address in the results");
});
