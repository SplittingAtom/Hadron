import { AlertTriangle, CircleCheck, CircleDashed, CircleX, Clock, Hourglass, MinusCircle } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import { formatDuration, gateStatusLabel, words } from "@/lib/lanes";
import {
  deployStatusTone,
  gateItemStateTone,
  gateStatusTone,
  laneLogKindTone,
  laneStatusTone,
  pill,
  runStatusTone,
  waveStatusTone,
} from "@/lib/tones";
import type {
  DeployStatus,
  GateItemState,
  GateStatus,
  LaneLogEntryKind,
  LaneStatus,
  RunStatus,
  WaveStatus,
} from "@/lib/types";

// Every badge here says its status in words: the colour only repeats it. A
// status this build does not know is shown as the server spells it, in the
// neutral tone.

export function LaneStatusBadge({ status }: { status: LaneStatus }) {
  return (
    <Badge variant="secondary" className={pill[laneStatusTone[status] ?? "neutral"]}>
      {words(status)}
    </Badge>
  );
}

export function WaveStatusBadge({ status }: { status: WaveStatus }) {
  return (
    <Badge variant="secondary" className={pill[waveStatusTone[status] ?? "neutral"]}>
      {words(status)}
    </Badge>
  );
}

export function GateStatusBadge({ status }: { status: GateStatus }) {
  return (
    <Badge variant="secondary" className={pill[gateStatusTone[status] ?? "neutral"]}>
      {status === "submitted" && <Hourglass aria-hidden />}
      {status === "rejected" && <CircleX aria-hidden />}
      {status === "approved" && <CircleCheck aria-hidden />}
      {gateStatusLabel(status)}
    </Badge>
  );
}

const itemIcons: Record<GateItemState, typeof CircleCheck> = {
  open: CircleDashed,
  done: CircleCheck,
  waived: MinusCircle,
};

export function GateItemStateBadge({ state }: { state: GateItemState }) {
  const Icon = itemIcons[state] ?? CircleDashed;
  return (
    <Badge variant="secondary" className={pill[gateItemStateTone[state] ?? "neutral"]}>
      <Icon aria-hidden />
      {words(state)}
    </Badge>
  );
}

export function DeployStatusBadge({ status }: { status: DeployStatus }) {
  return (
    <Badge variant="secondary" className={pill[deployStatusTone[status] ?? "neutral"]}>
      {status === "failed" && <CircleX aria-hidden />}
      {status === "rolled_back" && <AlertTriangle aria-hidden />}
      {status === "succeeded" && <CircleCheck aria-hidden />}
      {words(status)}
    </Badge>
  );
}

export function RunStatusBadge({ status }: { status: RunStatus }) {
  return (
    <Badge variant="secondary" className={pill[runStatusTone[status] ?? "neutral"]}>
      {status === "failed" && <CircleX aria-hidden />}
      {words(status)}
    </Badge>
  );
}

export function LaneLogKindBadge({ kind }: { kind: LaneLogEntryKind }) {
  return (
    <Badge variant="outline" className={cn("shrink-0", pill[laneLogKindTone[kind] ?? "neutral"])}>
      {kind === "cap_exceeded" && <AlertTriangle aria-hidden />}
      {words(kind)}
    </Badge>
  );
}

// Shown on an active lane whose coordinator has not been heard from for
// longer than the project allows. The server decides; nothing is shown when
// it does not say.
export function StaleFlag({ stale }: { stale?: boolean }) {
  if (!stale) return null;
  return (
    <Badge
      variant="secondary"
      className={pill.danger}
      title="The coordinator has not sent a heartbeat for longer than the project's limit."
    >
      <AlertTriangle aria-hidden />
      stale
    </Badge>
  );
}

// Shown on a running run that has gone on longer than its role's limit, or,
// with a count, on a lane that has such runs.
export function OverdueFlag({
  overdue,
  afterSeconds,
  count,
}: {
  overdue?: boolean;
  afterSeconds?: number;
  count?: number;
}) {
  if (!overdue) return null;
  return (
    <Badge
      variant="secondary"
      className={pill.danger}
      title={
        afterSeconds
          ? `Running for longer than the ${formatDuration(afterSeconds)} the project allows this role.`
          : "Running for longer than the project allows this role."
      }
    >
      <Clock aria-hidden />
      {count ? `${count} overdue` : "overdue"}
    </Badge>
  );
}
