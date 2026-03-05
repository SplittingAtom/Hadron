import type { PriorityLevel } from "@/lib/types";

const config: Record<PriorityLevel, { dots: number; color: string; label: string }> = {
  critical: { dots: 4, color: "bg-red-500", label: "Critical" },
  high: { dots: 3, color: "bg-orange-500", label: "High" },
  medium: { dots: 2, color: "bg-yellow-500", label: "Medium" },
  low: { dots: 1, color: "bg-gray-400", label: "Low" },
};

export function PriorityIndicator({ priority }: { priority: PriorityLevel }) {
  const { dots, color, label } = config[priority];
  return (
    <div className="flex items-center gap-1" title={label}>
      {[1, 2, 3, 4].map((i) => (
        <span
          key={i}
          className={`inline-block h-2 w-2 rounded-full ${i <= dots ? color : "bg-gray-200"}`}
        />
      ))}
      <span className="ml-1 text-xs text-muted-foreground">{label.toLowerCase()}</span>
    </div>
  );
}
