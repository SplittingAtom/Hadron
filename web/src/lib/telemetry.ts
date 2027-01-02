import type { CSSProperties } from "react";
import { format } from "date-fns";
import type { StageDuration, TelemetryStage } from "@/lib/types";

// What the telemetry views work out from what the server sends: names,
// scales and ticks. Nothing here asks the server for anything, and nothing
// here changes a figure.

// Below this many samples a stage's 90th percentile is drawn from too few
// tickets to mean much: the median is shown and the spread is not.
export const FEW_SAMPLES = 5;

// The stages in the server's order, each with its name and the two
// milestones it runs between, in the words of the API reference.
export const stageInfo: Record<TelemetryStage, { name: string; span: string }> = {
  build: { name: "Build", span: "claim to pull request opened" },
  pr_to_ci_pass: { name: "Pull request to CI pass", span: "pull request opened to first CI pass" },
  review: { name: "Review", span: "CI pass to first approval" },
  merge_queue: { name: "Merge queue", span: "queued to merged" },
  merged_to_deployed: { name: "Merged to deployed", span: "merged to first deploy" },
  lead_time: { name: "Lead time", span: "claim to merged" },
};

export function stageName(stage: string): string {
  return stageInfo[stage as TelemetryStage]?.name ?? stage.replace(/_/g, " ");
}

// Whether a stage has enough samples for its spread to be drawn.
export function hasSpread(stage: StageDuration): boolean {
  return stage.count >= FEW_SAMPLES && stage.p90_seconds !== null;
}

// The unit an axis of durations is drawn in, chosen so its ticks are small
// whole numbers: seconds under two minutes, minutes under two hours, hours
// under three days, days beyond.
export interface DurationUnit {
  name: "seconds" | "minutes" | "hours" | "days";
  seconds: number;
}

export function durationUnit(maxSeconds: number): DurationUnit {
  if (maxSeconds < 120) return { name: "seconds", seconds: 1 };
  if (maxSeconds < 2 * 3600) return { name: "minutes", seconds: 60 };
  if (maxSeconds < 72 * 3600) return { name: "hours", seconds: 3600 };
  return { name: "days", seconds: 86400 };
}

// Round ticks from 0 to at least `max`: steps of 1, 2 or 5 times a power of
// ten, about `about` of them. With `whole`, never a step below 1 (counts).
export function niceTicks(max: number, about = 4, whole = false): number[] {
  const top = max > 0 ? max : 1;
  const rough = top / about;
  const power = Math.pow(10, Math.floor(Math.log10(rough)));
  let step = [1, 2, 5, 10].map((m) => m * power).find((s) => s >= rough) ?? 10 * power;
  if (whole) step = Math.max(1, Math.round(step));
  const ticks: number[] = [];
  // Multiplying an index keeps 0.1 + 0.2 out of the labels.
  for (let i = 0; i * step < top + step - 1e-9; i++) ticks.push(Number((i * step).toPrecision(12)));
  return ticks;
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const timeSteps = [
  MINUTE,
  5 * MINUTE,
  15 * MINUTE,
  30 * MINUTE,
  HOUR,
  2 * HOUR,
  3 * HOUR,
  6 * HOUR,
  12 * HOUR,
  DAY,
  2 * DAY,
  7 * DAY,
  14 * DAY,
  30 * DAY,
  60 * DAY,
  90 * DAY,
  180 * DAY,
  365 * DAY,
];

export interface TimeTick {
  at: number;
  // The time of day, or the date when the steps are days.
  label: string;
  // The date, on the first tick and where the day changes.
  day?: string;
}

// Ticks along a time axis in the viewer's own time zone: on the hour or at
// midnight where the step allows, at most `most` of them.
export function timeTicks(from: number, to: number, most: number): TimeTick[] {
  const span = Math.max(to - from, MINUTE);
  const step = timeSteps.find((s) => span / s <= Math.max(most, 2)) ?? timeSteps[timeSteps.length - 1];
  const ticks: TimeTick[] = [];
  const cursor = new Date(from);
  cursor.setHours(0, 0, 0, 0);
  if (step >= DAY) {
    const days = step / DAY;
    for (; cursor.getTime() <= to; cursor.setDate(cursor.getDate() + days)) {
      if (cursor.getTime() >= from) {
        ticks.push({ at: cursor.getTime(), label: format(cursor, step >= 90 * DAY ? "MMM yyyy" : "MMM d") });
      }
    }
    return ticks;
  }
  let lastDay = "";
  for (let at = cursor.getTime(); at <= to; at += step) {
    if (at < from) continue;
    const day = format(at, "MMM d");
    ticks.push({ at, label: format(at, "HH:mm"), day: day !== lastDay ? day : undefined });
    lastDay = day;
  }
  return ticks;
}

// A moment as the readouts and tables show it, in the viewer's time zone.
export function formatMoment(at: number | string): string {
  return format(new Date(at), "MMM d, HH:mm");
}

// The viewer's time zone by name, for the axis: "America/Chicago".
export function timeZoneName(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "local time";
  } catch {
    return "local time";
  }
}

// A share as a whole percentage: 0.4 is "40%".
export function formatShare(share: number): string {
  return `${Math.round(share * 100)}%`;
}

// A count with its noun: 1 ticket, 2 tickets.
export function count(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`;
}

// An estimated amount is drawn in the colour of the measured one, hatched,
// so the two differ by pattern and not by colour alone.
export const hatched: CSSProperties = {
  backgroundColor: "color-mix(in oklab, var(--chart-1) 18%, transparent)",
  backgroundImage:
    "repeating-linear-gradient(135deg, var(--chart-1) 0 1.5px, transparent 1.5px 5px)",
};
