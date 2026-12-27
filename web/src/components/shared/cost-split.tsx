import { cn } from "@/lib/utils";
import type { CostSplit } from "@/lib/types";

const usd = (n: number) => `$${n.toFixed(2)}`;

// Says how much of a total was measured and how much was estimated. Shows
// nothing when the server sent no split.
export function CostSplitText({ split, className }: { split?: CostSplit | null; className?: string }) {
  if (!split) return null;
  return (
    <span className={cn("text-xs text-muted-foreground", className)}>
      {usd(split.measured)} measured · {usd(split.estimated)} estimated
    </span>
  );
}

// A bar for one row of a cost breakdown. Its length is the row's share of the
// whole breakdown; the solid part is measured cost and the faded part is
// estimated cost. Without a split the whole bar is solid.
export function CostSplitBar({
  dollars,
  measured,
  estimated,
  of,
  color,
}: {
  dollars: number;
  measured?: number;
  estimated?: number;
  of: number;
  color: string;
}) {
  const pct = (n: number) => (of > 0 ? (n / of) * 100 : 0);
  const hasSplit = measured !== undefined && estimated !== undefined;
  return (
    <div className="mt-1 flex h-2 w-full overflow-hidden rounded bg-muted">
      <div
        data-part="measured"
        className={cn("h-2", color)}
        style={{ width: `${pct(hasSplit ? measured : dollars)}%` }}
      />
      {hasSplit && (
        <div data-part="estimated" className={cn("h-2 opacity-40", color)} style={{ width: `${pct(estimated)}%` }} />
      )}
    </div>
  );
}
