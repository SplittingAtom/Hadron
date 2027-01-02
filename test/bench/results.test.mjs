// The statistics, the format and what happens when the version changes.  node --test test/bench/*.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import { benchmarks, settings } from "./measure.mjs";
import { Unmeasured } from "./read.mjs";
import { LONGEST_MS, definitions, measureTwice, median, summary } from "./results.mjs";

test("the median, and a summary with the number of samples, the lowest and the highest", () => {
  assert.equal(median([3]), 3);
  assert.equal(median([9, 1, 10]), 9); // by number, not by text
  assert.equal(median([4, 1, 2, 3]), 2.5);
  assert.deepEqual(summary([30.04, 10.16, 20.25]), { value: 20.3, samples: 3, low: 10.2, high: 30 });
  assert.throws(() => summary([]), Unmeasured);
  assert.throws(() => summary([1, NaN]), Unmeasured);
});

test("the nine definitions are what Hadron takes, and the script measures all but the one of CI", () => {
  assert.equal(definitions.length, 9);
  assert.equal(new Set(definitions.map((d) => d.key)).size, 9);
  for (const d of definitions) {
    assert.deepEqual(Object.keys(d).sort(), ["area", "better", "how", "key", "kind", "method", "name", "unit"]);
    assert.match(d.key, /^[a-z0-9-]+$/);
    assert.ok(["timed", "exact"].includes(d.kind) && d.better === "lower" && d.method === 1);
  }
  const measured = Object.keys(benchmarks({ base: "http://x", project: "p" }));
  assert.deepEqual(definitions.map((d) => d.key).filter((key) => !measured.includes(key)), ["mcp-ticket-tokens"]);
  assert.ok(measured.every((key) => definitions.some((d) => d.key === key)));
});

const two = [
  { key: "read", kind: "timed", method: 3 },
  { key: "size", kind: "exact", method: 1 },
  { key: "list", kind: "timed", method: 1 },
];
const measures = (over = {}) => ({ read: async () => [5, 7, 6, 8, 4], size: async () => [1234], list: async () => [1, 1, 1, 1, 2], ...over });
const go = (over) =>
  measureTwice({
    benchmarks: two,
    measure: measures(),
    version: async () => "aaa",
    dataSize: async () => ({ count: 200, of: "tickets" }),
    pause: async () => {},
    environment: "production",
    now: () => new Date("2027-01-02T03:04:05.678Z"),
    ...over,
  });
const errors = (run) => Object.fromEntries(run.results.filter((r) => r.error).map((r) => [r.key, r.error]));

test("a run has the format of the contract: timed results twice, an exact one once", async () => {
  let pauses = 0;
  const { run_key, ...run } = await go({ pause: async () => void pauses++ });
  const read = { value: 6, samples: 5, low: 4, high: 8 };
  const list = { value: 1, samples: 5, low: 1, high: 2 };
  const data_size = { count: 200, of: "tickets" };
  assert.match(run_key, /^20270102t030405z-[0-9a-f]{8}$/);
  assert.equal(pauses, 1);
  assert.deepEqual(run, {
    environment: "production",
    version: "aaa",
    measured_at: "2027-01-02T03:04:05.678Z",
    note: "",
    history: false,
    results: [
      { key: "read", method: 3, first: read, second: read, data_size },
      { key: "size", method: 1, first: { value: 1234, samples: 1 } },
      { key: "list", method: 1, first: list, second: list, data_size },
    ],
  });
  assert.notEqual((await go()).run_key, run_key);
});

test("what cannot be measured, in either measurement, is an error and the others go on", async () => {
  let asked = 0;
  const run = await go({
    dataSize: async () => { throw new Error("no"); },
    measure: measures({
      read: async () => { throw Object.assign(new Error("connect ECONNREFUSED 192.0.2.1:80"), { code: "ECONNREFUSED" }); },
      list: async () => { if (++asked === 2) throw new Unmeasured("the list answered 500"); return [1, 1, 1, 1, 1]; },
    }),
  });
  assert.deepEqual(errors(run), { read: "not measured: ECONNREFUSED", list: "the list answered 500" }); // no address
  assert.deepEqual(run.results[1], { key: "size", method: 1, first: { value: 1234, samples: 1 } });
  assert.ok(run.results.every((r) => !r.error || !r.first), "a failed result has no figures");
});

test("a version that changes between the measurements fails what was measured twice", async () => {
  let now = "a".repeat(40);
  const kept = [];
  const run = await go({ version: async () => now, pause: async () => void (now = "b".repeat(40)), keep: (r) => kept.push(r) });
  const error = "the version changed from aaaaaaaaaaaa to bbbbbbbbbbbb during the run";
  assert.deepEqual(errors(run), { read: error, list: error });
  assert.equal(run.version, "a".repeat(40));
  assert.equal(run.note, error);
  assert.equal(kept.at(-2).note, `${error}; the run ended early`, "a run that is stopped as well says both");
  assert.equal(run.results[1].first.value, 1234, "the size is of the first version alone");
});

test("a version that changes within the first measurement fails what came after, also when it stays", async () => {
  let now = "aaa";
  const run = await go({ version: async () => now, measure: measures({ size: async () => ((now = "bbb"), [1]) }) });
  assert.deepEqual(Object.keys(errors(run)), ["read", "size", "list"]);
});

test("no version, no run", () => assert.rejects(go({ version: async () => { throw new Unmeasured("the version answered 500"); } }), /500/));

test("the settings: an address and a project are required, and the pause is 30 minutes", () => {
  const env = { BENCH_URL: "https://hadron.example.com/", BENCH_PROJECT: "demo" };
  assert.deepEqual(settings(env), { base: "https://hadron.example.com", project: "demo", key: "", ticket: "", environment: "production", out: "results.json", minutes: 30 });
  assert.equal(settings({ ...env, BENCH_PAUSE_MINUTES: "0.05" }).minutes, 0.05);
  assert.equal(settings({ ...env, BENCH_PAUSE_MINUTES: "0" }).minutes, 0);
  for (const wrong of [{ BENCH_URL: "" }, { BENCH_PROJECT: "" }, { BENCH_URL: "ftp://x" }, { BENCH_PAUSE_MINUTES: "soon" }, { BENCH_PAUSE_MINUTES: "-1" }]) {
    assert.throws(() => settings({ ...env, ...wrong }));
  }
});

test("when the time of a measurement is used up, what is left is an error and asks nothing more", async () => {
  assert.equal(LONGEST_MS, 10 * 60_000);
  let versions = 0;
  let lists = 0;
  const run = await go({
    longest: 80,
    version: async ({ left }) => (versions++, assert.ok(versions === 1 ? !left : left() > 0, "the version is read in the time of the measurement"), "aaa"),
    measure: measures({
      size: async ({ left }) => { while (left() > 0) await new Promise((done) => setTimeout(done, 5)); throw new Unmeasured("cut off"); },
      list: async () => (lists++, [1]),
    }),
  });
  assert.deepEqual(errors(run), { size: "cut off", list: "the 10 minutes for one measurement were used up" });
  assert.equal(lists, 0);
  assert.equal(versions, 6); // the run's, two around read, one before size, and two around read again
});

test("the second measurement has its own time, and the pause is in neither", async () => {
  const wait = (ms) => new Promise((done) => setTimeout(done, ms));
  const run = await go({ longest: 150, pause: () => wait(200), measure: measures({ read: async () => (await wait(90), [1, 1, 1, 1, 1]) }) });
  assert.deepEqual(errors(run), {});
});

test("after every benchmark the run is kept as far as it is known, and what is missing is an error", async () => {
  const kept = [];
  const all = await go({ keep: (run) => kept.push(structuredClone(run)) });
  const missing = "the run ended before this was measured";
  const half = (value) => `the run ended before the second measurement; the first was ${value}`;
  assert.deepEqual(kept.map(errors), [
    { read: half(6), size: missing, list: missing },
    { read: half(6), list: missing },
    { read: half(6), list: half(1) }, // the first measurement is done
    { list: half(1) },
    {},
    {},
  ]);
  for (const run of kept) {
    assert.equal(run.run_key, all.run_key);
    assert.equal(run.measured_at, all.measured_at);
    assert.ok(run.results.every((r) => Boolean(r.error) !== Boolean(r.first)));
  }
  assert.equal(kept[0].note, "the run ended early");
  assert.deepEqual(kept.at(-1), all);
  assert.equal(all.note, "");
});
