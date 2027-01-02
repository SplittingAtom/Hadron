// What is measured is what the definitions say, and nothing waits without a limit. Needs Chrome.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { chmodSync, existsSync, linkSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import http from "node:http";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { browser } from "./browser.mjs";
import { benchmarks } from "./measure.mjs";
import { AT_ONCE, reader } from "./read.mjs";
import { runEnded } from "./store.mjs";

const sleep = (ms) => new Promise((done) => setTimeout(done, ms));

async function server(t, answer) {
  const srv = http.createServer(answer);
  srv.listen(0, "127.0.0.1");
  await once(srv, "listening");
  t.after(() => {
    srv.closeAllConnections();
    srv.close();
  });
  return `http://127.0.0.1:${srv.address().port}`;
}
function folder(t) {
  const dir = mkdtempSync(path.join(tmpdir(), "bench-limits-"));
  t.after(() => rmSync(dir, { recursive: true }));
  return dir;
}
const send = (res, data) => res.end(JSON.stringify({ data }));
const silent = () => {}; // takes the request and never answers

// Fails instead of waiting when `work` does not end.
async function ends(ms, work) {
  let late;
  const limit = new Promise((_done, failed) => (late = setTimeout(() => failed(new Error(`still waiting after ${ms} ms`)), ms)));
  try {
    return await Promise.race([work, limit]);
  } finally {
    clearTimeout(late);
  }
}

// ---- the reader ----

test("a request has a limit: its own, and what the measurement has left, in any fraction", async (t) => {
  const slow = await server(t, silent);
  const own = reader(slow, { most: 100, left: () => 60_000 });
  const measurement = reader(slow, { left: () => 100.4 });
  const stuck = reader(await server(t, (_req, res) => void res.write("{")), { most: 100 }); // starts to answer
  t.after(() => [own, measurement, stuck].forEach((r) => r.close()));
  for (const { get } of [own, measurement, stuck]) {
    await assert.rejects(ends(5000, get("/x", "the ticket")), /^Error: the ticket did not answer within 1 seconds$/);
  }
  const used = reader(slow, { left: () => 0 });
  await assert.rejects(async () => used.get("/x"), /the 10 minutes/);
});

test("only 200 is an answer", async (t) => {
  let status;
  const { get, close } = reader(await server(t, (_req, res) => res.writeHead(status).end("{}")));
  t.after(close);
  for (status of [204, 301, 400, 401, 404, 429, 500, 503]) await assert.rejects(get("/x", "the ticket"), new RegExp(`the ticket answered ${status}`));
});

// ---- what each benchmark asks ----

const left = () => 60_000;
const listOf = (n) => ({ items: Array.from({ length: n }, (_, i) => ({ display_id: `DMO-${i + 1}` })) });

test("the first request, which makes the connection, is no sample", async (t) => {
  let asked = 0;
  const first = async (ms) => void (asked++ === 0 && (await sleep(ms)));
  const base = await server(t, async (req, res) => {
    const { pathname } = new URL(req.url, "http://x");
    if (pathname.endsWith("/me")) return send(res, { sign_in: "off" });
    if (pathname.endsWith("/board")) {
      await first(1500);
      return res.setHeader("Content-Type", "text/html").end(`<div aria-label="Board columns"><a href="/projects/demo/tickets/DMO-1">x</a></div>`);
    }
    if (pathname.endsWith("/tickets")) return send(res, listOf(40));
    if (pathname.startsWith("/api/")) await first(1500);
    send(res, {});
  });
  const measure = benchmarks({ base, project: "demo", key: "", ticket: "DMO-1" });
  for (const [key, samples, requests] of [["session-briefing", 20, 21], ["ticket-read", 20, 21], ["analytics", 20, 21], ["reads-40-by-8", 10, 440], ["board-ready", 10, 11]]) {
    asked = 0;
    const measured = await measure[key]({ left });
    assert.equal(measured.length, samples, key);
    assert.equal(asked, requests, key);
    assert.ok(Math.max(...measured) < 1500, `${key}: ${measured}`);
  }
});

test("the list is of 200 tickets, and a project with fewer is an error", async (t) => {
  let has = 1000;
  const sizes = new Set();
  const base = await server(t, (req, res) => {
    const size = Number(new URL(req.url, "http://x").searchParams.get("per_page"));
    sizes.add(size);
    send(res, listOf(Math.min(has, size)));
  });
  const list = benchmarks({ base, project: "demo", key: "" })["ticket-list-200"];
  assert.equal((await list({ left })).length, 20);
  assert.deepEqual([...sizes], [200]);
  for (has of [0, 199]) await assert.rejects(list({ left }), new RegExp(`the list has ${has} tickets and not 200`));
});

test("the 40 reads are of 40 tickets, 8 at a time, and fewer tickets are an error", async (t) => {
  let has = 1000;
  let now = 0;
  let most = 0;
  const read = {};
  const base = await server(t, async (req, res) => {
    const { pathname, searchParams } = new URL(req.url, "http://x");
    if (pathname.endsWith("/tickets")) return send(res, listOf(Math.min(has, Number(searchParams.get("per_page")))));
    read[pathname] = (read[pathname] ?? 0) + 1;
    most = Math.max(most, ++now);
    await sleep(10);
    now--;
    send(res, {});
  });
  const reads = benchmarks({ base, project: "demo", key: "" })["reads-40-by-8"];
  await reads({ left });
  assert.equal(most, AT_ONCE);
  assert.equal(AT_ONCE, 8);
  assert.equal(Object.keys(read).length, 40);
  assert.ok(Object.values(read).every((n) => n === 11));
  has = 39;
  await assert.rejects(reads({ left }), /the project has 39 tickets, and this takes 40/);
});

// ---- Chrome that does not go on ----

test("a server that takes the page's request and never answers ends the visit in time", async (t) => {
  const chrome = await browser(await server(t, silent));
  t.after(chrome.close);
  await assert.rejects(ends(10_000, chrome.firstVisit("/", "false", { what: "the board showed no ticket", left: () => 1000.5 })), /the board showed no ticket within 2 seconds/);
});

test("Chrome that dies during a visit ends it at once, and can be closed", async (t) => {
  const chrome = await browser(await server(t, silent));
  const visit = chrome.firstVisit("/", "false", { what: "no end" });
  setTimeout(() => process.kill(chrome.pid, "SIGKILL"), 500);
  await assert.rejects(ends(10_000, visit), /Chrome ended/); // and not after the 30 seconds of a page
  await assert.rejects(ends(5000, chrome.firstVisit("/", "false", { what: "no end" })), /Chrome ended/);
  await ends(10_000, chrome.close());
});

test("Chrome that starts and never says its address is given up and killed", async (t) => {
  const dir = folder(t);
  const file = path.join(dir, "chrome");
  writeFileSync(file, `#!/bin/sh\necho $$ > ${dir}/pid\ntrap '' TERM\nexec sleep 60\n`);
  chmodSync(file, 0o755);
  const installed = process.env.CHROME;
  process.env.CHROME = file;
  try {
    await assert.rejects(ends(15_000, browser("http://127.0.0.1:1", { left: () => 500 })), /Chrome was not ready within 1 seconds/);
  } finally {
    if (installed === undefined) delete process.env.CHROME;
    else process.env.CHROME = installed;
  }
  const pid = Number(readFileSync(path.join(dir, "pid"), "utf8"));
  assert.throws(() => process.kill(pid, 0), { code: "ESRCH" });
});

// ---- a run that is stopped ----

const script = fileURLToPath(new URL("measure.mjs", import.meta.url));
const command = (env) => spawn(process.execPath, [script], { stdio: "ignore", env: { ...process.env, BENCH_PROJECT: "demo", ...env } });

// The pause is longer than the quiet time this test allows, and the quiet time longer than the
// 10 seconds between two signs of life.
test("a pause is not silence, and the file is replaced and never written over", async (t) => {
  const dir = folder(t);
  const [out, alive, before] = ["results.json", "alive", "before.json"].map((name) => path.join(dir, name));
  writeFileSync(before, "an earlier run");
  linkSync(before, out); // one file with two names: writing over results.json would change both
  const base = await server(t, (req, res) => {
    if (req.url.endsWith("/version")) return send(res, { commit: "abc123" });
    if (req.url.startsWith("/api/")) return send(res, { ...listOf(200), sign_in: "required" });
    res.end('<script type="module" src="/main.js"></script>');
  });
  const run = command({ BENCH_URL: base, BENCH_OUT: out, BENCH_ALIVE: alive, BENCH_PAUSE_MINUTES: "0.5" });
  t.after(() => run.kill());
  const start = Date.now();
  assert.equal(await runEnded(alive, { stop: AbortSignal.timeout(90_000), quiet: 18_000, every: 100 }), "ended");
  assert.ok(Date.now() - start > 30_000);
  const { note, results } = JSON.parse(readFileSync(out, "utf8"));
  assert.equal(note, "");
  assert.ok(results.find((r) => r.key === "ticket-read").second);
  assert.equal(readFileSync(before, "utf8"), "an earlier run");
});

for (const signal of ["SIGHUP", "SIGINT", "SIGTERM"]) {
  test(`a command that gets ${signal} ends its Chrome`, async (t) => {
    const dir = folder(t);
    const pidFile = path.join(dir, "pid");
    const chrome = path.join(dir, "chrome");
    writeFileSync(chrome, `#!/bin/sh\necho $$ > "${pidFile}"\nexec "${process.env.CHROME ?? "google-chrome"}" "$@"\n`);
    chmodSync(chrome, 0o755);
    let opened;
    const visit = new Promise((done) => (opened = done));
    const base = await server(t, (req, res) => {
      if (req.url.endsWith("/version")) return send(res, { commit: "abc123" });
      if (req.url.startsWith("/api/")) return send(res, { sign_in: "off" });
      opened(); // the page is never answered: Chrome is in the middle of a visit
    });
    const run = command({ BENCH_URL: base, BENCH_OUT: path.join(dir, "results.json"), CHROME: chrome });
    const gone = once(run, "exit");
    await ends(20_000, visit);
    const pid = Number(readFileSync(pidFile, "utf8"));
    process.kill(pid, 0); // it runs
    run.kill(signal);
    await ends(5000, gone);
    const running = () => {
      try {
        return process.kill(pid, 0);
      } catch {
        return false;
      }
    };
    for (let i = 0; i < 40 && running(); i++) await sleep(50);
    const left = running();
    if (left) process.kill(pid, "SIGKILL");
    assert.ok(!left, "Chrome still runs");
  });
}

for (const signal of ["SIGKILL", "SIGTERM"]) {
  test(`a command that gets ${signal} leaves a whole file with what it had measured`, async (t) => {
    const dir = folder(t);
    const out = path.join(dir, "results.json");
    const alive = path.join(dir, "alive");
    const base = await server(t, (req, res) => {
      if (req.url.endsWith("/version")) return send(res, { commit: "abc123" });
      if (req.url.endsWith("/ignite")) return; // the last benchmark never ends
      if (req.url.startsWith("/api/")) return send(res, { ...listOf(200), sign_in: "required" });
      res.end('<script type="module" src="/main.js"></script>');
    });
    const run = command({ BENCH_URL: base, BENCH_OUT: out, BENCH_ALIVE: alive });
    const gone = once(run, "exit");
    for (let i = 0; i < 200 && !(existsSync(out) && readFileSync(out, "utf8").includes("the first was")); i++) await sleep(50);
    run.kill(signal);
    await gone;
    const { version, results } = JSON.parse(readFileSync(out, "utf8"));
    assert.equal(version, "abc123");
    assert.equal(results.length, 8);
    assert.ok(results.find((r) => r.key === "main-script-size").first);
    assert.match(results.find((r) => r.key === "ticket-read").error, /the first was [\d.]+$/);
    assert.match(results.find((r) => r.key === "session-briefing").error, /ended before this was measured/);
    assert.equal(readFileSync(alive, "utf8"), signal === "SIGKILL" ? "running" : "ended");
  });
}
