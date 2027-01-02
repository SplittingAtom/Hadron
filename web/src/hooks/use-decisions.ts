import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { decisions } from "@/lib/api";
import type { DecisionAnswerRequest, DecisionCreateRequest, DecisionListParams } from "@/lib/types";

// Every decision the filter selects, however many pages that takes. Without a
// status these are the current records, open and decided.
export function useDecisions(slug: string, params?: DecisionListParams, enabled = true) {
  return useQuery({
    queryKey: ["decisions", slug, "all", params],
    queryFn: () => decisions.listAll(slug, params),
    enabled: !!slug && enabled,
  });
}

// One decision with its history: the records it replaced.
export function useDecision(slug: string, decisionId: string, enabled = true) {
  return useQuery({
    queryKey: ["decisions", slug, "one", decisionId],
    queryFn: () => decisions.get(slug, decisionId),
    enabled: !!slug && !!decisionId && enabled,
  });
}

// A write to a decision changes the lists it is in and, when it is about a
// ticket, that ticket's log. A refused write is refreshed too: the usual
// refusal is that someone else answered first.
function useRefresh() {
  const qc = useQueryClient();
  return (slug: string) => {
    qc.invalidateQueries({ queryKey: ["decisions", slug] });
    qc.invalidateQueries({ queryKey: ["tickets", slug] });
    // Hadron carries out an answer about a benchmark.
    qc.invalidateQueries({ queryKey: ["benchmarks", slug] });
  };
}

export function useAskDecision() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({ slug, data }: { slug: string; data: DecisionCreateRequest }) =>
      decisions.create(slug, data),
    onSettled: (_d, _e, vars) => refresh(vars.slug),
  });
}

export function useAnswerDecision() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: ({
      slug,
      decisionId,
      data,
      asOwner,
    }: {
      slug: string;
      decisionId: string;
      data: DecisionAnswerRequest;
      asOwner?: boolean;
    }) => decisions.answer(slug, decisionId, data, asOwner),
    onSettled: (_d, _e, vars) => refresh(vars.slug),
  });
}
