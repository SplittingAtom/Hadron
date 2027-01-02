import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { projects } from "@/lib/api";
import type { ApiKeyCreateRequest, ApiKeyUpdateRequest, ProjectCreateRequest, ProjectUpdateRequest } from "@/lib/types";

export function useProjects(enabled = true) {
  return useQuery({
    enabled,
    queryKey: ["projects"],
    queryFn: projects.list,
  });
}

export function useArchivedProjects(enabled: boolean) {
  return useQuery({ queryKey: ["projects", "", "archived"], queryFn: projects.listArchived, enabled });
}

/** Archives the project, or restores it with false. */
export function useArchiveProject(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (archived: boolean) => projects.setArchived(slug, archived),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["projects"] }),
  });
}

/** Deletes the archived project; its argument is the name the person typed. */
export function useDeleteProject(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => projects.delete(slug, name),
    onSuccess: () => qc.removeQueries({ queryKey: ["projects"] }),
  });
}

/** staleTime: how old an answer may be, in ms, for a part of a page that opens after it. */
export function useProject(slug: string, staleTime?: number) {
  return useQuery({
    staleTime,
    queryKey: ["projects", slug],
    queryFn: () => projects.get(slug),
    enabled: !!slug,
  });
}

export function useCreateProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: ProjectCreateRequest) => projects.create(data),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["projects"] }),
  });
}

export function useUpdateProject(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: ProjectUpdateRequest) => projects.update(slug, data),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["projects"] });
      // Whether a project needs benchmarks is a setting.
      qc.invalidateQueries({ queryKey: ["benchmarks", slug] });
    },
  });
}

export function useProjectKeys(slug: string, enabled = true) {
  return useQuery({
    queryKey: ["projects", slug, "keys"],
    queryFn: () => projects.listKeys(slug),
    enabled: enabled && !!slug,
  });
}

export function useCreateKey(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: ApiKeyCreateRequest) => projects.createKey(slug, data),
    onSuccess: () =>
      qc.invalidateQueries({ queryKey: ["projects", slug, "keys"] }),
  });
}

export function useUpdateKey(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...data }: ApiKeyUpdateRequest & { id: string }) => projects.updateKey(slug, id, data),
    onSuccess: () =>
      qc.invalidateQueries({ queryKey: ["projects", slug, "keys"] }),
  });
}

export function useRotateKey(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (keyId: string) => projects.rotateKey(slug, keyId),
    onSuccess: () =>
      qc.invalidateQueries({ queryKey: ["projects", slug, "keys"] }),
  });
}

export function useDeleteKey(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (keyId: string) => projects.deleteKey(slug, keyId),
    onSuccess: () =>
      qc.invalidateQueries({ queryKey: ["projects", slug, "keys"] }),
  });
}

// The owner's change to the agent cap of new lanes, sent with the owner key
// the tab holds.
export function useSetDefaultAgentCap(slug: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (cap: number) => projects.setDefaultAgentCap(slug, cap),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["projects"] }),
  });
}
