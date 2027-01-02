import { useId, useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { useBenchmark } from "@/hooks/use-benchmarks";
import { problemText } from "@/lib/benchmarks";
import { ago } from "@/lib/lanes";
import type { Benchmark, Decision } from "@/lib/types";

/**
 * A question about a benchmark in one row, that opens to all of it: what is
 * wrong, where, and since when. An answer that was begun stays while it is shut.
 */
export function QuestionRow({
  slug,
  questionKey,
  benchmark,
  environment,
  proposal,
  since,
  startOpen,
  children,
}: {
  slug: string;
  questionKey: string;
  benchmark: Benchmark;
  // Left out for a proposal that is not about one environment.
  environment?: string;
  proposal?: Decision["benchmark_proposal"];
  since: string;
  startOpen: boolean;
  children: ReactNode;
}) {
  const id = useId();
  const [open, setOpen] = useState(startOpen);
  const [opened, setOpened] = useState(startOpen);
  // The page lists one environment; the question may be about another.
  const elsewhere = environment !== undefined && environment !== benchmark.environment;
  const other = useBenchmark(slug, benchmark.display_id, elsewhere ? environment : undefined);
  const about = elsewhere ? other.data : benchmark;
  const Chevron = open ? ChevronDown : ChevronRight;
  return (
    <li className="py-1">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => {
          setOpen(!open);
          setOpened(true);
        }}
        className="flex w-full min-w-0 items-start gap-2 rounded-md px-1 py-2 text-left text-sm hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring"
      >
        <Chevron aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
        <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-3 gap-y-0.5 [overflow-wrap:anywhere]">
          <span className="font-mono text-xs font-semibold">{questionKey}</span>{" "}
          <span className="font-medium">{benchmark.name}</span>{" "}
          <span className="tabular-nums">{about ? problemText(about, proposal) : other.error ? "" : "Loading..."}</span>{" "}
          <span className="text-xs text-muted-foreground md:ml-auto">
            {environment && `${environment}, `}
            {ago(since)}
          </span>
        </span>
      </button>
      <div id={id} hidden={!open} className="pt-1 pb-2">
        {opened && children}
      </div>
    </li>
  );
}
