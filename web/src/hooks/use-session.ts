import { useSyncExternalStore } from "react";
import { useQuery } from "@tanstack/react-query";
import { account } from "@/lib/api";
import { session } from "@/lib/session";

/** The sign-in mode and who is signed in. */
export function useMe() {
  return useQuery({ queryKey: ["me"], queryFn: account.me, retry: false });
}

export function useSessionEnded() {
  return useSyncExternalStore(session.subscribe, session.hasEnded);
}
