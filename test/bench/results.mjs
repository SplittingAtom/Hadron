// results.json: the statistics, the two measurements and what Hadron takes
// (POST /projects/{slug}/benchmark-runs).
import { randomBytes } from "node:crypto";
import { readFileSync } from "node:fs";
import { Unmeasured, reason } from "./read.mjs";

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

export const run = ({ at, environment, version, note = "", results }) => ({
  run_key: runKey(at),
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
//   measure     for each key, a function that takes a pass ({ left }) and returns the samples
//   version     reads the version of the system
//   dataSize    reads what the results depend on, or is left out
//   pause       waits between the two measurements
//
// The version is read before and after every benchmark. A result counts only when each of them was
// the run's version, so two versions are never mixed in one. What cannot be measured is an error in
// its place, and the others go on.
export async function measureTwice({ benchmarks, measure, version, dataSize, pause, environment, now = () => new Date(), say = () => {} }) {
  const at = now();
  const measured = await version(); // without it there is no run to write
  const passes = [];
  let size;

  for (const nth of ["first", "second"]) {
    if (nth === "second") await pause();
    const start = performance.now();
    const left = () => LONGEST_MS - (performance.now() - start);
    const pass = {};
    passes.push(pass);
    if (nth === "first" && dataSize) {
      size = await dataSize().catch((err) => void say(`data size: ${reason(err)}`));
    }
    for (const { key, kind } of benchmarks) {
      if (nth === "second" && (kind === "exact" || passes[0][key].error)) continue;
      try {
        const before = await version();
        const samples = await measure[key]({ left });
        const after = await version();
        const other = [before, after].find((v) => v !== measured);
        if (other) throw new Unmeasured(`the version changed from ${short(measured)} to ${short(other)} during the run`);
        pass[key] = kind === "exact" ? { value: samples[0], samples: 1 } : summary(samples);
        say(`${nth} ${key}: ${pass[key].value}`);
      } catch (err) {
        pass[key] = { error: reason(err) };
        say(`${nth} ${key}: ${pass[key].error}`);
      }
    }
  }

  const [first, second] = passes;
  const results = benchmarks.map(({ key, method, kind }) => {
    const error = first[key].error ?? second[key]?.error;
    if (error) return { key, method, error };
    return { key, method, first: first[key], ...(kind !== "exact" && { second: second[key], ...(size && { data_size: size }) }) };
  });
  const changed = results.find((r) => r.error?.startsWith("the version changed"));
  return run({ at, environment, version: measured, note: changed?.error, results });
}
