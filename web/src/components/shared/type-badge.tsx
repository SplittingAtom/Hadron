import { Badge } from "@/components/ui/badge";
import type { TicketType } from "@/lib/types";

const typeColors: Record<TicketType, string> = {
  feature: "bg-purple-100 text-purple-700",
  enhancement: "bg-blue-100 text-blue-700",
  optimization: "bg-cyan-100 text-cyan-700",
  bug: "bg-red-100 text-red-700",
};

const typeAbbrev: Record<TicketType, string> = {
  feature: "feat",
  enhancement: "enhance",
  optimization: "opt",
  bug: "bug",
};

export function TypeBadge({ type }: { type: TicketType }) {
  return (
    <Badge variant="secondary" className={typeColors[type]}>
      {typeAbbrev[type]}
    </Badge>
  );
}
