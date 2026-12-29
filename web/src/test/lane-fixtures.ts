import type {
  AgentRun,
  Deploy,
  AcceptanceItem,
  Gate,
  GateAcceptance,
  GateItem,
  Lane,
  LaneDetail,
  LaneLogEntry,
  WaveDetail,
  WaveTicket,
} from "@/lib/types";

// Records for the lane pages' tests. Times are given as minutes before now,
// because the pages show ages.
export function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

export function lane(over: Partial<Lane> = {}): Lane {
  return {
    id: "lane-2",
    project_id: "p",
    number: 2,
    display_id: "HDN-L2",
    name: "Lanes in the web UI",
    goal: "Show a lane's progress to the owner",
    status: "active",
    agent_cap: 3,
    next: "Wait for wave 2 to merge",
    next_updated_at: minutesAgo(5),
    coordinator: "claude-coordinator",
    last_heartbeat_at: minutesAgo(12),
    started_at: minutesAgo(600),
    created_at: minutesAgo(900),
    updated_at: minutesAgo(5),
    ...over,
  };
}

export function waveTicket(n: number, over: Partial<WaveTicket> = {}): WaveTicket {
  return {
    ticket_id: `t${n}`,
    display_id: `HDN-${n}`,
    title: `Ticket ${n}`,
    status: "ready",
    priority: "medium",
    position: 1,
    added_at: minutesAgo(800),
    ...over,
  };
}

export function wave(seq: number, over: Partial<WaveDetail> = {}): WaveDetail {
  return {
    id: `wave-${seq}`,
    lane_id: "lane-2",
    seq,
    display_id: `HDN-L2-W${seq}`,
    name: `Wave number ${seq}`,
    status: "planned",
    created_at: minutesAgo(900),
    updated_at: minutesAgo(900),
    tickets: [],
    ...over,
  };
}

export function deploy(over: Partial<Deploy> = {}): Deploy {
  return {
    id: "deploy-1",
    project_id: "p",
    wave_id: "wave-1",
    wave_display_id: "HDN-L2-W1",
    lane_id: "lane-2",
    environment: "production",
    version: "v0.2.0-rc1",
    commit_sha: "abc1234def5678",
    status: "succeeded",
    browser_passed: 12,
    browser_failed: 0,
    started_by: "claude-coordinator",
    started_at: minutesAgo(100),
    finished_at: minutesAgo(92),
    created_at: minutesAgo(100),
    updated_at: minutesAgo(92),
    ...over,
  };
}

export function gateItem(n: number, over: Partial<GateItem> = {}): GateItem {
  return {
    id: `item-${n}`,
    gate_id: "gate-1",
    text: `Check number ${n}`,
    kind: "check",
    state: "open",
    created_by: "claude-coordinator",
    created_at: minutesAgo(300),
    updated_at: minutesAgo(300),
    ...over,
  };
}

export function acceptanceItem(n: number, over: Partial<AcceptanceItem> = {}): AcceptanceItem {
  return {
    id: `try-${n}`,
    gate_id: "gate-1",
    step: `Step ${n}`,
    expect: `Result ${n}`,
    created_by: "claude-b",
    created_at: minutesAgo(200),
    updated_at: minutesAgo(200),
    ...over,
  };
}

// A gate's user acceptance list, counted as the server counts it.
export function acceptance(...items: AcceptanceItem[]): GateAcceptance {
  const count = (r?: string) => items.filter((i) => i.mark?.result === r).length;
  const [passed, failed, skipped, unmarked] = [count("passed"), count("failed"), count("skipped"), count(undefined)];
  return { total: items.length, passed, failed, skipped, unmarked, complete: failed + unmarked === 0, items };
}

export function gate(over: Partial<Gate> = {}): Gate {
  return {
    id: "gate-1",
    project_id: "p",
    lane_id: "lane-2",
    seq: 1,
    display_id: "HDN-L2-G1",
    lane_display_id: "HDN-L2",
    title: "Lanes pages are ready",
    status: "open",
    round: 0,
    submission: 0,
    open_items: 0,
    created_by: "claude-coordinator",
    created_at: minutesAgo(300),
    updated_at: minutesAgo(300),
    items: [],
    acceptance: acceptance(),
    unblocks: [],
    ...over,
  };
}

export function run(n: number, over: Partial<AgentRun> = {}): AgentRun {
  return {
    id: `run-${n}`,
    project_id: "p",
    lane_id: "lane-2",
    wave_id: "wave-2",
    ticket_id: `t${n}`,
    role: "implementer",
    model: "opus",
    label: `impl-${n}`,
    status: "running",
    started_at: minutesAgo(30),
    tokens_in: 0,
    tokens_out: 0,
    dollars: 0,
    estimated: true,
    lane_display_id: "HDN-L2",
    wave_display_id: "HDN-L2-W2",
    ticket_display_id: `HDN-${n}`,
    duration_seconds: 1800,
    created_at: minutesAgo(30),
    updated_at: minutesAgo(30),
    ...over,
  };
}

export function logEntry(n: number, over: Partial<LaneLogEntry> = {}): LaneLogEntry {
  return {
    id: `log-${n}`,
    lane_id: "lane-2",
    at: minutesAgo(n),
    kind: "note",
    message: `Entry ${n}`,
    ...over,
  };
}

// A lane in the middle of its work: wave 1 merged and deployed after one
// failed deploy, wave 2 in progress, wave 3 planned; a rejected gate with
// three items.
export function laneDetail(over: Partial<LaneDetail> = {}): LaneDetail {
  return {
    ...lane(),
    waves: [
      wave(1, {
        status: "deployed",
        tickets: [
          waveTicket(1, {
            status: "done",
            stage: "deployed",
            last_event: { type: "deployed", occurred_at: minutesAgo(92), data: { environment: "production" } },
            pull_request: { number: 41, url: "https://example.com/pull/41" },
          }),
          waveTicket(2, {
            status: "done",
            position: 2,
            stage: "merged",
            last_event: { type: "merged", occurred_at: minutesAgo(200), data: { pr_number: 42 } },
            pull_request: { number: 42 },
          }),
        ],
      }),
      wave(2, {
        status: "active",
        tickets: [
          waveTicket(3, {
            status: "in_progress",
            stage: "building",
            last_event: { type: "ci", occurred_at: minutesAgo(8), data: { result: "fail", attempt: 2 } },
            pull_request: { number: 43, url: "https://example.com/pull/43" },
          }),
          waveTicket(4, { status: "in_review", position: 2, stage: "in_review" }),
          waveTicket(5, { status: "cancelled", position: 3 }),
        ],
      }),
      wave(3, { tickets: [waveTicket(6)] }),
    ],
    gates: [
      gate({
        status: "rejected",
        round: 1,
        open_items: 1,
        evidence: "## Evidence\n\nAll **pages** checked in a browser.",
        submitted_by: "claude-coordinator",
        submitted_at: minutesAgo(60),
        decided_by: "chris",
        decided_at: minutesAgo(40),
        decision_notes: "The log needs paging.",
        items: [
          gateItem(1, { state: "done", resolved_by: "claude-b", resolved_at: minutesAgo(70) }),
          gateItem(2, {
            state: "waived",
            kind: "deploy_step",
            waive_note: "No migration in this lane",
            resolved_by: "claude-coordinator",
            resolved_at: minutesAgo(65),
          }),
          gateItem(3, { kind: "decision", source_ticket_id: "t3", source_ticket_display_id: "HDN-3" }),
        ],
        unblocks: [{ id: "lane-3", display_id: "HDN-L3", name: "Telemetry", status: "planned" }],
      }),
    ],
    deploys: [
      deploy(),
      deploy({
        id: "deploy-0",
        status: "failed",
        version: "v0.2.0-rc0",
        browser_passed: 9,
        browser_failed: 3,
        notes: "Board page did not load",
        started_at: minutesAgo(180),
        finished_at: minutesAgo(170),
      }),
    ],
    ...over,
  };
}
