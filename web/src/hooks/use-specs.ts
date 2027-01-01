import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { specs } from "@/lib/api";
import type { SpecCreateRequest, SpecListParams, SpecStatus, SpecUpdateRequest } from "@/lib/types";

// Every spec the filter selects, however many pages that takes: the pages
// that list specs or offer one to choose need the whole set. The list carries
// every spec's text, so a page asks for it only while it shows it.
export function useSpecs(slug: string, params?: SpecListParams, enabled = true) {
  return useQuery({
    queryKey: ["specs", slug, "all", params],
    queryFn: () => specs.listAll(slug, params),
    enabled: !!slug && enabled,
  });
}

export function useSpec(slug: string, specId: string) {
  return useQuery({
    queryKey: ["specs", slug, specId],
    queryFn: () => specs.get(slug, specId),
    enabled: !!slug && !!specId,
  });
}

export function useSpecTickets(slug: string, specId: string) {
  return useQuery({
    queryKey: ["specs", slug, specId, "tickets"],
    queryFn: () => specs.listTickets(slug, specId),
    enabled: !!slug && !!specId,
  });
}

export function useCreateSpec() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ slug, data }: { slug: string; data: SpecCreateRequest }) =>
      specs.create(slug, data),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["specs", vars.slug] }),
  });
}

export function useUpdateSpec() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      slug,
      specId,
      data,
    }: {
      slug: string;
      specId: string;
      data: SpecUpdateRequest;
    }) => specs.update(slug, specId, data),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["specs", vars.slug] }),
  });
}

export function useTransitionSpec() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      slug,
      specId,
      status,
      approvedBy,
    }: {
      slug: string;
      specId: string;
      status: SpecStatus;
      approvedBy?: string;
    }) => specs.transition(slug, specId, status, approvedBy),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["specs", vars.slug] }),
  });
}
