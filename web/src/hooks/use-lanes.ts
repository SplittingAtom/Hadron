import { keepPreviousData, useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { decisions, gates, lanes, runs } from "@/lib/api";
import { LANE_REFRESH_MS } from "@/lib/lanes";
import type { AcceptanceResult, DecisionListParams, GateDecideRequest, LaneListParams, RunListParams } from "@/lib/types";

// The lane pages show work in progress, so their queries ask again every
// LANE_REFRESH_MS while the tab is visible and stop while it is hidden.
const live = { refetchInterval: LANE_REFRESH_MS, refetchIntervalInBackground: false } as const;

// Every lane of the project the filter selects.
export function useLanes(slug: string, params?: LaneListParams) {
  return useQuery({
    queryKey: ["lanes", slug, "all", params],
    queryFn: () => lanes.listAll(slug, params),
    enabled: !!slug,
    ...live,
  });
}

const laneQuery = (slug: string, laneId: string) => ({
  queryKey: ["lanes", slug, "one", laneId],
  queryFn: () => lanes.get(slug, laneId),
  enabled: !!slug && !!laneId,
  ...live,
});

// One lane with its waves, gates and deploys, by display id or UUID.
export function useLane(slug: string, laneId: string) {
  return useQuery(laneQuery(slug, laneId));
}

// Several lanes with their waves, gates and deploys: one request each, in
// the order of laneIds.
export function useLaneDetails(slug: string, laneIds: string[]) {
  return useQueries({ queries: laneIds.map((id) => laneQuery(slug, id)) });
}

// One page of a lane's log, newest first. The page shown stays up while the
// next one loads.
export function useLaneLog(slug: string, laneId: string, page: number, perPage: number) {
  return useQuery({
    queryKey: ["lanes", slug, "log", laneId, page, perPage],
    queryFn: () => lanes.log(slug, laneId, { page: String(page), per_page: String(perPage) }),
    enabled: !!slug && !!laneId,
    placeholderData: keepPreviousData,
    ...live,
  });
}

// Every agent run the filter selects.
export function useRuns(slug: string, params?: RunListParams, enabled = true) {
  return useQuery({
    queryKey: ["runs", slug, "all", params],
    queryFn: () => runs.listAll(slug, params),
    enabled: !!slug && enabled,
    ...live,
  });
}

// The decisions the filter selects, kept fresh like the rest of a lane page.
// It shares its cache with useDecisions.
export function useLiveDecisions(slug: string, params?: DecisionListParams) {
  return useQuery({
    queryKey: ["decisions", slug, "all", params],
    queryFn: () => decisions.listAll(slug, params),
    enabled: !!slug,
    ...live,
  });
}

// The owner's decision on a submitted gate, sent with the owner key the tab
// holds. A decision moves the gate and its lane, so every read of the
// project's lanes is asked for again before the mutation settles: the page
// shows the result without a reload.
export function useDecideGate(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ gateId, data }: { gateId: string; data: GateDecideRequest }) => gates.decide(slug, gateId, data),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["lanes", slug] }),
  });
}

// What a person found when they tried a user acceptance item; no result takes
// the mark back. The lanes are read again even when it is refused: the gate
// may have been withdrawn or submitted again meanwhile.
export function useMarkAcceptance(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ itemId, submission, result, note }: MarkAcceptance) =>
      result
        ? gates.mark(slug, itemId, note ? { submission, result, note } : { submission, result })
        : gates.clearMark(slug, itemId, submission),
    onSettled: () => qc.invalidateQueries({ queryKey: ["lanes", slug] }),
  });
}

interface MarkAcceptance {
  itemId: string;
  submission: number;
  result: AcceptanceResult | null;
  note?: string;
}

// The owner's change to a lane's agent cap, sent with the owner key.
export function useSetLaneAgentCap(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ laneId, cap }: { laneId: string; cap: number }) => lanes.setAgentCap(slug, laneId, cap),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["lanes", slug] }),
  });
}
