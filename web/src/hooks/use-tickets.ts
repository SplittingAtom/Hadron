import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { tickets } from "@/lib/api";
import type { PaginatedData } from "@/lib/api";
import type { Ticket, TicketUpdate } from "@/lib/types";

export function useTickets(slug: string, params?: Record<string, string>) {
  return useQuery({
    queryKey: ["tickets", slug, params],
    queryFn: () => tickets.list(slug, params),
    enabled: !!slug,
  });
}

// Every ticket of the project, however many pages that takes.
export function useAllTickets(slug: string) {
  return useQuery({
    queryKey: ["tickets", slug, "all"],
    queryFn: () => tickets.listAll(slug),
    enabled: !!slug,
  });
}

export function useTicketsPaginated(slug: string, params?: Record<string, string>) {
  return useQuery<PaginatedData<Ticket>>({
    queryKey: ["tickets-paginated", slug, params],
    queryFn: () => tickets.listPaginated(slug, params),
    enabled: !!slug,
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
    mutationFn: ({ slug, data }: { slug: string; data: Partial<Ticket> }) =>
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
      data: TicketUpdate;
    }) => tickets.update(slug, ticketId, data),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["tickets", vars.slug] }),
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
      status: string;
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
