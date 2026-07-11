import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { suggestions } from "@/lib/api";

export function useSuggestions(params?: Record<string, string>) {
  return useQuery({
    queryKey: ["suggestions", params],
    queryFn: () => suggestions.list(params),
  });
}

export function useCreateSuggestion() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: { project_slug: string; body: string; author?: string }) =>
      suggestions.create(data),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["suggestions"] }),
  });
}

export function useUpdateSuggestionStatus() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, status }: { id: string; status: string }) =>
      suggestions.updateStatus(id, status),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["suggestions"] }),
  });
}
