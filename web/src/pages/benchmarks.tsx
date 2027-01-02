import { Link, useParams } from "react-router-dom";
import { Gauge } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { NeedsOwner } from "@/components/benchmarks/needs-owner";
import {
  EnvironmentSelect,
  StandingBadges,
  StaleLine,
  StandingDetails,
  TrendLine,
} from "@/components/benchmarks/parts";
import { EmptyState } from "@/components/shared/empty-state";
import { ErrorMessage } from "@/components/shared/error-message";
import { Loading } from "@/components/shared/loading";
import { useBenchmarkRuns, useBenchmarks, useBenchmarkSummary, useEnvironment } from "@/hooks/use-benchmarks";
import { useKept } from "@/hooks/use-kept";
import { usePageTitle } from "@/hooks/use-page-title";
import { useUpdateProject } from "@/hooks/use-projects";
import { useMay } from "@/hooks/use-role";
import {
  dayOf,
  dueText,
  formatChange,
  newestRuns,
  shortVersion,
  standings,
  withUnit,
} from "@/lib/benchmarks";
import { count } from "@/lib/telemetry";
import type { Benchmark, BenchmarkRun } from "@/lib/types";

export function BenchmarksPage() {
  usePageTitle("Benchmarks");
  const { slug } = useParams<{ slug: string }>();
  const summary = useBenchmarkSummary(slug!);
  const [environment, setEnvironment] = useEnvironment(summary.data?.environment);
  const list = useBenchmarks(slug!, environment);
  const runs = useBenchmarkRuns(slug!, environment);
  // Another environment changes the figures and nothing else on the page.
  const shown = useKept(list.data, slug!);

  const error = summary.error ?? list.error;
  const retry = () => void Promise.all([summary.refetch(), list.refetch(), runs.refetch()]);
  if (!summary.data || !shown || !environment) {
    return error ? <ErrorMessage message={error.message} onRetry={retry} /> : <Loading message="Loading benchmarks..." />;
  }
  if (shown.length === 0) return <NoBenchmarks slug={slug!} notNeeded={summary.data.not_needed} />;

  const newest = newestRuns(runs.data ?? []);
  const areas = [...new Set(shown.map((b) => b.area))];
  const waiting = summary.data.waiting;
  return (
    <div className="space-y-6">
      <h1 className="text-xl font-bold">Benchmarks</h1>
      {error && <StaleLine message={error.message} shown={shown[0].environment} chosen={environment} onRetry={retry} />}
      <section aria-label="Needs the owner">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">
              <h2>Needs the owner{waiting.length > 0 && ` (${waiting.length})`}</h2>
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            {waiting.length === 0 && (
              <p className="text-sm text-muted-foreground">Nothing. No benchmark is flagged, and no number waits for approval.</p>
            )}
            <NeedsOwner slug={slug!} waiting={waiting} list={shown} />
          </CardContent>
        </Card>
      </section>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64 space-y-1 text-sm">
          {summary.data.results_due && (
            <p>
              <strong className="font-medium">Results are due:</strong> {dueText(summary.data)}. Ask an agent to collect them.
            </p>
          )}
          {runs.data ? (
            <NewestRun {...newest} environment={environment} />
          ) : (
            runs.error && <p role="alert" className="text-status-error">{runs.error.message}</p>
          )}
          {!list.data && !list.error && <p role="status" className="text-muted-foreground">Loading {environment}...</p>}
        </div>
        <EnvironmentSelect value={environment} all={shown.flatMap((b) => b.environments)} onChange={setEnvironment} />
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
                {shown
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

function NewestRun({
  counts,
  voided,
  environment,
}: ReturnType<typeof newestRuns> & { environment: string }) {
  return (
    <>
      {counts ? (
        <p className="text-muted-foreground [overflow-wrap:anywhere]">
          Newest run in {environment}: {dayOf(counts.measured_at)}, version {shortVersion(counts.version)},{" "}
          {count(counts.result_count, "result")}.
        </p>
      ) : (
        <p className="text-muted-foreground [overflow-wrap:anywhere]">No run in {environment} counts yet.</p>
      )}
      {counts && counts.failed_count > 0 && (
        <p>
          <strong className="font-medium">That run was partial:</strong> {count(counts.failed_count, "benchmark")} could not be measured.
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
      <h1 className="text-xl font-bold">Benchmarks</h1>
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
