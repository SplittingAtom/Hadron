import type { TicketStatus } from "@/lib/types";

// The ticket lifecycle as the UI needs it. The server is the authority on
// which moves are allowed (internal/models/ticket.go).

export const allTicketStatuses: TicketStatus[] = [
  "backlog",
  "ready",
  "assigned",
  "in_progress",
  "in_review",
  "done",
  "blocked",
  "changes_requested",
  "cancelled",
];

// A closed ticket is finished with: the work was accepted (done) or will not
// be done (cancelled). Both are final.
export const closedTicketStatuses: TicketStatus[] = ["done", "cancelled"];

export function isClosed(status: TicketStatus): boolean {
  return closedTicketStatuses.includes(status);
}

export const openTicketStatuses: TicketStatus[] = allTicketStatuses.filter((s) => !isClosed(s));

// Moves offered on a ticket. Every open status can be cancelled, which needs a
// reason; a closed status offers nothing.
export const ticketTransitions: Record<TicketStatus, TicketStatus[]> = {
  backlog: ["ready", "cancelled"],
  ready: ["backlog", "assigned", "cancelled"],
  assigned: ["ready", "in_progress", "cancelled"],
  in_progress: ["in_review", "blocked", "cancelled"],
  in_review: ["done", "changes_requested", "cancelled"],
  done: [],
  blocked: ["in_progress", "cancelled"],
  changes_requested: ["in_progress", "cancelled"],
  cancelled: [],
};

export function statusLabel(status: TicketStatus): string {
  return status.replace(/_/g, " ");
}
