import type { ReleaseNote } from "@/lib/release-note-format";

// Which release notes a browser has seen, and which to show. Hadron has no
// accounts, so the record is kept in localStorage.
//
// A note's id starts with the date and time it was written, so ids sort by
// time, but notes do not merge in that order: a pull request open for a week
// brings a note older than notes already shown. So the record is not one
// "newest seen" position. It is the ids of the notes shown, plus a mark at or
// before which every note counts as seen. The mark trails the newest note by
// FOLD_DAYS, which is the room a late note has; ids at or before it are
// dropped, so the record stays small.

export type { ReleaseNote };

export interface SeenState {
  /** Every note with an id at or before this counts as seen. "" before any. */
  mark: string;
  /** Ids after the mark that were shown. */
  seen: string[];
}

export const SEEN_KEY = "hadron_whats_new";
/** Seen notes this many days older than the newest note fold into the mark. */
export const FOLD_DAYS = 14;
/** The most ids kept; beyond it the oldest fold into the mark whatever their date. */
export const SEEN_MAX = 24;
/** Opened by hand with nothing new: the latest notes, at most this many. */
export const RECENT_LIMIT = 8;

const dateOf = (id: string) => id.slice(0, 10);
const newestFirst = (notes: readonly ReleaseNote[]) =>
  [...notes].sort((a, b) => (a.id < b.id ? 1 : a.id > b.id ? -1 : 0));

function isSeen(id: string, state: SeenState): boolean {
  return id <= state.mark || state.seen.includes(id);
}

/**
 * The notes this browser has not been shown, newest first. A browser with no
 * record (`state` null) gets the newest batch only: the notes of the newest
 * date, not the whole history.
 */
export function unseenNotes(notes: readonly ReleaseNote[], state: SeenState | null): ReleaseNote[] {
  const sorted = newestFirst(notes);
  if (sorted.length === 0) return [];
  if (state === null) {
    const newest = dateOf(sorted[0].id);
    return sorted.filter((note) => dateOf(note.id) === newest);
  }
  return sorted.filter((note) => !isSeen(note.id, state));
}

/** The latest `limit` notes, newest first. */
export function latestNotes(notes: readonly ReleaseNote[], limit = RECENT_LIMIT): ReleaseNote[] {
  return newestFirst(notes).slice(0, limit);
}

/** Notes by area, keeping their order; the areas in the order they first appear. */
export function groupByArea(notes: readonly ReleaseNote[]): { area: string; notes: ReleaseNote[] }[] {
  const groups = new Map<string, ReleaseNote[]>();
  for (const note of notes) {
    const group = groups.get(note.area);
    if (group) group.push(note);
    else groups.set(note.area, [note]);
  }
  return [...groups].map(([area, grouped]) => ({ area, notes: grouped }));
}

function daysBefore(date: string, days: number): string {
  const day = new Date(`${date}T00:00:00Z`);
  day.setUTCDate(day.getUTCDate() - days);
  return day.toISOString().slice(0, 10);
}

/**
 * The record after `shown` was shown. `all` is every note in this build: ids
 * no longer in it are dropped. For a browser with no record, the notes older
 * than the ones shown count as seen as well, since they are never offered.
 */
export function seenAfter(
  shown: readonly ReleaseNote[],
  state: SeenState | null,
  all: readonly ReleaseNote[],
): SeenState {
  const ascending = newestFirst(all).reverse();
  if (ascending.length === 0) return state ?? { mark: "", seen: [] };

  let mark = state?.mark ?? "";
  const seen = new Set(state?.seen ?? []);
  for (const note of shown) seen.add(note.id);
  if (state === null && shown.length > 0) {
    const oldestShown = shown.reduce((a, b) => (a.id < b.id ? a : b)).id;
    for (const note of ascending) {
      if (note.id < oldestShown) mark = note.id;
    }
  }

  // Move the mark over the oldest notes while they are seen and old enough,
  // or while the list is over its size.
  const foldBefore = daysBefore(dateOf(ascending[ascending.length - 1].id), FOLD_DAYS);
  const pending = () => ascending.filter((note) => note.id > mark && seen.has(note.id)).length;
  for (const note of ascending) {
    if (note.id <= mark) continue;
    if (!seen.has(note.id)) break;
    if (dateOf(note.id) > foldBefore && pending() <= SEEN_MAX) break;
    mark = note.id;
  }

  return {
    mark,
    seen: ascending.filter((note) => note.id > mark && seen.has(note.id)).map((note) => note.id),
  };
}

/** Where the record is kept. The browser's localStorage, or a stand-in in tests. */
export interface SeenStore {
  /** False when nothing can be stored: then What's new never opens by itself. */
  usable(): boolean;
  read(): SeenState | null;
  write(state: SeenState): void;
}

function parseState(raw: string | null): SeenState | null {
  if (raw === null) return null;
  try {
    const value: unknown = JSON.parse(raw);
    const { mark, seen } = value as { mark?: unknown; seen?: unknown };
    if (typeof mark !== "string" || !Array.isArray(seen)) return null;
    return { mark, seen: seen.filter((id): id is string => typeof id === "string") };
  } catch {
    return null;
  }
}

/**
 * The record in `storage`. Every call tolerates a storage that is switched
 * off or full: reading then finds no record, writing does nothing, and
 * `usable` says so.
 */
export function browserSeenStore(storage: () => Storage = () => window.localStorage): SeenStore {
  return {
    usable() {
      try {
        const probe = `${SEEN_KEY}_probe`;
        storage().setItem(probe, "1");
        storage().removeItem(probe);
        return true;
      } catch {
        return false;
      }
    },
    read() {
      try {
        return parseState(storage().getItem(SEEN_KEY));
      } catch {
        return null;
      }
    },
    write(state) {
      try {
        storage().setItem(SEEN_KEY, JSON.stringify(state));
      } catch {
        // Nothing to do: the notes are offered again on the next load.
      }
    },
  };
}

type Listener = () => void;
const openRequests = new Set<Listener>();

/** Asks the What's new dialog to open (the header button). */
export function requestWhatsNew(): void {
  for (const listener of [...openRequests]) listener();
}

/** The dialog listens here. Returns the function that stops listening. */
export function onWhatsNewRequest(listener: Listener): () => void {
  openRequests.add(listener);
  return () => {
    openRequests.delete(listener);
  };
}

/**
 * Whether opening the dialog unasked would get in the way: another dialog is
 * open, or the person is typing (the focused field has text in it).
 */
export function autoOpenBlocked(doc: Document): boolean {
  if (doc.querySelector('[role="dialog"], [role="alertdialog"]') !== null) return true;
  const active = doc.activeElement;
  if (active instanceof HTMLTextAreaElement || active instanceof HTMLInputElement) {
    return active.value.trim() !== "";
  }
  return active instanceof HTMLElement && active.isContentEditable
    ? (active.textContent ?? "").trim() !== ""
    : false;
}
