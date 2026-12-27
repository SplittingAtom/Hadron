import type { TicketStage } from "@/lib/types";

const stageLabels: Record<TicketStage, string> = {
  building: "building",
  in_ci: "in CI",
  in_review: "in review",
  in_merge_queue: "in merge queue",
  merged: "merged",
  deployed: "deployed",
  waiting_on_owner: "waiting on owner",
};

// A stage in words. One this build does not know is shown as the server
// spells it, with spaces.
export function stageLabel(stage: TicketStage): string {
  return stageLabels[stage] ?? stage.replace(/_/g, " ");
}
