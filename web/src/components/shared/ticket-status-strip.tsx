import { memo } from "react";
import { useNavigate } from "react-router-dom";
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
// a spec is, with each ticket's name under the pointer. A click on a square
// opens its ticket (and not the spec: it is taken before the card's own link).
// That is a shortcut for the pointer only, so the squares have no role and no
// tab stop, which would be hundreds on a page: the keyboard and a screen reader
// reach the same tickets as links on the spec's page. A page of specs has a
// square for every ticket, so typing on it does not render them again.
export const TicketStatusStrip = memo(function TicketStatusStrip({ tickets, slug }: { tickets: Ticket[]; slug: string }) {
  const navigate = useNavigate();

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
        <div role="img" aria-label={`Tickets: ${counts.join(", ")}`} className="flex max-w-md flex-wrap gap-0.5 pointer-coarse:gap-0">
          {sorted.map((t) => (
            <Tooltip key={t.id}>
              <TooltipTrigger asChild>
                <span
                  onClick={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    navigate(`/projects/${slug}/tickets/${t.display_id ?? t.id}`);
                  }}
                  className={`h-3.5 w-3.5 cursor-pointer rounded-sm transition-shadow hover:ring-2 hover:ring-ring pointer-coarse:size-6 pointer-coarse:bg-clip-content pointer-coarse:p-[5px] ${swatch[ticketStatusTone[t.status]]}`}
                />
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
