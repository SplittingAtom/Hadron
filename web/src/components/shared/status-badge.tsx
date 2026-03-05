import { Badge } from "@/components/ui/badge";
import type { TicketStatus, SpecStatus } from "@/lib/types";

const ticketStatusColors: Record<TicketStatus, string> = {
  backlog: "bg-gray-100 text-gray-700",
  ready: "bg-blue-100 text-blue-700",
  assigned: "bg-indigo-100 text-indigo-700",
  in_progress: "bg-yellow-100 text-yellow-800",
  in_review: "bg-purple-100 text-purple-700",
  done: "bg-green-100 text-green-700",
  blocked: "bg-red-100 text-red-700",
  changes_requested: "bg-orange-100 text-orange-700",
};

const specStatusColors: Record<SpecStatus, string> = {
  draft: "bg-gray-100 text-gray-700",
  review: "bg-blue-100 text-blue-700",
  approved: "bg-green-100 text-green-700",
  in_progress: "bg-yellow-100 text-yellow-800",
  complete: "bg-emerald-100 text-emerald-700",
};

export function TicketStatusBadge({ status }: { status: TicketStatus }) {
  return (
    <Badge variant="secondary" className={ticketStatusColors[status]}>
      {status.replace(/_/g, " ")}
    </Badge>
  );
}

export function SpecStatusBadge({ status }: { status: SpecStatus }) {
  return (
    <Badge variant="secondary" className={specStatusColors[status]}>
      {status.replace(/_/g, " ")}
    </Badge>
  );
}
