import { createElement, lazy, useState, type ComponentType } from "react";

// Each page is a part of the build of its own, fetched when it is first
// shown or, before that, while the browser is idle (loadWhenIdle).

/** How long a page may take to arrive before the person is told that it is loading. */
export const SLOW_PART_MS = 250;
/** How long after the page's load the idle loading starts, and how long it waits while the page is busy. */
export const IDLE_START_MS = 2_000;
export const IDLE_RETRY_MS = 500;

export interface PartsState {
  /** Parts that arrived for a page being shown. */
  arrived: number;
  /** Parts being waited for, for longer than SLOW_PART_MS. */
  slow: number;
}

let state: PartsState = { arrived: 0, slow: 0 };
let wanted = 0;
const listeners = new Set<() => void>();

function change(by: Partial<PartsState>) {
  state = { ...state, ...by };
  for (const listener of [...listeners]) listener();
}

export const partsState = {
  get: () => state,
  subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  },
};

/** Follows one part a page waits for. Runs while React renders, so it tells nobody at once. */
async function waitFor<T>(load: Promise<T>): Promise<T> {
  wanted++;
  let slow = false;
  const timer = setTimeout(() => {
    slow = true;
    change({ slow: state.slow + 1 });
  }, SLOW_PART_MS);
  try {
    return await load;
  } finally {
    clearTimeout(timer);
    wanted--;
    change({ arrived: state.arrived + 1, slow: state.slow - (slow ? 1 : 0) });
  }
}

export interface PagePart {
  /** The page, for a route. */
  Page: ComponentType;
  /** Fetches the part without showing it. */
  load: () => Promise<unknown>;
}

/**
 * A page that is fetched when it is first shown. Once its part is here it
 * renders at once, without the wait of a lazy component. React.lazy keeps a
 * failure for good, so a page that failed is recovered by reloading.
 */
export function pagePart(fetchPage: () => Promise<ComponentType>): PagePart {
  let here: ComponentType | undefined;
  const load = async () => (here = await fetchPage());
  const Later = lazy(async () => ({ default: await waitFor(load()) }));
  function Page() {
    // Settled when the page opens: a part that arrives later must not remount it.
    const [Shown] = useState<ComponentType>(() => here ?? Later);
    return createElement(Shown);
  }
  return { Page, load };
}

/** Whether the person asked the browser to use less data. */
function savesData(win: Window): boolean {
  const { connection } = win.navigator as Navigator & { connection?: { saveData?: boolean } };
  return connection?.saveData === true;
}

/**
 * Runs the loads one after another while the browser is idle, so that an open
 * tab holds every page before the next deploy takes the files away. It starts
 * after the page's own load, and waits while `busy`, while a page is waiting
 * for its part, and while there is no network. It stops at the first failure:
 * the page is then fetched when it is opened. Returns the function that stops it.
 */
export function loadWhenIdle(loads: (() => Promise<unknown>)[], busy: () => boolean, win: Window = window): () => void {
  if (savesData(win)) return () => {};
  const left = [...loads];
  let stopped = false;
  let timer: number | undefined;

  const later = (ms: number) => {
    // Safari has no requestIdleCallback.
    timer = win.setTimeout(() => (win.requestIdleCallback ? win.requestIdleCallback(next) : next()), ms);
  };
  async function next() {
    if (stopped) return;
    if (busy() || wanted > 0 || !win.navigator.onLine) return later(IDLE_RETRY_MS);
    try {
      await left.shift()?.();
    } catch {
      return;
    }
    if (!stopped && left.length > 0) later(0);
  }
  const start = () => later(IDLE_START_MS);

  if (win.document.readyState === "complete") start();
  else win.addEventListener("load", start, { once: true });
  return () => {
    stopped = true;
    win.clearTimeout(timer);
    win.removeEventListener("load", start);
  };
}
