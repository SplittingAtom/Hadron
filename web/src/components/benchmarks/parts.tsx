import { Badge } from "@/components/ui/badge";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { DecisionCard } from "@/components/shared/decisions";
import { BenchmarkLink } from "@/components/benchmarks/link";
import { useDecision } from "@/hooks/use-decisions";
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

/** A question that was answered and waits again, by its key. */
export function AskedBefore({ slug, decisionKey, name }: { slug: string; decisionKey: string; name?: string }) {
  const { data, error } = useDecision(slug, decisionKey);
  if (error) {
    return (
      <p role="alert" className="text-sm text-status-error">
        {decisionKey}: {error.message}
      </p>
    );
  }
  if (!data) return <p className="text-sm text-muted-foreground">Loading {decisionKey}...</p>;
  return (
    <div className="space-y-1">
      <p className="text-sm">Its acceptance has ended, and it is still worse or off target. Change the answer below.</p>
      <DecisionCard slug={slug} decision={data} about={<BenchmarkLink slug={slug} decision={data} name={name} />} />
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
