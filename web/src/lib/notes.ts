import type { Note, NoteRemovalReason, NoteStatus, NoteType, NoteUpdateRequest, NoteVersion } from "@/lib/types";

// What the Notes page calls things, and how its edit form works out what to
// send. The rules (who may do what, the lengths) are the server's, in
// internal/service/memory.go.

export const NOTE_STATUSES: Record<NoteStatus, string> = {
  unreviewed: "Unreviewed",
  accepted: "Accepted",
  removed: "Removed",
};

export const NOTE_TYPES: Record<NoteType, string> = {
  fact: "Fact",
  definition: "Definition",
  convention: "Convention",
  howto: "How-to",
  warning: "Warning",
  plan: "Plan",
};

export const REMOVAL_REASONS: Record<NoteRemovalReason, string> = {
  wrong: "It is wrong",
  out_of_date: "It is out of date",
  duplicate: "Another note says it",
  other: "Another reason",
};

/** The longest title, in characters, and text, in bytes. */
export const MAX_NOTE_TITLE = 120;
export const MAX_NOTE_BYTES = 4000;

export const byteLength = (text: string) => new TextEncoder().encode(text).length;

/** A date without a time, the same day wherever it is read. */
export function calendarDay(date: string): string {
  return new Date(`${date}T00:00:00Z`).toLocaleDateString(undefined, { timeZone: "UTC" });
}

export interface NoteForm {
  title: string;
  body: string;
  type: NoteType;
  review_on: string;
}

export function noteForm(note: Note): NoteForm {
  return { title: note.title, body: note.body, type: note.type, review_on: note.review_on ?? "" };
}

const FIELDS = ["title", "body", "type", "review_on"] as const;

/** The fields of the form that differ from the note it started from. */
export function noteChanges(form: NoteForm, from: Note): Omit<NoteUpdateRequest, "version"> {
  const was = noteForm(from);
  return Object.fromEntries(FIELDS.filter((f) => form[f] !== was[f]).map((f) => [f, form[f]]));
}

/**
 * The form after somebody else changed the note: what the person changed stays
 * as they typed it, and what they left alone is the note's as it is now.
 */
export function rebase(form: NoteForm, from: Note, now: Note): NoteForm {
  return { ...noteForm(now), ...noteChanges(form, from) };
}

/**
 * Whether a version is worth reading: the first, and each with other words than
 * the one before. older is the version before, undefined for the first.
 */
export function saysSomethingNew(version: NoteVersion, older: NoteVersion | undefined): boolean {
  return !older || version.title !== older.title || version.body !== older.body;
}
