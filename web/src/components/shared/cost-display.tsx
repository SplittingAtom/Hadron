import type { AgentCost } from "@/lib/types";

// The hover text: tokens, and how much of the cost was measured and how much
// estimated when the server says.
function describe(cost: AgentCost): string {
  const tokens = `${cost.tokens_in} in / ${cost.tokens_out} out`;
  if (!cost.measured || !cost.estimated) return tokens;
  return `${tokens}; $${cost.measured.dollars.toFixed(2)} measured, $${cost.estimated.dollars.toFixed(2)} estimated`;
}

export function CostDisplay({ cost }: { cost?: AgentCost | null }) {
  if (!cost) return <span className="text-muted-foreground">-</span>;
  return (
    <span className="font-mono text-sm" title={describe(cost)}>
      ${cost.dollars.toFixed(2)}
    </span>
  );
}
