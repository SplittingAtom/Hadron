import { useEffect, useId, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import { format } from "date-fns";
import { formatMoment, niceTicks, timeTicks, timeZoneName } from "@/lib/telemetry";

// One line of a chart of counts over time. Its colour is a theme token; the
// dash and the fill tell the lines apart without it.
export interface TimeSeries {
  key: string;
  name: string;
  color: string;
  // null where the line has no value.
  values: (number | null)[];
  // How the values are drawn: as steps, which is the default, as points joined
  // by straight lines, or as points alone. A mark's form tells points apart.
  shape?: "line" | "points";
  mark?: "disc" | "ring" | "diamond" | "cross";
  // Where a line starts anew: the indexes that are not joined to the one before.
  breaks?: number[];
  dash?: string;
  // A light wash under the line.
  area?: boolean;
}

// A level drawn across the plot, such as a cap: dashed, with its name and
// its number at the end.
export interface ReferenceLine {
  value: number;
  label: string;
}

// A moment that something was changed, drawn from top to bottom, or an attempt
// without a value, drawn on the axis.
export interface ChartMark {
  at: number;
  kind: "change" | "failed";
}

const HEIGHT = 232;
const MARGIN = { top: 26, right: 16, bottom: 40, left: 36 };
const markNames: Record<ChartMark["kind"], string> = { change: "Something was changed", failed: "Could not be measured" };
const FALLBACK_WIDTH = 640;

// The width the chart has to draw in. Where the browser cannot say (a test
// without layout), a fixed width.
function useWidth() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(FALLBACK_WIDTH);
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver((entries) => {
      const next = Math.floor(entries[0].contentRect.width);
      if (next > 0) setWidth(next);
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  return [ref, width] as const;
}

// One point, in a form that is told from the others without its colour.
function Point({ series, x, y }: { series: TimeSeries; x: number; y: number }) {
  const r = 3.5;
  if (series.mark === "cross") {
    const d = `M${x - r},${y - r}L${x + r},${y + r}M${x - r},${y + r}L${x + r},${y - r}`;
    return <path d={d} stroke={series.color} strokeWidth="2" strokeLinecap="round" />;
  }
  const hollow = { stroke: series.color, strokeWidth: 1.75, className: "fill-card" };
  if (series.mark === "diamond") {
    return <path d={`M${x},${y - r - 1}l${r + 1},${r + 1}l${-r - 1},${r + 1}l${-r - 1},${-r - 1}Z`} {...hollow} />;
  }
  return series.mark === "ring" ? <circle cx={x} cy={y} r={r} {...hollow} /> : <circle cx={x} cy={y} r="3" fill={series.color} />;
}

function MarkKey({ kind }: { kind: ChartMark["kind"] }) {
  return (
    <svg aria-hidden width="18" height="10" className="shrink-0 text-muted-foreground">
      {kind === "change" ? (
        <line x1="9" x2="9" y1="0" y2="10" stroke="currentColor" strokeWidth="1.5" strokeDasharray="2 2" />
      ) : (
        <path d="M5,9L9,1L13,9Z" className="fill-status-error" />
      )}
    </svg>
  );
}

function LineKey({ series }: { series: TimeSeries }) {
  if (series.shape) {
    return (
      <svg aria-hidden width="18" height="10" className="shrink-0">
        {series.shape === "line" && <line x1="0" x2="18" y1="5" y2="5" stroke={series.color} strokeWidth="2" />}
        <Point series={series} x={9} y={5} />
      </svg>
    );
  }
  return (
    <svg aria-hidden width="18" height="10" className="shrink-0">
      {series.area && <rect x="0" y="5" width="18" height="5" fill={series.color} opacity="0.15" />}
      <line
        x1="1"
        x2="17"
        y1="5"
        y2="5"
        stroke={series.color}
        strokeWidth="2"
        strokeDasharray={series.dash}
        strokeLinecap="round"
      />
    </svg>
  );
}

// TimeChart draws counts over time as steps: a count holds until the next
// point, where it changes. The vertical axis starts at 0 and counts whole
// things; the horizontal axis is the viewer's own time. Pointing at the plot,
// or focusing it and pressing the arrow keys, reads every line at one
// moment; the same figures are in the table the caller puts beside it. With
// `format` the axis is of measured numbers, and a point is an instant.
export function TimeChart({
  label,
  unit,
  times,
  series,
  from,
  to,
  reference,
  step,
  marks = [],
  notes,
  format: write,
}: {
  // What the chart shows, for a reader who cannot see it.
  label: string;
  // What the vertical axis counts: "Tickets".
  unit: string;
  // The moment of each point, in milliseconds.
  times: number[];
  series: TimeSeries[];
  from: number;
  to: number;
  reference?: ReferenceLine;
  // When a point stands for a stretch of time and not for an instant, the
  // length of that stretch in milliseconds: the readout then names both ends.
  step?: number;
  marks?: ChartMark[];
  // What the readout says of each point besides its values.
  notes?: string[][];
  // How a measured number is written, short on the axis. Without it the chart
  // counts whole things.
  format?: (value: number, short?: boolean) => string;
}) {
  const [wrap, width] = useWidth();
  const [at, setAt] = useState<number | null>(null);
  const readoutId = useId();

  const start = Math.min(from, times[0] ?? from);
  const end = Math.max(to, start + 60_000);
  const top = Math.max(
    reference?.value ?? 0,
    ...series.flatMap((s) => s.values.map((v) => v ?? 0)),
    write ? Number.MIN_VALUE : 1,
  );
  const yTicks = niceTicks(top, 4, !write);
  const number = (v: number, short?: boolean) => (write ? write(v, short) : String(v));
  const marginLeft = Math.max(MARGIN.left, 14 + 7 * Math.max(...yTicks.map((t) => number(t, true).length)));
  const plotW = Math.max(width - marginLeft - MARGIN.right, 80);
  const plotH = HEIGHT - MARGIN.top - MARGIN.bottom;
  const yMax = yTicks[yTicks.length - 1];
  const x = (t: number) => marginLeft + ((t - start) / (end - start)) * plotW;
  const y = (v: number) => MARGIN.top + plotH - (v / yMax) * plotH;
  const xTicks = timeTicks(start, end, Math.max(2, Math.floor(plotW / 90)));

  // A stepped line: level until the next point, then straight up or down.
  const steps = (values: TimeSeries["values"]) => {
    const first = values.findIndex((v) => v !== null);
    return (
      values.map((v, i) => (v === null ? "" : i === first ? `M${x(times[i])},${y(v)}` : `H${x(times[i])}V${y(v)}`)).join("") +
      `H${x(end)}`
    );
  };
  // Straight from value to value, over those that are missing.
  const joined = (s: TimeSeries) => {
    let pen = false;
    return s.values
      .map((v, i) => {
        if (s.breaks?.includes(i)) pen = false;
        if (v === null) return "";
        const d = `${pen ? "L" : "M"}${x(times[i])},${y(v)}`;
        pen = true;
        return d;
      })
      .join("");
  };
  const line = (s: TimeSeries) => (s.shape ? joined(s) : steps(s.values));
  const drawn = (s: TimeSeries) => s.values.some((v) => v !== null);
  const last = (s: TimeSeries) => s.values.filter((v) => v !== null).at(-1);

  function nearest(clientX: number, target: Element) {
    const box = target.getBoundingClientRect();
    const t = start + ((clientX - box.left - marginLeft) / plotW) * (end - start);
    // The point in effect at that moment: the last one at or before it.
    let found = 0;
    if (write) {
      for (let i = 0; i < times.length; i++) if (Math.abs(times[i] - t) <= Math.abs(times[found] - t)) found = i;
      return found;
    }
    for (let i = 0; i < times.length; i++) if (times[i] <= t) found = i;
    return found;
  }
  const onMove = (e: PointerEvent<SVGSVGElement>) => setAt(nearest(e.clientX, e.currentTarget));
  function onKey(e: KeyboardEvent<HTMLDivElement>) {
    const last = times.length - 1;
    const moves: Record<string, number> = {
      ArrowLeft: (at ?? last) - 1,
      ArrowRight: (at ?? -1) + 1,
      Home: 0,
      End: last,
    };
    if (!(e.key in moves)) return;
    e.preventDefault();
    setAt(Math.min(last, Math.max(0, moves[e.key])));
  }

  const shown = at !== null && at < times.length ? at : null;
  const left = shown !== null ? x(times[shown]) : 0;

  return (
    <div className="space-y-2">
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {series.map((s) => (
          <li key={s.key} className="flex items-center gap-1.5">
            <LineKey series={s} />
            <span>{s.name}</span>
            <span className="font-medium text-foreground tabular-nums">{s.shape === "points" ? "" : number(last(s) ?? 0)}</span>
          </li>
        ))}
        {reference && (
          <li className="flex items-center gap-1.5">
            <svg aria-hidden width="18" height="10" className="shrink-0 text-muted-foreground">
              <line x1="0" x2="18" y1="5" y2="5" stroke="currentColor" strokeWidth="1.5" strokeDasharray="6 4" />
            </svg>
            <span>{reference.label}</span>
          </li>
        )}
        {[...new Set(marks.map((m) => m.kind))].map((kind) => (
          <li key={kind} className="flex items-center gap-1.5">
            <MarkKey kind={kind} />
            <span>{markNames[kind]}</span>
          </li>
        ))}
      </ul>
      <div
        ref={wrap}
        role="group"
        tabIndex={0}
        aria-label={`${label}. Press the left and right arrow keys to read it point by point.`}
        aria-describedby={shown !== null ? readoutId : undefined}
        onKeyDown={onKey}
        onFocus={() => setAt((current) => current ?? times.length - 1)}
        onBlur={() => setAt(null)}
        className="relative rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <svg
          role="img"
          aria-label={label}
          width={width}
          height={HEIGHT}
          className="block max-w-full touch-pan-y select-none"
          onPointerMove={onMove}
          onPointerDown={onMove}
          onPointerLeave={() => setAt(null)}
        >
          {yTicks.map((t) => (
            <g key={t}>
              <line
                x1={marginLeft}
                x2={marginLeft + plotW}
                y1={y(t)}
                y2={y(t)}
                className={t === 0 ? "stroke-muted-foreground/60" : "stroke-muted-foreground/15"}
                strokeWidth="1"
              />
              <text
                x={marginLeft - 8}
                y={y(t)}
                dy="0.32em"
                textAnchor="end"
                className="fill-muted-foreground text-[11px] tabular-nums"
              >
                {number(t, true)}
              </text>
            </g>
          ))}
          <text x={0} y={10} className="fill-muted-foreground text-[11px]">
            {unit}
          </text>
          {xTicks.map((t) => (
            <g key={t.at}>
              <line
                x1={x(t.at)}
                x2={x(t.at)}
                y1={MARGIN.top + plotH}
                y2={MARGIN.top + plotH + 4}
                className="stroke-muted-foreground/60"
                strokeWidth="1"
              />
              <text
                x={x(t.at)}
                y={MARGIN.top + plotH + 16}
                textAnchor="middle"
                className="fill-muted-foreground text-[11px] tabular-nums"
              >
                {t.label}
              </text>
              {t.day && (
                <text
                  x={x(t.at)}
                  y={MARGIN.top + plotH + 30}
                  textAnchor="middle"
                  className="fill-muted-foreground text-[11px] tabular-nums"
                >
                  {t.day}
                </text>
              )}
            </g>
          ))}
          {series.map(
            (s) =>
              s.area &&
              s.values.length > 0 && (
                <path
                  key={`${s.key}-area`}
                  d={`${line(s)}V${y(0)}H${x(times[0])}Z`}
                  fill={s.color}
                  opacity="0.1"
                />
              ),
          )}
          {marks.map((m, i) =>
            m.kind === "change" ? (
              <line
                key={i}
                data-mark="change"
                x1={x(m.at)}
                x2={x(m.at)}
                y1={MARGIN.top}
                y2={MARGIN.top + plotH}
                className="stroke-muted-foreground"
                strokeWidth="1"
                strokeDasharray="2 3"
              />
            ) : (
              <path key={i} data-mark="failed" d={`M${x(m.at) - 4},${y(0)}l4,-8l4,8Z`} className="fill-status-error" />
            ),
          )}
          {reference && (
            <g>
              <line
                x1={marginLeft}
                x2={marginLeft + plotW}
                y1={y(reference.value)}
                y2={y(reference.value)}
                className="stroke-muted-foreground"
                strokeWidth="1.5"
                strokeDasharray="6 4"
              />
              <text
                x={marginLeft + plotW}
                y={y(reference.value) - 5}
                textAnchor="end"
                className="fill-muted-foreground stroke-card text-[11px] tabular-nums"
                strokeWidth="3"
                paintOrder="stroke"
              >
                {reference.label}
              </text>
            </g>
          )}
          {series.map(
            (s) =>
              drawn(s) &&
              s.shape !== "points" && (
                <path
                  key={s.key}
                  data-series={s.key}
                  d={line(s)}
                  fill="none"
                  stroke={s.color}
                  strokeWidth="2"
                  strokeDasharray={s.dash}
                  strokeLinejoin="round"
                  strokeLinecap="round"
                />
              ),
          )}
          {series.map(
            (s) =>
              s.shape && (
                <g key={`${s.key}-points`} data-points={s.key}>
                  {s.values.map((v, i) => v !== null && <Point key={i} series={s} x={x(times[i])} y={y(v)} />)}
                </g>
              ),
          )}
          {shown !== null && (
            <g>
              <line
                x1={left}
                x2={left}
                y1={MARGIN.top}
                y2={MARGIN.top + plotH}
                className="stroke-muted-foreground/60"
                strokeWidth="1"
              />
              {series.map((s) => {
                const v = s.values[shown];
                if (v === null) return null;
                return (
                  <circle key={s.key} cx={left} cy={y(v)} r="4" fill={s.color} className="stroke-card" strokeWidth="2" />
                );
              })}
            </g>
          )}
        </svg>
        {shown !== null && (
          <div
            id={readoutId}
            role="status"
            className="pointer-events-none absolute top-0 z-10 max-w-[min(18rem,70%)] min-w-36 rounded-md border bg-popover px-2.5 py-1.5 text-xs text-popover-foreground shadow-md"
            style={left > width / 2 ? { right: width - left + 10 } : { left: left + 10 }}
          >
            <p className="mb-1 text-muted-foreground tabular-nums">
              {write ? format(times[shown], "MMM d yyyy, HH:mm") : formatMoment(times[shown])}
              {step ? ` to ${format(Math.min(times[shown] + step, end), "HH:mm")}` : ""}
            </p>
            {series.map((s) => {
              const v = s.values[shown];
              if (v === null) return null;
              return (
                <p key={s.key} className="flex items-center gap-1.5">
                  <LineKey series={s} />
                  <span className="font-semibold tabular-nums">{number(v)}</span>
                  <span className="text-muted-foreground">{s.name}</span>
                </p>
              );
            })}
            {notes?.[shown]?.map((note) => (
              <p key={note} className="text-muted-foreground [overflow-wrap:anywhere]">
                {note}
              </p>
            ))}
          </div>
        )}
      </div>
      <p className="text-right text-[11px] text-muted-foreground">{write ? "Times" : "Time of day"} in {timeZoneName()}</p>
    </div>
  );
}
