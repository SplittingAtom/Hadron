import { useQuery } from "@tanstack/react-query";
import { analytics } from "@/lib/api";

export function useAnalytics(slug: string, days?: number) {
  return useQuery({
    queryKey: ["analytics", slug, days],
    queryFn: () => analytics.summary(slug, days),
    enabled: !!slug,
  });
}
