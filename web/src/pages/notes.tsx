import { useEffect, useRef, useState } from "react";
import { useParams, useSearchParams } from "react-router-dom";
import { StickyNote } from "lucide-react";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { EmptyState } from "@/components/shared/empty-state";
import { ErrorMessage } from "@/components/shared/error-message";
import { Loading } from "@/components/shared/loading";
import { EditNoteDialog, EraseNoteDialog, NoteCard, RemoveNoteDialog, type NoteAsk } from "@/components/shared/notes";
import { OwnerKeyDialog } from "@/components/shared/owner-key";
import { useNoteCounts, useNotes } from "@/hooks/use-notes";
import { useOwnerPrompt } from "@/hooks/use-owner-key";
import { useProject } from "@/hooks/use-projects";
import { NOTE_STATUSES } from "@/lib/notes";
import { keepsNotes } from "@/lib/project-settings";
import type { Note, NoteFilter, NoteStatus } from "@/lib/types";

const dialogs = { edit: EditNoteDialog, remove: RemoveNoteDialog, erase: EraseNoteDialog };

// NotesPage is where a person keeps a project's notes in order: they read what
// agents suggested, and accept, edit, pin, remove and restore it. A project has
// it only with the setting coordinator_notes on.
export function NotesPage() {
  const { slug } = useParams<{ slug: string }>();
  const { data: project, error: projectError } = useProject(slug!);
  const on = keepsNotes(project?.settings);

  // The filter is in the address, so that it can be linked to and survives a reload.
  const [search, setSearch] = useSearchParams();
  const asked = search.get("status") ?? "";
  const status = Object.hasOwn(NOTE_STATUSES, asked) ? (asked as NoteStatus) : undefined;
  const late = search.get("out_of_date") === "true";
  const filter: NoteFilter = { ...(status && { status }), ...(late && { out_of_date: "true" }) };

  const { data: list, error, refetch } = useNotes(slug!, filter, on);
  const { data: counts } = useNoteCounts(slug!, on);
  const owner = useOwnerPrompt(slug!);
  const [open, setOpen] = useState<{ ask: NoteAsk; note: Note }>();
  const [said, setSaid] = useState<{ id: string; text: string }>();
  const message = useRef<HTMLParagraphElement>(null);

  // The keyboard goes on from the button that opened a dialog. What was pressed
  // can be gone once it is done: then from the note or, when that left the
  // list, from what the page says.
  const opener = useRef<Element>(null);
  const inDialog = open !== undefined || owner.prompt.open;
  useEffect(() => {
    if (inDialog) return;
    const timer = setTimeout(() => {
      if (document.activeElement !== document.body) return;
      const button = opener.current?.isConnected ? opener.current : null;
      const next = button ?? (said && (document.getElementById(`note-${said.id}`) ?? message.current));
      if (next instanceof HTMLElement) next.focus({ preventScroll: true });
    }, 50);
    return () => clearTimeout(timer);
  }, [said, inDialog, list]);

  if (projectError) return <ErrorMessage message={projectError.message} />;
  if (!project) return <Loading message="Loading notes..." />;
  if (!on) {
    return (
      <EmptyState
        icon={StickyNote}
        title="This project does not keep coordinator's notes"
        description="A Project Admin can switch them on in the project's settings."
      />
    );
  }

  function choose(change: Record<string, string>) {
    setSearch(
      (now) => {
        for (const [name, value] of Object.entries(change)) {
          if (value) now.set(name, value);
          else now.delete(name);
        }
        return now;
      },
      { replace: true },
    );
    setSaid(undefined);
  }

  function ask(what: NoteAsk, note: Note) {
    opener.current = document.activeElement;
    if (what === "erase") owner.withKey(() => setOpen({ ask: what, note }));
    else setOpen({ ask: what, note });
  }

  const count = (n: number | undefined) => (n === undefined ? "" : ` (${n})`);
  const Asked = open && dialogs[open.ask];
  return (
    <Card>
      <CardHeader className="space-y-3">
        <CardTitle className="text-base">Notes{count(list?.length)}</CardTitle>
        <p className="text-sm text-muted-foreground">
          What agents should know in every session. Pinned notes, 10 at most, open each briefing. The code, the spec and the
          ticket win over a note.
        </p>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <div className="flex items-center gap-2">
            <label htmlFor="note-status" className="text-sm font-medium">
              Status
            </label>
            <select
              id="note-status"
              className="h-9 rounded-md border border-input bg-background px-2 text-sm"
              value={status ?? ""}
              onChange={(e) => choose({ status: e.target.value })}
            >
              <option value="">In use{count(counts && counts.unreviewed + counts.accepted)}</option>
              {Object.entries(NOTE_STATUSES).map(([value, label]) => (
                <option key={value} value={value}>
                  {label}
                  {count(counts?.[value as NoteStatus])}
                </option>
              ))}
            </select>
          </div>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              className="accent-primary dark:[color-scheme:dark]"
              checked={late}
              onChange={(e) => choose({ out_of_date: e.target.checked ? "true" : "" })}
            />
            Only those that may be out of date{!status && count(counts?.out_of_date)}
          </label>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        <p ref={message} role="status" tabIndex={-1} className="text-sm text-muted-foreground outline-none empty:hidden">
          {said?.text}
        </p>
        {error ? (
          <ErrorMessage message={error.message} onRetry={() => void refetch()} />
        ) : !list ? (
          <Loading message="Loading notes..." />
        ) : list.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {status || late
              ? "No note matches the filter."
              : "There are no notes yet. Agents suggest them as they work, with hadron remember or the hadron_remember tool."}
          </p>
        ) : (
          list.map((note) => (
            <NoteCard
              key={note.id}
              slug={slug!}
              note={note}
              onAsk={ask}
              onDone={(n, what) => setSaid({ id: n.id, text: `${n.display_id} ${what}.` })}
            />
          ))
        )}
      </CardContent>
      <OwnerKeyDialog {...owner.prompt} />
      {Asked && (
        <Asked
          slug={slug!}
          note={open.note}
          onClose={() => setOpen(undefined)}
          onDone={(n, what) => setSaid({ id: n.id, text: `${n.display_id} ${what}.` })}
        />
      )}
    </Card>
  );
}
