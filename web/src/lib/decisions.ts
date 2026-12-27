import type { Decision } from "@/lib/types";

// The UI has no login, so an answer's form asks who decided. The last name
// given is kept in this browser and offered again; it is never sent unless
// the form is submitted with it.

export const DECIDED_BY_KEY = "hadron_decided_by";

export function readDecidedBy(): string {
  try {
    return window.localStorage.getItem(DECIDED_BY_KEY) ?? "";
  } catch {
    /* storage is unavailable: the form starts empty */
    return "";
  }
}

export function rememberDecidedBy(name: string): void {
  try {
    window.localStorage.setItem(DECIDED_BY_KEY, name);
  } catch {
    /* the name is asked for again next time */
  }
}

// Open questions first, the one that has waited longest at the top; then the
// decided, the most recent first.
export function openFirst(decisions: Decision[]): Decision[] {
  const open = decisions.filter((d) => d.status === "open");
  const rest = decisions.filter((d) => d.status !== "open");
  open.sort((a, b) => a.created_at.localeCompare(b.created_at));
  rest.sort((a, b) => b.created_at.localeCompare(a.created_at));
  return [...open, ...rest];
}
