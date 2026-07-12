import { useNavigate } from "react-router-dom";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import type { Ticket, TicketStatus } from "@/lib/types";

const stripColors: Record<TicketStatus, string> = {
  backlog: "bg-gray-400 dark:bg-gray-500",
  ready: "bg-blue-500",
  assigned: "bg-indigo-500",
  in_progress: "bg-yellow-500",
  in_review: "bg-purple-500",
  done: "bg-green-500",
  blocked: "bg-red-500",
  changes_requested: "bg-orange-500",
};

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
};

// TicketStatusStrip renders one colored square per ticket. Hover shows the
// ticket; click navigates to it (works inside a parent Link — the click is
// intercepted before the card's navigation fires).
export function TicketStatusStrip({ tickets, slug }: { tickets: Ticket[]; slug: string }) {
  const navigate = useNavigate();

  if (!tickets.length) return null;

  const sorted = [...tickets].sort(
    (a, b) => statusOrder[a.status] - statusOrder[b.status],
  );
  const done = tickets.filter((t) => t.status === "done").length;

  return (
    <TooltipProvider delayDuration={150}>
      <div className="flex items-center gap-2">
        <div className="flex max-w-md flex-wrap gap-0.5">
          {sorted.map((t) => (
            <Tooltip key={t.id}>
              <TooltipTrigger asChild>
                <span
                  role="link"
                  tabIndex={0}
                  aria-label={`${t.display_id ?? t.id.slice(0, 8)}: ${t.title} (${t.status})`}
                  onClick={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    navigate(`/projects/${slug}/tickets/${t.display_id ?? t.id}`);
                  }}
                  className={`h-3.5 w-3.5 cursor-pointer rounded-sm transition-shadow hover:ring-2 hover:ring-ring ${stripColors[t.status]}`}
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
          {done}/{tickets.length} done
        </span>
      </div>
    </TooltipProvider>
  );
}
