import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { specs } from "@/lib/api";
import type { Spec } from "@/lib/types";

export function useSpecs(slug: string, params?: Record<string, string>) {
  return useQuery({
    queryKey: ["specs", slug, params],
    queryFn: () => specs.list(slug, params),
    enabled: !!slug,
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
    mutationFn: ({ slug, data }: { slug: string; data: Partial<Spec> }) =>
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
      data: Partial<Spec>;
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
      status: string;
      approvedBy?: string;
    }) => specs.transition(slug, specId, status, approvedBy),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["specs", vars.slug] }),
  });
}
