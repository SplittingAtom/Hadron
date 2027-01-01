import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { Waves } from "lucide-react";
import { usePageTitle } from "@/hooks/use-page-title";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { ErrorMessage } from "@/components/shared/error-message";
import { Loading } from "@/components/shared/loading";
import { LaneStatusBadge, StaleFlag } from "@/components/lanes/badges";
import { GatesAwaitingOwner } from "@/components/lanes/gates-awaiting";
import { LaneFacts, LaneNext } from "@/components/lanes/lane-facts";
import { WaveStrip } from "@/components/lanes/wave-strip";
import { ProjectTelemetry } from "@/components/telemetry/telemetry";
import { useLaneDetails, useLanes, useLiveDecisions, useRuns } from "@/hooks/use-lanes";
import { LANE_REFRESH_MS, isOpenLane, laneDecisions, runsOfLane, sortLanes } from "@/lib/lanes";
import type { AgentRun, Decision, Lane, LaneDetail } from "@/lib/types";

function LaneCard({
  slug,
  lane,
  detail,
  detailError,
  running,
  openDecisions,
}: {
  slug: string;
  lane: Lane;
  detail?: LaneDetail;
  detailError?: Error | null;
  running?: AgentRun[];
  openDecisions?: Decision[];
}) {
  // The detail is the fresher read of the same lane once it has arrived.
  const current = detail ?? lane;
  const titleId = `lane-${lane.id}`;
  return (
    <Card role="article" aria-labelledby={titleId} className="gap-4 py-5">
      <CardContent className="space-y-4">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h3 id={titleId} className="text-base font-semibold">
              <Link to={`/projects/${slug}/lanes/${lane.display_id}`} className="hover:underline">
                <span className="mr-2 font-mono text-sm font-normal text-muted-foreground">
                  {lane.display_id}
                </span>{" "}
                {current.name}
              </Link>
            </h3>
            <LaneStatusBadge status={current.status} />
            <StaleFlag stale={current.stale} />
          </div>
          {current.goal && <p className="text-sm text-muted-foreground">{current.goal}</p>}
        </div>

        <LaneFacts
          slug={slug}
          lane={current}
          detail={detail}
          running={running && runsOfLane(running, lane.id)}
          openDecisions={detail && openDecisions ? laneDecisions(detail, openDecisions).length : undefined}
        />

        {detailError ? (
          <p role="alert" className="text-sm text-status-error">
            The waves of this lane could not be read: {detailError.message}
          </p>
        ) : detail ? (
          <WaveStrip waves={detail.waves ?? []} />
        ) : (
          <p className="text-sm text-muted-foreground">Loading waves...</p>
        )}

        <LaneNext lane={current} />
      </CardContent>
    </Card>
  );
}

// LanesPage lists the project's lanes: the ones in progress first, then those
// waiting at a gate and those planned. Closed and abandoned lanes are counted
// and shown on request, and the gates that wait for the owner are listed
// first. The page only reads: lanes are coordinated through the API, and a
// gate is decided on its lane's page.
export function LanesPage() {
  usePageTitle("Lanes");
  const { slug } = useParams<{ slug: string }>();
  const [showFinished, setShowFinished] = useState(false);
  const all = useLanes(slug!);
  const running = useRuns(slug!, { status: "running" });
  const open = useLiveDecisions(slug!, { status: "open" });

  const sorted = sortLanes(all.data ?? []);
  const finished = sorted.filter((l) => !isOpenLane(l.status));
  const shown = showFinished ? sorted : sorted.filter((l) => isOpenLane(l.status));
  // The waves, the gate and the tickets of each lane shown come from the
  // lane's own read: one request for each, so finished lanes are read only
  // when they are asked for.
  const details = useLaneDetails(
    slug!,
    shown.map((l) => l.display_id),
  );

  if (all.isLoading) return <Loading message="Loading lanes..." />;
  if (all.error) return <ErrorMessage message={all.error.message} onRetry={() => all.refetch()} />;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <Waves aria-hidden className="h-5 w-5" />
          <h2 className="text-xl font-semibold">Lanes</h2>
          <span className="text-xs text-muted-foreground">
            Refreshes every {LANE_REFRESH_MS / 1000} seconds
          </span>
        </div>
        <div className="flex items-center gap-3">
          <Link to="/docs/lanes" className="tap text-sm text-primary hover:underline">
            What is a lane?
          </Link>
          {finished.length > 0 && (
            <Button
              variant="outline"
              size="sm"
              aria-pressed={showFinished}
              onClick={() => setShowFinished((on) => !on)}
            >
              {showFinished ? "Hide" : "Show"} closed and abandoned ({finished.length})
            </Button>
          )}
        </div>
      </div>

      <GatesAwaitingOwner slug={slug!} lanes={details.flatMap((d) => (d.data ? [d.data] : []))} />

      {sorted.length === 0 ? (
        <Card>
          <CardContent className="flex flex-col items-center py-12 text-center">
            <Waves aria-hidden className="mb-4 h-12 w-12 text-muted-foreground" />
            <p className="text-lg font-medium">No lanes yet</p>
            <p className="max-w-xl text-sm text-muted-foreground">
              A lane is a planned stretch of work with a goal, split into waves of tickets that are
              built, reviewed and merged together. A coordinating agent plans a lane through the API
              or the command line; this page then shows how far it has come.{" "}
              <Link to="/docs/lanes" className="text-primary underline underline-offset-2">
                Read about lanes
              </Link>
              .
            </p>
          </CardContent>
        </Card>
      ) : (
        shown.length === 0 && (
          <Card>
            <CardContent className="py-8 text-center text-sm text-muted-foreground">
              No lane is planned or in progress. {finished.length}{" "}
              {finished.length === 1 ? "lane is" : "lanes are"} closed or abandoned.
            </CardContent>
          </Card>
        )
      )}

      {shown.map((lane, i) => (
        <LaneCard
          key={lane.id}
          slug={slug!}
          lane={lane}
          detail={details[i]?.data}
          detailError={details[i]?.error}
          running={running.data}
          openDecisions={open.data}
        />
      ))}

      {sorted.length > 0 && <ProjectTelemetry slug={slug!} />}
    </div>
  );
}
