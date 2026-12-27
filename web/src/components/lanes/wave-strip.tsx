import { ProgressBar } from "@/components/lanes/progress";
import { waveProgress, words } from "@/lib/lanes";
import { waveStatusTone } from "@/lib/tones";
import type { WaveDetail } from "@/lib/types";

// The lane's waves in order, each as a small cell: its number, its status in
// words, how many of its tickets are done, and a bar for the same.
export function WaveStrip({ waves }: { waves: WaveDetail[] }) {
  if (waves.length === 0) {
    return <p className="text-sm text-muted-foreground">No waves planned yet.</p>;
  }
  return (
    <ol aria-label="Waves" className="flex flex-wrap gap-2">
      {waves.map((wave) => {
        const p = waveProgress(wave);
        const cancelled = wave.status === "cancelled";
        return (
          <li
            key={wave.id}
            title={wave.name ? `${wave.display_id}: ${wave.name}` : wave.display_id}
            className="w-28 rounded-md border bg-background px-2 py-1.5 text-xs"
          >
            <div className="flex items-baseline justify-between gap-2">
              <span className="font-mono font-medium">W{wave.seq}</span>
              <span className="tabular-nums text-muted-foreground">
                {p.done}/{p.tickets - p.cancelled}
              </span>
            </div>
            <div className={cancelled ? "text-muted-foreground line-through" : "text-muted-foreground"}>
              {words(wave.status)}
            </div>
            <ProgressBar
              percent={p.percent}
              tone={waveStatusTone[wave.status] ?? "neutral"}
              label={`${wave.display_id}: ${p.done} of ${p.tickets - p.cancelled} tickets done`}
              className="mt-1"
            />
          </li>
        );
      })}
    </ol>
  );
}
