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

// A done ticket closed `daysAgo` days before now.
export function doneTicket(n: number, daysAgo: number): Ticket {
  const closed = new Date(Date.now() - daysAgo * 24 * 60 * 60 * 1000).toISOString();
  return ticket({
    id: `t${n}`,
    display_id: `HDN-${n}`,
    title: `Ticket ${n}`,
    status: "done",
    updated_at: closed,
    closed_at: closed,
  });
}

// The tickets a request's filters select, for the filters the web UI uses:
// status, and closed_after (from that moment on) and closed_before (before
// it), which leave out a ticket that was never closed, as the server does.
function select(all: Ticket[], query: URLSearchParams): Ticket[] {
  const statuses = query.get("status")?.split(",");
  const after = query.get("closed_after");
  const before = query.get("closed_before");
  return all.filter((t) => {
    if (statuses && !statuses.includes(t.status)) return false;
    const closed = t.closed_at ? Date.parse(t.closed_at) : undefined;
    if (after && !(closed !== undefined && closed >= Date.parse(after))) return false;
    if (before && !(closed !== undefined && closed < Date.parse(before))) return false;
    return true;
  });
}

// GET /tickets as the server answers it for the filters the web UI uses: the
// filters above, the sort by updated_at or closed_at, and one page of the
// result.
export function listTickets(all: Ticket[]) {
  return ({ query }: Call) => {
    const selected = select(all, query);
    const sort = query.get("sort");
    if (sort === "updated_at" || sort === "closed_at") {
      selected.sort((a, b) => (a[sort] ?? "").localeCompare(b[sort] ?? ""));
      if (query.get("order") === "desc") selected.reverse();
    }
    return paginate(selected, query);
  };
}

// GET /tickets/count: how many tickets the same filters select.
export function countTickets(all: Ticket[]) {
  return ({ query }: Call) => ({ count: select(all, query).length });
}

// GET /tickets/summary: every status is counted, zero included.
export function summarise(all: Ticket[]): TicketSummary {
  const by_status = Object.fromEntries(
    allTicketStatuses.map((s) => [s, all.filter((t) => t.status === s).length]),
  ) as Record<TicketStatus, number>;
  return { total: all.length, by_status, by_label: {}, by_lane: {}, by_wave: {} };
}
