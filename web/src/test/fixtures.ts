import type { Ticket, TicketStatus, TicketSummary } from "@/lib/types";
import { allTicketStatuses } from "@/lib/ticket-status";
import { paginate, type Call } from "./strict-server";

export function ticket(over: Partial<Ticket>): Ticket {
  return {
    id: "t1",
    display_id: "HDN-1",
    project_id: "p",
    title: "A ticket",
    description: "What to do",
    acceptance_criteria: [],
    ticket_type: "feature",
    priority: "medium",
    status: "in_progress",
    attempts: 0,
    created_at: "2026-12-01T10:00:00Z",
    updated_at: "2026-12-01T10:00:00Z",
    ...over,
  };
}

// `count` tickets numbered from `from`, all in one status. Ticket n was last
// changed n minutes into the day, so a higher number is a more recent change.
export function ticketsIn(status: TicketStatus, count: number, from: number): Ticket[] {
  return Array.from({ length: count }, (_, i) => {
    const n = from + i;
    const minute = new Date(Date.UTC(2026, 11, 1, 0, n)).toISOString();
    return ticket({
      id: `t${n}`,
      display_id: `HDN-${n}`,
      title: `Ticket ${n}`,
      status,
      updated_at: minute,
    });
  });
}

// GET /tickets as the server answers it for the filters the web UI uses: the
// status filter, the sort by updated_at, and one page of the result.
export function listTickets(all: Ticket[]) {
  return ({ query }: Call) => {
    const statuses = query.get("status")?.split(",");
    let selected = statuses ? all.filter((t) => statuses.includes(t.status)) : [...all];
    if (query.get("sort") === "updated_at") {
      selected = selected.sort((a, b) => a.updated_at.localeCompare(b.updated_at));
      if (query.get("order") === "desc") selected.reverse();
    }
    return paginate(selected, query);
  };
}

// GET /tickets/summary: every status is counted, zero included.
export function summarise(all: Ticket[]): TicketSummary {
  const by_status = Object.fromEntries(
    allTicketStatuses.map((s) => [s, all.filter((t) => t.status === s).length]),
  ) as Record<TicketStatus, number>;
  return { total: all.length, by_status, by_label: {}, by_lane: {}, by_wave: {} };
}
