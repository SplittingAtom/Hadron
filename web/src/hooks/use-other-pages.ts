import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { loadWhenIdle } from "@/lib/page-parts";
import { otherParts } from "@/pages";

/** Fetches the pages not opened yet once the first one is up and has its data. */
export function useOtherPagesWhenIdle() {
  const client = useQueryClient();
  useEffect(() => loadWhenIdle(otherParts, () => client.isFetching() > 0), [client]);
}
