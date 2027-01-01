import type { AuditAction } from "@/lib/types";

/** What each action is called, in the order they are offered to filter by. */
export const AUDIT_ACTIONS: Record<AuditAction, string> = {
  sign_in: "Signed in",
  sign_in_refused: "Sign-in refused",
  sign_out: "Signed out",
  session_ended: "Session ended",
  admin_recovered: "Hadron Admin recovered",
  admin_visit: "Hadron Admin visit",
  gate_decided: "Gate decided",
  ticket_reopened: "Ticket reopened",
  note_erased: "Note erased",
  settings_changed: "Settings changed",
  project_created: "Project created",
  project_archived: "Project archived",
  project_restored: "Project restored",
  project_deleted: "Project deleted",
  member_added: "Member added",
  member_changed: "Member changed",
  member_removed: "Member removed",
  key_created: "Key created",
  key_changed: "Key changed",
  key_rotated: "Key rotated",
  key_revoked: "Key revoked",
  provisioning_key_created: "Provisioning key created",
  provisioning_key_revoked: "Provisioning key revoked",
};

/** An entry's detail as pairs to read: "expires_at" is "expires at", and a list its items. */
export function detailPairs(detail: Record<string, unknown>): [name: string, value: string][] {
  return Object.entries(detail).map(([name, value]) => [
    name.replaceAll("_", " "),
    Array.isArray(value) ? value.join(", ") : typeof value === "object" ? JSON.stringify(value) : String(value),
  ]);
}

/**
 * The moment a day of a date input (YYYY-MM-DD) begins for the reader, or with
 * plus 1 the next day. Undefined for a day that is not filled in.
 */
export function startOfDay(day: string, plus = 0): string | undefined {
  const start = new Date(`${day}T00:00:00`);
  if (Number.isNaN(start.getTime())) return undefined;
  start.setDate(start.getDate() + plus);
  return start.toISOString();
}
