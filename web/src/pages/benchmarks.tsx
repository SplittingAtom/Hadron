import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { Gauge } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { BenchmarkLink } from "@/components/benchmarks/link";
import {
  AskedBefore,
  EnvironmentSelect,
  StandingBadges,
  StandingDetails,
  TrendLine,
} from "@/components/benchmarks/parts";
import { QuestionRow } from "@/components/benchmarks/question-row";
import { DecisionCard } from "@/components/shared/decisions";
import { EmptyState } from "@/components/shared/empty-state";
import { ErrorMessage } from "@/components/shared/error-message";
import { Loading } from "@/components/shared/loading";
import { useBenchmarkRuns, useBenchmarks, useBenchmarkSummary, useEnvironment } from "@/hooks/use-benchmarks";
import { useDecisions } from "@/hooks/use-decisions";
import { usePageTitle } from "@/hooks/use-page-title";
import { useUpdateProject } from "@/hooks/use-projects";
import { useMay } from "@/hooks/use-role";
import {
  dayOf,
  dueText,
  formatChange,
  newestRuns,
  notInRun,
  shortVersion,
  standings,
  waitingAgain,
  withUnit,
} from "@/lib/benchmarks";
import { openFirst } from "@/lib/decisions";
import { count } from "@/lib/telemetry";
import type { Benchmark, BenchmarkRun } from "@/lib/types";

// How many questions are shown before the rest is asked for, so that the
// benchmarks are not far below them.
const FIRST_QUESTIONS = 5;

export function BenchmarksPage() {
  usePageTitle("Benchmarks");
  const { slug } = useParams<{ slug: string }>();
  const summary = useBenchmarkSummary(slug!);
  const [environment, setEnvironment] = useEnvironment(summary.data?.environment);
  const list = useBenchmarks(slug!, environment);
  const runs = useBenchmarkRuns(slug!, environment);
  const open = useDecisions(slug!, { status: "open" });

  const error = summary.error ?? list.error;
  if (error) {
    return <ErrorMessage message={error.message} onRetry={() => void Promise.all([summary.refetch(), list.refetch()])} />;
  }
  if (!summary.data || !list.data || !environment) return <Loading message="Loading benchmarks..." />;
  if (list.data.length === 0) return <NoBenchmarks slug={slug!} notNeeded={summary.data.not_needed} />;

  const newest = newestRuns(runs.data ?? []);
  const areas = [...new Set(list.data.map((b) => b.area))];
  return (
    <div className="space-y-6">
      <NeedsTheOwner
        slug={slug!}
        list={list.data}
        open={openFirst((open.data ?? []).filter((d) => d.benchmark_id))}
        error={open.error?.message}
        loading={open.isLoading}
      />
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64 space-y-1 text-sm">
          {summary.data.results_due && (
            <p>
              <strong className="font-medium">Results are due:</strong> {dueText(summary.data)}. Ask an agent to collect them.
            </p>
          )}
          {runs.error ? (
            <p role="alert" className="text-status-error">{runs.error.message}</p>
          ) : (
            runs.data && <NewestRun {...newest} environment={environment} missing={newest.counts ? notInRun(list.data, newest.counts) : []} />
          )}
        </div>
        <EnvironmentSelect value={environment} all={list.data.flatMap((b) => b.environments)} onChange={setEnvironment} />
      </div>
      {areas.map((area) => (
        <section key={area} aria-label={area}>
          <Card className="gap-2 py-4">
            <CardHeader>
              <CardTitle className="text-base [overflow-wrap:anywhere]">
                <h2>{area}</h2>
              </CardTitle>
            </CardHeader>
            <CardContent>
              <ul className="divide-y">
                {list.data
                  .filter((b) => b.area === area)
                  .map((b) => (
                    <Row key={b.id} slug={slug!} benchmark={b} newest={newest.counts} />
                  ))}
              </ul>
            </CardContent>
          </Card>
        </section>
      ))}
    </div>
  );
}

// The flags and proposals, a row each that opens to the card of the Decisions tab.
function NeedsTheOwner({
  slug,
  list,
  open,
  error,
  loading,
}: {
  slug: string;
  list: Benchmark[];
  open: ReturnType<typeof openFirst>;
  error?: string;
  loading: boolean;
}) {
  const [all, setAll] = useState(false);
  const byID = new Map(list.map((b) => [b.id, b]));
  const byFlag = new Map(list.flatMap((b) => b.flags.map((f) => [f.decision_key, { b, f }] as const)));
  // Until the open questions are here, every flag would seem to have none.
  const again = loading || error ? [] : waitingAgain(list, open);
  // A question of a benchmark that was made since the list was read comes with the next one.
  const about = open.filter((d) => byID.has(d.benchmark_id!));
  const only = about.length + again.length === 1;
  const cards = [
    ...about.map((d) => {
      const b = byID.get(d.benchmark_id!)!;
      return (
        <QuestionRow
          key={d.key}
          slug={slug}
          questionKey={d.key}
          benchmark={b}
          environment={d.benchmark_environment}
          proposal={d.benchmark_proposal}
          since={d.created_at}
          startOpen={only}
        >
          <DecisionCard slug={slug} decision={d} about={<BenchmarkLink slug={slug} decision={d} name={b.name} />} />
        </QuestionRow>
      );
    }),
    ...again.map((key) => {
      const { b, f } = byFlag.get(key)!;
      return (
        <QuestionRow key={key} slug={slug} questionKey={key} benchmark={b} environment={f.environment} since={f.opened_at} startOpen={only}>
          <AskedBefore slug={slug} decisionKey={key} name={b.name} />
        </QuestionRow>
      );
    }),
  ];
  return (
    <section aria-label="Needs the owner">
      <Card>
        <CardHeader>
          <CardTitle className="text-base">
            <h2>Needs the owner{cards.length > 0 && ` (${cards.length})`}</h2>
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          {error && <p role="alert" className="text-sm text-status-error">{error}</p>}
          {loading && <p className="text-sm text-muted-foreground">Loading questions...</p>}
          {!loading && !error && cards.length === 0 && (
            <p className="text-sm text-muted-foreground">Nothing. No benchmark is flagged, and no number waits for approval.</p>
          )}
          {cards.length > 0 && <ul className="divide-y">{all ? cards : cards.slice(0, FIRST_QUESTIONS)}</ul>}
          {!all && cards.length > FIRST_QUESTIONS && (
            <Button variant="outline" size="sm" onClick={() => setAll(true)}>
              Show all {cards.length}
            </Button>
          )}
        </CardContent>
      </Card>
    </section>
  );
}

function NewestRun({
  counts,
  voided,
  environment,
  missing,
}: ReturnType<typeof newestRuns> & { environment: string; missing: Benchmark[] }) {
  return (
    <>
      {counts ? (
        <p className="text-muted-foreground [overflow-wrap:anywhere]">
          Newest run in {environment}: {dayOf(counts.measured_at)}, version {shortVersion(counts.version)},{" "}
          {count(counts.result_count, "result")}
          {counts.failed_count > 0 && `, ${counts.failed_count} failed`}.
        </p>
      ) : (
        <p className="text-muted-foreground [overflow-wrap:anywhere]">No run in {environment} counts yet.</p>
      )}
      {missing.length > 0 && (
        <p>
          <strong className="font-medium">That run was partial:</strong> {count(missing.length, "benchmark")} not in it.
        </p>
      )}
      {voided && (
        <p className="[overflow-wrap:anywhere]">
          A later run, of {dayOf(voided.measured_at)}, was voided and does not count: {voided.void_reason}
        </p>
      )}
    </>
  );
}

function Row({ slug, benchmark: b, newest }: { slug: string; benchmark: Benchmark; newest?: BenchmarkRun }) {
  const says = standings(b, newest);
  const value = b.latest?.value;
  return (
    <li className="grid grid-cols-2 gap-x-4 gap-y-2 py-3 md:grid-cols-[minmax(0,1fr)_11rem_9rem_120px] md:items-center">
      <div className="col-span-2 min-w-0 space-y-1.5 md:col-span-1">
        <p className="text-sm [overflow-wrap:anywhere]">
          <Link
            to={`/projects/${slug}/benchmarks/${b.display_id}?env=${encodeURIComponent(b.environment)}`}
            className="tap font-medium text-primary hover:underline"
          >
            {b.name}
          </Link>{" "}
          <span className="font-mono text-xs text-muted-foreground">{b.display_id}</span>
        </p>
        <StandingBadges list={says} />
        <StandingDetails list={says} />
      </div>
      <div className="min-w-0 text-sm">
        <p className="text-xs text-muted-foreground">Latest</p>
        <p className="font-semibold tabular-nums [overflow-wrap:anywhere]">
          {value === undefined ? "None" : value === null ? "Not measured" : withUnit(value, b.unit)}
        </p>
        {b.change_percent !== null && !b.judged && (
          <p className="text-xs text-muted-foreground tabular-nums">{formatChange(b.change_percent)} against the baseline</p>
        )}
      </div>
      <div className="min-w-0 text-sm">
        <p className="text-xs text-muted-foreground">{b.target !== null && !b.target_approved ? "Proposed target" : "Target"}</p>
        <p className="tabular-nums [overflow-wrap:anywhere]">{b.target === null ? "None" : withUnit(b.target, b.unit)}</p>
      </div>
      <TrendLine points={b.trend ?? []} unit={b.unit} />
    </li>
  );
}

function NoBenchmarks({ slug, notNeeded }: { slug: string; notNeeded: boolean }) {
  const may = useMay(slug);
  const update = useUpdateProject(slug);
  return (
    <div className="space-y-3">
      <EmptyState
        icon={Gauge}
        title={notNeeded ? "This project needs no benchmarks" : "No benchmarks yet"}
        description={
          notNeeded
            ? "It is marked so, and the dashboard does not remind anybody."
            : "A benchmark is a number to watch, such as how long a page takes. Ask an agent to define some with hadron bench."
        }
      />
      {may.admin && (
        <div className="text-center">
          <Button
            variant="outline"
            disabled={update.isPending}
            onClick={() => update.mutate({ settings: { benchmarks_not_needed: !notNeeded } })}
          >
            {notNeeded ? "It needs benchmarks after all" : "This project needs none"}
          </Button>
        </div>
      )}
      {update.error && <p role="alert" className="text-center text-sm text-status-error">{update.error.message}</p>}
    </div>
  );
}
