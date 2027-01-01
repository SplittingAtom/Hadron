import { keepPreviousData, useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { suggestions } from "@/lib/api";
import type { Suggestion, SuggestionCreateRequest } from "@/lib/types";

// One page of the suggestions, newest first. What is shown stays up while the
// next page or another status loads.
export function useSuggestions(params: { status?: Suggestion["status"]; page: string }) {
  return useQuery({
    queryKey: ["suggestions", params],
    queryFn: () => suggestions.list(params),
    placeholderData: keepPreviousData,
  });
}

export function useCreateSuggestion() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: SuggestionCreateRequest) =>
      suggestions.create(data),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["suggestions"] }),
  });
}

export function useUpdateSuggestionStatus() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, status }: { id: string; status: Suggestion["status"] }) =>
      suggestions.updateStatus(id, status),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["suggestions"] }),
  });
}
