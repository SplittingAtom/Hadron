import type { AcceptanceItem, AcceptanceMark, Gate, GateAcceptance } from "@/lib/types";

const items = (n: number) => `${n} ${n === 1 ? "item" : "items"}`;

/** Where a list stands: "5 of 7 passed, 1 failed, 1 not tried". */
export function acceptanceProgress(a: GateAcceptance): string {
  const rest = [
    [a.failed, "failed"],
    [a.skipped, "skipped"],
    [a.unmarked, "not tried"],
  ] as const;
  return [`${a.passed} of ${a.total} passed`, ...rest.filter(([n]) => n > 0).map(([n, what]) => `${n} ${what}`)].join(", ");
}

/** What keeps the gate from being approved, or nothing. */
export function acceptanceMissing(a: GateAcceptance): string {
  if (a.complete) return "";
  const left = [];
  if (a.failed > 0) left.push(`${items(a.failed)} failed`);
  if (a.unmarked > 0) left.push(`${items(a.unmarked)} not tried yet`);
  return left.join(" and ");
}

/** The start of a rejection's comment: what failed, and what was said about it. */
export function rejectionDraft(a: GateAcceptance): string {
  const failed = a.items.filter((i) => i.mark?.result === "failed");
  if (failed.length === 0) return "";
  return ["User acceptance failed:", ...failed.map((i) => `- ${i.step}: ${i.mark?.note ?? ""}`)].join("\n");
}

/**
 * What was found the last time round. While a gate is worked on, that is the
 * mark of the submission that is over; once it is submitted again, the one
 * from before.
 */
export function lastFound(gate: Gate, item: AcceptanceItem): AcceptanceMark | undefined {
  const over = gate.status === "open" || gate.status === "rejected";
  return over ? (item.mark ?? item.previous) : item.previous;
}

/** An item's address, when it is one a page may link to. */
export function linkOf(item: AcceptanceItem): string | undefined {
  return item.url && /^https?:\/\//i.test(item.url) ? item.url : undefined;
}
