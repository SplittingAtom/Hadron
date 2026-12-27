import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { GateStatusBadge, OverdueFlag, StaleFlag } from "@/components/lanes/badges";
import { ProgressBar } from "@/components/lanes/progress";
import { ago, currentGate, exact, laneProgress } from "@/lib/lanes";
import type { AgentRun, Lane, LaneDetail } from "@/lib/types";

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm tabular-nums">{children}</dd>
    </div>
  );
}

const unknown = <span className="text-muted-foreground">...</span>;

// The facts both lane pages lead with: who coordinates and when they were
// last heard from, how much is done, how many agents run against the cap,
// where the gate stands and how many questions wait for the owner. A fact
// whose data has not arrived shows an ellipsis; one the lane does not have
// says so.
export function LaneFacts({
  slug,
  lane,
  detail,
  running,
  openDecisions,
}: {
  slug: string;
  lane: Lane;
  // The lane with its waves and gates, when it has been read.
  detail?: LaneDetail;
  // The lane's running runs, when they have been read.
  running?: AgentRun[];
  // How many open questions are about the lane or its tickets, when known.
  openDecisions?: number;
}) {
  const page = `/projects/${slug}/lanes/${lane.display_id}`;
  const progress = detail && laneProgress(detail);
  const gate = detail && currentGate(detail);
  const overdue = running?.filter((r) => r.overdue).length ?? 0;
  const overCap = running !== undefined && running.length > lane.agent_cap;

  return (
    <dl className="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-3 lg:grid-cols-6">
      <Fact label="Coordinator">
        {lane.coordinator ? (
          <span className="truncate" title={lane.coordinator}>
            {lane.coordinator}
          </span>
        ) : (
          <span className="text-muted-foreground">none</span>
        )}
      </Fact>
      <Fact label="Heartbeat">
        {lane.last_heartbeat_at ? (
          <time dateTime={lane.last_heartbeat_at} title={exact(lane.last_heartbeat_at)}>
            {ago(lane.last_heartbeat_at)}
          </time>
        ) : (
          <span className="text-muted-foreground">never</span>
        )}
        <StaleFlag stale={lane.stale} />
      </Fact>
      <Fact label="Tickets done">
        {!progress ? (
          unknown
        ) : progress.tickets === 0 ? (
          <span className="text-muted-foreground">no tickets</span>
        ) : (
          <>
            <span>
              {progress.done} of {progress.tickets - progress.cancelled}
            </span>
            {progress.cancelled > 0 && (
              <span className="text-xs text-muted-foreground">{progress.cancelled} cancelled</span>
            )}
            <ProgressBar percent={progress.percent} label={`${progress.percent}% of tickets done`} />
          </>
        )}
      </Fact>
      <Fact label="Agents running">
        {running ? (
          <>
            <span>
              {running.length} of {lane.agent_cap}
            </span>
            {overCap && <span className="text-xs font-medium text-status-error">over the cap</span>}
            <OverdueFlag overdue={overdue > 0} count={overdue} />
          </>
        ) : (
          unknown
        )}
      </Fact>
      <Fact label="Gate">
        {!detail ? (
          unknown
        ) : gate ? (
          <>
            <Link to={`${page}?tab=gate`} className="font-mono text-xs text-primary hover:underline">
              {gate.display_id}
            </Link>
            <GateStatusBadge status={gate.status} />
          </>
        ) : (
          <span className="text-muted-foreground">none</span>
        )}
      </Fact>
      <Fact label="Open decisions">
        {openDecisions === undefined ? (
          unknown
        ) : openDecisions > 0 ? (
          <Link to={`${page}?tab=decisions`} className="font-medium text-status-warning hover:underline">
            {openDecisions} waiting
          </Link>
        ) : (
          <span className="text-muted-foreground">none</span>
        )}
      </Fact>
    </dl>
  );
}

// What the coordinator will do next, as the lane records it.
export function LaneNext({ lane }: { lane: Lane }) {
  return (
    <p className="text-sm">
      <span className="font-medium">Next: </span>
      {lane.next ? (
        <>
          <span className="whitespace-pre-wrap">{lane.next}</span>
          {lane.next_updated_at && (
            <time
              dateTime={lane.next_updated_at}
              title={exact(lane.next_updated_at)}
              className="ml-2 text-xs tabular-nums text-muted-foreground"
            >
              set {ago(lane.next_updated_at)}
            </time>
          )}
        </>
      ) : (
        <span className="text-muted-foreground">nothing recorded.</span>
      )}
    </p>
  );
}
