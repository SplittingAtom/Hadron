import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { projects } from "@/lib/api";
import type { ApiKeyCreateRequest, ApiKeyUpdateRequest, ProjectCreateRequest, ProjectUpdateRequest } from "@/lib/types";

export function useProjects() {
  return useQuery({
    queryKey: ["projects"],
    queryFn: projects.list,
  });
}

export function useProject(slug: string) {
  return useQuery({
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
    onSuccess: () => qc.invalidateQueries({ queryKey: ["projects"] }),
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
