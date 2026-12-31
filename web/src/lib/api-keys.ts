import type { ApiKey, ApiKeyRole, ToolSet } from "@/lib/types";
import type { Tone } from "@/lib/tones";

// An owner key stands out from the agent keys around it.
export const keyRoleTone: Record<ApiKeyRole, Tone> = {
  agent: "neutral",
  owner: "violet",
};

/** The day of a moment, as the reader writes it. */
export function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });
}

/** Whether the key's expiry has passed. A key with no expiry never expires. */
export function isKeyExpired(key: Pick<ApiKey, "expires_at">, now: Date = new Date()): boolean {
  return !!key.expires_at && new Date(key.expires_at).getTime() <= now.getTime();
}

/**
 * Turns the value of a date input (YYYY-MM-DD) into the expiry sent to the
 * API: the end of that day in the browser's time zone, so a key that "expires
 * on the 5th" works through the 5th. An empty or unreadable value means no expiry.
 */
export function expiryFromDateInput(value: string): string | undefined {
  if (!value) return undefined;
  const end = new Date(`${value}T23:59:59`);
  return Number.isNaN(end.getTime()) ? undefined : end.toISOString();
}

/** Today as a date input value, in the browser's time zone. */
export function todayDateInput(now: Date = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

/**
 * The latest day a personal or a provisioning key can expire on. It lasts 365 days at most and
 * the day chosen counts to its end, so that is one day less from today.
 */
export function lastKeyExpiry(now: Date = new Date()): string {
  return todayDateInput(new Date(now.getFullYear(), now.getMonth(), now.getDate() + 364));
}

/** The day a new provisioning key expires on unless another is chosen: in 90 days. */
export function usualExpiry(now: Date = new Date()): string {
  return todayDateInput(new Date(now.getFullYear(), now.getMonth(), now.getDate() + 90));
}

/**
 * The server-side command that creates a project's first owner key. It runs
 * inside the Hadron container, so on Kubernetes it goes through kubectl exec;
 * the namespace and deployment are whatever the chart was installed as.
 */
export function ownerKeyCommand(slug: string): string {
  return `kubectl -n <namespace> exec deploy/<release> -- hadron keys create --project ${slug} --name owner --role owner`;
}

// The sets of MCP tools a key can see, the smallest first.
export const TOOL_SETS: { value: ToolSet; label: string }[] = [
  { value: "reader", label: "Reader: look only" },
  { value: "core", label: "Core: work a ticket" },
  { value: "planner", label: "Planner: and file work" },
  { value: "coordinator", label: "Coordinator: and run a lane" },
];
