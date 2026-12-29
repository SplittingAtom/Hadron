import { useSyncExternalStore } from "react";
import { useQuery } from "@tanstack/react-query";
import { account } from "@/lib/api";
import { session } from "@/lib/session";

/** The sign-in mode and who is signed in. */
export function useMe() {
  return useQuery({
    queryKey: ["me"],
    queryFn: account.me,
    retry: false,
    // Many parts of a page ask this, some as they open: one answer does for
    // them. Coming back to the page asks again, in case the session ended.
    staleTime: 10_000,
    refetchOnWindowFocus: "always",
  });
}

export function useSessionEnded() {
  return useSyncExternalStore(session.subscribe, session.hasEnded);
}
