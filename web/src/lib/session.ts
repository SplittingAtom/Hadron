import type { Me } from "./types";

// Who is signed in, as this page knows it, and what happens when that ends.
//
// A session can end while a form is open. The page then stays as it is, and
// the person signs in again in another tab (components/shared/session-ended):
//
//   - a read waits, and is made again once somebody is signed in, so no page
//     swaps a form for an error;
//   - a change is refused here and not repeated by itself: the person looks at
//     what they typed and saves it again.

/** On every request: the server takes a change made with a session only with it. */
export const SESSION_HEADERS = { "X-Hadron-Session": "1" };

/** What an open page shows after signing in again in another tab. */
export const SIGNED_IN_PAGE = "/signed-in";

/** The address that signs a person in and brings them to a page of Hadron. */
export function signInAddress(returnTo: string): string {
  return `/auth/sign-in?return_to=${encodeURIComponent(returnTo)}`;
}

/** A change was not sent, or was refused, because the session has ended. */
export class SessionEndedError extends Error {
  constructor() {
    super("Your session has ended and this was not saved. Sign in again, then save it once more.");
    this.name = "SessionEndedError";
  }
}

let last: Me | undefined;
let ended = false;
let waiting: (() => void)[] = [];
const listeners = new Set<() => void>();

function set(next: boolean) {
  if (ended === next) return;
  ended = next;
  if (!ended) {
    const ready = waiting;
    waiting = [];
    ready.forEach((go) => go());
  }
  listeners.forEach((tell) => tell());
}

export const session = {
  hasEnded: () => ended,
  /** Somebody signed in on this page, and it is still theirs. */
  isSomebodys: () => last !== undefined,
  markEnded: () => set(true),
  subscribe: (listener: () => void) => {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  },
  /** Resolves when somebody is signed in again; at once when no session ended. */
  restored: () => (ended ? new Promise<void>((resolve) => waiting.push(resolve)) : Promise.resolve()),

  /**
   * Takes the server's answer about who is signed in and returns what to show.
   * Nobody, where there was somebody, means the session ended: the person is
   * still shown, since the page is still theirs.
   */
  learn: (me: Me): Me => {
    if (me.user) {
      last = me;
      set(false);
      return me;
    }
    if (last?.user) {
      set(true);
      return last;
    }
    return me;
  },
  /** Forgets everything, as a new page would. */
  reset: () => {
    last = undefined;
    set(false);
  },
};
