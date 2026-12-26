import { priorityTone, swatch } from "@/lib/tones";
import type { PriorityLevel } from "@/lib/types";

const config: Record<PriorityLevel, { dots: number; label: string }> = {
  critical: { dots: 4, label: "Critical" },
  high: { dots: 3, label: "High" },
  medium: { dots: 2, label: "Medium" },
  low: { dots: 1, label: "Low" },
};

export function PriorityIndicator({ priority }: { priority: PriorityLevel }) {
  const { dots, label } = config[priority];
  const color = swatch[priorityTone[priority]];
  return (
    <div className="flex items-center gap-1" title={label}>
      {[1, 2, 3, 4].map((i) => (
        <span
          key={i}
          className={`inline-block h-2 w-2 rounded-full ${i <= dots ? color : "bg-muted"}`}
        />
      ))}
      <span className="ml-1 text-xs text-muted-foreground">{label.toLowerCase()}</span>
    </div>
  );
}
