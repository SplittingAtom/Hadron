import { Badge } from "@/components/ui/badge";
import { pill, specStatusTone, ticketStatusTone } from "@/lib/tones";
import type { TicketStatus, SpecStatus } from "@/lib/types";

export function TicketStatusBadge({ status }: { status: TicketStatus }) {
  return (
    <Badge variant="secondary" className={pill[ticketStatusTone[status]]}>
      {status.replace(/_/g, " ")}
    </Badge>
  );
}

export function SpecStatusBadge({ status }: { status: SpecStatus }) {
  return (
    <Badge variant="secondary" className={pill[specStatusTone[status]]}>
      {status.replace(/_/g, " ")}
    </Badge>
  );
}
