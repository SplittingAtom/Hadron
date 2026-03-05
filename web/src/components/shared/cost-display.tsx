import type { AgentCost } from "@/lib/types";

export function CostDisplay({ cost }: { cost?: AgentCost | null }) {
  if (!cost) return <span className="text-muted-foreground">-</span>;
  return (
    <span className="font-mono text-sm" title={`${cost.tokens_in} in / ${cost.tokens_out} out`}>
      ${cost.dollars.toFixed(2)}
    </span>
  );
}
