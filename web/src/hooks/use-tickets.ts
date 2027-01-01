import { hashKey, keepPreviousData, useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { tickets } from "@/lib/api";
import type { PaginatedData } from "@/lib/api";
import { isClosed } from "@/lib/ticket-status";
import type {
  Ticket,
  TicketCreateRequest,
  TicketFilterParams,
  TicketListParams,
  TicketStatus,
  TicketUpdateRequest,
} from "@/lib/types";

// One page of tickets: 50 unless params.per_page says otherwise. For a page
// that shows a fixed number of tickets; use useAllTickets for a whole set.
export function useTickets(slug: string, params?: TicketListParams) {
  return useQuery({
    queryKey: ["tickets", slug, "page", params],
    queryFn: () => tickets.list(slug, params),
    enabled: !!slug,
  });
}

// Every ticket the filters select, or every ticket of the project without
// filters, however many pages that takes.
export function useAllTickets(slug: string, params?: TicketFilterParams, enabled = true) {
  return useQuery({
    queryKey: ["tickets", slug, "all", params],
    queryFn: () => tickets.listAll(slug, params),
    enabled: !!slug && enabled,
  });
}

// How many tickets the filters select, without reading them.
export function useTicketCount(slug: string, params?: TicketFilterParams) {
  return useQuery({
    queryKey: ["tickets", slug, "count", params],
    queryFn: () => tickets.count(slug, params),
    enabled: !!slug,
  });
}

// How many tickets the filters select, by status and by label.
export function useTicketSummary(slug: string, params?: TicketFilterParams, enabled = true) {
  return useQuery({
    queryKey: ["tickets", slug, "summary", params],
    queryFn: () => tickets.summary(slug, params),
    enabled: !!slug && enabled,
  });
}

const withoutPage = (params: unknown) => ({ ...(params as TicketListParams | undefined), page: undefined });

// One page of a table that is paged through. The page shown stays up while
// another page of the same tickets loads, and so do the buttons that turn it.
export function useTicketsPaginated(slug: string, params?: TicketListParams, enabled = true) {
  return useQuery<PaginatedData<Ticket>>({
    queryKey: ["tickets", slug, "paginated", params],
    queryFn: () => tickets.listPaginated(slug, params),
    enabled: !!slug && enabled,
    placeholderData: (shown, before) => {
      const sameTickets = before && hashKey([before.queryKey[1], withoutPage(before.queryKey[3])]) === hashKey([slug, withoutPage(params)]);
      return sameTickets ? shown : undefined;
    },
  });
}

// How often an open ticket and its log are read again.
export const TICKET_REFRESH_MS = 10_000;

// An agent may still be at work on the ticket, so its page is kept fresh.
export function isLive(ticket: Ticket): boolean {
  return !isClosed(ticket.status) && !ticket.deleted_at;
}

// The ticket is read as often as its log, so that the two do not disagree.
export function useTicket(slug: string, ticketId: string) {
  return useQuery({
    queryKey: ["tickets", slug, ticketId],
    queryFn: () => tickets.get(slug, ticketId),
    enabled: !!slug && !!ticketId,
    refetchInterval: ({ state }) => (state.data && isLive(state.data) ? TICKET_REFRESH_MS : false),
  });
}

// One page of a ticket's log, newest first. The page shown stays up while the
// next one loads. `live` is part of the key: when the ticket closes, the log is
// read once more, with the entry that says so, and then left alone.
export function useTicketLog(slug: string, ticketId: string, page: number, perPage: number, live: boolean) {
  return useQuery({
    queryKey: ["tickets", slug, ticketId, "log", { page, perPage, live }],
    queryFn: () => tickets.log(slug, ticketId, { page: String(page), per_page: String(perPage) }),
    enabled: !!slug && !!ticketId,
    placeholderData: keepPreviousData,
    staleTime: 0,
    refetchInterval: live ? TICKET_REFRESH_MS : false,
  });
}

// What a change to a ticket puts out of date: everything read about the
// project's tickets, its figures, and the tickets listed on a spec's page, but
// not the specs themselves. The change is settled once the tickets are read again.
function useTicketRefresh() {
  const qc = useQueryClient();
  return (slug: string) => {
    void qc.invalidateQueries({ queryKey: ["analytics", slug] });
    void qc.invalidateQueries({ queryKey: ["specs", slug], predicate: (q) => q.queryKey[3] === "tickets" });
    return qc.invalidateQueries({ queryKey: ["tickets", slug] });
  };
}

export function useCreateTicket() {
  const refresh = useTicketRefresh();
  return useMutation({
    mutationFn: ({ slug, data }: { slug: string; data: TicketCreateRequest }) =>
      tickets.create(slug, data),
    onSuccess: (_d, vars) => refresh(vars.slug),
  });
}

export function useUpdateTicket() {
  const refresh = useTicketRefresh();
  return useMutation({
    mutationFn: ({
      slug,
      ticketId,
      data,
    }: {
      slug: string;
      ticketId: string;
      data: TicketUpdateRequest;
    }) => tickets.update(slug, ticketId, data),
    onSuccess: (_d, vars) => refresh(vars.slug),
  });
}

// Adds tags to a ticket and takes others off. Only the change is sent, so tags
// an agent put on the ticket meanwhile stay.
export function useChangeTags(slug: string, ticketId: string) {
  const refresh = useTicketRefresh();
  return useMutation({
    mutationFn: (change: { add?: string[]; remove?: string[] }) =>
      tickets.changeLabels(slug, ticketId, change),
    onSuccess: () => refresh(slug),
  });
}

export function useTransitionTicket() {
  const refresh = useTicketRefresh();
  return useMutation({
    mutationFn: ({
      slug,
      ticketId,
      status,
      reason,
    }: {
      slug: string;
      ticketId: string;
      status: TicketStatus;
      reason?: string;
    }) => tickets.transition(slug, ticketId, status, reason),
    onSuccess: (_d, vars) => refresh(vars.slug),
  });
}

export function useDeleteTicket() {
  const refresh = useTicketRefresh();
  return useMutation({
    mutationFn: ({ slug, ticketId }: { slug: string; ticketId: string }) =>
      tickets.delete(slug, ticketId),
    onSuccess: (_d, vars) => refresh(vars.slug),
  });
}

// Adds (add: true) or removes a dependency between ticketId and other, which
// is a display id or a UUID.
export function useChangeDependency() {
  const refresh = useTicketRefresh();
  return useMutation({
    mutationFn: ({
      slug,
      ticketId,
      direction,
      other,
      add,
    }: {
      slug: string;
      ticketId: string;
      direction: "blocked_by" | "blocks";
      other: string;
      add: boolean;
    }) =>
      add
        ? tickets.addDependency(slug, ticketId, direction, other)
        : tickets.removeDependency(slug, ticketId, direction, other),
    onSuccess: (_d, vars) => refresh(vars.slug),
  });
}

// The owner's reopen of a done or cancelled ticket, sent with the owner key
// the tab holds. The ticket returns to ready.
export function useReopenTicket(slug: string) {
  const refresh = useTicketRefresh();
  return useMutation({
    mutationFn: ({ ticketId, reason }: { ticketId: string; reason: string }) =>
      tickets.reopen(slug, ticketId, reason),
    onSuccess: () => refresh(slug),
  });
}
