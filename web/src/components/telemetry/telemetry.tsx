import { lazy, Suspense, useState } from "react";
import { Activity } from "lucide-react";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { ErrorMessage } from "@/components/shared/error-message";
import { Loading } from "@/components/shared/loading";
import { useLaneTelemetry, useProjectTelemetry } from "@/hooks/use-telemetry";
import { PROJECT_TELEMETRY_REFRESH_MS } from "@/lib/lanes";
import type { Telemetry } from "@/lib/types";

// The charts are in a part of the build that is fetched the first time
// telemetry is shown, so the other pages do not carry them.
const TelemetryView = lazy(() => import("@/components/telemetry/telemetry-view"));

const RANGES = [
  [7, "7 days"],
  [14, "14 days"],
  [30, "30 days"],
  [90, "90 days"],
  [365, "1 year"],
] as const;

interface Read {
  data?: Telemetry;
  isLoading: boolean;
  error: Error | null;
  refetch: () => unknown;
}

// What is shown for one read of telemetry: a wait, a failure that can be
// retried, or the figures. Figures already shown stay up when a later read
// fails, with a line that says so.
function Shown({ slug, read, dimmed }: { slug: string; read: Read; dimmed?: boolean }) {
  if (read.data) {
    return (
      <div className="space-y-4">
        {read.error && (
          <p role="alert" className="text-sm text-status-error">
            The telemetry could not be refreshed: {read.error.message}. The figures below are the last ones read.
          </p>
        )}
        <Suspense fallback={<Loading message="Loading charts..." />}>
          <div className={dimmed ? "opacity-60 transition-opacity" : "transition-opacity"} aria-busy={dimmed}>
            <TelemetryView slug={slug} data={read.data} />
          </div>
        </Suspense>
      </div>
    );
  }
  if (read.error) {
    return (
      <ErrorMessage
        message={`The telemetry could not be read: ${read.error.message}`}
        onRetry={() => read.refetch()}
      />
    );
  }
  return <Loading message="Loading telemetry..." />;
}

// The Telemetry tab of a lane's page: the lane over its whole life.
export function LaneTelemetry({ slug, laneId }: { slug: string; laneId: string }) {
  const read = useLaneTelemetry(slug, laneId);
  return <Shown slug={slug} read={read} />;
}

// Telemetry for the whole project on the Lanes page, over a range of days
// the reader picks.
export function ProjectTelemetry({ slug }: { slug: string }) {
  const [days, setDays] = useState(30);
  const read = useProjectTelemetry(slug, days);
  return (
    <section aria-labelledby="project-telemetry" className="space-y-4 pt-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <Activity aria-hidden className="h-5 w-5" />
          <h2 id="project-telemetry" className="text-xl font-semibold">
            Telemetry for the project
          </h2>
          <span className="text-xs text-muted-foreground">Refreshes every {PROJECT_TELEMETRY_REFRESH_MS / 1000} seconds</span>
        </div>
        <Select value={String(days)} onValueChange={(v) => setDays(Number(v))}>
          <SelectTrigger className="w-32" aria-label="Range of days">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {RANGES.map(([value, label]) => (
              <SelectItem key={value} value={String(value)}>
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <Shown slug={slug} read={read} dimmed={read.isPlaceholderData} />
    </section>
  );
}
