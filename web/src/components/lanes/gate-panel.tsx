import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Markdown } from "@/components/shared/markdown";
import { GateItemStateBadge, GateStatusBadge, LaneStatusBadge } from "@/components/lanes/badges";
import { GateAcceptanceList } from "@/components/lanes/gate-acceptance";
import { TicketLink } from "@/components/lanes/lane-plan";
import { ago, decisionIsFromEarlierRound, exact, words } from "@/lib/lanes";
import type { Gate } from "@/lib/types";

function When({ at }: { at?: string }) {
  if (!at) return null;
  return (
    <time dateTime={at} title={exact(at)} className="tabular-nums">
      {ago(at)}
    </time>
  );
}

// One gate of a lane: where it stands, who submitted it and in which round,
// what the owner decided and said, the evidence, and the checklist with each
// item's state. Between them is what people try, which they mark there
// (gate-acceptance.tsx). The rest of the panel only shows the gate. `actions` is where a page
// that lets the owner decide puts its controls; without it the
// gate cannot be decided here.
export function GatePanel({ slug, gate, actions }: { slug: string; gate: Gate; actions?: ReactNode }) {
  const items = gate.items ?? [];
  const unblocks = gate.unblocks ?? [];
  const earlier = decisionIsFromEarlierRound(gate);
  const titleId = `gate-${gate.id}`;
  return (
    <Card role="region" aria-labelledby={titleId} className="gap-4 py-5">
      <CardHeader className="flex flex-row flex-wrap items-center gap-2">
        <h3 id={titleId} className="text-base font-semibold">
          <span className="mr-2 font-mono text-sm font-normal text-muted-foreground">{gate.display_id}</span>{" "}
          {gate.title}
        </h3>
        <GateStatusBadge status={gate.status} />
        {gate.round > 0 && <span className="text-sm tabular-nums text-muted-foreground">round {gate.round}</span>}
      </CardHeader>
      <CardContent className="space-y-4">
        <dl className="grid gap-x-6 gap-y-3 text-sm sm:grid-cols-2">
          <div>
            <dt className="text-xs text-muted-foreground">Submitted</dt>
            <dd>
              {gate.submitted_at ? (
                <>
                  by {gate.submitted_by || "an unnamed agent"}, <When at={gate.submitted_at} />
                </>
              ) : (
                <span className="text-muted-foreground">
                  Not submitted yet: {gate.open_items} of {items.length} {items.length === 1 ? "item" : "items"} open.
                </span>
              )}
            </dd>
          </div>
          <div>
            <dt className="text-xs text-muted-foreground">
              {earlier ? "Owner's decision in the round before" : "Owner's decision"}
            </dt>
            <dd className="space-y-1">
              {gate.decided_at ? (
                <>
                  <p>
                    {earlier ? "rejected" : words(gate.status)} by {gate.decided_by || "the owner"},{" "}
                    <When at={gate.decided_at} />
                  </p>
                  {gate.approved_without_results && (
                    <p className="break-words text-muted-foreground">
                      Without benchmark results for its version: {gate.approved_without_results}
                    </p>
                  )}
                  {gate.decision_notes && (
                    <p className="whitespace-pre-wrap break-words text-muted-foreground">{gate.decision_notes}</p>
                  )}
                </>
              ) : (
                <span className="text-muted-foreground">
                  {gate.status === "submitted" ? "Waiting for the owner." : "None yet."}
                </span>
              )}
            </dd>
          </div>
        </dl>

        {actions}

        {unblocks.length > 0 && (
          <div className="text-sm">
            <span className="text-muted-foreground">Approving it lets these lanes start: </span>
            <ul className="mt-1 flex flex-wrap gap-x-4 gap-y-1">
              {unblocks.map((l) => (
                <li key={l.id} className="flex items-center gap-2">
                  <Link to={`/projects/${slug}/lanes/${l.display_id}`} className="text-primary hover:underline">
                    <span className="mr-1 font-mono text-xs">{l.display_id}</span>{" "}
                    {l.name}
                  </Link>
                  <LaneStatusBadge status={l.status} />
                </li>
              ))}
            </ul>
          </div>
        )}

        <GateAcceptanceList slug={slug} gate={gate} />

        <div className="space-y-2">
          <h4 className="text-sm font-medium">
            Checklist{" "}
            <span className="tabular-nums text-muted-foreground">
              ({items.length - gate.open_items} of {items.length} resolved)
            </span>
          </h4>
          {items.length === 0 ? (
            <p className="text-sm text-muted-foreground">This gate has no items yet.</p>
          ) : (
            <Table>
              <caption className="sr-only">Checklist of {gate.display_id}</caption>
              <TableHeader>
                <TableRow>
                  <TableHead>State</TableHead>
                  <TableHead>Kind</TableHead>
                  <TableHead>Item</TableHead>
                  <TableHead>From</TableHead>
                  <TableHead>Resolved</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {items.map((item) => (
                  <TableRow key={item.id}>
                    <TableCell>
                      <GateItemStateBadge state={item.state} />
                    </TableCell>
                    <TableCell>{words(item.kind)}</TableCell>
                    <TableCell className="max-w-lg whitespace-normal">
                      <p className="whitespace-pre-wrap break-words">{item.text}</p>
                      {item.waive_note && (
                        <p className="whitespace-pre-wrap break-words text-xs text-muted-foreground">
                          Waived: {item.waive_note}
                        </p>
                      )}
                    </TableCell>
                    <TableCell>
                      {item.source_ticket_id ? (
                        <TicketLink slug={slug} id={item.source_ticket_id} displayId={item.source_ticket_display_id} />
                      ) : (
                        <span className="text-muted-foreground">none</span>
                      )}
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      {item.resolved_at ? (
                        <>
                          {item.resolved_by && <>by {item.resolved_by}, </>}
                          <When at={item.resolved_at} />
                        </>
                      ) : (
                        <span className="text-muted-foreground">not yet</span>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </div>

        {gate.evidence && (
          <div className="space-y-2">
            <h4 className="text-sm font-medium">Evidence</h4>
            <div className="rounded-md border bg-background p-4">
              <Markdown>{gate.evidence}</Markdown>
            </div>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
