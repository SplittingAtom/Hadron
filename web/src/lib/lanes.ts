import type {
  AgentRun,
  Decision,
  Gate,
  GateStatus,
  Lane,
  LaneDetail,
  LaneStatus,
  WaveDetail,
  WaveTicket,
  WaveTicketEvent,
} from "@/lib/types";

// What the lane pages work out from what the server sends. Nothing here asks
// the server for anything.

// How often the lane pages ask again while their tab is visible. A hidden
// tab does not ask.
export const LANE_REFRESH_MS = 15_000;
// The project's telemetry covers days to a year, and is the heaviest read on
// the Lanes page: it is asked for less often.
export const PROJECT_TELEMETRY_REFRESH_MS = 60_000;

// A word for a status as the server spells it: at_gate is "at gate".
export function words(value: string): string {
  return value.replace(/_/g, " ");
}

const gateLabels: Record<GateStatus, string> = {
  open: "open",
  submitted: "awaiting owner",
  approved: "approved",
  rejected: "rejected",
};

// A gate's status in words. A submitted gate is waiting for the owner.
export function gateStatusLabel(status: GateStatus): string {
  return gateLabels[status] ?? words(status);
}

export function isOpenLane(status: LaneStatus): boolean {
  return status !== "closed" && status !== "abandoned";
}

const laneOrder: Record<LaneStatus, number> = { active: 0, at_gate: 1, planned: 2, closed: 3, abandoned: 4 };

// Lanes in the order the Lanes page lists them: active first, then the ones
// waiting at a gate, the planned ones, and the finished ones; the newest
// first within each.
export function sortLanes<T extends Lane>(lanes: T[]): T[] {
  return [...lanes].sort(
    (a, b) => (laneOrder[a.status] ?? 9) - (laneOrder[b.status] ?? 9) || b.number - a.number,
  );
}

// A length of time in two units at most: 45 s, 12 min, 3 h 5 min, 2 d 4 h.
export function formatDuration(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  if (s < 60) return `${s} s`;
  const minutes = Math.floor(s / 60);
  if (minutes < 60) return `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return minutes % 60 ? `${hours} h ${minutes % 60} min` : `${hours} h`;
  const days = Math.floor(hours / 24);
  return hours % 24 ? `${days} d ${hours % 24} h` : `${days} d`;
}

// The seconds since a moment, or undefined when there is none.
export function secondsSince(at?: string, now = Date.now()): number | undefined {
  if (!at) return undefined;
  const then = Date.parse(at);
  return Number.isNaN(then) ? undefined : Math.max(0, (now - then) / 1000);
}

// How long ago a moment was: "12 min ago". Empty when there is none.
export function ago(at?: string, now = Date.now()): string {
  const seconds = secondsSince(at, now);
  return seconds === undefined ? "" : `${formatDuration(seconds)} ago`;
}

// The moment in full, for a title.
export function exact(at?: string): string {
  return at ? new Date(at).toLocaleString() : "";
}

export interface Progress {
  tickets: number;
  done: number;
  cancelled: number;
  // done as a share of the tickets that are not cancelled, 0 to 100.
  percent: number;
}

function progressOf(tickets: WaveTicket[]): Progress {
  // A ticket moved between two waves of a lane is counted once.
  const byId = new Map(tickets.map((t) => [t.ticket_id, t]));
  let done = 0;
  let cancelled = 0;
  for (const t of byId.values()) {
    if (t.status === "done") done++;
    if (t.status === "cancelled") cancelled++;
  }
  const live = byId.size - cancelled;
  return { tickets: byId.size, done, cancelled, percent: live > 0 ? Math.round((done / live) * 100) : 0 };
}

export function waveProgress(wave: WaveDetail): Progress {
  return progressOf(wave.tickets ?? []);
}

// The lane's tickets: those of every wave that was not cancelled.
export function laneTickets(lane: LaneDetail): WaveTicket[] {
  return (lane.waves ?? []).filter((w) => w.status !== "cancelled").flatMap((w) => w.tickets ?? []);
}

export function laneProgress(lane: LaneDetail): Progress {
  return progressOf(laneTickets(lane));
}

// The gate that matters now: the one not approved yet, or else the last one.
// A lane has one gate at a time.
export function currentGate(lane: LaneDetail): Gate | undefined {
  const gates = lane.gates ?? [];
  return gates.find((g) => g.status !== "approved") ?? gates[gates.length - 1];
}

// The submitted gates of the lanes given, each with its lane: the ones the
// owner has to decide, the longest wait first.
export function gatesAwaitingOwner(lanes: LaneDetail[]): { lane: LaneDetail; gate: Gate }[] {
  return lanes
    .flatMap((lane) => (lane.gates ?? []).filter((g) => g.status === "submitted").map((gate) => ({ lane, gate })))
    .sort((a, b) => Date.parse(a.gate.submitted_at ?? "") - Date.parse(b.gate.submitted_at ?? ""));
}

// Whether a submitted gate was sent back before: its decision is older than
// its submission, so it describes the round before this one.
export function decisionIsFromEarlierRound(gate: Gate): boolean {
  return (
    gate.status === "submitted" &&
    !!gate.decided_at &&
    !!gate.submitted_at &&
    Date.parse(gate.decided_at) < Date.parse(gate.submitted_at)
  );
}

// The decisions about a lane: those asked about the lane itself and those
// asked about one of its tickets.
export function laneDecisions(lane: LaneDetail, decisions: Decision[]): Decision[] {
  const ticketIds = new Set((lane.waves ?? []).flatMap((w) => (w.tickets ?? []).map((t) => t.ticket_id)));
  return decisions.filter(
    (d) => d.lane_id === lane.id || (d.ticket_id !== undefined && ticketIds.has(d.ticket_id)),
  );
}

// The runs of one lane, out of a list for the project.
export function runsOfLane(runs: AgentRun[], laneId: string): AgentRun[] {
  return runs.filter((r) => r.lane_id === laneId);
}

function text(data: WaveTicketEvent["data"], field: string): string {
  const value = data?.[field];
  return typeof value === "string" || typeof value === "number" ? String(value) : "";
}

// A milestone event in a few words: "PR #41 opened", "CI failed (attempt 2)",
// "merged #41". An event type this build does not know is shown as the server
// spells it.
export function milestoneLabel(event: WaveTicketEvent): string {
  const d = event.data;
  const pr = text(d, "pr_number") ? ` #${text(d, "pr_number")}` : "";
  switch (event.type) {
    case "pr_opened":
      return `PR${pr} opened`;
    case "ci": {
      const result = text(d, "result");
      const attempt = text(d, "attempt") ? ` (attempt ${text(d, "attempt")})` : "";
      return `CI ${result === "pass" ? "passed" : result === "fail" ? "failed" : result || "ran"}${attempt}`;
    }
    case "review":
      return `review: ${words(text(d, "verdict") || "recorded")}`;
    case "fix_round":
      return `fix round${text(d, "round") ? ` ${text(d, "round")}` : ""}`;
    case "merge_queued":
      return `queued to merge${pr}`;
    case "merge_dropped":
      return `dropped from the merge queue${text(d, "reason") ? ` (${text(d, "reason")})` : ""}`;
    case "merged":
      return `merged${pr}`;
    case "deployed":
      return `deployed${text(d, "environment") ? ` to ${text(d, "environment")}` : ""}`;
    default:
      return words(event.type);
  }
}

// Whether a milestone is a setback: something the implementer has to fix.
export function milestoneIsSetback(event: WaveTicketEvent): boolean {
  if (event.type === "merge_dropped") return true;
  if (event.type === "ci") return text(event.data, "result") !== "pass";
  if (event.type === "review") return text(event.data, "verdict") !== "approved";
  return false;
}

// Who wrote a lane log entry, when the entry says.
export function logActor(metadata?: Record<string, unknown> | null): string {
  const actor = metadata?.actor;
  return typeof actor === "string" ? actor : "";
}
