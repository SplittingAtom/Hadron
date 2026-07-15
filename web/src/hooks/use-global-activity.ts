import { useQuery } from "@tanstack/react-query";
import { activity } from "@/lib/api";

// Cross-project agent activity feed with automatic polling. When `projects` is
// provided the feed is restricted to those project slugs (undefined = all).
export function useGlobalActivity(
  refetchInterval: number | false,
  projects?: string[],
  limit = 50,
) {
  return useQuery({
    queryKey: ["global-activity", limit, projects ?? "all"],
    queryFn: () => activity.feed(limit, projects),
    refetchInterval,
    refetchIntervalInBackground: false,
  });
}
