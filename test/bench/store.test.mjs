import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtempSync, readFileSync, rmSync, utimesSync, writeFileSync } from "node:fs";
import https from "node:https";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { ANSWER_MS, configMap, runEnded, store } from "./store.mjs";

const text = JSON.stringify({ run_key: "20270102t030405z-0a1b2c3d", results: [] });
const body = configMap(text, { prefix: "hadron-bench", instance: "hadron" });
const sending = (...answers) => {
  const sent = [];
  return { sent, send: async (b) => (sent.push(b), typeof answers[0] === "number" ? answers.shift() : Promise.reject(answers.shift())) };
};
const wait = async () => {};

test("a run is a ConfigMap of its own, named by its id, that cannot be changed", () => {
  assert.equal(body.metadata.name, "hadron-bench-20270102t030405z-0a1b2c3d");
  assert.equal(body.immutable, true);
  assert.equal(body.data["results.json"], text);
});

test("it is sent again when Kubernetes does not answer, and the same run twice is one", async () => {
  const again = sending(Object.assign(new Error(), { code: "ECONNRESET" }), 503, 409);
  assert.equal(await store(body, { send: again.send, wait }), body.metadata.name);
  assert.equal(again.sent.length, 3);
});

test("a refusal is an error at once, and so is no answer in five tries", async () => {
  const refused = sending(403, 201);
  await assert.rejects(store(body, { send: refused.send, wait }), /403/);
  assert.equal(refused.sent.length, 1);
  const down = sending(500, 500, 500, 500, 500, 201);
  await assert.rejects(store(body, { send: down.send, wait }), /500/);
  assert.equal(down.sent.length, 5);
});

test("what is there is stored when the run says it ended, when it was killed, and when the Job is stopped", async (t) => {
  const folder = mkdtempSync(path.join(tmpdir(), "bench-store-"));
  t.after(() => rmSync(folder, { recursive: true }));
  const alive = path.join(folder, "alive");
  const never = new AbortController().signal;

  writeFileSync(alive, "running");
  const ended = runEnded(alive, { stop: never, every: 10 });
  setTimeout(() => writeFileSync(alive, "ended"), 50);
  assert.equal(await ended, "ended");

  writeFileSync(alive, "running");
  utimesSync(alive, new Date(0), new Date(0)); // nobody has written it since
  assert.equal(await runEnded(alive, { stop: never, every: 10 }), "silent");
  assert.equal(await runEnded(path.join(folder, "none"), { stop: never, quiet: 50, every: 10 }), "silent");

  writeFileSync(alive, "running");
  assert.equal(await runEnded(alive, { stop: AbortSignal.timeout(50), every: 10 }), "stopped");
});

test("a run that was quiet for 100 seconds is not given up: it writes every 10", async (t) => {
  const folder = mkdtempSync(path.join(tmpdir(), "bench-store-"));
  t.after(() => rmSync(folder, { recursive: true }));
  const alive = path.join(folder, "alive");
  writeFileSync(alive, "running");
  utimesSync(alive, new Date(), new Date(Date.now() - 100_000));
  assert.equal(await runEnded(alive, { stop: AbortSignal.timeout(100), every: 10 }), "stopped");
});

test("the pod has time to stop for every try and every wait between them", async () => {
  let waited = 0;
  const down = sending(...Array(20).fill(500));
  await assert.rejects(store(body, { send: down.send, wait: async (ms) => void (waited += ms) }));
  const chart = readFileSync(new URL("../../charts/hadron/templates/bench-cronjob.yaml", import.meta.url), "utf8");
  const grace = Number(chart.match(/terminationGracePeriodSeconds: (\d+)/)[1]) * 1000;
  assert.ok(waited > 0 && waited + down.sent.length * ANSWER_MS < grace, `${waited} and ${down.sent.length} tries in ${grace}`);
});

// Against a Kubernetes of its own, over TLS as in the cluster.
test("the command stores what is there when it is told to stop, while the run still goes on", async (t) => {
  const folder = mkdtempSync(path.join(tmpdir(), "bench-store-"));
  t.after(() => rmSync(folder, { recursive: true }));
  const file = (name) => path.join(folder, name);
  execFileSync("openssl", ["req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes", "-days", "1",
    "-subj", "/CN=test", "-addext", "subjectAltName=IP:127.0.0.1", "-keyout", file("key"), "-out", file("ca.crt")], { stdio: "ignore" });
  for (const [name, content] of [["token", "the-token"], ["namespace", "demo"], ["results.json", text], ["alive", "running"]]) writeFileSync(file(name), content);

  const posts = [];
  const kubernetes = https.createServer({ key: readFileSync(file("key")), cert: readFileSync(file("ca.crt")) }, async (req, res) => {
    let sent = "";
    for await (const part of req) sent += part;
    posts.push({ method: req.method, url: req.url, as: req.headers.authorization, body: JSON.parse(sent) });
    res.writeHead(201).end("{}");
  });
  kubernetes.listen(0, "127.0.0.1");
  await once(kubernetes, "listening");
  t.after(() => kubernetes.close());

  const run = spawn(process.execPath, [fileURLToPath(new URL("store.mjs", import.meta.url))], {
    stdio: "ignore",
    env: {
      ...process.env, KUBERNETES_SERVICE_HOST: "127.0.0.1", KUBERNETES_SERVICE_PORT: `${kubernetes.address().port}`, STORE_ACCOUNT: folder,
      BENCH_OUT: file("results.json"), BENCH_ALIVE: file("alive"), STORE_PREFIX: "hadron-bench", STORE_INSTANCE: "hadron",
    },
  });
  t.after(() => run.kill("SIGKILL"));
  const gone = once(run, "exit", { signal: AbortSignal.timeout(20_000) });
  await new Promise((done) => setTimeout(done, 1500));
  assert.equal(posts.length, 0, "it waits while the run goes on");
  run.kill("SIGTERM");
  assert.deepEqual(await gone, [0, null]);
  assert.deepEqual(posts, [{ method: "POST", url: "/api/v1/namespaces/demo/configmaps", as: "Bearer the-token", body }]);
});
