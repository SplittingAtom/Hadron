import { Badge } from "@/components/ui/badge";
import { pill, ticketTypeTone } from "@/lib/tones";
import type { TicketType } from "@/lib/types";

const typeAbbrev: Record<TicketType, string> = {
  feature: "feat",
  enhancement: "enhance",
  optimization: "opt",
  bug: "bug",
};

export function TypeBadge({ type }: { type: TicketType }) {
  return (
    <Badge variant="secondary" className={pill[ticketTypeTone[type]]}>
      {typeAbbrev[type]}
    </Badge>
  );
}
