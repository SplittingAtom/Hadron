import { Workflow } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import { stageLabel } from "@/lib/stage";
import { pill, stageTone } from "@/lib/tones";
import type { TicketStage } from "@/lib/types";

// Where a ticket stands in the pipeline. The server derives the stage from
// the ticket's milestone events and open decisions; nothing here sets it. A
// ticket with no stage gets no badge. The icon tells it apart from the status
// badge, which can read the same ("in review").
export function StageBadge({ stage, className }: { stage?: TicketStage; className?: string }) {
  if (!stage) return null;
  const label = stageLabel(stage);
  return (
    <Badge
      variant="outline"
      aria-label={`Stage: ${label}`}
      title={`Stage: ${label}. Derived from the ticket's milestone events and open decisions.`}
      className={cn("shrink-0 gap-1 text-xs", pill[stageTone[stage] ?? "neutral"], className)}
    >
      <Workflow aria-hidden className="h-3 w-3" />
      {label}
    </Badge>
  );
}
