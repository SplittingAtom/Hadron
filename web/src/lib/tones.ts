import type {
  DecisionStatus,
  DeployStatus,
  GateItemState,
  GateStatus,
  LaneLogEntryKind,
  LaneStatus,
  LogKind,
  NoteStatus,
  PriorityLevel,
  RunStatus,
  SpecStatus,
  TicketStage,
  TicketStatus,
  TicketType,
  WaveStatus,
} from "@/lib/types";

// Every status, type and priority colour in the UI comes from here, and every
// entry is built from theme tokens, so each theme shows them in its own palette.
// A tone is a soft pill (tinted background, coloured text) and a solid swatch
// (for dots, strips and bars).

export type Tone = "neutral" | "info" | "cyan" | "warning" | "violet" | "success" | "danger" | "attention" | "closed";

export const pill: Record<Tone, string> = {
  neutral: "bg-muted text-muted-foreground",
  info: "bg-status-info/15 text-status-info",
  cyan: "bg-chart-5/15 text-chart-5",
  warning: "bg-status-warning/15 text-status-warning",
  violet: "bg-chart-4/15 text-chart-4",
  success: "bg-status-success/15 text-status-success",
  danger: "bg-status-error/15 text-status-error",
  // Shares the warning hue; the outline tells the two apart.
  attention: "border-status-warning/60 bg-transparent text-status-warning",
  // Work that will not be done: drained of colour and struck through.
  closed: "border-border bg-transparent text-muted-foreground line-through",
};

export const swatch: Record<Tone, string> = {
  neutral: "bg-muted-foreground/50",
  info: "bg-status-info",
  cyan: "bg-chart-5",
  warning: "bg-status-warning",
  violet: "bg-chart-4",
  success: "bg-status-success",
  danger: "bg-status-error",
  attention: "bg-status-warning/50",
  closed: "bg-muted-foreground/20",
};

export const ticketStatusTone: Record<TicketStatus, Tone> = {
  backlog: "neutral",
  ready: "info",
  assigned: "cyan",
  in_progress: "warning",
  in_review: "violet",
  done: "success",
  blocked: "danger",
  changes_requested: "attention",
  cancelled: "closed",
};

export const stageTone: Record<TicketStage, Tone> = {
  building: "warning",
  in_ci: "cyan",
  in_review: "violet",
  in_merge_queue: "info",
  merged: "success",
  deployed: "success",
  waiting_on_owner: "attention",
};

export const specStatusTone: Record<SpecStatus, Tone> = {
  draft: "neutral",
  review: "info",
  approved: "cyan",
  in_progress: "warning",
  complete: "success",
};

export const ticketTypeTone: Record<TicketType, Tone> = {
  feature: "violet",
  enhancement: "info",
  optimization: "cyan",
  bug: "danger",
};

export const priorityTone: Record<PriorityLevel, Tone> = {
  critical: "danger",
  high: "warning",
  medium: "info",
  low: "neutral",
};

export const logKindTone: Record<LogKind, Tone> = {
  info: "neutral",
  warning: "warning",
  decision: "violet",
  queue_drop: "danger",
  flake: "attention",
};

export const decisionStatusTone: Record<DecisionStatus, Tone> = {
  open: "attention",
  decided: "success",
  superseded: "closed",
};

export const noteStatusTone: Record<NoteStatus, Tone> = {
  unreviewed: "attention",
  accepted: "success",
  removed: "closed",
};

export const laneStatusTone: Record<LaneStatus, Tone> = {
  planned: "neutral",
  active: "warning",
  at_gate: "attention",
  closed: "success",
  abandoned: "closed",
};

export const waveStatusTone: Record<WaveStatus, Tone> = {
  planned: "neutral",
  active: "warning",
  merged: "violet",
  deployed: "cyan",
  closed: "success",
  cancelled: "closed",
};

export const gateStatusTone: Record<GateStatus, Tone> = {
  open: "neutral",
  submitted: "attention",
  approved: "success",
  rejected: "danger",
};

export const gateItemStateTone: Record<GateItemState, Tone> = {
  open: "neutral",
  done: "success",
  waived: "attention",
};

export const deployStatusTone: Record<DeployStatus, Tone> = {
  running: "warning",
  succeeded: "success",
  failed: "danger",
  rolled_back: "attention",
};

export const runStatusTone: Record<RunStatus, Tone> = {
  running: "warning",
  succeeded: "success",
  failed: "danger",
  abandoned: "closed",
};

export const laneLogKindTone: Record<LaneLogEntryKind, Tone> = {
  note: "neutral",
  plan_change: "info",
  next: "cyan",
  status: "violet",
  decision: "attention",
  cap_exceeded: "danger",
};
