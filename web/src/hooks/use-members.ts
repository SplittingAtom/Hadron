import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { members } from "@/lib/api";
import type { MemberAddRequest, ProjectRole } from "@/lib/types";

export function useMembers(slug: string) {
  return useQuery({ queryKey: ["projects", slug, "members"], queryFn: () => members.list(slug) });
}

/** People and groups in Catalyst; the server searches from two characters on. */
export function useMemberSearch(slug: string, q: string) {
  return useQuery({
    queryKey: ["projects", slug, "member-search", q],
    queryFn: () => members.search(slug, q),
    enabled: q.length >= 2,
    staleTime: 30_000,
    retry: false,
  });
}

// A change can be to the person's own role, which every page of the project
// goes by, so all of it is read again.
function useMemberChange<T>(change: (what: T) => Promise<unknown>) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: change, onSuccess: () => qc.invalidateQueries({ queryKey: ["projects"] }) });
}

export const useAddMember = (slug: string) =>
  useMemberChange((data: MemberAddRequest) => members.add(slug, data));

export const useSetMemberRole = (slug: string) =>
  useMemberChange(({ id, role }: { id: string; role: ProjectRole }) => members.setRole(slug, id, role));

export const useRemoveMember = (slug: string) => useMemberChange((id: string) => members.remove(slug, id));
