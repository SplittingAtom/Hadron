import { useParams, Link } from "react-router-dom";
import { useTickets } from "@/hooks/use-tickets";
import { Card, CardContent } from "@/components/ui/card";
import { ScrollArea } from "@/components/ui/scroll-area";
import { TicketStatusBadge } from "@/components/shared/status-badge";
import { CostDisplay } from "@/components/shared/cost-display";
import { Activity as ActivityIcon, Bot } from "lucide-react";
import { formatDistanceToNow } from "date-fns";
import type { Ticket } from "@/lib/types";

export function ActivityPage() {
  const { slug } = useParams<{ slug: string }>();
  const { data: allTickets, isLoading } = useTickets(slug!);

  if (isLoading) return <p className="text-muted-foreground">Loading activity...</p>;

  const ticketList = allTickets ?? [];

  // Build a feed from ticket state: recently updated tickets sorted by time
  const feed = [...ticketList]
    .sort(
      (a, b) =>
        new Date(b.updated_at).getTime() - new Date(a.updated_at).getTime(),
    )
    .slice(0, 50);

  return (
    <div className="space-y-4">
      <div className="flex items-center gap-2">
        <ActivityIcon className="h-5 w-5" />
        <h2 className="text-xl font-semibold">Agent Activity</h2>
      </div>

      <Card>
        <CardContent className="p-0">
          {feed.length === 0 ? (
            <div className="py-12 text-center">
              <p className="text-muted-foreground">No activity yet.</p>
            </div>
          ) : (
            <ScrollArea className="h-[600px]">
              <div className="divide-y">
                {feed.map((ticket) => (
                  <ActivityRow key={ticket.id} ticket={ticket} slug={slug!} />
                ))}
              </div>
            </ScrollArea>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

function ActivityRow({ ticket, slug }: { ticket: Ticket; slug: string }) {
  return (
    <Link
      to={`/projects/${slug}/tickets/${ticket.display_id ?? ticket.id}`}
      className="flex items-center justify-between px-4 py-3 hover:bg-accent"
    >
      <div className="flex items-center gap-3">
        <span className="text-xs text-muted-foreground">
          {formatDistanceToNow(new Date(ticket.updated_at), { addSuffix: true })}
        </span>
        {ticket.assigned_to && (
          <span className="flex items-center gap-1 text-xs">
            <Bot className="h-3 w-3" />
            {ticket.assigned_to}
          </span>
        )}
        {ticket.display_id && (
          <span className="font-mono text-xs text-muted-foreground">{ticket.display_id}</span>
        )}
        <span className="text-sm">{ticket.title}</span>
      </div>
      <div className="flex items-center gap-2">
        <CostDisplay cost={ticket.cost} />
        <TicketStatusBadge status={ticket.status} />
      </div>
    </Link>
  );
}
