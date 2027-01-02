import { Link } from "react-router-dom";
import type { Decision } from "@/lib/types";

/** What a question about a benchmark is about, as a link to its page. */
export function BenchmarkLink({ slug, decision, name }: { slug: string; decision: Decision; name?: string }) {
  const environment = decision.benchmark_environment;
  return (
    <Link
      to={`/projects/${slug}/benchmarks/${decision.benchmark_display_id}${environment ? `?env=${encodeURIComponent(environment)}` : ""}`}
      className="tap text-xs text-primary [overflow-wrap:anywhere] hover:underline"
    >
      {name ?? `Benchmark ${decision.benchmark_display_id}`}
      {environment && ` in ${environment}`}
    </Link>
  );
}
