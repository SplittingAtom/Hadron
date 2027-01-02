import { useQuery } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { benchmarks } from "@/lib/api";

// How many results a trend line has.
const TREND = 20;

/** Counts, whether results are due, and what waits for the owner. */
export function useBenchmarkSummary(slug: string) {
  return useQuery({ queryKey: ["benchmarks", slug, "summary"], queryFn: () => benchmarks.summary(slug), enabled: !!slug });
}

// Nothing is read until the environment is known: the address names it, or the
// project's setting, which the summary has.

export function useBenchmarks(slug: string, environment?: string) {
  return useQuery({
    queryKey: ["benchmarks", slug, "list", environment],
    queryFn: () => benchmarks.listAll(slug, environment!, TREND),
    enabled: !!slug && !!environment,
  });
}

/** The newest runs in an environment, voided ones and history too. */
export function useBenchmarkRuns(slug: string, environment?: string) {
  return useQuery({
    queryKey: ["benchmarks", slug, "runs", environment],
    queryFn: () => benchmarks.runs(slug, environment!),
    enabled: !!slug && !!environment,
  });
}

export function useBenchmark(slug: string, ref: string, environment?: string) {
  return useQuery({
    queryKey: ["benchmarks", slug, "one", ref, environment],
    queryFn: () => benchmarks.get(slug, ref, environment!),
    enabled: !!slug && !!environment,
  });
}

export function useBenchmarkHistory(slug: string, ref: string, environment?: string) {
  return useQuery({
    queryKey: ["benchmarks", slug, "history", ref, environment],
    queryFn: () => benchmarks.history(slug, ref, environment!),
    enabled: !!slug && !!environment,
  });
}

/** The environment of the page is in its address. */
export function useEnvironment(fallback?: string) {
  const [address, setAddress] = useSearchParams();
  const asked = address.get("env");
  const change = (to: string) =>
    setAddress(
      (now) => {
        now.set("env", to);
        return now;
      },
      { replace: true },
    );
  return [asked || fallback, change] as const;
}
