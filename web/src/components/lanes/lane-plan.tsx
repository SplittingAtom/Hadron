import { Link } from "react-router-dom";
import { ExternalLink } from "lucide-react";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { StageBadge } from "@/components/shared/stage-badge";
import { TicketStatusBadge } from "@/components/shared/status-badge";
import { DeployStatusBadge, WaveStatusBadge } from "@/components/lanes/badges";
import { ago, exact, formatDuration, milestoneIsSetback, milestoneLabel, secondsSince, waveProgress } from "@/lib/lanes";
import { cn } from "@/lib/utils";
import type { Deploy, LaneDetail, WaveDetail, WaveTicket } from "@/lib/types";

// A pull request as a link out of the app, or its number when the event that
// recorded it carried no address.
export function PullRequestLink({ pull }: { pull?: WaveTicket["pull_request"] }) {
  if (!pull) return <span className="text-muted-foreground">none</span>;
  if (!pull.url || !/^https?:\/\//.test(pull.url)) return <span className="font-mono text-xs">#{pull.number}</span>;
  return (
    <a
      href={pull.url}
      target="_blank"
      rel="noreferrer"
      className="tap inline-flex items-center gap-1 font-mono text-xs text-primary hover:underline"
    >
      #{pull.number}
      <ExternalLink aria-hidden className="h-3 w-3" />
      <span className="sr-only">(opens the pull request)</span>
    </a>
  );
}

export function TicketLink({ slug, id, displayId }: { slug: string; id: string; displayId?: string }) {
  return (
    <Link
      to={`/projects/${slug}/tickets/${displayId || id}`}
      className="tap font-mono text-xs whitespace-nowrap text-primary hover:underline"
    >
      {displayId || id.slice(0, 8)}
    </Link>
  );
}

function WaveTickets({ slug, wave }: { slug: string; wave: WaveDetail }) {
  const tickets = wave.tickets ?? [];
  if (tickets.length === 0) {
    return <p className="text-sm text-muted-foreground">No tickets in this wave yet.</p>;
  }
  return (
    <Table className="min-w-[64rem] table-fixed">
      <caption className="sr-only">Tickets of {wave.display_id}, in rank order</caption>
      <TableHeader>
        <TableRow>
          <TableHead className="w-10">#</TableHead>
          <TableHead>Ticket</TableHead>
          <TableHead className="w-40">Status</TableHead>
          <TableHead className="w-44">Stage</TableHead>
          <TableHead className="w-72">Last milestone</TableHead>
          <TableHead className="w-28">Pull request</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {tickets.map((t) => (
          <TableRow key={t.ticket_id}>
            <TableCell className="text-muted-foreground">{t.position}</TableCell>
            <TableCell className="whitespace-normal">
              <TicketLink slug={slug} id={t.ticket_id} displayId={t.display_id} />
              <span className="ml-2">{t.title}</span>
            </TableCell>
            <TableCell>
              <TicketStatusBadge status={t.status} />
            </TableCell>
            <TableCell>
              {t.stage ? <StageBadge stage={t.stage} /> : <span className="text-muted-foreground">none</span>}
            </TableCell>
            <TableCell className="whitespace-normal">
              {t.last_event ? (
                <>
                  <span className={cn(milestoneIsSetback(t.last_event) && "font-medium text-status-error")}>
                    {milestoneLabel(t.last_event)}
                  </span>
                  <time
                    dateTime={t.last_event.occurred_at}
                    title={exact(t.last_event.occurred_at)}
                    className="ml-2 text-xs text-muted-foreground"
                  >
                    {ago(t.last_event.occurred_at)}
                  </time>
                </>
              ) : (
                <span className="text-muted-foreground">none yet</span>
              )}
            </TableCell>
            <TableCell>
              <PullRequestLink pull={t.pull_request} />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function took(deploy: Deploy): string {
  if (!deploy.finished_at) return `running for ${formatDuration(secondsSince(deploy.started_at) ?? 0)}`;
  return formatDuration((Date.parse(deploy.finished_at) - Date.parse(deploy.started_at)) / 1000);
}

// A wave's deploy records, newest first. A failed or rolled back deploy is
// marked by its badge, by its row and in words.
function WaveDeploys({ wave, deploys }: { wave: WaveDetail; deploys: Deploy[] }) {
  if (deploys.length === 0) return null;
  const failed = deploys.filter((d) => d.status === "failed").length;
  return (
    <div className="space-y-2">
      <h4 className="text-sm font-medium">
        Deploys <span className="tabular-nums text-muted-foreground">({deploys.length})</span>
        {failed > 0 && <span className="ml-2 text-xs font-medium text-status-error">{failed} failed</span>}
      </h4>
      <Table className="min-w-[64rem] table-fixed">
        <caption className="sr-only">Deploy records of {wave.display_id}, newest first</caption>
        <TableHeader>
          <TableRow>
            <TableHead className="w-36">Result</TableHead>
            <TableHead className="w-36">Environment</TableHead>
            <TableHead>Version</TableHead>
            <TableHead className="w-44">Browser checks</TableHead>
            <TableHead className="w-32">Started</TableHead>
            <TableHead className="w-36">Took</TableHead>
            <TableHead className="w-40">By</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {deploys.map((d) => (
            <TableRow key={d.id} className={cn(d.status === "failed" && "bg-status-error/5")}>
              <TableCell>
                <DeployStatusBadge status={d.status} />
              </TableCell>
              <TableCell>{d.environment || <span className="text-muted-foreground">not given</span>}</TableCell>
              <TableCell className="whitespace-normal">
                {d.version || <span className="text-muted-foreground">not given</span>}
                {d.commit_sha && (
                  <code className="ml-2 text-xs text-muted-foreground">{d.commit_sha.slice(0, 7)}</code>
                )}
                {d.notes && <p className="text-xs text-muted-foreground">{d.notes}</p>}
              </TableCell>
              <TableCell>
                {d.browser_passed + d.browser_failed === 0 ? (
                  <span className="text-muted-foreground">none</span>
                ) : (
                  <>
                    {d.browser_passed} passed
                    {d.browser_failed > 0 && (
                      <span className="font-medium text-status-error">, {d.browser_failed} failed</span>
                    )}
                  </>
                )}
              </TableCell>
              <TableCell>
                <time dateTime={d.started_at} title={exact(d.started_at)}>
                  {ago(d.started_at)}
                </time>
              </TableCell>
              <TableCell>{took(d)}</TableCell>
              <TableCell className="truncate" title={d.started_by}>
                {d.started_by || <span className="text-muted-foreground">unknown</span>}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

// The lane's plan: its waves in order, each with its tickets in rank order
// and, below them, its deploy records.
export function LanePlan({ slug, lane }: { slug: string; lane: LaneDetail }) {
  const waves = lane.waves ?? [];
  const deploys = lane.deploys ?? [];
  if (waves.length === 0) {
    return (
      <Card>
        <CardContent className="py-8 text-center text-sm text-muted-foreground">
          This lane has no waves yet. Its coordinator adds them, each with the tickets to build together.
        </CardContent>
      </Card>
    );
  }
  return (
    <div className="space-y-4">
      {waves.map((wave) => {
        const p = waveProgress(wave);
        const titleId = `wave-${wave.id}`;
        return (
          <Card key={wave.id} role="region" aria-labelledby={titleId} className="gap-4 py-5">
            <CardHeader className="flex flex-row flex-wrap items-center gap-2">
              <h3 id={titleId} className="text-base font-semibold">
                <span className="mr-2 font-mono text-sm font-normal text-muted-foreground">{wave.display_id}</span>{" "}
                {wave.name || `Wave ${wave.seq}`}
              </h3>
              <WaveStatusBadge status={wave.status} />
              <span className="text-sm tabular-nums text-muted-foreground">
                {p.done} of {p.tickets - p.cancelled} done
                {p.cancelled > 0 && `, ${p.cancelled} cancelled`}
              </span>
            </CardHeader>
            <CardContent className="space-y-4">
              <WaveTickets slug={slug} wave={wave} />
              <WaveDeploys wave={wave} deploys={deploys.filter((d) => d.wave_id === wave.id)} />
            </CardContent>
          </Card>
        );
      })}
    </div>
  );
}
