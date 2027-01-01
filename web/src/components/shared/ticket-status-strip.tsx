import { memo } from "react";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { swatch, ticketStatusTone } from "@/lib/tones";
import type { Ticket, TicketStatus } from "@/lib/types";

// Workflow-progress order so the strip reads left-to-right as "most done first".
const statusOrder: Record<TicketStatus, number> = {
  done: 0,
  in_review: 1,
  in_progress: 2,
  assigned: 3,
  changes_requested: 4,
  blocked: 5,
  ready: 6,
  backlog: 7,
  cancelled: 8,
};

// TicketStatusStrip draws one colored square per ticket: a picture of how far
// a spec is, with each ticket's name under the pointer. It is no control. The
// card it stands in opens the spec, whose page lists the same tickets as links.
// A page of specs has a square for every ticket, so typing on it does not
// render them again.
export const TicketStatusStrip = memo(function TicketStatusStrip({ tickets }: { tickets: Ticket[] }) {
  if (!tickets.length) return null;

  const sorted = [...tickets].sort(
    (a, b) => statusOrder[a.status] - statusOrder[b.status],
  );
  const counts = Object.keys(statusOrder)
    .map((status) => ({ status, n: tickets.filter((t) => t.status === status).length }))
    .filter(({ n }) => n > 0)
    .map(({ status, n }) => `${n} ${status.replace(/_/g, " ")}`);
  const done = tickets.filter((t) => t.status === "done").length;
  // A cancelled ticket is not work still to do, so it is not counted in the total.
  const planned = tickets.filter((t) => t.status !== "cancelled").length;

  return (
    <TooltipProvider delayDuration={150}>
      <div className="flex items-center gap-2">
        <div role="img" aria-label={`Tickets: ${counts.join(", ")}`} className="flex max-w-md flex-wrap gap-0.5">
          {sorted.map((t) => (
            <Tooltip key={t.id}>
              <TooltipTrigger asChild>
                <span className={`h-3.5 w-3.5 rounded-sm ${swatch[ticketStatusTone[t.status]]}`} />
              </TooltipTrigger>
              <TooltipContent>
                <span className="font-mono">{t.display_id ?? t.id.slice(0, 8)}</span>
                {" "}[{t.status.replace(/_/g, " ")}] {t.title}
              </TooltipContent>
            </Tooltip>
          ))}
        </div>
        <span className="whitespace-nowrap text-xs text-muted-foreground">
          {done}/{planned} done
        </span>
      </div>
    </TooltipProvider>
  );
});
