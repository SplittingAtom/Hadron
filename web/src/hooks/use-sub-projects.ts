import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { subProjects } from "@/lib/api";
import type { SubProject } from "@/lib/types";

export function useSubProjects(slug: string) {
  return useQuery({
    queryKey: ["sub-projects", slug],
    queryFn: () => subProjects.list(slug),
    enabled: !!slug,
  });
}

export function useCreateSubProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ slug, data }: { slug: string; data: Partial<SubProject> }) =>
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
      data: Partial<SubProject>;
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
