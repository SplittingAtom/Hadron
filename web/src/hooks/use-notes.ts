import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { notes } from "@/lib/api";
import type { Note, NoteFilter, NoteRemovalReason, NoteUpdateRequest } from "@/lib/types";

// Every note the filter selects, newest first.
export function useNotes(slug: string, filter: NoteFilter, enabled: boolean) {
  return useQuery({
    queryKey: ["notes", slug, "all", filter],
    queryFn: () => notes.listAll(slug, filter),
    enabled,
  });
}

export function useNoteCounts(slug: string, enabled: boolean) {
  return useQuery({ queryKey: ["notes", slug, "counts"], queryFn: () => notes.counts(slug), enabled });
}

export function useNoteHistory(slug: string, id: string) {
  return useQuery({ queryKey: ["notes", slug, "history", id], queryFn: () => notes.history(slug, id) });
}

/** What can be done to a note beside editing it. */
export type NoteDeed =
  | { does: "accept" | "pin" | "unpin" | "restore" | "erase" }
  | { does: "remove"; reason: NoteRemovalReason };

// A refused change is read again too: the usual refusal is that somebody else
// changed the note first. It is done when the lists have been.
function useRefresh(slug: string) {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: ["notes", slug] });
}

/** done is called as soon as the deed is, whatever became of the caller. */
export function useNoteDeed(slug: string, done?: (note: Note, deed: NoteDeed) => void) {
  return useMutation({
    mutationFn: ({ note, deed }: { note: Note; deed: NoteDeed }): Promise<unknown> => {
      if (deed.does === "remove") return notes.remove(slug, note.id, deed.reason);
      if (deed.does === "erase") return notes.erase(slug, note.id);
      return notes[deed.does](slug, note.id, note.version);
    },
    onSuccess: (_answer, { note, deed }) => done?.(note, deed),
    onSettled: useRefresh(slug),
  });
}

export function useEditNote(slug: string) {
  return useMutation({
    mutationFn: ({ id, data }: { id: string; data: NoteUpdateRequest }) => notes.update(slug, id, data),
    onSettled: useRefresh(slug),
  });
}
