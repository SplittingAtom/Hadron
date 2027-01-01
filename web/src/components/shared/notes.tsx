import { useEffect, useId, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { useEditNote, useNoteDeed, useNoteHistory, type NoteDeed } from "@/hooks/use-notes";
import { useMay } from "@/hooks/use-role";
import { ApiError, notes } from "@/lib/api";
import {
  MAX_NOTE_BYTES,
  MAX_NOTE_TITLE,
  NOTE_STATUSES,
  NOTE_TYPES,
  REMOVAL_REASONS,
  byteLength,
  calendarDay,
  noteChanges,
  noteForm,
  rebase,
  saysSomethingNew,
  type NoteForm,
} from "@/lib/notes";
import { noteStatusTone, pill } from "@/lib/tones";
import type { Note, NoteRemovalReason, NoteType, NoteVersion } from "@/lib/types";
import { cn } from "@/lib/utils";

// Coordinator's notes: one in the list, and the dialogs that change one.

const day = (at: string) => new Date(at).toLocaleDateString();
const moment = (at: string) => new Date(at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });

const selectStyle = "h-9 w-full rounded-md border border-input bg-background px-2 text-sm";

function Refusal({ error }: { error: Error | null }) {
  return error ? (
    <p role="alert" className="whitespace-pre-wrap text-sm text-status-error [overflow-wrap:anywhere]">
      {error.message}
    </p>
  ) : null;
}

// What a note or a version of it says. A text of more lines than fit, at the
// page's width, starts folded. A title that only repeats how the text starts is
// left out.
function NoteText({ title, body, name }: { title: string; body: string; name: string }) {
  const [whole, setWhole] = useState(false);
  const [cut, setCut] = useState(false);
  const text = useRef<HTMLParagraphElement>(null);
  useLayoutEffect(() => {
    const shown = text.current;
    if (!shown || whole) return;
    const measure = () => setCut(shown.scrollHeight > shown.clientHeight);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(shown);
    return () => observer.disconnect();
  }, [body, whole]);
  return (
    <div className="space-y-1">
      {!body.startsWith(title) && <p className="text-sm font-medium [overflow-wrap:anywhere]">{title}</p>}
      <p ref={text} className={cn("whitespace-pre-wrap text-sm [overflow-wrap:anywhere]", !whole && "line-clamp-6")}>
        {body}
      </p>
      {(cut || whole) && (
        <Button
          size="sm"
          variant="link"
          className="h-auto px-0"
          aria-expanded={whole}
          aria-label={`${whole ? "Show less of" : "Show all of"} ${name}`}
          onClick={() => setWhole(!whole)}
        >
          {whole ? "Show less" : "Show all"}
        </Button>
      )}
    </div>
  );
}

const CHANGES: Record<NoteVersion["change"], string> = {
  created: "Suggested",
  edited: "Edited",
  accepted: "Accepted",
  pinned: "Pinned",
  unpinned: "Unpinned",
  removed: "Removed",
  restored: "Restored",
};

function NoteHistory({ slug, note }: { slug: string; note: Note }) {
  const { data, error } = useNoteHistory(slug, note.id);
  if (error) return <Refusal error={error} />;
  if (!data) return <p className="text-sm text-muted-foreground">Loading history...</p>;
  return (
    <ol aria-label={`History of ${note.display_id}`} className="space-y-3 border-l pl-3">
      {data.map((v, i) => (
        <li key={v.version} className="space-y-1">
          <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
            <span className="font-medium text-foreground">{CHANGES[v.change] ?? v.change}</span>
            {v.changed_by && <> by {v.changed_by}</>}
            {v.as_coordinator && ", as coordinator"}
            {", "}
            <time dateTime={v.changed_at}>{moment(v.changed_at)}</time>
            {v.removal_reason && `. ${REMOVAL_REASONS[v.removal_reason]}`}
          </p>
          {saysSomethingNew(v, data[i + 1]) && (
            <NoteText title={v.title} body={v.body} name={`version ${v.version} of ${note.display_id}`} />
          )}
        </li>
      ))}
    </ol>
  );
}

/** What the page opens a dialog for. */
export type NoteAsk = "edit" | "remove" | "erase";

/** What was done to a note, for the page to say. */
export type NoteDone = (note: Note, what: string) => void;

const DONE: Record<NoteDeed["does"], string> = {
  accept: "accepted",
  pin: "pinned",
  unpin: "unpinned",
  restore: "restored",
  remove: "removed",
  erase: "erased for good",
};

// One note: what it says, what it is worth, and what may be done with it.
export function NoteCard({
  slug,
  note,
  onAsk,
  onDone,
}: {
  slug: string;
  note: Note;
  onAsk: (ask: NoteAsk, note: Note) => void;
  onDone: NoteDone;
}) {
  const may = useMay(slug);
  const [showHistory, setShowHistory] = useState(false);
  const deed = useNoteDeed(slug, (n, d) => onDone(n, DONE[d.does]));
  const ref = note.display_id;
  const removed = note.status === "removed";

  // Left enabled while it runs, so that the keyboard keeps its place.
  const act = (does: "accept" | "pin" | "unpin" | "restore", label: string) => (
    <Button
      size="sm"
      variant="outline"
      aria-label={`${label} ${ref}`}
      aria-disabled={deed.isPending}
      onClick={() => deed.isPending || deed.mutate({ note, deed: { does } })}
    >
      {label}
    </Button>
  );
  const ask = (what: NoteAsk, label: string) => (
    <Button size="sm" variant="ghost" aria-label={`${label} ${ref}`} onClick={() => onAsk(what, note)}>
      {label}
    </Button>
  );

  return (
    <article
      id={`note-${note.id}`}
      tabIndex={-1}
      aria-label={`Note ${ref}`}
      className="space-y-2 rounded-md border p-3 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-xs font-semibold">{ref}</span>
        <Badge variant="secondary" className={pill[noteStatusTone[note.status]]}>
          {NOTE_STATUSES[note.status]}
        </Badge>
        {note.pinned && (
          <Badge variant="secondary" className={pill.info}>
            Pinned
          </Badge>
        )}
        {note.out_of_date && (
          <Badge variant="secondary" className={pill.danger}>
            May be out of date
          </Badge>
        )}
        <Badge variant="outline">{NOTE_TYPES[note.type] ?? note.type}</Badge>
      </div>
      <NoteText title={note.title} body={note.body} name={ref} />
      <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
        {note.author ? `Suggested by ${note.author} on` : "Written on"} {day(note.created_at)}
        {note.version > 1 && `. Last changed${note.updated_by ? ` by ${note.updated_by}` : ""} on ${day(note.updated_at)}`}
        {note.review_on && `. Review ${note.out_of_date ? "was due" : "due"} after ${calendarDay(note.review_on)}`}
        {removed && note.removal_reason && `. Why it was removed: ${REMOVAL_REASONS[note.removal_reason]}`}
      </p>
      <div className="flex flex-wrap items-center gap-2">
        {may.work && (
          <>
            {note.status === "unreviewed" && act("accept", "Accept")}
            {note.status === "accepted" && (note.pinned ? act("unpin", "Unpin") : act("pin", "Pin"))}
            {removed && act("restore", "Restore")}
            {!removed && ask("edit", "Edit")}
            {!removed && ask("remove", "Remove...")}
          </>
        )}
        {may.admin && ask("erase", "Erase...")}
        <Button
          size="sm"
          variant="ghost"
          aria-expanded={showHistory}
          aria-label={`${showHistory ? "Hide history" : "Show history"} of ${ref}`}
          onClick={() => setShowHistory(!showHistory)}
        >
          {showHistory ? "Hide history" : "Show history"}
        </Button>
      </div>
      <Refusal error={deed.error} />
      {showHistory && <NoteHistory slug={slug} note={note} />}
    </article>
  );
}

interface NoteDialogProps {
  slug: string;
  note: Note;
  onClose: () => void;
  onDone: NoteDone;
}

// What both dialogs that take a note away have in common.
function AwayDialog({
  title,
  description,
  children,
  error,
  pending,
  ready = true,
  keep,
  confirm,
  onClose,
  onConfirm,
}: {
  title: string;
  description: string;
  children?: ReactNode;
  error: Error | null;
  pending: boolean;
  ready?: boolean;
  keep: string;
  confirm: string;
  onClose: () => void;
  onConfirm: () => void;
}) {
  return (
    <Dialog open onOpenChange={(next) => !next && !pending && onClose()}>
      <DialogContent className="max-h-[85vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        {children}
        <Refusal error={error} />
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="ghost" disabled={pending} onClick={onClose}>
            {keep}
          </Button>
          <Button variant="destructive" disabled={!ready || pending} onClick={onConfirm}>
            {confirm}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

export function RemoveNoteDialog({ slug, note, onClose, onDone }: NoteDialogProps) {
  const name = useId();
  const [reason, setReason] = useState<NoteRemovalReason>();
  const remove = useNoteDeed(slug, (n) => onDone(n, DONE.remove));
  return (
    <AwayDialog
      title={`Remove ${note.display_id}?`}
      description="It leaves the briefing, the lists and search. It is kept with its history, and can be restored."
      error={remove.error}
      pending={remove.isPending}
      ready={reason !== undefined}
      keep="Keep it"
      confirm={remove.isPending ? "Removing..." : "Remove note"}
      onClose={onClose}
      onConfirm={() => reason && remove.mutate({ note, deed: { does: "remove", reason } }, { onSuccess: onClose })}
    >
      <fieldset className="space-y-2">
        <legend className="mb-2 text-sm font-medium">Why?</legend>
        {Object.entries(REMOVAL_REASONS).map(([value, label]) => (
          <label key={value} className="flex items-center gap-2 text-sm">
            <input
              type="radio"
              name={name}
              className="accent-primary dark:[color-scheme:dark]"
              checked={reason === value}
              onChange={() => setReason(value as NoteRemovalReason)}
            />
            {label}
          </label>
        ))}
      </fieldset>
    </AwayDialog>
  );
}

// Erasing is a Project Admin's or, with nobody signed in, takes the owner key,
// which the page has asked for before it opens this.
export function EraseNoteDialog({ slug, note, onClose, onDone }: NoteDialogProps) {
  const erase = useNoteDeed(slug, (n) => onDone(n, DONE.erase));
  return (
    <AwayDialog
      title={`Erase ${note.display_id} for good?`}
      description="The note and its whole history are deleted. This is permanent: nobody can restore it. To only take it out of use, remove it instead."
      error={erase.error}
      pending={erase.isPending}
      keep="Keep it"
      confirm={erase.isPending ? "Erasing..." : "Erase for good"}
      onClose={onClose}
      onConfirm={() => erase.mutate({ note, deed: { does: "erase" } }, { onSuccess: onClose })}
    >
      <p className="line-clamp-3 rounded-md border p-3 text-sm [overflow-wrap:anywhere]">{note.title}</p>
      <p className="text-xs text-muted-foreground">A backup or an export made earlier still has it.</p>
    </AwayDialog>
  );
}

// The edit form. It holds the note it started from, so a list that is read
// again behind it takes nothing away. When somebody else changed the note first
// the server refuses the edit; the form then starts from the note as it is now,
// keeps what was typed, and shows what the note says.
export function EditNoteDialog({ slug, note, onClose, onDone }: NoteDialogProps) {
  const id = useId();
  const edit = useEditNote(slug);
  const restore = useNoteDeed(slug);
  const [from, setFrom] = useState(note);
  const [form, setForm] = useState(() => noteForm(note));
  const [overtaken, setOvertaken] = useState(false);
  const [rereading, setRereading] = useState<Error | null>(null);
  const [leaving, setLeaving] = useState(false);
  const notice = useRef<HTMLDivElement>(null);
  const keepEditing = useRef<HTMLButtonElement>(null);

  const changes = noteChanges(form, from);
  const dirty = Object.keys(changes).length > 0;
  const bytes = byteLength(form.body);
  const removed = from.status === "removed";
  const pending = edit.isPending || restore.isPending;

  useEffect(() => {
    if (overtaken) notice.current?.focus();
  }, [overtaken, from]);
  useEffect(() => {
    if (leaving) keepEditing.current?.focus();
  }, [leaving]);

  const set = (change: Partial<NoteForm>) => setForm((now) => ({ ...now, ...change }));

  async function startFromNow() {
    try {
      const now = await notes.get(slug, note.id);
      setForm((typed) => rebase(typed, from, now));
      setFrom(now);
      setOvertaken(true);
      setRereading(null);
      edit.reset();
    } catch (err) {
      setRereading(err as Error);
    }
  }

  function save(event: FormEvent) {
    event.preventDefault();
    if (!dirty || pending || removed || bytes > MAX_NOTE_BYTES) return;
    edit.mutate(
      { id: note.id, data: { version: from.version, ...changes } },
      {
        onSuccess: (saved) => {
          onDone(saved, "saved");
          onClose();
        },
        onError: (err) => {
          if (err instanceof ApiError && (err.code === "NOTE_CHANGED" || err.code === "DELETED")) void startFromNow();
        },
      },
    );
  }

  function leave() {
    if (pending) return;
    // Asked already: whoever presses Escape again keeps what they typed.
    if (dirty) setLeaving(!leaving);
    else onClose();
  }

  function bringBack() {
    restore.mutate(
      { note: from, deed: { does: "restore" } },
      { onSettled: async (_note, refused) => {
          await startFromNow();
          if (!refused) setOvertaken(false);
        } },
    );
  }

  // With nobody signed in the server calls everybody in a browser web_ui.
  const somebody = !from.updated_by || from.updated_by === "web_ui" ? "Somebody" : from.updated_by;
  return (
    <Dialog open onOpenChange={(next) => !next && leave()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Edit {note.display_id}</DialogTitle>
          <DialogDescription>
            {from.status === "unreviewed"
              ? "Saving also accepts the note. The version before is kept in its history."
              : "The version before is kept in the note's history."}
          </DialogDescription>
        </DialogHeader>

        {overtaken && (
          <div
            ref={notice}
            role="alert"
            tabIndex={-1}
            className="min-w-0 space-y-2 rounded-md border border-status-warning/60 p-3 text-sm outline-none"
          >
            <p className="[overflow-wrap:anywhere]">
              <span className="font-medium">
                {somebody} {removed ? "removed" : "changed"} this note while you were editing it.
              </span>{" "}
              {dirty ? "What you typed is still below." : "The form shows the note as it is now."}{" "}
              {removed && "Restore the note to save your text."}
            </p>
            <div role="region" aria-label="The note now" tabIndex={0} className="max-h-40 overflow-y-auto rounded-md border p-2">
              <p className="text-xs text-muted-foreground">
                The note now: {NOTE_TYPES[from.type]}
                {from.review_on && `, review after ${calendarDay(from.review_on)}`}
              </p>
              <p className="font-medium [overflow-wrap:anywhere]">{from.title}</p>
              <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{from.body}</p>
            </div>
            <div className="flex flex-wrap gap-2">
              {removed && (
                <Button
                  size="sm"
                  variant="outline"
                  disabled={pending}
                  onClick={bringBack}
                >
                  Restore the note
                </Button>
              )}
              {dirty && (
                <Button size="sm" variant="ghost" disabled={pending} onClick={() => setForm(noteForm(from))}>
                  Drop mine and use this
                </Button>
              )}
            </div>
          </div>
        )}

        <form onSubmit={save} className="min-w-0 space-y-3">
          <div>
            <label htmlFor={`${id}-title`} className="mb-1 block text-sm font-medium">
              Title
            </label>
            <Input
              id={`${id}-title`}
              value={form.title}
              maxLength={MAX_NOTE_TITLE}
              placeholder="The first line of the text when left empty"
              autoComplete="off"
              onChange={(e) => set({ title: e.target.value })}
            />
          </div>
          <div>
            <label htmlFor={`${id}-body`} className="mb-1 block text-sm font-medium">
              Text
            </label>
            <Textarea
              id={`${id}-body`}
              className="max-h-[40vh]"
              rows={6}
              value={form.body}
              aria-describedby={`${id}-help`}
              aria-invalid={bytes > MAX_NOTE_BYTES}
              onChange={(e) => set({ body: e.target.value })}
            />
            <p id={`${id}-help`} className="mt-1 text-xs text-muted-foreground">
              <span className={cn(bytes > MAX_NOTE_BYTES && "font-medium text-status-error")}>
                {bytes.toLocaleString()} of {MAX_NOTE_BYTES.toLocaleString()} bytes.
              </span>{" "}
              Point to the code, the spec or the ticket, which win over a note. Never put a secret here.
            </p>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label htmlFor={`${id}-type`} className="mb-1 block text-sm font-medium">
                Type
              </label>
              <select
                id={`${id}-type`}
                className={selectStyle}
                value={form.type}
                onChange={(e) => set({ type: e.target.value as NoteType })}
              >
                {Object.entries(NOTE_TYPES).map(([value, label]) => (
                  <option key={value} value={value}>
                    {label}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label htmlFor={`${id}-review`} className="mb-1 block text-sm font-medium">
                Review after
              </label>
              <Input
                id={`${id}-review`}
                type="date"
                className="dark:[color-scheme:dark]"
                value={form.review_on}
                aria-describedby={`${id}-review-help`}
                onChange={(e) => set({ review_on: e.target.value })}
              />
              <p id={`${id}-review-help`} className="mt-1 text-xs text-muted-foreground">
                {form.type === "plan"
                  ? "Left empty, a plan gets the day 14 days after it was written."
                  : "Optional. After this day the note may be out of date and leaves the briefing."}
              </p>
            </div>
          </div>
          <Refusal error={rereading ?? edit.error ?? restore.error} />
          {/* The keys keep the two rows apart: a button that became another one
              while it is pressed would do what the other does. */}
          {leaving ? (
            <div key="leaving" role="alertdialog" aria-label="Discard what you typed?" className="flex flex-wrap items-center justify-end gap-2">
              <p className="mr-auto text-sm">Discard what you typed?</p>
              <Button ref={keepEditing} type="button" variant="ghost" onClick={() => setLeaving(false)}>
                Keep editing
              </Button>
              <Button type="button" variant="destructive" onClick={onClose}>
                Discard
              </Button>
            </div>
          ) : (
            <div key="editing" className="flex flex-wrap justify-end gap-2">
              <Button type="button" variant="ghost" disabled={pending} onClick={leave}>
                Cancel
              </Button>
              <Button type="submit" disabled={!dirty || pending || removed || bytes > MAX_NOTE_BYTES || !form.body.trim()}>
                {edit.isPending ? "Saving..." : overtaken ? "Save mine over it" : "Save"}
              </Button>
            </div>
          )}
        </form>
      </DialogContent>
    </Dialog>
  );
}
