import type { AgentCost } from "@/lib/types";
import { formatCost, tokensOf } from "@/lib/cost";

// The hover text: tokens, and how much of the cost was measured and how much
// estimated when the server says.
function describe(cost: AgentCost): string {
  const tokens = `${cost.tokens_in} in / ${cost.tokens_out} out`;
  if (!cost.measured || !cost.estimated) return tokens;
  const side = (part: NonNullable<AgentCost["measured"]>) => formatCost(part.dollars, tokensOf(part), " and ");
  return `${tokens}; ${side(cost.measured)} measured, ${side(cost.estimated)} estimated`;
}

// A ticket's cost: dollars, with tokens beside them, or tokens alone when no
// dollars were reported.
export function CostDisplay({ cost }: { cost?: AgentCost | null }) {
  if (!cost) return <span className="text-muted-foreground">-</span>;
  return (
    <span className="font-mono text-sm" title={describe(cost)}>
      {formatCost(cost.dollars, tokensOf(cost))}
    </span>
  );
}
