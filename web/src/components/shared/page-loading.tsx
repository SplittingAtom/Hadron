import { useSyncExternalStore } from "react";
import { Loader2 } from "lucide-react";
import { partsState } from "@/lib/page-parts";

/**
 * Says that a page is loading, once it has taken long enough to notice. The
 * status region is always in the page so that filling it is announced.
 */
export function PageLoading() {
  const slow = useSyncExternalStore(partsState.subscribe, () => partsState.get().slow > 0);
  return (
    <div role="status" className="pointer-events-none fixed inset-x-0 top-3 z-50 flex justify-center px-4">
      {slow && (
        <p className="flex items-center gap-2 rounded-lg border bg-card px-4 py-2 text-sm text-card-foreground shadow-lg">
          <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          Loading the page...
        </p>
      )}
    </div>
  );
}
