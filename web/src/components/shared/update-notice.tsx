import { useEffect, useState, useSyncExternalStore } from "react";
import { Button } from "@/components/ui/button";
import { pageBuildId } from "@/lib/build-id";
import {
  createBuildWatcher,
  fetchServedBuildId,
  watchForNewBuild,
  type BuildWatcher,
} from "@/lib/build-watcher";

/** The watcher for this page, or undefined when the page has no build id (dev server, tests). */
function pageWatcher(): BuildWatcher | undefined {
  const current = pageBuildId(document);
  if (current === undefined) return undefined;
  return createBuildWatcher({ current, fetchServedId: fetchServedBuildId, now: () => Date.now() });
}

const never = () => false;
const noSubscription = () => () => {};

/**
 * Tells an open page that Hadron was redeployed, with a Reload button. It
 * sits above everything, cannot be dismissed, and never reloads the page by
 * itself: a half-written ticket is the person's to finish first. The status
 * region is always in the page so that filling it is announced.
 */
export function UpdateNotice({
  watcher: given,
  reload = () => window.location.reload(),
}: {
  watcher?: BuildWatcher;
  reload?: () => void;
}) {
  const [watcher] = useState(() => given ?? pageWatcher());
  useEffect(() => (watcher ? watchForNewBuild(window, watcher) : undefined), [watcher]);
  const stale = useSyncExternalStore(
    watcher?.subscribe ?? noSubscription,
    watcher?.isStale ?? never,
  );

  return (
    <div
      role="status"
      className="pointer-events-none fixed inset-x-0 top-3 z-[60] flex justify-center px-4"
    >
      {stale && (
        <div className="pointer-events-auto flex items-center gap-4 rounded-lg border bg-card py-2 pr-2 pl-4 text-sm text-card-foreground shadow-lg">
          <p>Hadron was updated. Reload to get the latest version.</p>
          <Button size="sm" onClick={() => reload()}>
            Reload
          </Button>
        </div>
      )}
    </div>
  );
}
