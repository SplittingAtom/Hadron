import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { provisioningKeys } from "@/lib/api";
import type { ProvisioningKeyCreateRequest } from "@/lib/types";

const queryKey = ["provisioning-keys"];

export function useProvisioningKeys() {
  return useQuery({ queryKey, queryFn: provisioningKeys.list });
}

export function useCreateProvisioningKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (data: ProvisioningKeyCreateRequest) => provisioningKeys.create(data),
    onSuccess: () => qc.invalidateQueries({ queryKey }),
  });
}

export function useRevokeProvisioningKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => provisioningKeys.revoke(id),
    onSuccess: () => qc.invalidateQueries({ queryKey }),
  });
}
