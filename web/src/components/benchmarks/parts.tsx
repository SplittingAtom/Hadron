import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { formatNumber, type Standing } from "@/lib/benchmarks";
import { pill } from "@/lib/tones";
import type { BenchmarkPoint } from "@/lib/types";

/** How a benchmark stands, each thing in words. */
export function StandingBadges({ list }: { list: Standing[] }) {
  return (
    <ul className="flex min-w-0 flex-wrap gap-1">
      {list.map((s) => (
        <li key={s.words} className="min-w-0">
          <Badge variant="secondary" className={`${pill[s.tone]} h-auto max-w-full whitespace-normal [overflow-wrap:anywhere]`}>
            {s.words}
          </Badge>
        </li>
      ))}
    </ul>
  );
}

/** The sentences that go with the words. */
export function StandingDetails({ list }: { list: Standing[] }) {
  const said = list.filter((s) => s.detail);
  if (said.length === 0) return null;
  return (
    <ul className="space-y-0.5 text-xs text-muted-foreground [overflow-wrap:anywhere]">
      {said.map((s) => (
        <li key={s.words}>{s.detail}</li>
      ))}
    </ul>
  );
}

export function EnvironmentSelect({
  value,
  all,
  onChange,
}: {
  value: string;
  all: string[];
  onChange: (to: string) => void;
}) {
  const names = [...new Set([value, ...all])].sort();
  if (names.length < 2) return <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">Measured in {value}</p>;
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className="w-44" aria-label="Environment">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {names.map((name) => (
          <SelectItem key={name} value={name}>
            {name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/**
 * That what was asked for could not be read. What is on the page stays, and the
 * line says of which environment it is when another was chosen.
 */
export function StaleLine({ message, shown, chosen, onRetry }: { message: string; shown: string; chosen: string; onRetry: () => void }) {
  return (
    <div role="alert" className="flex flex-wrap items-center gap-3 rounded-md border border-status-error/50 px-3 py-2 text-sm">
      <span className="min-w-0 flex-1 basis-64 [overflow-wrap:anywhere]">{shown === chosen ? "Could not be read again, so this may be out of date" : `${chosen} could not be read, and this is still ${shown}`}: {message}</span>
      <Button variant="outline" size="sm" onClick={onRetry}>Retry</Button>
    </div>
  );
}

const W = 120;
const H = 32;

/** A small line of the newest results, the oldest first. */
export function TrendLine({ points, unit }: { points: BenchmarkPoint[]; unit: string }) {
  if (points.length < 2) return null;
  const values = points.map((p) => p.value);
  const middle = (Math.min(...values) + Math.max(...values)) / 2;
  // At least a fifth of the number from bottom to top, so that noise looks like noise.
  const span = Math.max(Math.max(...values) - Math.min(...values), Math.abs(middle) / 5) || 1;
  const x = (i: number) => 4 + (i / (points.length - 1)) * (W - 8);
  const y = (v: number) => H / 2 - ((v - middle) / span) * (H - 10);
  const label = `The last ${points.length} results, from ${formatNumber(values[0])} to ${formatNumber(values[values.length - 1])} ${unit}`;
  return (
    <svg role="img" aria-label={label} width={W} height={H} className="max-w-full shrink-0">
      <polyline
        points={values.map((v, i) => `${x(i)},${y(v)}`).join(" ")}
        fill="none"
        stroke="var(--chart-1)"
        strokeWidth="1.5"
        strokeLinejoin="round"
        strokeLinecap="round"
      />
      <circle cx={x(points.length - 1)} cy={y(values[values.length - 1])} r="2.5" fill="var(--chart-1)" />
    </svg>
  );
}
