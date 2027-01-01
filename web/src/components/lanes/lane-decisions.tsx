import { Link } from "react-router-dom";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { DecisionStatusBadge } from "@/components/shared/decisions";
import { TicketLink } from "@/components/lanes/lane-plan";
import { openFirst } from "@/lib/decisions";
import { ago, exact } from "@/lib/lanes";
import type { Decision } from "@/lib/types";

// The decisions about the lane or one of its tickets: the open questions
// first, then what was decided. They are read here and answered on the
// Decisions page.
export function LaneDecisions({
  slug,
  decisions,
  isLoading,
  error,
}: {
  slug: string;
  decisions?: Decision[];
  isLoading: boolean;
  error?: Error | null;
}) {
  const list = openFirst(decisions ?? []);
  const open = list.filter((d) => d.status === "open").length;
  return (
    <Card role="region" aria-labelledby="lane-decisions-title" className="gap-4 py-5">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
        <h3 id="lane-decisions-title" className="text-base font-semibold">
          Decisions{" "}
          <span className="tabular-nums text-muted-foreground">
            ({open} open, {list.length - open} decided)
          </span>
        </h3>
        <Link to={`/projects/${slug}/decisions`} className="tap text-sm text-primary hover:underline">
          {open > 0 ? "Answer on the Decisions page" : "All decisions of the project"}
        </Link>
      </CardHeader>
      <CardContent>
        {error ? (
          <p role="alert" className="text-sm text-status-error">
            The decisions could not be read: {error.message}
          </p>
        ) : isLoading || !decisions ? (
          <p className="text-sm text-muted-foreground">Loading decisions...</p>
        ) : list.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            No question has been asked about this lane or its tickets.
          </p>
        ) : (
          <ul aria-label="Decisions about this lane" className="divide-y">
            {list.map((d) => (
              <li key={d.id} className="space-y-1 py-3 text-sm">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs font-medium">{d.key}</span>
                  <DecisionStatusBadge status={d.status} />
                  {d.ticket_id ? (
                    <TicketLink slug={slug} id={d.ticket_id} displayId={d.ticket_display_id} />
                  ) : (
                    <span className="text-xs text-muted-foreground">about the lane</span>
                  )}
                  <time
                    dateTime={d.created_at}
                    title={exact(d.created_at)}
                    className="text-xs tabular-nums text-muted-foreground"
                  >
                    asked {ago(d.created_at)} by {d.asked_by}
                  </time>
                </div>
                <p className="whitespace-pre-wrap break-words">{d.question}</p>
                {d.chosen && (
                  <p className="text-muted-foreground">
                    Answer: <span className="font-medium text-foreground">{d.chosen}</span>
                    {d.decided_by && <>, decided by {d.decided_by}</>}
                    {d.note && <span className="whitespace-pre-wrap"> ({d.note})</span>}
                  </p>
                )}
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}
