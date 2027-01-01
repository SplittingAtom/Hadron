import { useState } from "react";
import { Link } from "react-router-dom";
import { AlertTriangle, CircleCheck } from "lucide-react";
import { Button } from "@/components/ui/button";
import { LaneStatusBadge, OverdueFlag, StaleFlag } from "@/components/lanes/badges";
import { BarAxis, DataTable, Empty, Key, Panel, Stat, Stats } from "@/components/telemetry/parts";
import { TimeChart } from "@/components/telemetry/time-chart";
import { compactTokens, formatCost, formatDollars, formatTokens } from "@/lib/cost";
import { exact, formatDuration, isOpenLane, words } from "@/lib/lanes";
import {
  FEW_SAMPLES,
  count,
  durationUnit,
  formatMoment,
  formatShare,
  hasSpread,
  hatched,
  niceTicks,
  stageInfo,
  stageName,
} from "@/lib/telemetry";
import { swatch, ticketStatusTone } from "@/lib/tones";
import { keyboardScroll } from "@/lib/keyboard-scroll";
import { cn } from "@/lib/utils";
import type { CostBreakdown, Telemetry } from "@/lib/types";

// Everything below draws one answer of the telemetry endpoints, for a lane
// or for the project. It shows the figures the server sent and adds none:
// each caption says what its figure counts, in the words of the API
// reference.

const barGrid =
  "grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5 sm:grid-cols-[minmax(0,13rem)_minmax(0,1fr)_minmax(9rem,auto)]";

function ticketPath(slug: string, displayId: string) {
  return `/projects/${slug}/tickets/${displayId}`;
}

// The time the figures cover, and how wide a step of the two charts is.
function WindowLine({ data }: { data: Telemetry }) {
  const { window: w, lane } = data;
  const seconds = (Date.parse(w.to) - Date.parse(w.from)) / 1000;
  const over = lane && !isOpenLane(lane.status);
  return (
    <p className="text-xs text-muted-foreground tabular-nums">
      {data.scope === "lane" ? (
        <>
          {lane?.status === "planned" ? "Since the lane was created" : "Since the lane started"},{" "}
          <time dateTime={w.from} title={exact(w.from)}>
            {formatMoment(w.from)}
          </time>
          {over ? (
            <>
              , until it ended, <time dateTime={w.to}>{formatMoment(w.to)}</time>
            </>
          ) : (
            ", until now"
          )}{" "}
          ({formatDuration(seconds)}).
        </>
      ) : (
        <>
          The last {count(w.days ?? Math.round(seconds / 86400), "day")}, from{" "}
          <time dateTime={w.from}>{formatMoment(w.from)}</time> until now.
        </>
      )}{" "}
      The charts over time move in steps of {formatDuration(w.bucket_seconds)}.
    </p>
  );
}

function ProgressPanel({ data }: { data: Telemetry }) {
  const p = data.progress;
  const live = p.tickets - p.cancelled;
  const points = p.burn_up;
  const lane = data.scope === "lane";
  return (
    <Panel
      title="Progress"
      note={
        <>
          The burn-up shows, at each moment, the tickets that were in {lane ? "the lane" : "a lane"} and not
          cancelled (scope), those whose pull request had merged, and those closed as done. Done is counted over
          the tickets that are not cancelled. A merged ticket is not done until it is closed, so the
          merged line runs above the done line or under it where the two are equal. The lines are drawn
          from {lane ? "the lane" : "the lanes"} as {lane ? "it is" : "they are"} now: a ticket taken out is not
          in the past of the line.
        </>
      }
    >
      {p.tickets === 0 ? (
        <Empty>
          No tickets {lane ? "in this lane" : "in any lane"} yet. Once tickets are placed in a wave, this shows
          how many are done and merged, and a burn-up of the scope against the work that has landed.
        </Empty>
      ) : (
        <>
          <Stats>
            <Stat
              label="Done"
              value={`${p.done} of ${live}`}
              detail={`${p.percent_done}% of the tickets not cancelled`}
            />
            <Stat label="Merged" value={p.merged} detail="tickets with a merged pull request" />
            <Stat label="Cancelled" value={p.cancelled} detail={`of ${count(p.tickets, "ticket")} in all`} />
            <div className="col-span-2 min-w-0 sm:col-span-1">
              <dt className="text-xs text-muted-foreground">By status</dt>
              <dd>
                <div className="my-1.5 flex h-2 w-full gap-0.5 overflow-hidden rounded-full">
                  {p.by_status.map((s) => (
                    <span
                      key={s.status}
                      className={cn("h-full", swatch[ticketStatusTone[s.status] ?? "neutral"])}
                      style={{ flexGrow: s.count, flexBasis: 0 }}
                    />
                  ))}
                </div>
                <ul className="flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
                  {p.by_status.map((s) => (
                    <Key key={s.status} className={swatch[ticketStatusTone[s.status] ?? "neutral"]}>
                      {words(s.status)} <span className="font-medium text-foreground tabular-nums">{s.count}</span>
                    </Key>
                  ))}
                </ul>
              </dd>
            </div>
          </Stats>
          <TimeChart
            label={`Burn-up: scope ${points[points.length - 1]?.scope ?? 0}, merged ${p.merged}, done ${p.done}`}
            unit="Tickets"
            times={points.map((b) => Date.parse(b.at))}
            from={Date.parse(data.window.from)}
            to={Date.parse(data.window.to)}
            series={[
              {
                key: "scope",
                name: "Scope",
                color: "var(--muted-foreground)",
                dash: "2 4",
                values: points.map((b) => b.scope),
              },
              { key: "merged", name: "Merged", color: "var(--chart-1)", values: points.map((b) => b.merged) },
              { key: "done", name: "Done", color: "var(--chart-2)", area: true, values: points.map((b) => b.done) },
            ]}
          />
          <DataTable
            caption="Burn-up: scope, merged and done tickets at each step"
            head={["Time", "Scope", "Merged", "Done"]}
            rows={points.map((b) => [formatMoment(b.at), b.scope, b.merged, b.done])}
          />
        </>
      )}
    </Panel>
  );
}

function PlanPanel({ data, slug }: { data: Telemetry; slug: string }) {
  const plan = data.plan;
  const lane = data.scope === "lane";
  const nothing = plan.planned + plan.added + plan.removed + plan.plan_changes === 0;
  const total = plan.planned + plan.added;
  return (
    <Panel
      title="Planned and added"
      note={
        <>
          Planned is the tickets that were in the lane when it started, or all of them while it has not. Added
          joined after the start; moving a ticket between two waves of a lane is not an addition. Removed were
          taken out after the start and are not in the lane now.
        </>
      }
    >
      {nothing ? (
        <Empty>
          Nothing is planned yet. Once {lane ? "the lane has" : "lanes have"} tickets, this shows how many were
          planned at the start and how many were added or removed afterwards.
        </Empty>
      ) : (
        <>
          <Stats>
            <Stat label="Planned at the start" value={plan.planned} />
            <Stat
              label="Added after the start"
              value={plan.added}
              detail={total > 0 ? `${formatShare(plan.added / total)} of the tickets` : undefined}
            />
            <Stat label="Removed after the start" value={plan.removed} />
            <Stat
              label="Plan changes"
              value={plan.plan_changes}
              detail={`${plan.plan_changes_mid_lane} after the start`}
            />
          </Stats>
          {total > 0 && (
            <div>
              <div
                role="img"
                aria-label={`${plan.planned} planned, ${plan.added} added`}
                className="flex h-2 w-full gap-0.5 overflow-hidden rounded-full"
              >
                <span className="h-full bg-chart-1" style={{ flexGrow: plan.planned, flexBasis: 0 }} />
                <span className="h-full" style={{ ...hatched, flexGrow: plan.added, flexBasis: 0 }} />
              </div>
              <ul className="mt-1.5 flex flex-wrap gap-x-3 text-xs text-muted-foreground">
                <Key className="bg-chart-1">Planned</Key>
                <Key style={hatched}>Added</Key>
              </ul>
            </div>
          )}
          {plan.added_tickets.length > 0 ? (
            <p className="text-sm">
              <span className="text-muted-foreground">Added, in the order they joined: </span>
              {plan.added_tickets.map((id, i) => (
                <span key={id}>
                  {i > 0 && ", "}
                  <Link to={ticketPath(slug, id)} className="font-mono text-xs text-primary hover:underline">
                    {id}
                  </Link>
                </span>
              ))}
              {plan.added > plan.added_tickets.length && (
                <span className="text-muted-foreground">
                  {" "}
                  and {plan.added - plan.added_tickets.length} more
                </span>
              )}
            </p>
          ) : (
            <p className="text-sm text-muted-foreground">No ticket was added after the start.</p>
          )}
        </>
      )}
    </Panel>
  );
}

function StagesPanel({ data }: { data: Telemetry }) {
  const stages = data.stages;
  const lane = data.scope === "lane";
  const sampled = stages.filter((s) => s.count > 0 && s.p50_seconds !== null);
  // The scale reaches the longest thing drawn: a p90 only where it is drawn.
  const longest = Math.max(0, ...sampled.map((s) => (hasSpread(s) ? s.p90_seconds! : s.p50_seconds!)));
  const unit = durationUnit(longest);
  const ticks = niceTicks(longest / unit.seconds);
  const max = ticks[ticks.length - 1] * unit.seconds;
  const pct = (seconds: number) => `${Math.min(100, (seconds / max) * 100)}%`;
  const few = sampled.some((s) => !hasSpread(s));
  return (
    <Panel
      title="Stage durations"
      note={
        <>
          How long {lane ? "the lane's tickets" : "tickets"} took between two milestones
          {lane ? "" : ", for the intervals that ended in the range shown"}. A ticket gives a stage one sample at
          most, from the first event of each kind; a ticket missing either end gives none. The median (p50) is the
          middle sample and p90 the time nine in ten were under. Lead time runs from the claim to the merge, not
          to the deploy, so it spans the stages before the merge and is not their sum.
        </>
      }
    >
      {sampled.length === 0 ? (
        <Empty>
          No stage has a sample yet. A stage gets one when a ticket has passed both of its milestones: for build,
          a claim and then a pull request; for lead time, a claim and then a merge. Agents report milestones as
          events on their tickets.
        </Empty>
      ) : (
        <>
          <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
            <Key className="bg-chart-1">Median (p50)</Key>
            <li className="flex items-center gap-1.5">
              <span aria-hidden className="flex items-center">
                <span className="h-0.5 w-3 bg-foreground/70" />
                <span className="h-2.5 w-0.5 bg-foreground/70" />
              </span>
              to the 90th percentile (p90)
            </li>
            {few && (
              <Key className="border border-dashed border-chart-1 bg-chart-1/15">
                Fewer than {FEW_SAMPLES} samples: median only
              </Key>
            )}
          </ul>
          <div className={barGrid}>
            {stages.map((s) => {
              const info = stageInfo[s.stage];
              const has = s.count > 0 && s.p50_seconds !== null;
              const spread = hasSpread(s);
              return (
                <div
                  key={s.stage}
                  data-stage={s.stage}
                  className={cn("contents", s.stage === "lead_time" && "[&>*]:mt-2 [&>*]:border-t [&>*]:pt-2")}
                >
                  <div className="col-span-2 min-w-0 sm:col-span-1">
                    <p className="text-sm">{stageName(s.stage)}</p>
                    {info && <p className="text-xs text-muted-foreground">{info.span}</p>}
                  </div>
                  <div className="relative h-6" title={has ? `${stageName(s.stage)}: median ${formatDuration(s.p50_seconds!)}` : undefined}>
                    {has && (
                      <span
                        data-part="p50"
                        className={cn(
                          "absolute top-1.5 left-0 h-3 min-w-0.5 rounded-r",
                          spread ? "bg-chart-1" : "border border-l-0 border-dashed border-chart-1 bg-chart-1/15",
                        )}
                        style={{ width: pct(s.p50_seconds!) }}
                      />
                    )}
                    {spread && (
                      <>
                        <span
                          data-part="p90"
                          className="absolute top-[11px] h-0.5 bg-foreground/70"
                          style={{ left: pct(s.p50_seconds!), right: `calc(100% - ${pct(s.p90_seconds!)})` }}
                        />
                        <span
                          className="absolute top-1.5 h-3 w-0.5 -translate-x-full bg-foreground/70"
                          style={{ left: pct(s.p90_seconds!) }}
                        />
                      </>
                    )}
                  </div>
                  <p className="text-xs text-muted-foreground tabular-nums">
                    {!has ? (
                      "no sample yet"
                    ) : (
                      <>
                        <span className="text-sm font-medium text-foreground">{formatDuration(s.p50_seconds!)}</span>
                        {spread ? (
                          <>
                            {" "}
                            · p90 {formatDuration(s.p90_seconds!)} · {count(s.count, "ticket")}
                          </>
                        ) : (
                          <> · {count(s.count, "ticket")}, too few for a spread</>
                        )}
                      </>
                    )}
                  </p>
                </div>
              );
            })}
            <div className="sm:col-start-2">
              <BarAxis ticks={ticks.map((t) => t * unit.seconds)} max={max} unit={`Time in ${unit.name}`} format={(t) => String(Number((t / unit.seconds).toPrecision(6)))} />
            </div>
          </div>
          <DataTable
            caption="Stage durations: median, 90th percentile and the number of tickets sampled"
            head={["Stage", "Median (p50)", "p90", "Tickets sampled"]}
            rows={stages.map((s) => [
              `${stageName(s.stage)} (${stageInfo[s.stage]?.span ?? s.stage})`,
              s.p50_seconds === null ? "none" : formatDuration(s.p50_seconds),
              s.p90_seconds === null
                ? "none"
                : `${formatDuration(s.p90_seconds)}${hasSpread(s) ? "" : ` (from ${count(s.count, "sample")})`}`,
              s.count,
            ])}
          />
        </>
      )}
    </Panel>
  );
}

function ReworkPanel({ data }: { data: Telemetry }) {
  const r = data.rework;
  const nothing =
    r.fix_rounds.total + r.ci.runs + r.queue_drops.total + r.flaky_tests.total + r.reviews.total === 0;
  return (
    <Panel
      title="Rework"
      note={
        <>
          Counted from the milestone events agents report on tickets, and from nothing else: a figure is 0 until
          its events are reported. The CI fail rate is failed runs over all runs reported, one event for each
          attempt.
        </>
      }
    >
      {nothing ? (
        <Empty>
          No rework has been reported. Fix rounds, CI runs, drops from the merge queue, flaky tests and reviews
          appear here as agents report them on their tickets.
        </Empty>
      ) : (
        <div className="grid gap-x-8 gap-y-5 md:grid-cols-2 xl:grid-cols-3">
          <dl>
            <Stat
              label="Fix rounds"
              value={r.fix_rounds.total}
              detail={
                r.fix_rounds.total > 0
                  ? `on ${count(r.fix_rounds.tickets, "ticket")}, at most ${r.fix_rounds.max_per_ticket} on one`
                  : "none reported"
              }
            />
          </dl>
          <dl>
            <Stat
              label="CI fail rate"
              value={r.ci.fail_rate === null ? "no runs" : formatShare(r.ci.fail_rate)}
              detail={
                r.ci.runs > 0 ? (
                  <>
                    <span
                      role="img"
                      aria-label={`${r.ci.passed} passed, ${r.ci.failed} failed`}
                      className="my-1 flex h-2 w-full max-w-64 gap-0.5 overflow-hidden rounded-full"
                    >
                      <span className="h-full bg-status-success" style={{ flexGrow: r.ci.passed, flexBasis: 0 }} />
                      <span className="h-full bg-status-error" style={{ flexGrow: r.ci.failed, flexBasis: 0 }} />
                    </span>
                    <span className="flex flex-wrap items-center gap-x-3">
                      <span className="inline-flex items-center gap-1">
                        <CircleCheck aria-hidden className="h-3 w-3 text-status-success" />
                        {r.ci.passed} passed
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <AlertTriangle aria-hidden className="h-3 w-3 text-status-error" />
                        {r.ci.failed} failed
                      </span>
                      <span>of {count(r.ci.runs, "run")}</span>
                    </span>
                  </>
                ) : (
                  "No CI run has been reported yet."
                )
              }
            />
          </dl>
          <dl>
            <Stat
              label="Dropped from the merge queue"
              value={r.queue_drops.total}
              detail={r.queue_drops.by_reason.map((d) => `${d.count} ${words(d.reason)}`).join(" · ")}
            />
          </dl>
          <dl>
            <Stat
              label="Reviews"
              value={r.reviews.total}
              detail={
                r.reviews.total > 0 ? (
                  <>
                    {r.reviews.approved} approved · {r.reviews.changes_requested} changes requested ·{" "}
                    {r.reviews.rejected} rejected
                    <br />
                    Findings: {r.reviews.fix_now} to fix now · {r.reviews.follow_up} for a follow-up ·{" "}
                    {r.reviews.dropped} dropped
                  </>
                ) : (
                  "none reported"
                )
              }
            />
          </dl>
          <div className="md:col-span-2">
            <dl>
            <Stat
              label="Flaky test reports"
              value={r.flaky_tests.total}
              detail={
                r.flaky_tests.total > 0
                  ? `${count(r.flaky_tests.distinct_tests, "different test")}; the most reported are listed`
                  : "none reported"
              }
            />
            </dl>
            {r.flaky_tests.tests.length > 0 && (
                <ol aria-label="Flaky tests, the most reported first" className="mt-1 space-y-0.5 text-xs">
                  {r.flaky_tests.tests.map((t) => (
                    <li key={t.test} className="flex gap-2">
                      <span className="w-8 shrink-0 text-right tabular-nums">{t.count}×</span>
                      <code className="min-w-0 break-all">{t.test}</code>
                    </li>
                  ))}
                </ol>
            )}
          </div>
        </div>
      )}
    </Panel>
  );
}

type CostUnit = "dollars" | "tokens";

function CostBars({
  title,
  rows,
  blank,
  unit,
  max,
  ticks,
}: {
  title: string;
  rows: CostBreakdown[];
  // What a row without a label is: the runs with no wave, say.
  blank: string;
  unit: CostUnit;
  max: number;
  ticks: number[];
}) {
  const amount = (r: CostBreakdown) =>
    unit === "dollars"
      ? { all: r.dollars, measured: r.measured_dollars ?? r.dollars, estimated: r.estimated_dollars ?? 0 }
      : { all: r.tokens ?? 0, measured: r.measured_tokens ?? r.tokens ?? 0, estimated: r.estimated_tokens ?? 0 };
  const text = (n: number) => (unit === "dollars" ? formatDollars(n) : formatTokens(n));
  return (
    <div data-cost-group={title} className="space-y-1.5">
      <h4 className="text-sm font-medium">{title}</h4>
      <div className={barGrid}>
        {rows.map((r) => {
          const a = amount(r);
          const name = r.label || blank;
          return (
            <div key={r.label} className="contents">
              <p className={cn("col-span-2 min-w-0 truncate text-sm sm:col-span-1", !r.label && "text-muted-foreground")} title={name}>
                {name}
              </p>
              <div
                className="flex h-6 items-center gap-0.5"
                title={`${name}: ${text(a.measured)} measured, ${text(a.estimated)} estimated, ${count(r.count, "run")}`}
              >
                {a.measured > 0 && (
                  <span
                    data-part="measured"
                    className="h-3 min-w-0.5 bg-chart-1 last:rounded-r"
                    style={{ width: `${(a.measured / max) * 100}%` }}
                  />
                )}
                {a.estimated > 0 && (
                  <span
                    data-part="estimated"
                    className="h-3 min-w-0.5 rounded-r"
                    style={{ ...hatched, width: `${(a.estimated / max) * 100}%` }}
                  />
                )}
              </div>
              <p className="text-xs text-muted-foreground tabular-nums">
                {unit === "dollars" && r.dollars <= 0 && (r.tokens ?? 0) > 0 ? (
                  "no dollars reported"
                ) : (
                  <span className="text-sm font-medium text-foreground">{text(a.all)}</span>
                )}{" "}
                · {count(r.count, "run")}
              </p>
            </div>
          );
        })}
        <div className="sm:col-start-2">
          <BarAxis
            ticks={ticks}
            max={max}
            unit={unit === "dollars" ? "US dollars" : "Tokens, in plus out"}
            format={(t) => (unit === "dollars" ? `$${t}` : compactTokens(t))}
          />
        </div>
      </div>
    </div>
  );
}

function CostPanel({ data }: { data: Telemetry }) {
  const c = data.cost;
  const lane = data.scope === "lane";
  const total = c.total;
  const tokens = total.tokens ?? 0;
  const [chosen, setChosen] = useState<CostUnit | null>(null);
  // Agents that report tokens only have no dollars to draw.
  const unit = chosen ?? (total.dollars <= 0 && tokens > 0 ? "tokens" : "dollars");
  const groups = [
    ...(lane ? [] : [{ title: "By lane", rows: c.by_lane, blank: "no lane" }]),
    { title: "By wave", rows: c.by_wave, blank: "no wave" },
    { title: "By role", rows: c.by_role, blank: "no role" },
    { title: "By model", rows: c.by_model, blank: "no model" },
  ];
  const of = (r: CostBreakdown) => (unit === "dollars" ? r.dollars : (r.tokens ?? 0));
  const ticks = niceTicks(Math.max(0, ...groups.flatMap((g) => g.rows.map(of))));
  const max = ticks[ticks.length - 1];
  const per = c.per_done_ticket;
  const money = (n?: number) => formatDollars(n ?? 0);
  const tok = (n?: number) => compactTokens(n ?? 0);
  return (
    <Panel
      title="Cost"
      note={
        <>
          The cost of agent runs only, running ones included with their figures so far
          {lane ? "" : "; for the project, the runs that started in the range shown"}. Cost reported on a ticket
          without a run is not here; the Analytics tab has it. Measured figures were read from the agent's
          usage; estimated figures are the agent's own estimate, and are not exact. Cost per done ticket divides
          the whole cost by the tickets done, whichever tickets the runs worked on.
        </>
      }
    >
      {total.count === 0 ? (
        <Empty>
          No agent run has been recorded{lane ? " in this lane" : " in the range shown"}. Once agents record
          their runs, this shows what they cost by wave, role and model, with measured and estimated cost told
          apart.
        </Empty>
      ) : (
        <>
          <Stats className="sm:grid-cols-3">
            <Stat
              label="Total"
              value={formatCost(total.dollars, tokens)}
              detail={`${formatCost(total.measured_dollars ?? 0, total.measured_tokens ?? 0, ", ")} measured · ${formatCost(total.estimated_dollars ?? 0, total.estimated_tokens ?? 0, ", ")} estimated`}
            />
            <Stat label="Agent runs" value={total.count} />
            <Stat
              label="Per done ticket"
              value={per.dollars === null ? "none done" : formatCost(per.dollars, per.tokens ?? 0)}
              detail={
                per.dollars === null
                  ? "No ticket is done yet, so there is nothing to divide by."
                  : `over ${count(per.done_tickets, "done ticket")}`
              }
            />
          </Stats>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
              <Key className="bg-chart-1">Measured</Key>
              <Key style={hatched}>Estimated</Key>
            </ul>
            <div role="group" aria-label="Draw the bars in" className="flex gap-1">
              {(["dollars", "tokens"] as const).map((u) => (
                <Button
                  key={u}
                  size="sm"
                  variant={unit === u ? "secondary" : "ghost"}
                  aria-pressed={unit === u}
                  onClick={() => setChosen(u)}
                  className="h-7 px-2 text-xs"
                >
                  {u === "dollars" ? "Dollars" : "Tokens"}
                </Button>
              ))}
            </div>
          </div>
          {max > 0 && ticks.length > 1 && groups.some((g) => g.rows.some((r) => of(r) > 0)) ? (
            <div className="grid gap-6">
              {groups.map((g) => (
                <CostBars key={g.title} {...g} unit={unit} max={max} ticks={ticks} />
              ))}
            </div>
          ) : (
            <Empty>
              No run has reported {unit === "dollars" ? "a dollar amount" : "tokens"}. Switch to{" "}
              {unit === "dollars" ? "tokens" : "dollars"} to see what was reported.
            </Empty>
          )}
          <DataTable
            caption="Cost of agent runs by wave, role and model, measured and estimated"
            head={[
              "Group",
              "Runs",
              "Dollars",
              "Measured",
              "Estimated",
              "Tokens",
              "Measured tokens",
              "Estimated tokens",
            ]}
            rows={[{ title: "Total", rows: [total], blank: "" }, ...groups].flatMap((g) =>
              g.rows.map((r) => [
                g.title === "Total" ? "Total" : `${g.title.replace("By ", "")}: ${r.label || g.blank}`,
                r.count,
                money(r.dollars),
                money(r.measured_dollars),
                money(r.estimated_dollars),
                tok(r.tokens),
                tok(r.measured_tokens),
                tok(r.estimated_tokens),
              ]),
            )}
          />
        </>
      )}
    </Panel>
  );
}

function ConcurrencyPanel({ data }: { data: Telemetry }) {
  const c = data.concurrency;
  const lane = data.scope === "lane";
  return (
    <Panel
      title="Agents at once"
      note={
        <>
          Each step is the most agent runs that were running at once during it, so a run shorter than a step still
          shows. The cap is {lane ? "the lane's cap" : "the sum of the caps of the lanes in progress"} as it is
          now: its history is not kept, so the line is today's cap drawn across the whole chart. A run started
          with its lane already at the cap is allowed, and counted.
        </>
      }
    >
      {c.peak === 0 && c.running === 0 ? (
        <Empty>
          No agent run has been recorded{lane ? " in this lane" : " in the range shown"}. Once a coordinator
          starts runs, this shows how many ran at once against the cap of {c.cap}.
        </Empty>
      ) : (
        <>
          <Stats>
            <Stat label="Running now" value={`${c.running} of ${c.cap}`} detail="against the cap" />
            <Stat label="Most at once" value={c.peak} detail={c.peak > c.cap ? "above the cap" : "within the cap"} />
            <Stat
              label="Started over the cap"
              value={c.cap_exceeded}
              detail={c.cap_exceeded > 0 ? "runs started with the lane at its cap" : "no run was"}
            />
          </Stats>
          <TimeChart
            label={`Agent runs running at once: at most ${c.peak}, against a cap of ${c.cap}`}
            unit="Agent runs"
            times={c.series.map((p) => Date.parse(p.at))}
            from={Date.parse(data.window.from)}
            to={Date.parse(data.window.to)}
            series={[
              {
                key: "running",
                name: "Running at once",
                color: "var(--chart-1)",
                area: true,
                values: c.series.map((p) => p.running),
              },
            ]}
            reference={{ value: c.cap, label: `Cap ${c.cap}` }}
            step={data.window.bucket_seconds * 1000}
          />
          <DataTable
            caption={`The most agent runs running at once in each step, against a cap of ${c.cap}`}
            head={["From", "Most running at once", "Cap"]}
            rows={c.series.map((p) => [formatMoment(p.at), p.running, c.cap])}
          />
        </>
      )}
    </Panel>
  );
}

function HealthPanel({ data, slug }: { data: Telemetry; slug: string }) {
  const h = data.health;
  const lane = data.scope === "lane";
  const own = lane ? h.lanes[0] : undefined;
  const lanePath = (id: string) => `/projects/${slug}/lanes/${id}`;
  return (
    <Panel
      title="Health"
      note={
        <>
          A lane in progress is stale when its coordinator has not been heard from for longer than the project
          allows. A run is overdue when it has been running for longer than the project allows its role. Both
          are worked out each time this is read.
        </>
      }
    >
      <Stats className="sm:grid-cols-3 lg:grid-cols-5">
        {lane ? (
          <Stat
            label="Coordinator"
            value={
              own?.stale ? (
                <StaleFlag stale />
              ) : own?.status === "active" ? (
                "heard from"
              ) : (
                <span className="text-muted-foreground">
                  {own?.status === "planned" ? "not started" : own?.status === "at_gate" ? "at the gate" : "finished"}
                </span>
              )
            }
            detail={
              own?.heartbeat_age_seconds != null
                ? `last heartbeat ${formatDuration(own.heartbeat_age_seconds)} ago`
                : "no heartbeat yet"
            }
          />
        ) : (
          <Stat label="Stale lanes" value={h.stale_lanes} detail={`of ${count(h.lanes.length, "lane")} shown`} />
        )}
        <Stat
          label="Running runs"
          value={own ? `${h.running_runs} of ${own.agent_cap}` : h.running_runs}
          detail={own ? "against the cap" : undefined}
        />
        <Stat label="Overdue runs" value={h.overdue_runs} detail={h.overdue_runs > 0 ? "listed below" : "none"} />
        <Stat label="Gates awaiting the owner" value={h.gates_awaiting_owner} />
        <Stat label="Open decisions" value={h.open_decisions} />
      </Stats>

      {!lane &&
        (h.lanes.length === 0 ? (
          <Empty>
            No lane is planned or in progress, and none closed in the range shown. Each lane appears here with
            its coordinator's last heartbeat and its runs.
          </Empty>
        ) : (
          <div ref={keyboardScroll} role="group" aria-label="Lanes" className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <caption className="sr-only">Lanes that are open or closed in the range shown</caption>
              <thead className="text-xs text-muted-foreground">
                <tr className="border-b">
                  <th scope="col" className="py-1.5 pr-3 font-medium">Lane</th>
                  <th scope="col" className="px-3 py-1.5 font-medium">Status</th>
                  <th scope="col" className="px-3 py-1.5 font-medium">Heartbeat</th>
                  <th scope="col" className="px-3 py-1.5 text-right font-medium">Running</th>
                  <th scope="col" className="px-3 py-1.5 text-right font-medium">Overdue</th>
                  <th scope="col" className="py-1.5 pl-3 text-right font-medium">Done</th>
                </tr>
              </thead>
              <tbody>
                {h.lanes.map((l) => (
                  <tr key={l.lane_id} className="border-b last:border-0">
                    <th scope="row" className="py-1.5 pr-3 font-normal">
                      <Link to={`${lanePath(l.display_id)}?tab=telemetry`} className="text-primary hover:underline">
                        <span className="mr-1 font-mono text-xs">{l.display_id}</span> {l.name}
                      </Link>
                    </th>
                    <td className="px-3 py-1.5">
                      <span className="flex flex-wrap items-center gap-1">
                        <LaneStatusBadge status={l.status} />
                        <StaleFlag stale={l.stale} />
                      </span>
                    </td>
                    <td className="px-3 py-1.5">
                      {l.heartbeat_age_seconds != null ? (
                        `${formatDuration(l.heartbeat_age_seconds)} ago`
                      ) : (
                        <span className="text-muted-foreground">never</span>
                      )}
                    </td>
                    <td className="px-3 py-1.5 text-right">
                      {l.running_runs} of {l.agent_cap}
                    </td>
                    <td className="px-3 py-1.5 text-right">{l.overdue_runs}</td>
                    <td className="py-1.5 pl-3 text-right">
                      {l.done} of {l.tickets - l.cancelled}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))}

      {h.overdue.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          No run is overdue. A run that goes on longer than the project allows its role is listed here, with
          its ticket.
        </p>
      ) : (
        <div ref={keyboardScroll} role="group" aria-label="Overdue runs" className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <caption className="pb-1 text-left text-sm font-medium">Overdue runs, the longest running first</caption>
            <thead className="text-xs text-muted-foreground">
              <tr className="border-b">
                <th scope="col" className="py-1.5 pr-3 font-medium">Ticket</th>
                {!lane && <th scope="col" className="px-3 py-1.5 font-medium">Lane</th>}
                <th scope="col" className="px-3 py-1.5 font-medium">Role</th>
                <th scope="col" className="px-3 py-1.5 font-medium">Agent</th>
                <th scope="col" className="px-3 py-1.5 font-medium">Model</th>
                <th scope="col" className="px-3 py-1.5 font-medium">Running for</th>
                <th scope="col" className="py-1.5 pl-3 font-medium">Allowed</th>
              </tr>
            </thead>
            <tbody>
              {h.overdue.map((run) => (
                <tr key={run.id} className="border-b last:border-0">
                  <th scope="row" className="py-1.5 pr-3 font-normal">
                    {run.ticket_display_id ? (
                      <Link
                        to={ticketPath(slug, run.ticket_display_id)}
                        className="font-mono text-xs text-primary hover:underline"
                      >
                        {run.ticket_display_id}
                      </Link>
                    ) : (
                      <span className="text-muted-foreground">no ticket</span>
                    )}
                  </th>
                  {!lane && (
                    <td className="px-3 py-1.5">
                      {run.lane_display_id ? (
                        <Link
                          to={`${lanePath(run.lane_display_id)}?tab=runs`}
                          className="font-mono text-xs text-primary hover:underline"
                        >
                          {run.lane_display_id}
                        </Link>
                      ) : (
                        <span className="text-muted-foreground">none</span>
                      )}
                    </td>
                  )}
                  <td className="px-3 py-1.5">{words(run.role)}</td>
                  <td className="px-3 py-1.5">{run.label || <span className="text-muted-foreground">none</span>}</td>
                  <td className="px-3 py-1.5">{run.model || <span className="text-muted-foreground">none</span>}</td>
                  <td className="px-3 py-1.5">
                    <span className="mr-2" title={`Started ${exact(run.started_at)}`}>
                      {formatDuration(run.running_seconds)}
                    </span>
                    <OverdueFlag overdue afterSeconds={run.overdue_after_seconds} />
                  </td>
                  <td className="py-1.5 pl-3">{formatDuration(run.overdue_after_seconds)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {lane && own && (
            <p className="mt-2 text-xs">
              <Link to={`${lanePath(own.display_id)}?tab=runs`} className="text-primary hover:underline">
                See every run of the lane
              </Link>
            </p>
          )}
        </div>
      )}
    </Panel>
  );
}

// TelemetryView is the telemetry of one lane or of the project: where the
// work stands, how the plan changed, how long each stage took, how much was
// redone, what the agents cost and how many ran at once.
export default function TelemetryView({ slug, data }: { slug: string; data: Telemetry }) {
  return (
    <div className="space-y-4">
      <WindowLine data={data} />
      <HealthPanel data={data} slug={slug} />
      <ProgressPanel data={data} />
      <PlanPanel data={data} slug={slug} />
      <StagesPanel data={data} />
      <ReworkPanel data={data} />
      <CostPanel data={data} />
      <ConcurrencyPanel data={data} />
    </div>
  );
}
