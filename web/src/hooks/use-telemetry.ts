import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { telemetry } from "@/lib/api";
import { LANE_REFRESH_MS } from "@/lib/lanes";

// Telemetry is read like the rest of the lane pages: again every
// LANE_REFRESH_MS while the tab is visible, not at all while it is hidden.
const live = { refetchInterval: LANE_REFRESH_MS, refetchIntervalInBackground: false } as const;

// One lane's telemetry over its whole life, by display id or UUID.
export function useLaneTelemetry(slug: string, laneId: string) {
  return useQuery({
    queryKey: ["telemetry", slug, "lane", laneId],
    queryFn: () => telemetry.lane(slug, laneId),
    enabled: !!slug && !!laneId,
    ...live,
  });
}

// The project's telemetry over the last `days` days. The figures of the
// range shown stay up while another range loads.
export function useProjectTelemetry(slug: string, days: number) {
  return useQuery({
    queryKey: ["telemetry", slug, "project", days],
    queryFn: () => telemetry.project(slug, days),
    enabled: !!slug,
    placeholderData: keepPreviousData,
    ...live,
  });
}
