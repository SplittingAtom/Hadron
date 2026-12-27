import { useEffect, useId, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import { format } from "date-fns";
import { formatMoment, niceTicks, timeTicks, timeZoneName } from "@/lib/telemetry";

// One line of a chart of counts over time. Its colour is a theme token; the
// dash and the fill tell the lines apart without it.
export interface TimeSeries {
  key: string;
  name: string;
  color: string;
  values: number[];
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

const HEIGHT = 232;
const MARGIN = { top: 26, right: 16, bottom: 40, left: 36 };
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

function LineKey({ series }: { series: TimeSeries }) {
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
// moment; the same figures are in the table the caller puts beside it.
export function TimeChart({
  label,
  unit,
  times,
  series,
  from,
  to,
  reference,
  step,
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
}) {
  const [wrap, width] = useWidth();
  const [at, setAt] = useState<number | null>(null);
  const readoutId = useId();

  const start = Math.min(from, times[0] ?? from);
  const end = Math.max(to, start + 60_000);
  const plotW = Math.max(width - MARGIN.left - MARGIN.right, 80);
  const plotH = HEIGHT - MARGIN.top - MARGIN.bottom;
  const top = Math.max(reference?.value ?? 0, ...series.flatMap((s) => s.values), 1);
  const yTicks = niceTicks(top, 4, true);
  const yMax = yTicks[yTicks.length - 1];
  const x = (t: number) => MARGIN.left + ((t - start) / (end - start)) * plotW;
  const y = (v: number) => MARGIN.top + plotH - (v / yMax) * plotH;
  const xTicks = timeTicks(start, end, Math.max(2, Math.floor(plotW / 90)));

  // A stepped line: level until the next point, then straight up or down.
  const line = (values: number[]) =>
    values.map((v, i) => (i === 0 ? `M${x(times[0])},${y(v)}` : `H${x(times[i])}V${y(v)}`)).join("") +
    `H${x(end)}`;

  function nearest(clientX: number, target: Element) {
    const box = target.getBoundingClientRect();
    const t = start + ((clientX - box.left - MARGIN.left) / plotW) * (end - start);
    // The point in effect at that moment: the last one at or before it.
    let found = 0;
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
            <span className="font-medium text-foreground tabular-nums">{s.values[s.values.length - 1]}</span>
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
                x1={MARGIN.left}
                x2={MARGIN.left + plotW}
                y1={y(t)}
                y2={y(t)}
                className={t === 0 ? "stroke-muted-foreground/60" : "stroke-muted-foreground/15"}
                strokeWidth="1"
              />
              <text
                x={MARGIN.left - 8}
                y={y(t)}
                dy="0.32em"
                textAnchor="end"
                className="fill-muted-foreground text-[11px] tabular-nums"
              >
                {t}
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
                  d={`${line(s.values)}V${y(0)}H${x(times[0])}Z`}
                  fill={s.color}
                  opacity="0.1"
                />
              ),
          )}
          {reference && (
            <g>
              <line
                x1={MARGIN.left}
                x2={MARGIN.left + plotW}
                y1={y(reference.value)}
                y2={y(reference.value)}
                className="stroke-muted-foreground"
                strokeWidth="1.5"
                strokeDasharray="6 4"
              />
              <text
                x={MARGIN.left + plotW}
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
              s.values.length > 0 && (
                <path
                  key={s.key}
                  data-series={s.key}
                  d={line(s.values)}
                  fill="none"
                  stroke={s.color}
                  strokeWidth="2"
                  strokeDasharray={s.dash}
                  strokeLinejoin="round"
                  strokeLinecap="round"
                />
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
              {series.map((s) => (
                <circle
                  key={s.key}
                  cx={left}
                  cy={y(s.values[shown])}
                  r="4"
                  fill={s.color}
                  className="stroke-card"
                  strokeWidth="2"
                />
              ))}
            </g>
          )}
        </svg>
        {shown !== null && (
          <div
            id={readoutId}
            role="status"
            className="pointer-events-none absolute top-0 z-10 min-w-36 rounded-md border bg-popover px-2.5 py-1.5 text-xs text-popover-foreground shadow-md"
            style={left > width / 2 ? { right: width - left + 10 } : { left: left + 10 }}
          >
            <p className="mb-1 text-muted-foreground tabular-nums">
              {formatMoment(times[shown])}
              {step ? ` to ${format(Math.min(times[shown] + step, end), "HH:mm")}` : ""}
            </p>
            {series.map((s) => (
              <p key={s.key} className="flex items-center gap-1.5">
                <LineKey series={s} />
                <span className="font-semibold tabular-nums">{s.values[shown]}</span>
                <span className="text-muted-foreground">{s.name}</span>
              </p>
            ))}
          </div>
        )}
      </div>
      <p className="text-right text-[11px] text-muted-foreground">Time of day in {timeZoneName()}</p>
    </div>
  );
}
