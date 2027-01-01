import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { subProjects } from "@/lib/api";
import type { SubProjectCreateRequest, SubProjectUpdateRequest } from "@/lib/types";

export function useSubProjects(slug: string, enabled = true) {
  return useQuery({
    queryKey: ["sub-projects", slug],
    queryFn: () => subProjects.list(slug),
    enabled: !!slug && enabled,
  });
}

export function useCreateSubProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ slug, data }: { slug: string; data: SubProjectCreateRequest }) =>
      subProjects.create(slug, data),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["sub-projects", vars.slug] }),
  });
}

export function useUpdateSubProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      slug,
      subSlug,
      data,
    }: {
      slug: string;
      subSlug: string;
      data: SubProjectUpdateRequest;
    }) => subProjects.update(slug, subSlug, data),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["sub-projects", vars.slug] }),
  });
}

export function useDeleteSubProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ slug, subSlug }: { slug: string; subSlug: string }) =>
      subProjects.delete(slug, subSlug),
    onSuccess: (_d, vars) =>
      qc.invalidateQueries({ queryKey: ["sub-projects", vars.slug] }),
  });
}
