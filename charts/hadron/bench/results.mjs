// results.json: the statistics, the two measurements and what Hadron takes
// (POST /projects/{slug}/benchmark-runs).
import { randomBytes } from "node:crypto";
import { readFileSync } from "node:fs";
import { Unmeasured, reason, timeFor } from "./read.mjs";

export const LONGEST_MS = 10 * 60_000;
export const definitions = JSON.parse(readFileSync(new URL("benchmarks.json", import.meta.url), "utf8"));

const round = (n) => Math.round(n * 10) / 10;

export function median(numbers) {
  const sorted = [...numbers].sort((a, b) => a - b);
  const half = sorted.length >> 1;
  return sorted.length % 2 ? sorted[half] : (sorted[half - 1] + sorted[half]) / 2;
}

export function summary(samples) {
  if (samples.length === 0 || !samples.every(Number.isFinite)) throw new Unmeasured("a sample is not a number");
  return { value: round(median(samples)), samples: samples.length, low: round(Math.min(...samples)), high: round(Math.max(...samples)) };
}

// The id a run keeps, so that sending it twice stores it once. Also a valid Kubernetes name.
export const runKey = (at) => `${at.toISOString().slice(0, 19).replace(/[-:]/g, "").toLowerCase()}z-${randomBytes(4).toString("hex")}`;

export const run = ({ at, key = runKey(at), environment, version, note = "", results }) => ({
  run_key: key,
  environment,
  version,
  measured_at: at.toISOString(),
  note,
  history: false,
  results,
});

const short = (version) => version.slice(0, 12);

// Measures everything twice and returns the run.
//
//   benchmarks  the definitions to measure, in order
//   measure     for each key, a function that returns the samples
//   version     reads the version of the system
//   dataSize    reads what the results depend on, or is left out
//   pause       waits between the two measurements
//   keep        takes the run as far as it is known, after every benchmark: a run that is stopped
//               leaves the last one. What it has not measured is an error there
//
// measure, version and dataSize are given { left }, which says how many milliseconds of the
// measurement are left. When they are used up, the benchmarks that remain are errors.
//
// The version is read before and after every benchmark. A result counts only when each of them was
// the run's version, so two versions are never mixed in one. What cannot be measured is an error in
// its place, and the others go on.
export async function measureTwice({
  benchmarks, measure, version, dataSize, pause, environment,
  keep = () => {}, now = () => new Date(), say = () => {}, longest = LONGEST_MS,
}) {
  const at = now();
  const key = runKey(at);
  const measured = await version({}); // without it there is no run to write
  const passes = [{}, {}];
  let size;

  const known = (ended) => {
    const results = benchmarks.map((benchmark) => result(benchmark, passes, size));
    const changed = results.find((r) => r.error?.startsWith("the version changed"));
    return run({ at, key, environment, version: measured, note: [changed?.error, !ended && "the run ended early"].filter(Boolean).join("; "), results });
  };

  for (const [nth, pass] of passes.entries()) {
    if (nth === 1) await pause();
    const start = performance.now();
    const time = { left: () => longest - (performance.now() - start) };
    if (nth === 0 && dataSize) {
      size = await dataSize(time).catch((err) => void say(`data size: ${reason(err)}`));
    }
    for (const { key, kind } of benchmarks) {
      if (nth === 1 && (kind === "exact" || passes[0][key].error)) continue;
      try {
        timeFor(time.left);
        const before = await version(time);
        const samples = await measure[key](time);
        const after = await version(time);
        const other = [before, after].find((v) => v !== measured);
        if (other) throw new Unmeasured(`the version changed from ${short(measured)} to ${short(other)} during the run`);
        pass[key] = kind === "exact" ? { value: samples[0], samples: 1 } : summary(samples);
      } catch (err) {
        pass[key] = { error: reason(err) };
      }
      say(`${nth ? "second" : "first"} ${key}: ${pass[key].error ?? pass[key].value}`);
      keep(known(false));
    }
  }
  const all = known(true);
  keep(all);
  return all;
}

// A benchmark's entry. A timed one counts only with both measurements; alone, the first is told in the
// error and not lost.
function result({ key, method, kind }, [{ [key]: first }, { [key]: second }], size) {
  const error = first?.error ?? second?.error;
  if (error) return { key, method, error };
  if (!first) return { key, method, error: "the run ended before this was measured" };
  if (kind === "exact") return { key, method, first };
  if (!second) return { key, method, error: `the run ended before the second measurement; the first was ${first.value}` };
  return { key, method, first, second, ...(size && { data_size: size }) };
}
