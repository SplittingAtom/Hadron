import type { Note, NoteVersion } from "@/lib/types";

/** The project's note of that number, as it was suggested. */
export function note(number: number, over: Partial<Note> = {}): Note {
  return {
    id: `n${number}`,
    display_id: `HDN-N${number}`,
    title: `Note ${number}`,
    body: `Note ${number} says this.`,
    type: "fact",
    status: "unreviewed",
    pinned: false,
    out_of_date: false,
    author: "scout",
    created_at: "2026-12-01T10:00:00Z",
    version: 1,
    updated_by: "scout",
    updated_at: "2026-12-01T10:00:00Z",
    ...over,
  };
}

export function noteVersion(of: Note, over: Partial<NoteVersion> = {}): NoteVersion {
  return {
    version: of.version,
    change: "created",
    changed_by: of.author,
    changed_at: of.created_at,
    as_coordinator: false,
    title: of.title,
    body: of.body,
    type: of.type,
    status: of.status,
    pinned: of.pinned,
    ...over,
  };
}
