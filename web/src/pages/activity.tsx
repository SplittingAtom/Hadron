import { useParams, Link } from "react-router-dom";
import { usePageTitle } from "@/hooks/use-page-title";
import { useTickets } from "@/hooks/use-tickets";
import { Card, CardContent } from "@/components/ui/card";
import { ErrorMessage } from "@/components/shared/error-message";
import { ScrollArea } from "@/components/ui/scroll-area";
import { TicketStatusBadge } from "@/components/shared/status-badge";
import { CostDisplay } from "@/components/shared/cost-display";
import { Activity as ActivityIcon, Bot } from "lucide-react";
import { formatDistanceToNow } from "date-fns";
import type { Ticket, TicketListParams } from "@/lib/types";

// The feed is the tickets changed most recently. The server sorts and cuts
// the list, so the page reads one page however many tickets the project has.
const feedParams: TicketListParams = { sort: "updated_at", order: "desc", per_page: "50" };

export function ActivityPage() {
  usePageTitle("Activity");
  const { slug } = useParams<{ slug: string }>();
  const { data: feedTickets, isLoading, error, refetch } = useTickets(slug!, feedParams);

  if (isLoading) return <p className="text-muted-foreground">Loading activity...</p>;
  if (error && !feedTickets) return <ErrorMessage message={error.message} onRetry={() => refetch()} />;

  const feed = feedTickets ?? [];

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
            <ScrollArea label="Activity" className="h-[600px]">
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
      className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 px-4 py-3 hover:bg-accent"
    >
      <div className="flex min-w-0 flex-1 basis-80 flex-wrap items-center gap-x-3 gap-y-1">
        <span className="text-xs text-muted-foreground">
          {formatDistanceToNow(new Date(ticket.updated_at), { addSuffix: true })}
        </span>
        {ticket.assigned_to && (
          <span className="flex min-w-0 items-center gap-1 text-xs [overflow-wrap:anywhere]">
            <Bot className="h-3 w-3 shrink-0" />
            {ticket.assigned_to}
          </span>
        )}
        {ticket.display_id && (
          <span className="font-mono text-xs text-muted-foreground">{ticket.display_id}</span>
        )}
        <span className="min-w-0 text-sm [overflow-wrap:anywhere]">{ticket.title}</span>
      </div>
      <div className="flex items-center gap-2">
        <CostDisplay cost={ticket.cost} />
        <TicketStatusBadge status={ticket.status} />
      </div>
    </Link>
  );
}
