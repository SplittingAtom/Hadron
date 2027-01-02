import type { Tone } from "@/lib/tones";
import type {
  Benchmark,
  BenchmarkChange,
  BenchmarkHistory,
  BenchmarkResult,
  BenchmarkRun,
  BenchmarkSummary,
  Decision,
} from "@/lib/types";

// What the benchmark pages say, worked out from what the server sends. The
// server judges; nothing here compares two results.

/** How many compared runs make a baseline. */
const BASELINE_RUNS = 3;

/** A measured number: whole above 1,000, and four digits below. `short` is for an axis. */
export function formatNumber(value: number, short = false): string {
  if (short && Math.abs(value) >= 10_000) {
    return new Intl.NumberFormat("en", { notation: "compact", maximumSignificantDigits: 3 }).format(value);
  }
  const digits = Math.abs(value) >= 1000 ? { maximumFractionDigits: 0 } : { maximumSignificantDigits: 4 };
  return new Intl.NumberFormat("en", digits).format(value);
}

export function withUnit(value: number, unit: string): string {
  return unit === "%" ? `${formatNumber(value)} %` : `${formatNumber(value)} ${unit}`;
}

/** A change against the baseline: "+12.3 %". */
export function formatChange(percent: number): string {
  const text = new Intl.NumberFormat("en", { maximumFractionDigits: 1, signDisplay: "exceptZero" }).format(percent);
  return `${text} %`;
}

export function shortVersion(version: string): string {
  return /^[0-9a-f]{12,}$/i.test(version) ? version.slice(0, 7) : version;
}

/** The day of a moment, in the viewer's time zone. */
export function dayOf(at: string): string {
  return new Date(at).toLocaleDateString("en", { year: "numeric", month: "short", day: "numeric" });
}

/** A date that is a day already, such as the last day of an acceptance. */
export function dateOf(day: string): string {
  return new Date(`${day}T00:00:00Z`).toLocaleDateString("en", {
    year: "numeric",
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
}

/** One thing to say about how a benchmark stands: a few words, and a sentence. */
export interface Standing {
  words: string;
  tone: Tone;
  detail?: string;
}

const counted = (r: BenchmarkResult) => r.first?.samples;

/** How a benchmark stands in its environment, in words, the most important first. */
export function standings(b: Benchmark, newestRun?: BenchmarkRun): Standing[] {
  const out: Standing[] = [];
  if (!b.active) out.push({ words: "switched off", tone: "neutral", detail: "It is not measured or judged any more." });
  const measured = b.environments.includes(b.environment);
  if (!measured) {
    const elsewhere = b.environments.length > 0 ? ` It has results in ${b.environments.join(", ")}.` : "";
    if (b.active) out.push({ words: "not measured here", tone: "neutral", detail: `No result in ${b.environment} yet.${elsewhere}` });
    return out;
  }

  const beside = b.active ? "danger" : "neutral";
  if (b.state === "failed") {
    out.push({ words: "failed", tone: beside, detail: `The newest run could not measure it: ${b.latest?.error ?? "no reason given"}` });
  } else if (b.state === "new") {
    const runs = `${b.compared_runs} of ${BASELINE_RUNS} runs`;
    out.push(
      b.method > 1
        ? { words: `new method ${b.method}, ${runs}`, tone: "info", detail: "The way it is measured changed. A new baseline needs 3 runs, and earlier results are not compared with it." }
        : { words: `new, ${runs}`, tone: "info", detail: "The first 3 runs make its baseline." },
    );
  } else if (b.state === "worse") {
    out.push({ words: "worse", tone: beside });
  } else {
    out.push({ words: b.state, tone: b.state === "better" ? "success" : "neutral" });
  }
  if (b.over_target) out.push({ words: b.better === "lower" ? "over target" : "under target", tone: beside });

  for (const flag of b.active ? b.flags.filter((f) => f.environment === b.environment) : []) {
    if (flag.accepted) {
      out.push({ words: `accepted until ${dateOf(flag.accepted_until!)}`, tone: "violet", detail: `Accepted by ${flag.accepted_by}.` });
    }
    if (flag.ticket_display_id) out.push({ words: `ticket ${flag.ticket_display_id}`, tone: "info" });
  }

  if (b.latest && b.latest.value !== null && !b.latest.compared) {
    const samples = counted(b.latest);
    const many = samples === undefined ? "too few samples" : `only ${samples} samples`;
    const judged = b.judged?.run ? ` It is judged by the result of ${dayOf(b.judged.run.measured_at)}.` : "";
    out.push({ words: "few samples", tone: "warning", detail: `The newest result has ${many}, so it is not compared.${judged}` });
  }
  if (b.active && newestRun && b.latest?.run?.id !== newestRun.id) {
    out.push({ words: "not in the newest run", tone: "warning", detail: b.latest?.run ? `Last measured on ${dayOf(b.latest.run.measured_at)}.` : undefined });
  }
  const miss = b.better === "lower" ? "over target" : "under target";
  for (const [word, where] of [["worse", b.worse_in], [miss, b.over_target_in]] as const) {
    const others = b.active ? where.filter((e) => e !== b.environment) : [];
    if (others.length > 0) out.push({ words: `${word} in ${others.join(", ")}`, tone: "warning" });
  }
  return out;
}

/** What one result was, in words: whether it counts, and if not, why. */
export function resultState(r: BenchmarkResult, method: number): string {
  if (r.run?.voided_at) return `Voided: ${r.run.void_reason ?? "no reason given"}`;
  if (r.value === null) return `Failed: ${r.error ?? "no reason given"}`;
  if (r.run?.history) return "History: measured differently, not compared";
  if (!r.compared) return "Too few samples, not compared";
  return r.method === method ? "Compared" : `Compared, with method ${r.method}`;
}

/** The newest run that counts, and the voided one that is newer than it. */
export function newestRuns(runs: BenchmarkRun[]): { counts?: BenchmarkRun; voided?: BenchmarkRun } {
  const at = runs.findIndex((r) => !r.voided_at && !r.history);
  const before = at < 0 ? runs : runs.slice(0, at);
  return { counts: runs[at], voided: before.find((r) => r.voided_at) };
}

/** The active benchmarks of an environment that its newest run has no result for. */
export function notInRun(list: Benchmark[], run: BenchmarkRun): Benchmark[] {
  return list.filter((b) => b.active && b.environments.includes(run.environment) && b.latest?.run?.id !== run.id);
}

/**
 * The keys of answered questions that wait again: a flag that is neither
 * accepted now nor has a ticket, and has no open question. Hadron asks anew with
 * the next run.
 */
export function waitingAgain(list: Benchmark[], open: Decision[]): string[] {
  const asked = new Set(open.map((d) => d.key));
  return list
    .filter((b) => b.active)
    .flatMap((b) => b.flags.filter((f) => !f.accepted && !f.ticket_display_id && !asked.has(f.decision_key)))
    .map((f) => f.decision_key);
}

/** What a question is about, in a few words: the figure and what is wrong with it, or the number proposed. */
export function problemText(b: Benchmark, proposal?: Decision["benchmark_proposal"]): string {
  if (proposal) {
    const names: Record<string, string> = { target: "target", limit: "limit", baseline: "baseline" };
    return `Proposed ${names[proposal.field] ?? proposal.field}: ${withUnit(proposal.value, proposal.field === "limit" ? "%" : b.unit)}`;
  }
  // What it is judged by: the newest result may have failed or have few samples.
  const value = (b.judged ?? b.latest)?.value;
  const wrong = [
    b.worse_in.includes(b.environment) &&
      (b.change_percent === null ? "worse" : `worse, ${formatChange(b.change_percent)} against the baseline`),
    b.over_target_in.includes(b.environment) &&
      `${b.better === "lower" ? "over" : "under"} the target${b.target === null ? "" : ` of ${withUnit(b.target, b.unit)}`}`,
  ].filter(Boolean);
  return [value === undefined || value === null ? "" : withUnit(value, b.unit), wrong.join(" and ")].filter(Boolean).join(": ");
}

/** Whether somebody had to approve a change, and who. */
export function approvalText(c: BenchmarkChange): string {
  if (c.approved_by) return c.approved_by;
  // A first baseline that somebody sets takes an approval; only Hadron makes one without.
  if (c.field === "baseline" && c.old_value === null) return `No approval needed: Hadron set it from the first ${BASELINE_RUNS} runs`;
  return `No approval needed. Entered by ${c.entered_by}`;
}

export function dueText(s: BenchmarkSummary): string {
  if (s.due_reason === "none") return `no results from ${s.environment} yet`;
  if (s.due_reason === "deployment") return `${s.environment} was deployed after the newest results`;
  return "the newest are more than 7 days old";
}

/** What a change was: "Target: 50 to 60". */
export function changeText(c: BenchmarkChange, unit: string): string {
  const word = (v: BenchmarkChange["new_value"]) => {
    if (v === null || v === undefined) return "none";
    if (typeof v === "boolean") return v ? "on" : "off";
    if (typeof v === "string") return dateOf(v);
    if (c.field === "method") return String(v);
    return withUnit(v, c.field === "limit" ? "%" : unit);
  };
  const names: Record<string, string> = { active: "Switched", acceptance: "Accepted until" };
  const name = names[c.field] ?? c.field[0].toUpperCase() + c.field.slice(1);
  if (c.field === "active") return `${name} ${word(c.new_value)}`;
  if (c.field === "acceptance") return c.new_value === null ? "Acceptance ended" : `${name} ${word(c.new_value)}`;
  return c.old_value === null ? `${name}: ${word(c.new_value)}` : `${name}: ${word(c.old_value)} to ${word(c.new_value)}`;
}

/** What the chart of one benchmark draws: a point for each result, the oldest first. */
export interface BenchmarkChart {
  times: number[];
  compared: (number | null)[];
  few: (number | null)[];
  history: (number | null)[];
  voided: (number | null)[];
  baseline: (number | null)[];
  // Where the method changed.
  breaks: number[];
  failed: number[];
  notes: string[][];
}

export function chartOf(h: BenchmarkHistory, method: number): BenchmarkChart {
  const results = [...h.results].reverse();
  const baselines = [...h.baselines].reverse();
  const only = (is: (r: BenchmarkResult) => boolean) => results.map((r) => (is(r) ? r.value : null));
  const voided = (r: BenchmarkResult) => Boolean(r.run!.voided_at);
  const history = (r: BenchmarkResult) => !voided(r) && r.run!.history;
  const plain = (r: BenchmarkResult) => !voided(r) && !r.run!.history;

  // The baseline a result was held to: the last one of its method when it was
  // sent, or the method's first, which it helped to make. What is not compared
  // keeps the line as it was.
  let held: number | null = null;
  const baseline = results.map((r) => {
    if (plain(r)) {
      const own = baselines.filter((b) => b.method === r.method);
      const then = own.filter((b) => b.created_at <= r.run!.created_at).at(-1) ?? own[0];
      held = then?.value ?? null;
    }
    return held;
  });
  let before: number | undefined;
  const breaks: number[] = [];
  results.forEach((r, i) => {
    if (!plain(r)) return;
    if (before !== undefined && before !== r.method) breaks.push(i);
    before = r.method;
  });
  return {
    times: results.map((r) => Date.parse(r.run!.measured_at)),
    compared: only((r) => plain(r) && r.compared),
    few: only((r) => plain(r) && !r.compared),
    history: only(history),
    voided: only(voided),
    baseline,
    breaks,
    failed: results.filter((r) => plain(r) && r.value === null).map((r) => Date.parse(r.run!.measured_at)),
    notes: results.map((r) => [
      resultState(r, method),
      `Version ${shortVersion(r.run!.version)}`,
      ...(r.data_size ? [`Measured with ${r.data_size.count.toLocaleString("en")} ${r.data_size.of}`] : []),
    ]),
  };
}
