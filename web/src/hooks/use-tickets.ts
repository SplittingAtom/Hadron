import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { tickets } from "@/lib/api";
import type { PaginatedData } from "@/lib/api";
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

export function useTicketsPaginated(slug: string, params?: TicketListParams, enabled = true) {
  return useQuery<PaginatedData<Ticket>>({
    queryKey: ["tickets-paginated", slug, params],
    queryFn: () => tickets.listPaginated(slug, params),
    enabled: !!slug && enabled,
  });
}

export function useTicket(slug: string, ticketId: string) {
  return useQuery({
    queryKey: ["tickets", slug, ticketId],
    queryFn: () => tickets.get(slug, ticketId),
    enabled: !!slug && !!ticketId,
  });
}

export function useTicketLog(slug: string, ticketId: string) {
  return useQuery({
    queryKey: ["tickets", slug, ticketId, "log"],
    queryFn: () => tickets.getLog(slug, ticketId),
    enabled: !!slug && !!ticketId,
    refetchInterval: 10000,
  });
}

export function useCreateTicket() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ slug, data }: { slug: string; data: TicketCreateRequest }) =>
      tickets.create(slug, data),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["tickets", vars.slug] }),
  });
}

export function useUpdateTicket() {
  const qc = useQueryClient();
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
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["tickets", vars.slug] }),
  });
}

// Adds tags to a ticket and takes others off. Only the change is sent, so tags
// an agent put on the ticket meanwhile stay.
export function useChangeTags(slug: string, ticketId: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (change: { add?: string[]; remove?: string[] }) =>
      tickets.changeLabels(slug, ticketId, change),
    onSuccess: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: ["tickets", slug] }),
        qc.invalidateQueries({ queryKey: ["tickets-paginated", slug] }),
      ]),
  });
}

export function useTransitionTicket() {
  const qc = useQueryClient();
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
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["tickets", vars.slug] }),
  });
}

export function useDeleteTicket() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ slug, ticketId }: { slug: string; ticketId: string }) =>
      tickets.delete(slug, ticketId),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["tickets", vars.slug] }),
  });
}

// Adds (add: true) or removes a dependency between ticketId and other, which
// is a display id or a UUID.
export function useChangeDependency() {
  const qc = useQueryClient();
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
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["tickets", vars.slug] }),
  });
}

// The owner's reopen of a done or cancelled ticket, sent with the owner key
// the tab holds. The ticket returns to ready.
export function useReopenTicket(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ ticketId, reason }: { ticketId: string; reason: string }) =>
      tickets.reopen(slug, ticketId, reason),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["tickets", slug] }),
  });
}
