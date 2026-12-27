import type { CostBreakdown, StageDuration, Telemetry, TelemetryStage } from "@/lib/types";
import { minutesAgo } from "./lane-fixtures";

// Telemetry answers for the tests, shaped as the server sends them: every
// group present, zeros and null quantiles where there is nothing to count.

const stageOrder: TelemetryStage[] = [
  "build",
  "pr_to_ci_pass",
  "review",
  "merge_queue",
  "merged_to_deployed",
  "lead_time",
];

export function stages(samples: Partial<Record<TelemetryStage, [count: number, p50: number, p90: number]>> = {}): StageDuration[] {
  return stageOrder.map((stage) => {
    const s = samples[stage];
    return { stage, count: s?.[0] ?? 0, p50_seconds: s?.[1] ?? null, p90_seconds: s?.[2] ?? null };
  });
}

export function cost(label: string, measured: number, estimated: number, count: number, tokens = [0, 0]): CostBreakdown {
  return {
    label,
    dollars: measured + estimated,
    measured_dollars: measured,
    estimated_dollars: estimated,
    count,
    tokens: tokens[0] + tokens[1],
    measured_tokens: tokens[0],
    estimated_tokens: tokens[1],
  };
}

// A lane that has just been planned: nothing to count anywhere.
export function emptyTelemetry(over: Partial<Telemetry> = {}): Telemetry {
  return {
    scope: "lane",
    lane: { id: "lane-2", display_id: "HDN-L2", name: "Lanes in the web UI", status: "active" },
    window: { from: minutesAgo(600), to: minutesAgo(0), bucket_seconds: 900 },
    progress: {
      tickets: 0,
      done: 0,
      cancelled: 0,
      merged: 0,
      percent_done: 0,
      by_status: [],
      burn_up: [
        { at: minutesAgo(600), scope: 0, merged: 0, done: 0 },
        { at: minutesAgo(0), scope: 0, merged: 0, done: 0 },
      ],
    },
    plan: { planned: 0, added: 0, removed: 0, plan_changes: 0, plan_changes_mid_lane: 0, added_tickets: [] },
    stages: stages(),
    rework: {
      fix_rounds: { total: 0, tickets: 0, max_per_ticket: 0 },
      ci: { runs: 0, passed: 0, failed: 0, fail_rate: null },
      queue_drops: {
        total: 0,
        by_reason: [
          { reason: "conflict", count: 0 },
          { reason: "flaky", count: 0 },
          { reason: "failure", count: 0 },
        ],
      },
      flaky_tests: { total: 0, distinct_tests: 0, tests: [] },
      reviews: { total: 0, approved: 0, changes_requested: 0, rejected: 0, fix_now: 0, follow_up: 0, dropped: 0 },
    },
    cost: {
      total: cost("total", 0, 0, 0),
      by_lane: [],
      by_wave: [],
      by_role: [],
      by_model: [],
      per_done_ticket: { done_tickets: 0, dollars: null, tokens: null },
    },
    concurrency: { cap: 3, running: 0, peak: 0, cap_exceeded: 0, series: [{ at: minutesAgo(600), running: 0 }] },
    health: {
      stale_lanes: 0,
      running_runs: 0,
      overdue_runs: 0,
      gates_awaiting_owner: 0,
      open_decisions: 0,
      lanes: [
        {
          lane_id: "lane-2",
          display_id: "HDN-L2",
          name: "Lanes in the web UI",
          status: "active",
          agent_cap: 3,
          stale: false,
          last_heartbeat_at: minutesAgo(1),
          heartbeat_age_seconds: 60,
          running_runs: 0,
          overdue_runs: 0,
          tickets: 0,
          done: 0,
          cancelled: 0,
        },
      ],
      overdue: [],
    },
    ...over,
  };
}

// A lane ten hours old with every group filled: the lane of the server's
// own telemetry test, with enough samples in two stages for a spread.
export function fullTelemetry(): Telemetry {
  const base = emptyTelemetry();
  return {
    ...base,
    progress: {
      tickets: 5,
      done: 2,
      cancelled: 1,
      merged: 3,
      percent_done: 50,
      by_status: [
        { status: "cancelled", count: 1 },
        { status: "done", count: 2 },
        { status: "in_progress", count: 1 },
        { status: "in_review", count: 1 },
      ],
      burn_up: [
        { at: minutesAgo(600), scope: 4, merged: 0, done: 0 },
        { at: minutesAgo(400), scope: 4, merged: 1, done: 1 },
        { at: minutesAgo(200), scope: 5, merged: 2, done: 1 },
        { at: minutesAgo(0), scope: 4, merged: 3, done: 2 },
      ],
    },
    plan: { planned: 4, added: 1, removed: 1, plan_changes: 3, plan_changes_mid_lane: 2, added_tickets: ["HDN-5"] },
    stages: stages({
      build: [6, 5400, 9720],
      pr_to_ci_pass: [5, 1200, 1680],
      review: [2, 2700, 3420],
      merge_queue: [2, 1200, 1680],
      lead_time: [3, 13800, 14280],
    }),
    rework: {
      fix_rounds: { total: 3, tickets: 2, max_per_ticket: 2 },
      ci: { runs: 5, passed: 3, failed: 2, fail_rate: 0.4 },
      queue_drops: {
        total: 1,
        by_reason: [
          { reason: "conflict", count: 0 },
          { reason: "flaky", count: 1 },
          { reason: "failure", count: 0 },
        ],
      },
      flaky_tests: { total: 1, distinct_tests: 1, tests: [{ test: "TestFlaky", count: 1 }] },
      reviews: { total: 3, approved: 2, changes_requested: 1, rejected: 0, fix_now: 3, follow_up: 3, dropped: 1 },
    },
    cost: {
      total: cost("total", 3.5, 7, 5, [1900, 3600]),
      by_lane: [cost("HDN-L2", 3.5, 7, 5, [1900, 3600])],
      by_wave: [cost("HDN-L2-W1", 3.5, 6, 4, [1900, 3000]), cost("", 0, 1, 1, [0, 600])],
      by_role: [cost("implementer", 3, 7, 4, [1500, 3600]), cost("reviewer", 0.5, 0, 1, [400, 0])],
      by_model: [cost("opus", 3, 6, 3, [1500, 3000]), cost("sonnet", 0.5, 1, 2, [400, 600])],
      per_done_ticket: { done_tickets: 2, dollars: 5.25, tokens: 2750 },
    },
    concurrency: {
      cap: 2,
      running: 1,
      peak: 3,
      cap_exceeded: 2,
      series: [
        { at: minutesAgo(600), running: 2 },
        { at: minutesAgo(585), running: 3 },
        { at: minutesAgo(570), running: 1 },
      ],
    },
    health: {
      ...base.health,
      running_runs: 1,
      overdue_runs: 1,
      gates_awaiting_owner: 1,
      open_decisions: 2,
      lanes: [{ ...base.health.lanes[0], agent_cap: 2, running_runs: 1, overdue_runs: 1, tickets: 5, done: 2, cancelled: 1 }],
      overdue: [
        {
          id: "run-9",
          role: "implementer",
          model: "opus",
          label: "impl-5",
          lane_display_id: "HDN-L2",
          ticket_display_id: "HDN-5",
          started_at: minutesAgo(480),
          running_seconds: 28800,
          overdue_after_seconds: 7200,
        },
      ],
    },
  };
}

// A lane a few hours old: five tickets, one merged, so one sample a stage,
// and a single run that reported tokens and no dollars.
export function sparseTelemetry(): Telemetry {
  const base = emptyTelemetry();
  return {
    ...base,
    window: { from: minutesAgo(180), to: minutesAgo(0), bucket_seconds: 300 },
    progress: {
      tickets: 5,
      done: 1,
      cancelled: 0,
      merged: 1,
      percent_done: 20,
      by_status: [
        { status: "ready", count: 3 },
        { status: "done", count: 1 },
        { status: "in_progress", count: 1 },
      ],
      burn_up: [
        { at: minutesAgo(180), scope: 5, merged: 0, done: 0 },
        { at: minutesAgo(0), scope: 5, merged: 1, done: 1 },
      ],
    },
    plan: { planned: 5, added: 0, removed: 0, plan_changes: 1, plan_changes_mid_lane: 0, added_tickets: [] },
    stages: stages({ build: [1, 3900, 3900], lead_time: [1, 6900, 6900] }),
    rework: { ...base.rework, ci: { runs: 1, passed: 1, failed: 0, fail_rate: 0 } },
    cost: {
      total: cost("total", 0, 0, 1, [0, 550_000]),
      by_lane: [cost("HDN-L2", 0, 0, 1, [0, 550_000])],
      by_wave: [cost("HDN-L2-W1", 0, 0, 1, [0, 550_000])],
      by_role: [cost("implementer", 0, 0, 1, [0, 550_000])],
      by_model: [cost("", 0, 0, 1, [0, 550_000])],
      per_done_ticket: { done_tickets: 1, dollars: 0, tokens: 550_000 },
    },
    concurrency: { cap: 3, running: 1, peak: 1, cap_exceeded: 0, series: [{ at: minutesAgo(180), running: 1 }] },
  };
}

// A long lane: 50 tickets, a full series of 60 steps, more added tickets
// than the server lists, ten flaky tests and long names.
export function largeTelemetry(): Telemetry {
  const base = fullTelemetry();
  const steps = Array.from({ length: 60 }, (_, i) => i);
  return {
    ...base,
    window: { from: minutesAgo(60 * 24 * 60), to: minutesAgo(0), bucket_seconds: 86400 },
    progress: {
      ...base.progress,
      tickets: 50,
      done: 40,
      cancelled: 2,
      merged: 44,
      percent_done: 83.3,
      burn_up: [
        ...steps.map((i) => ({ at: minutesAgo((60 - i) * 24 * 60), scope: 30 + Math.floor(i / 3), merged: Math.floor(i * 0.7), done: Math.floor(i * 0.66) })),
        { at: minutesAgo(0), scope: 48, merged: 44, done: 40 },
      ],
    },
    plan: {
      planned: 30,
      added: 60,
      removed: 4,
      plan_changes: 40,
      plan_changes_mid_lane: 38,
      added_tickets: Array.from({ length: 50 }, (_, i) => `HDN-${100 + i}`),
    },
    stages: stages({
      build: [44, 90_000, 400_000],
      pr_to_ci_pass: [44, 1500, 7200],
      review: [40, 5400, 30_000],
      merge_queue: [44, 900, 3000],
      merged_to_deployed: [30, 86_400, 260_000],
      lead_time: [44, 180_000, 520_000],
    }),
    rework: {
      ...base.rework,
      flaky_tests: {
        total: 31,
        distinct_tests: 14,
        tests: Array.from({ length: 10 }, (_, i) => ({
          test: `github.com/example/hadron/internal/api.TestAVeryLongTestNameNumber${i}/with_a_subtest`,
          count: 10 - i,
        })),
      },
    },
    cost: {
      ...base.cost,
      total: cost("total", 1200, 345.67, 150, [90_000_000, 30_000_000]),
      by_wave: Array.from({ length: 8 }, (_, i) => cost(`HDN-L2-W${i + 1}`, 150 - i * 10, 43 - i, 18, [11_000_000, 3_700_000])),
      by_model: [cost("a-model-with-a-very-long-name-that-does-not-fit-20261227", 1200, 345.67, 150, [90_000_000, 30_000_000])],
    },
    concurrency: {
      cap: 3,
      running: 2,
      peak: 7,
      cap_exceeded: 12,
      series: steps.map((i) => ({ at: minutesAgo((60 - i) * 24 * 60), running: i % 8 })),
    },
  };
}

// The project's telemetry over a range of days: the same groups, with
// by_lane and a row of health for each lane.
export function projectTelemetry(days: number): Telemetry {
  const base = fullTelemetry();
  return {
    ...base,
    scope: "project",
    lane: undefined,
    window: { from: minutesAgo(days * 24 * 60), to: minutesAgo(0), days, bucket_seconds: 43200 },
    health: {
      ...base.health,
      stale_lanes: 1,
      lanes: [
        base.health.lanes[0],
        {
          ...base.health.lanes[0],
          lane_id: "lane-3",
          display_id: "HDN-L3",
          name: "Rate limits",
          stale: true,
          last_heartbeat_at: null,
          heartbeat_age_seconds: null,
          overdue_runs: 0,
        },
      ],
      overdue: [...base.health.overdue, { ...base.health.overdue[0], id: "run-10", lane_display_id: undefined, ticket_display_id: undefined, label: undefined, model: undefined }],
    },
  };
}
