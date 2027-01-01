import { Link } from "react-router-dom";
import { Hourglass } from "lucide-react";
import { Card, CardContent } from "@/components/ui/card";
import { ago, exact, gatesAwaitingOwner } from "@/lib/lanes";
import { useMe } from "@/hooks/use-session";
import type { LaneDetail } from "@/lib/types";

// The gates that wait for the owner's decision, the longest wait first, each
// with a link to where it is decided. Nothing is shown when none waits.
export function GatesAwaitingOwner({ slug, lanes }: { slug: string; lanes: LaneDetail[] }) {
  const waiting = gatesAwaitingOwner(lanes);
  const signedIn = Boolean(useMe().data?.user);
  if (waiting.length === 0) return null;
  return (
    <Card role="region" aria-labelledby="gates-awaiting" className="gap-3 border-status-warning/60 py-5">
      <CardContent className="space-y-3">
        <h3 id="gates-awaiting" className="flex items-center gap-2 text-base font-semibold">
          <Hourglass aria-hidden className="h-4 w-4 text-status-warning" />
          {signedIn ? "Awaiting a Project Admin" : "Awaiting the owner"}
          <span className="text-sm font-normal tabular-nums text-muted-foreground">
            {waiting.length} {waiting.length === 1 ? "gate" : "gates"}
          </span>
        </h3>
        <ul className="space-y-2">
          {waiting.map(({ lane, gate }) => (
            <li key={gate.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
              <Link
                to={`/projects/${slug}/lanes/${lane.display_id}?tab=gate`}
                className="tap font-medium text-primary hover:underline"
              >
                <span className="mr-1 font-mono text-xs">{gate.display_id}</span> {gate.title}
              </Link>
              <span className="text-muted-foreground">
                lane {lane.display_id} {lane.name}, round {gate.round}
                {gate.submitted_at && (
                  <>
                    , submitted by {gate.submitted_by || "an unnamed agent"}{" "}
                    <time dateTime={gate.submitted_at} title={exact(gate.submitted_at)} className="tabular-nums">
                      {ago(gate.submitted_at)}
                    </time>
                  </>
                )}
              </span>
            </li>
          ))}
        </ul>
        <p className="text-xs text-muted-foreground">
          Open a gate to read its evidence and checklist, then approve or reject it{signedIn ? "" : " with the owner key"}.{" "}
          <Link to="/docs/lanes" className="text-primary underline underline-offset-2">
            How to approve a gate
          </Link>
        </p>
      </CardContent>
    </Card>
  );
}
