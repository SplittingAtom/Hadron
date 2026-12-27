import type { CostSplit } from "@/lib/types";

// The split of one cost breakdown row, or nothing when the server sent none.
export function rowSplit(row: { measured_dollars?: number; estimated_dollars?: number }): CostSplit | undefined {
  if (row.measured_dollars === undefined || row.estimated_dollars === undefined) return undefined;
  return { measured: row.measured_dollars, estimated: row.estimated_dollars };
}
