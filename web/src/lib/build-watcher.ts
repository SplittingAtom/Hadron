import { BUILD_FILE } from "@/lib/build-id";

// Whether Hadron was redeployed under an open page. The page knows its own
// build id and asks the server for the one being served: when the tab becomes
// visible or the window gains focus, every ten minutes, and at once when a
// script or stylesheet of the build fails to load. A different id makes the
// watcher stale, and it stays stale: the notice offers a reload, and nothing
// here reloads the page or asks again.
//
// During a rolling upgrade two builds answer behind one address. Any answer
// that differs from the page's own id means stale, whichever pod gave it: a
// page from the old build is right to offer the reload, and a page from the
// new build that reached an old pod offers one that may land on either
// build. The notice never flaps, because stale is final and nothing reloads
// by itself; a reload that lands on the old build is told again once the new
// one answers.

export const BUILD_URL = `/${BUILD_FILE}`;
export const PERIODIC_CHECK_MS = 10 * 60_000;
/** At most one request per this gap, except after a failed load. */
export const MIN_CHECK_GAP_MS = 30_000;

export type CheckReason = "visible" | "periodic" | "load-error";

export interface BuildWatcherDeps {
  /** The page's own build id. */
  current: string;
  /** The served build's id, or undefined when it could not be read. */
  fetchServedId: () => Promise<string | undefined>;
  now: () => number;
}

export interface BuildWatcher {
  /** Asks, unless throttled, and resolves whether the page is stale. */
  check(reason: CheckReason): Promise<boolean>;
  isStale(): boolean;
  subscribe(listener: () => void): () => void;
}

export function createBuildWatcher(deps: BuildWatcherDeps): BuildWatcher {
  let stale = false;
  let lastCheck: number | undefined;
  let inflight: { request: Promise<boolean>; reason: CheckReason } | undefined;
  const listeners = new Set<() => void>();

  async function ask(reason: CheckReason): Promise<boolean> {
    lastCheck = deps.now();
    const served = await deps.fetchServedId();
    // An unreachable server means unchanged, unless part of the page just
    // failed to load: then a deploy is most likely under way.
    const differs = served === undefined ? reason === "load-error" : served !== deps.current;
    if (differs && !stale) {
      stale = true;
      for (const listener of [...listeners]) listener();
    }
    return stale;
  }

  return {
    check(reason) {
      if (stale) return Promise.resolve(true);
      // Overlapping checks share one request. A failed load does not join a
      // request made for another reason: it would inherit "unreachable means
      // unchanged".
      if (inflight !== undefined && (reason !== "load-error" || inflight.reason === reason)) {
        return inflight.request;
      }
      const throttled =
        reason !== "load-error" &&
        lastCheck !== undefined &&
        deps.now() - lastCheck < MIN_CHECK_GAP_MS;
      if (throttled) return Promise.resolve(false);
      const request = ask(reason).finally(() => {
        if (inflight?.request === request) inflight = undefined;
      });
      inflight = { request, reason };
      return request;
    },
    isStale: () => stale,
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}

/** The served build's id from build.json, or undefined on any failure. */
export async function fetchServedBuildId(): Promise<string | undefined> {
  try {
    const res = await fetch(BUILD_URL, { cache: "no-store" });
    if (!res.ok) return undefined;
    const body: unknown = await res.json();
    const id = (body as { id?: unknown } | null)?.id;
    return typeof id === "string" && id !== "" ? id : undefined;
  } catch {
    return undefined;
  }
}

const IMPORT_FAILED =
  /Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Unable to preload CSS/i;

/** A dynamic `import()` that failed to load: a deploy removed the file. */
export function isImportError(value: unknown): boolean {
  return value instanceof Error && IMPORT_FAILED.test(value.message);
}

/** A script or stylesheet of the build (under /assets/) whose load failed. */
function isFailedAsset(target: EventTarget | null): boolean {
  const url =
    target instanceof HTMLScriptElement
      ? target.src
      : target instanceof HTMLLinkElement
        ? target.href
        : "";
  return url.includes("/assets/");
}

/**
 * Starts the checks on `win`: visibility, focus, the periodic timer and
 * failed loads. There is no check on start: the page was just loaded.
 * Returns the function that stops them.
 */
export function watchForNewBuild(win: Window, watcher: BuildWatcher): () => void {
  const doc = win.document;
  const onVisible = () => {
    if (doc.visibilityState !== "hidden") void watcher.check("visible");
  };
  const onLoadError = () => void watcher.check("load-error");
  const onError = (event: Event) => {
    const error = event instanceof ErrorEvent ? event.error : undefined;
    if (isFailedAsset(event.target) || isImportError(error)) onLoadError();
  };
  const onRejection = (event: Event) => {
    if (isImportError((event as PromiseRejectionEvent).reason)) onLoadError();
  };
  const timer = win.setInterval(() => void watcher.check("periodic"), PERIODIC_CHECK_MS);
  doc.addEventListener("visibilitychange", onVisible);
  win.addEventListener("focus", onVisible);
  // Capture: the error event of a failed <script> or <link> does not bubble.
  win.addEventListener("error", onError, true);
  win.addEventListener("unhandledrejection", onRejection);
  // Vite's own event for a preloaded chunk or stylesheet that failed.
  win.addEventListener("vite:preloadError", onLoadError);
  return () => {
    win.clearInterval(timer);
    doc.removeEventListener("visibilitychange", onVisible);
    win.removeEventListener("focus", onVisible);
    win.removeEventListener("error", onError, true);
    win.removeEventListener("unhandledrejection", onRejection);
    win.removeEventListener("vite:preloadError", onLoadError);
  };
}
