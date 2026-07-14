import { useQuery } from "@tanstack/react-query";
import { activity } from "@/lib/api";

// Cross-project agent activity feed with automatic polling.
export function useGlobalActivity(refetchInterval: number | false, limit = 50) {
  return useQuery({
    queryKey: ["global-activity", limit],
    queryFn: () => activity.feed(limit),
    refetchInterval,
    refetchIntervalInBackground: false,
  });
}
