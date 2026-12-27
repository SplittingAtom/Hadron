import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import { logKindTone, pill } from "@/lib/tones";
import type { LogKind } from "@/lib/types";

// Labels a log entry that is more than a plain note. Most entries are info,
// and those get no label, so the ones that matter stand out.
export function LogKindBadge({ kind }: { kind?: LogKind }) {
  if (!kind || kind === "info") return null;
  return (
    <Badge variant="outline" className={cn("shrink-0 text-xs", pill[logKindTone[kind] ?? "neutral"])}>
      {kind.replace(/_/g, " ")}
    </Badge>
  );
}
