import { useState, type ReactNode } from "react";
import { Link, useParams } from "react-router-dom";
import { ArrowLeft } from "lucide-react";
import { Button } from "@/components/ui/button";
import { AskedBefore, EnvironmentSelect, StandingBadges, StandingDetails } from "@/components/benchmarks/parts";
import { DecisionCard } from "@/components/shared/decisions";
import { ErrorMessage } from "@/components/shared/error-message";
import { Loading } from "@/components/shared/loading";
import { Empty, Panel, Stat, Stats } from "@/components/telemetry/parts";
import { TimeChart, type ChartMark, type TimeSeries } from "@/components/telemetry/time-chart";
import { useBenchmark, useBenchmarkHistory, useBenchmarkRuns, useBenchmarkSummary, useEnvironment } from "@/hooks/use-benchmarks";
import { useDecisions } from "@/hooks/use-decisions";
import { usePageTitle } from "@/hooks/use-page-title";
import {
  changeText,
  chartOf,
  dayOf,
  formatChange,
  formatNumber,
  newestRuns,
  resultState,
  shortVersion,
  standings,
  waitingAgain,
  withUnit,
} from "@/lib/benchmarks";
import { openFirst } from "@/lib/decisions";
import { keyboardScroll } from "@/lib/keyboard-scroll";
import { formatMoment } from "@/lib/telemetry";
import type { Benchmark, BenchmarkHistory } from "@/lib/types";

const DAY = 24 * 3600_000;
const ROWS = 20;

export function BenchmarkDetailPage() {
  const { slug, benchmarkRef } = useParams<{ slug: string; benchmarkRef: string }>();
  const summary = useBenchmarkSummary(slug!);
  const [environment, setEnvironment] = useEnvironment(summary.data?.environment);
  const one = useBenchmark(slug!, benchmarkRef!, environment);
  const history = useBenchmarkHistory(slug!, benchmarkRef!, environment);
  const runs = useBenchmarkRuns(slug!, environment);
  const open = useDecisions(slug!, { status: "open" });
  const b = one.data;
  usePageTitle(b ? `${b.display_id} ${b.name}` : "Benchmark");

  const error = one.error ?? history.error ?? (environment ? null : summary.error);
  if (error) {
    return <ErrorMessage message={error.message} onRetry={() => void Promise.all([summary.refetch(), one.refetch(), history.refetch()])} />;
  }
  if (!b || !environment) return <Loading message="Loading the benchmark..." />;

  const says = standings(b, newestRuns(runs.data ?? []).counts);
  const questions = openFirst((open.data ?? []).filter((d) => d.benchmark_id === b.id));
  const again = open.data ? waitingAgain([b], questions) : [];
  return (
    <div className="space-y-6">
      <div className="space-y-2">
        <Link to={`/projects/${slug}/benchmarks?env=${encodeURIComponent(environment)}`} className="tap inline-flex items-center gap-1 text-sm text-primary hover:underline">
          <ArrowLeft className="h-4 w-4" /> Benchmarks
        </Link>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 flex-1 basis-64 space-y-2">
            <h1 className="text-xl font-bold [overflow-wrap:anywhere]">
              {b.name} <span className="font-mono text-sm font-normal text-muted-foreground">{b.display_id}</span>
            </h1>
            <StandingBadges list={says} />
            <StandingDetails list={says} />
          </div>
          <EnvironmentSelect value={environment} all={b.environments} onChange={setEnvironment} />
        </div>
      </div>

      {(questions.length > 0 || again.length > 0) && (
        <Panel title="Needs the owner">
          {questions.map((d) => (
            <DecisionCard key={d.id} slug={slug!} decision={d} about={d.benchmark_environment && <span className="text-xs text-muted-foreground">in {d.benchmark_environment}</span>} />
          ))}
          {again.map((key) => (
            <AskedBefore key={key} slug={slug!} decisionKey={key} />
          ))}
        </Panel>
      )}

      <Figures b={b} />
      {history.data ? <History b={b} history={history.data} /> : <Loading message="Loading its results..." />}

      <Panel title="How it is measured">
        <p className="text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">{b.how}</p>
      </Panel>
    </div>
  );
}

function Figures({ b }: { b: Benchmark }) {
  const latest = b.latest;
  const better = b.better === "lower" ? "Lower is better" : "Higher is better";
  return (
    <Panel title="Now" note={`${better}. Worse means more than ${formatNumber(b.limit_percent)} % from the baseline.${b.target_reason ? ` Why this target: ${b.target_reason}` : ""}`}>
      <Stats>
        <Stat
          label="Latest"
          value={!latest ? "None" : latest.value === null ? "Not measured" : withUnit(latest.value, b.unit)}
          detail={latest?.run && `${dayOf(latest.run.measured_at)}, version ${shortVersion(latest.run.version)}`}
        />
        <Stat
          label="Baseline"
          value={b.baseline ? withUnit(b.baseline.value, b.unit) : "None yet"}
          detail={b.change_percent !== null ? `The ${b.judged ? "judged" : "latest"} result is ${formatChange(b.change_percent)} from it` : undefined}
        />
        <Stat
          label={b.target !== null && !b.target_approved ? "Proposed target" : "Target"}
          value={b.target === null ? "None" : withUnit(b.target, b.unit)}
          detail={b.target === null ? undefined : b.target_approved ? `Approved by ${b.target_approved_by}` : "Not approved, so it cannot be missed"}
        />
        <Stat
          label="Data size"
          value={latest?.data_size ? latest.data_size.count.toLocaleString("en") : "Not given"}
          detail={latest?.data_size?.of}
        />
      </Stats>
    </Panel>
  );
}

function History({ b, history }: { b: Benchmark; history: BenchmarkHistory }) {
  const [rows, setRows] = useState(ROWS);
  if (history.results.length === 0) {
    return (
      <Panel title="Results">
        <Empty>No result in {b.environment} yet.</Empty>
        <Changes b={b} history={history} />
      </Panel>
    );
  }
  const chart = chartOf(history, b.method);
  const has = (values: (number | null)[]) => values.some((v) => v !== null);
  const gray = "var(--muted-foreground)";
  const series: TimeSeries[] = [
    ...(has(chart.compared)
      ? [{ key: "result", name: "Result", color: "var(--chart-1)", values: chart.compared, shape: "line" as const, mark: "disc" as const, breaks: chart.breaks }]
      : []),
    ...(has(chart.baseline) ? [{ key: "baseline", name: "Baseline", color: "var(--chart-2)", values: chart.baseline, dash: "2 4" }] : []),
    ...(has(chart.few) ? [{ key: "few", name: "Too few samples", color: gray, values: chart.few, shape: "points" as const, mark: "ring" as const }] : []),
    ...(has(chart.history)
      ? [{ key: "history", name: "History, measured differently", color: gray, values: chart.history, shape: "points" as const, mark: "diamond" as const }]
      : []),
    ...(has(chart.voided) ? [{ key: "voided", name: "Voided", color: gray, values: chart.voided, shape: "points" as const, mark: "cross" as const }] : []),
  ];
  const start = chart.times[0];
  const marks: ChartMark[] = [
    ...history.changes
      .filter((c) => c.field !== "acceptance" && Date.parse(c.created_at) >= start)
      .map((c) => ({ at: Date.parse(c.created_at), kind: "change" as const })),
    ...chart.failed.map((at) => ({ at, kind: "failed" as const })),
  ];
  const end = Math.max(chart.times[chart.times.length - 1], ...marks.map((m) => m.at));
  const room = Math.max((end - start) * 0.03, DAY / 2);
  return (
    <>
      <Panel
        title={`Results in ${b.environment}`}
        note={chart.breaks.length > 0 ? "The line is broken where the way of measuring changed: results on either side are not compared." : undefined}
      >
        <TimeChart
          label={`${b.name} over time, in ${b.unit}`}
          unit={b.unit}
          times={chart.times}
          series={series}
          from={start - room}
          to={end + room}
          reference={
            b.target === null
              ? undefined
              : { value: b.target, label: `${b.target_approved ? "Target" : "Proposed target"} ${formatNumber(b.target)}` }
          }
          marks={marks}
          notes={chart.notes}
          format={formatNumber}
        />
        <Table caption={`Results in ${b.environment}`} head={["Measured", "Result", "What it was", "Version", "Data size"]}>
          {history.results.slice(0, rows).map((r) => (
            <tr key={r.run!.id} className="border-t align-top">
              <th scope="row" className="px-3 py-1.5 font-normal whitespace-nowrap">{formatMoment(r.run!.measured_at)}, {new Date(r.run!.measured_at).getFullYear()}</th>
              <td className="px-3 py-1.5 whitespace-nowrap tabular-nums">{r.value === null ? "None" : withUnit(r.value, r.unit)}</td>
              <td className="min-w-48 px-3 py-1.5 [overflow-wrap:anywhere]">{resultState(r, b.method)}</td>
              <td className="px-3 py-1.5 font-mono">{shortVersion(r.run!.version)}</td>
              <td className="px-3 py-1.5 whitespace-nowrap">{r.data_size ? `${r.data_size.count.toLocaleString("en")} ${r.data_size.of}` : "Not given"}</td>
            </tr>
          ))}
        </Table>
        {history.results.length > rows && (
          <Button variant="outline" size="sm" onClick={() => setRows(rows + 100)}>
            Show more of {history.results.length}
          </Button>
        )}
      </Panel>
      {(history.changes.length > 0 || b.earlier_methods) && (
        <Panel title="What was changed">
          <Changes b={b} history={history} />
          <EarlierMethods b={b} />
        </Panel>
      )}
    </>
  );
}

function Changes({ b, history }: { b: Benchmark; history: BenchmarkHistory }) {
  if (history.changes.length === 0) return null;
  return (
    <Table caption="Changes" head={["Date", "Change", "Approved by", "Why"]}>
      {history.changes.map((c, i) => (
        <tr key={i} className="border-t align-top">
          <th scope="row" className="px-3 py-1.5 font-normal whitespace-nowrap">{dayOf(c.created_at)}</th>
          <td className="min-w-40 px-3 py-1.5">
            {changeText(c, b.unit)}
          </td>
          <td className="px-3 py-1.5">{c.approved_by ?? `Not needed. Entered by ${c.entered_by}`}</td>
          <td className="min-w-48 px-3 py-1.5 [overflow-wrap:anywhere]">{c.reason}</td>
        </tr>
      ))}
    </Table>
  );
}

// A decline that several new methods hid shows here, method by method.
function EarlierMethods({ b }: { b: Benchmark }) {
  if (!b.earlier_methods?.length) return null;
  return (
    <Table caption="Earlier methods" head={["Method", "Baseline", "Last result", "Between them"]}>
      {b.earlier_methods.map((m) => (
        <tr key={m.method} className="border-t">
          <th scope="row" className="px-3 py-1.5 font-normal">{m.method}</th>
          <td className="px-3 py-1.5 tabular-nums">{m.baseline ? withUnit(m.baseline.value, b.unit) : "None"}</td>
          <td className="px-3 py-1.5 tabular-nums">{m.last && m.last.value !== null ? withUnit(m.last.value, b.unit) : "None"}</td>
          <td className="px-3 py-1.5 tabular-nums">{m.change_percent === null ? "Not known" : formatChange(m.change_percent)}</td>
        </tr>
      ))}
    </Table>
  );
}

function Table({ caption, head, children }: { caption: string; head: string[]; children: ReactNode }) {
  return (
    <div ref={keyboardScroll} className="max-h-96 overflow-auto rounded-md border">
      <table className="w-full text-left text-xs">
        <caption className="sr-only">{caption}</caption>
        <thead className="sticky top-0 bg-muted text-muted-foreground">
          <tr>
            {head.map((h) => (
              <th key={h} scope="col" className="px-3 py-1.5 font-medium">{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  );
}
