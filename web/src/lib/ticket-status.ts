import type { PriorityLevel, TicketStatus, TicketType } from "@/lib/types";
import transitions from "./ticket-transitions.json";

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

export const allTicketTypes: TicketType[] = ["feature", "enhancement", "optimization", "bug"];
export const allPriorities: PriorityLevel[] = ["critical", "high", "medium", "low"];

// A closed ticket is finished with: the work was accepted (done) or will not
// be done (cancelled). Both are final.
export const closedTicketStatuses: TicketStatus[] = ["done", "cancelled"];

export function isClosed(status: TicketStatus): boolean {
  return closedTicketStatuses.includes(status);
}

export const openTicketStatuses: TicketStatus[] = allTicketStatuses.filter((s) => !isClosed(s));

// Moves offered on a ticket: the server's own table, written to
// ticket-transitions.json by a Go test that fails when the file and
// models.ValidTicketTransitions differ (internal/models/
// ticket_transitions_web_test.go). Do not edit the file by hand. The order of
// a list is the order of the buttons. Every open status can be cancelled,
// which needs a reason; a closed status offers nothing, and is reopened only
// with an owner key.
export const ticketTransitions = transitions as Record<TicketStatus, TicketStatus[]>;

export function statusLabel(status: TicketStatus): string {
  return status.replace(/_/g, " ");
}
