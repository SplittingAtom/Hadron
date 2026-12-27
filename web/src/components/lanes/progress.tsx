import { cn } from "@/lib/utils";
import { swatch, type Tone } from "@/lib/tones";

// A thin bar for a share of a whole. The numbers beside it say the same
// thing in text, so the bar itself is named for a screen reader and no more.
export function ProgressBar({
  percent,
  label,
  tone = "success",
  className,
}: {
  percent: number;
  label: string;
  tone?: Tone;
  className?: string;
}) {
  const value = Math.min(100, Math.max(0, Math.round(percent)));
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={value}
      className={cn("h-1.5 w-full overflow-hidden rounded bg-muted", className)}
    >
      <div className={cn("h-full rounded", swatch[tone])} style={{ width: `${value}%` }} />
    </div>
  );
}
