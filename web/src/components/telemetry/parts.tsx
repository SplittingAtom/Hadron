import { useId, type CSSProperties, type ReactNode } from "react";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { keyboardScroll } from "@/lib/keyboard-scroll";
import { cn } from "@/lib/utils";

// The pieces every telemetry panel is made of.

// One group of telemetry: a titled region with what it shows, then the
// definitions its figures rest on.
export function Panel({
  title,
  note,
  children,
  className,
  level: Heading = "h3",
}: {
  title: string;
  // Definitions the reader needs to read the figures correctly.
  note?: ReactNode;
  children: ReactNode;
  className?: string;
  // The heading that fits where the panel is.
  level?: "h2" | "h3";
}) {
  const id = useId();
  return (
    <Card role="region" aria-labelledby={id} className={cn("gap-4 py-5", className)}>
      <CardHeader>
        <Heading id={id} className="text-base font-semibold">
          {title}
        </Heading>
      </CardHeader>
      <CardContent className="space-y-4">
        {children}
        {note && <p className="max-w-[80ch] text-xs text-muted-foreground">{note}</p>}
      </CardContent>
    </Card>
  );
}

// What a chart or a list shows before there is anything to count: what is
// missing and what will fill it.
export function Empty({ children }: { children: ReactNode }) {
  return (
    <p data-empty className="rounded-md border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">
      {children}
    </p>
  );
}

// A figure with its name, and a line of detail under it.
export function Stat({ label, value, detail }: { label: string; value: ReactNode; detail?: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-xl font-semibold">{value}</dd>
      {detail && <dd className="text-xs text-muted-foreground tabular-nums">{detail}</dd>}
    </div>
  );
}

export function Stats({ children, className }: { children: ReactNode; className?: string }) {
  return <dl className={cn("grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-4", className)}>{children}</dl>;
}

// The figures of a chart as a table, closed until asked for. Everything a
// chart draws is in its table, so nothing depends on seeing the chart.
export function DataTable({
  caption,
  head,
  rows,
  summary = "Show as a table",
}: {
  caption: string;
  head: string[];
  rows: ReactNode[][];
  summary?: string;
}) {
  return (
    <details className="text-sm">
      <summary className="w-fit cursor-pointer rounded text-xs text-primary hover:underline">{summary}</summary>
      <div ref={keyboardScroll} className="mt-2 max-h-80 overflow-auto rounded-md border">
        <table className="w-full text-left text-xs">
          <caption className="sr-only">{caption}</caption>
          <thead className="sticky top-0 bg-muted text-muted-foreground">
            <tr>
              {head.map((h, i) => (
                <th key={h} scope="col" className={cn("px-3 py-1.5 font-medium", i > 0 && "text-right")}>
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row, r) => (
              <tr key={r} className="border-t">
                {row.map((cell, i) =>
                  i === 0 ? (
                    <th key={i} scope="row" className="px-3 py-1.5 font-normal">
                      {cell}
                    </th>
                  ) : (
                    <td key={i} className="px-3 py-1.5 text-right">
                      {cell}
                    </td>
                  ),
                )}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </details>
  );
}

// A square of a legend: solid, or hatched for estimates.
export function Key({ className, style, children }: { className?: string; style?: CSSProperties; children: ReactNode }) {
  return (
    <li className="flex items-center gap-1.5">
      <span aria-hidden className={cn("h-2.5 w-2.5 shrink-0 rounded-[2px]", className)} style={style} />
      <span>{children}</span>
    </li>
  );
}

// The scale under a column of horizontal bars: ticks from 0, and what they
// are measured in.
export function BarAxis({ ticks, max, unit, format = String }: {
  ticks: number[];
  max: number;
  unit: string;
  format?: (tick: number) => string;
}) {
  return (
    <div aria-hidden className="text-[11px] text-muted-foreground tabular-nums">
      <div className="relative h-5 border-t border-muted-foreground/60">
        {ticks.map((t, i) => (
          <span
            key={t}
            className={cn(
              "absolute top-1 whitespace-nowrap",
              i === 0 ? "" : i === ticks.length - 1 ? "-translate-x-full" : "-translate-x-1/2",
            )}
            style={{ left: `${(t / max) * 100}%` }}
          >
            {format(t)}
          </span>
        ))}
      </div>
      <p className="text-center">{unit}</p>
    </div>
  );
}
