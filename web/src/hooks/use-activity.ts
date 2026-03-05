import { useQuery } from "@tanstack/react-query";
import { tickets } from "@/lib/api";
import type { ExecutionLogEntry, Ticket } from "@/lib/types";

// Aggregate activity from all recent tickets' execution logs
export function useActivity(slug: string) {
  const ticketsQuery = useQuery({
    queryKey: ["tickets", slug, { limit: "50" }],
    queryFn: () => tickets.list(slug, { limit: "50" }),
    enabled: !!slug,
  });

  return useQuery({
    queryKey: ["activity", slug],
    queryFn: async () => {
      const allTickets = ticketsQuery.data ?? [];
      const activeTickets = allTickets.filter((t: Ticket) =>
        ["assigned", "in_progress", "in_review"].includes(t.status),
      );

      const logs = await Promise.all(
        activeTickets.slice(0, 10).map(async (t: Ticket) => {
          try {
            const entries = await tickets.getLog(slug, t.id);
            return entries.map((e: ExecutionLogEntry) => ({ ...e, ticket: t }));
          } catch {
            return [];
          }
        }),
      );

      return logs
        .flat()
        .sort(
          (a: ExecutionLogEntry, b: ExecutionLogEntry) =>
            new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime(),
        );
    },
    enabled: !!slug && !!ticketsQuery.data,
    refetchInterval: 15000,
  });
}
