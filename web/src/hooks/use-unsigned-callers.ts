import { useQuery } from "@tanstack/react-query";
import { unsignedCallers } from "@/lib/api";

export function useUnsignedCallers() {
  return useQuery({ queryKey: ["unsigned-callers"], queryFn: unsignedCallers.report, staleTime: 0 });
}
