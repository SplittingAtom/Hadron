import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { audit } from "@/lib/api";
import type { AuditFilter } from "@/lib/types";

/** A page of the audit log: a project's, or everything without a slug. */
export function useAudit(slug: string | undefined, filter: AuditFilter, page: number) {
  return useQuery({
    queryKey: ["audit", slug ?? "", filter, page],
    queryFn: () => audit.list(slug, filter, page),
    placeholderData: keepPreviousData,
    staleTime: 0,
  });
}
