import type { ReactNode } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { ArrowLeft } from "lucide-react";
import { Card, CardContent } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ScrollRow } from "@/components/shared/scroll-row";
import { ErrorMessage } from "@/components/shared/error-message";
import { Loading } from "@/components/shared/loading";
import { GateStatusBadge, LaneStatusBadge, StaleFlag } from "@/components/lanes/badges";
import { GateDecision } from "@/components/lanes/gate-decision";
import { GatePanel } from "@/components/lanes/gate-panel";
import { LaneDecisions } from "@/components/lanes/lane-decisions";
import { LaneFacts, LaneNext } from "@/components/lanes/lane-facts";
import { LaneLog } from "@/components/lanes/lane-log";
import { LanePlan } from "@/components/lanes/lane-plan";
import { LaneRuns } from "@/components/lanes/lane-runs";
import { LaneTelemetry } from "@/components/telemetry/telemetry";
import { AgentCapEditor } from "@/components/shared/agent-cap-editor";
import { usePageTitle } from "@/hooks/use-page-title";
import { useLane, useLiveDecisions, useRuns, useSetLaneAgentCap } from "@/hooks/use-lanes";
import { ApiError } from "@/lib/api";
import { currentGate, gateStatusLabel, isOpenLane, laneDecisions } from "@/lib/lanes";
import type { AgentRun, Decision, LaneDetail } from "@/lib/types";

// What every tab of the lane page is given: the lane as read, and the runs
// and decisions that go with it, each with its own loading state.
export interface LaneTabContext {
  slug: string;
  lane: LaneDetail;
  runs: { data?: AgentRun[]; isLoading: boolean; error: Error | null };
  // The decisions about the lane or its tickets, open and decided.
  decisions: { data?: Decision[]; isLoading: boolean; error: Error | null };
}

interface LaneTab {
  id: string;
  // The tab's name, with a count or a state where that helps.
  label: (ctx: LaneTabContext) => string;
  render: (ctx: LaneTabContext) => ReactNode;
}

// The tabs of the lane page, in order. The first is shown when the address
// names none (?tab=). A new tab is one more entry here: it gets the same
// context and needs nothing else from the page.
const laneTabs: LaneTab[] = [
  {
    id: "plan",
    label: () => "Plan",
    render: ({ slug, lane }) => <LanePlan slug={slug} lane={lane} />,
  },
  {
    id: "runs",
    label: ({ runs }) => {
      const running = runs.data?.filter((r) => r.status === "running").length;
      return running ? `Runs (${running} running)` : "Runs";
    },
    render: ({ slug, lane, runs }) => (
      <LaneRuns slug={slug} lane={lane} runs={runs.data} isLoading={runs.isLoading} error={runs.error} />
    ),
  },
  {
    id: "log",
    label: () => "Log",
    render: ({ slug, lane }) => <LaneLog slug={slug} lane={lane} />,
  },
  {
    id: "gate",
    label: ({ lane }) => {
      const gate = currentGate(lane);
      return gate ? `Gate (${gateStatusLabel(gate.status)})` : "Gate";
    },
    render: ({ slug, lane }) => <LaneGates slug={slug} lane={lane} />,
  },
  {
    id: "decisions",
    label: ({ decisions }) => {
      const open = decisions.data?.filter((d) => d.status === "open").length;
      return open ? `Decisions (${open} open)` : "Decisions";
    },
    render: ({ slug, decisions }) => (
      <LaneDecisions slug={slug} decisions={decisions.data} isLoading={decisions.isLoading} error={decisions.error} />
    ),
  },
  {
    id: "telemetry",
    label: () => "Telemetry",
    render: ({ slug, lane }) => <LaneTelemetry slug={slug} laneId={lane.display_id} />,
  },
];

// The lane's gates, the latest first, each with the owner's controls: Approve
// and Reject for a submitted gate, which ask for the owner key.
function LaneGates({ slug, lane }: { slug: string; lane: LaneDetail }) {
  const gates = lane.gates ?? [];
  if (gates.length === 0) {
    return (
      <Card>
        <CardContent className="py-8 text-center text-sm text-muted-foreground">
          This lane has no gate. A gate is a checklist the coordinator submits to the owner when the
          lane's work is ready; the lane closes when the owner approves it.
        </CardContent>
      </Card>
    );
  }
  return (
    <div className="space-y-4">
      {[...gates].reverse().map((gate) => (
        <GatePanel
          key={gate.id}
          slug={slug}
          gate={gate}
          actions={<GateDecision slug={slug} lane={lane} gate={gate} />}
        />
      ))}
    </div>
  );
}

// LaneDetailPage is one lane: what it is for and where it stands, then its
// plan, its runs, its log, its gate and its decisions, each in a tab. It
// reads, except for what is the owner's: deciding a submitted gate and
// changing the agent cap, each with the owner key. Everything else about a
// lane is coordinated through the API and the command line.
export function LaneDetailPage() {
  const { slug, laneId } = useParams<{ slug: string; laneId: string }>();
  // The key keeps what is open or typed about one lane from the next.
  return <LaneBody key={`${slug}/${laneId}`} slug={slug!} laneId={laneId!} />;
}

function LaneBody({ slug, laneId }: { slug: string; laneId: string }) {
  const [search, setSearch] = useSearchParams();
  const lane = useLane(slug, laneId);
  const missing = lane.error instanceof ApiError && lane.error.status === 404;
  usePageTitle(lane.data ? `${lane.data.display_id} ${lane.data.name}` : missing ? "Lane not found" : `Lane ${laneId}`);
  // A lane that could not be read has no runs to ask for.
  const runs = useRuns(slug, { lane: laneId }, !lane.error);
  const decisions = useLiveDecisions(slug);
  const capMutation = useSetLaneAgentCap(slug);
  const back = (
    <Link
      to={`/projects/${slug}/lanes`}
      className="tap inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground"
    >
      <ArrowLeft aria-hidden className="h-4 w-4" />
      All lanes
    </Link>
  );

  if (lane.isLoading) return <Loading message="Loading lane..." />;
  if (lane.error || !lane.data) {
    return (
      <div className="space-y-4">
        {back}
        {missing ? (
          <Card>
            <CardContent className="py-8 text-center">
              <p className="text-lg font-medium">No lane {laneId} in this project</p>
              <p className="text-sm text-muted-foreground">
                A lane is named by its display id, such as HDN-L2.
              </p>
            </CardContent>
          </Card>
        ) : (
          <ErrorMessage message={lane.error?.message ?? "The lane could not be read."} onRetry={() => lane.refetch()} />
        )}
      </div>
    );
  }

  const detail = lane.data;
  const about = decisions.data && laneDecisions(detail, decisions.data);
  const ctx: LaneTabContext = {
    slug,
    lane: detail,
    runs: { data: runs.data, isLoading: runs.isLoading, error: runs.error },
    decisions: { data: about, isLoading: decisions.isLoading, error: decisions.error },
  };
  const asked = search.get("tab");
  const tab = laneTabs.some((t) => t.id === asked) ? asked! : laneTabs[0].id;
  const requires = detail.requires_gate;

  return (
    <div className="space-y-4">
      {back}
      <Card className="gap-4 py-5">
        <CardContent className="space-y-4">
          <div className="space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-xl font-semibold">
                <span className="mr-2 font-mono text-base font-normal text-muted-foreground">
                  {detail.display_id}
                </span>{" "}
                {detail.name}
              </h2>
              <LaneStatusBadge status={detail.status} />
              <StaleFlag stale={detail.stale} />
            </div>
            {detail.goal && <p className="text-sm text-muted-foreground">{detail.goal}</p>}
            {requires && (
              <p className="flex flex-wrap items-center gap-2 text-sm">
                <span className="text-muted-foreground">Starts after the owner approves</span>
                <Link
                  to={`/projects/${slug}/lanes/${requires.lane_display_id}?tab=gate`}
                  className="text-primary hover:underline"
                >
                  <span className="mr-1 font-mono text-xs">{requires.display_id}</span>{" "}
                  {requires.title}
                </Link>
                <GateStatusBadge status={requires.status} />
              </p>
            )}
          </div>
          <LaneFacts
            slug={slug}
            lane={detail}
            detail={detail}
            running={runs.data?.filter((r) => r.status === "running")}
            openDecisions={about?.filter((d) => d.status === "open").length}
          />
          <LaneNext lane={detail} />
          {isOpenLane(detail.status) && (
            <div className="text-sm">
              <span className="font-medium">Agent cap: </span>
              <span className="mr-2 tabular-nums">{detail.agent_cap}</span>
              <AgentCapEditor
                slug={slug}
                what={`lane ${detail.display_id}`}
                current={detail.agent_cap}
                save={(cap) => capMutation.mutateAsync({ laneId: detail.id, cap })}
              />
            </div>
          )}
        </CardContent>
      </Card>

      <Tabs
        value={tab}
        onValueChange={(next) =>
          setSearch(
            (current) => {
              const params = new URLSearchParams(current);
              if (next === laneTabs[0].id) params.delete("tab");
              else params.set("tab", next);
              return params;
            },
            { replace: true },
          )
        }
        className="gap-4"
      >
        {/* On a phone the tabs scroll by themselves, not the page. */}
        <ScrollRow current={tab}>
          <TabsList aria-label="Parts of the lane">
            {laneTabs.map((t) => (
              <TabsTrigger key={t.id} value={t.id} className="px-3 tabular-nums">
                {t.label(ctx)}
              </TabsTrigger>
            ))}
          </TabsList>
        </ScrollRow>
        {laneTabs.map((t) => (
          <TabsContent key={t.id} value={t.id}>
            {t.render(ctx)}
          </TabsContent>
        ))}
      </Tabs>
    </div>
  );
}
