import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { OverdueFlag, RunStatusBadge } from "@/components/lanes/badges";
import { PullRequestLink, TicketLink } from "@/components/lanes/lane-plan";
import { formatCost } from "@/lib/cost";
import { ago, exact, formatDuration, laneTickets, secondsSince, words } from "@/lib/lanes";
import type { AgentRun, LaneDetail, WaveTicket } from "@/lib/types";

// How many ended runs are shown before the reader asks for the rest.
export const ENDED_RUNS_SHOWN = 50;

const none = <span className="text-muted-foreground">none</span>;

function RunTicket({ slug, run }: { slug: string; run: AgentRun }) {
  if (!run.ticket_id) return none;
  return <TicketLink slug={slug} id={run.ticket_id} displayId={run.ticket_display_id} />;
}

// The lane's agent runs: the ones still running first, each with how long it
// has run and whether that is over its role's limit, then the ones that
// ended, with how they ended and what they cost.
export function LaneRuns({
  slug,
  lane,
  runs,
  isLoading,
  error,
}: {
  slug: string;
  lane: LaneDetail;
  runs?: AgentRun[];
  isLoading: boolean;
  error?: Error | null;
}) {
  const [showAll, setShowAll] = useState(false);
  if (error) {
    return (
      <p role="alert" className="text-sm text-status-error">
        The runs could not be read: {error.message}
      </p>
    );
  }
  if (isLoading || !runs) return <p className="text-sm text-muted-foreground">Loading runs...</p>;

  const pulls = new Map<string, WaveTicket["pull_request"]>(
    laneTickets(lane).map((t) => [t.ticket_id, t.pull_request]),
  );
  const pullOf = (run: AgentRun) => (run.ticket_id ? pulls.get(run.ticket_id) : undefined);
  const running = runs
    .filter((r) => r.status === "running")
    .sort((a, b) => a.started_at.localeCompare(b.started_at));
  const ended = runs
    .filter((r) => r.status !== "running")
    .sort((a, b) => (b.ended_at ?? b.started_at).localeCompare(a.ended_at ?? a.started_at));
  const endedShown = showAll ? ended : ended.slice(0, ENDED_RUNS_SHOWN);

  return (
    <div className="space-y-4">
      <Card role="region" aria-labelledby="runs-running" className="gap-4 py-5">
        <CardHeader>
          <h3 id="runs-running" className="text-base font-semibold">
            Running ({running.length} of {lane.agent_cap})
          </h3>
        </CardHeader>
        <CardContent>
          {running.length === 0 ? (
            <p className="text-sm text-muted-foreground">No agent is running in this lane.</p>
          ) : (
            <Table>
              <caption className="sr-only">Runs in progress, the longest running first</caption>
              <TableHeader>
                <TableRow>
                  <TableHead>Role</TableHead>
                  <TableHead>Agent</TableHead>
                  <TableHead>Model</TableHead>
                  <TableHead>Ticket</TableHead>
                  <TableHead>Wave</TableHead>
                  <TableHead>Running for</TableHead>
                  <TableHead>Pull request</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {running.map((r) => (
                  <TableRow key={r.id}>
                    <TableCell>{words(r.role)}</TableCell>
                    <TableCell>{r.label || none}</TableCell>
                    <TableCell>{r.model || none}</TableCell>
                    <TableCell>
                      <RunTicket slug={slug} run={r} />
                    </TableCell>
                    <TableCell className="font-mono text-xs">{r.wave_display_id || none}</TableCell>
                    <TableCell>
                      <span className="mr-2" title={`Started ${exact(r.started_at)}`}>
                        {formatDuration(secondsSince(r.started_at) ?? r.duration_seconds)}
                      </span>
                      <OverdueFlag overdue={r.overdue} afterSeconds={r.overdue_after_seconds} />
                    </TableCell>
                    <TableCell>
                      <PullRequestLink pull={pullOf(r)} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <Card role="region" aria-labelledby="runs-ended" className="gap-4 py-5">
        <CardHeader>
          <h3 id="runs-ended" className="text-base font-semibold">
            Ended ({ended.length})
          </h3>
        </CardHeader>
        <CardContent className="space-y-3">
          {ended.length === 0 ? (
            <p className="text-sm text-muted-foreground">No run has ended yet.</p>
          ) : (
            <Table>
              <caption className="sr-only">Runs that ended, the latest first</caption>
              <TableHeader>
                <TableRow>
                  <TableHead>Role</TableHead>
                  <TableHead>Agent</TableHead>
                  <TableHead>Model</TableHead>
                  <TableHead>Ticket</TableHead>
                  <TableHead>Result</TableHead>
                  <TableHead>Took</TableHead>
                  <TableHead>Cost</TableHead>
                  <TableHead>Ended</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {endedShown.map((r) => (
                  <TableRow key={r.id}>
                    <TableCell>{words(r.role)}</TableCell>
                    <TableCell>{r.label || none}</TableCell>
                    <TableCell>{r.model || none}</TableCell>
                    <TableCell>
                      <RunTicket slug={slug} run={r} />
                    </TableCell>
                    <TableCell className="max-w-sm whitespace-normal">
                      <RunStatusBadge status={r.status} />
                      {r.outcome && <span className="ml-2 text-xs text-muted-foreground">{r.outcome}</span>}
                    </TableCell>
                    <TableCell>{formatDuration(r.duration_seconds)}</TableCell>
                    <TableCell>
                      {formatCost(r.dollars, r.tokens_in + r.tokens_out)}
                      <span className="ml-1 text-xs text-muted-foreground">
                        {r.estimated ? "estimated" : "measured"}
                      </span>
                    </TableCell>
                    <TableCell>
                      <time dateTime={r.ended_at} title={exact(r.ended_at)}>
                        {ago(r.ended_at)}
                      </time>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
          {ended.length > ENDED_RUNS_SHOWN && (
            <Button variant="outline" size="sm" aria-pressed={showAll} onClick={() => setShowAll((on) => !on)}>
              {showAll ? `Show the latest ${ENDED_RUNS_SHOWN} only` : `Show all ${ended.length} ended runs`}
            </Button>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
