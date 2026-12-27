import type { AgentCost, CostBreakdown, CostPart, CostSplit } from "@/lib/types";

// The one place a cost is turned into text. A cost has dollars and tokens;
// either can be zero, and an agent that reports tokens only has dollars 0.

// The split of one cost breakdown row, or nothing when the server sent none.
export function rowSplit(row: { measured_dollars?: number; estimated_dollars?: number }): CostSplit | undefined {
  if (row.measured_dollars === undefined || row.estimated_dollars === undefined) return undefined;
  return { measured: row.measured_dollars, estimated: row.estimated_dollars };
}

// The token split of one cost breakdown row, or nothing when the server sent none.
export function rowTokenSplit(row: { measured_tokens?: number; estimated_tokens?: number }): CostSplit | undefined {
  if (row.measured_tokens === undefined || row.estimated_tokens === undefined) return undefined;
  return { measured: row.measured_tokens, estimated: row.estimated_tokens };
}

// Tokens in plus tokens out.
export function tokensOf(cost?: Pick<CostPart, "tokens_in" | "tokens_out"> | null): number {
  return cost ? cost.tokens_in + cost.tokens_out : 0;
}

// Whether there is anything to show: dollars or tokens.
export function hasCost(cost?: AgentCost | null): boolean {
  return !!cost && (cost.dollars > 0 || tokensOf(cost) > 0);
}

const units: [number, string][] = [
  [1e9, "B"],
  [1e6, "M"],
  [1e3, "k"],
];

// A token count in compact form: 950, 1.2k, 302k, 3.3M. One decimal below
// ten of a unit, none above.
export function compactTokens(n: number): string {
  for (let i = 0; i < units.length; i++) {
    const [size, suffix] = units[i];
    if (n < size) continue;
    const scaled = n / size;
    const text = scaled < 9.95 ? scaled.toFixed(1).replace(/\.0$/, "") : scaled.toFixed(0);
    // 999,600 is 1M, not 1000k.
    if (text === "1000" && i > 0) return `1${units[i - 1][1]}`;
    return `${text}${suffix}`;
  }
  return String(Math.round(n));
}

export const formatDollars = (n: number) => `$${n.toFixed(2)}`;
export const formatTokens = (n: number) => `${compactTokens(n)} ${n === 1 ? "token" : "tokens"}`;

// A cost as text: dollars, then tokens when there are any. Zero dollars are
// left out when there are tokens, so a cost reported in tokens only does not
// read as $0.00. With neither it is $0.00.
export function formatCost(dollars: number, tokens = 0, separator = " · "): string {
  if (tokens <= 0) return formatDollars(dollars);
  if (dollars <= 0) return formatTokens(tokens);
  return `${formatDollars(dollars)}${separator}${formatTokens(tokens)}`;
}

// How a total splits: "$3.00 measured · $1.50 estimated", with each side's
// tokens beside its dollars when the server sent a token split.
export function formatCostSplit(dollars?: CostSplit | null, tokens?: CostSplit | null): string {
  const side = (name: "measured" | "estimated") =>
    `${formatCost(dollars?.[name] ?? 0, tokens?.[name] ?? 0, ", ")} ${name}`;
  return `${side("measured")} · ${side("estimated")}`;
}

// What a breakdown's bars are measured in: dollars, or tokens when no row has
// any dollars. The amounts of one row, and the whole the bars are a share of.
export function barScale(rows: CostBreakdown[]) {
  const inTokens = rows.every((r) => r.dollars <= 0) && rows.some((r) => (r.tokens ?? 0) > 0);
  const amounts = (r: CostBreakdown) =>
    inTokens
      ? { dollars: r.tokens ?? 0, measured: r.measured_tokens, estimated: r.estimated_tokens }
      : { dollars: r.dollars, measured: r.measured_dollars, estimated: r.estimated_dollars };
  return { amounts, of: rows.reduce((sum, r) => sum + amounts(r).dollars, 0) };
}

// The name shown for an agent in analytics. The server reports a ticket
// nobody claimed as "unassigned", and one claimed without an agent id under
// an empty name; the two are different, so the second gets its own words.
export function agentLabel(name: string): string {
  return name === "" ? "no agent id" : name;
}
