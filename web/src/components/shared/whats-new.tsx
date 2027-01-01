import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import {
  Bell,
  Coins,
  Columns3,
  FolderTree,
  Gift,
  Link2,
  MessageCircleQuestion,
  Sparkles,
  Ticket,
  Wrench,
  type LucideIcon,
} from "lucide-react";
import bundledNotes from "virtual:release-notes";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { keyboardScroll } from "@/lib/keyboard-scroll";
import {
  autoOpenBlocked,
  browserSeenStore,
  groupByArea,
  latestNotes,
  onWhatsNewRequest,
  requestWhatsNew,
  seenAfter,
  unseenNotes,
  type ReleaseNote,
  type SeenStore,
} from "@/lib/release-notes";

const ICONS: Record<ReleaseNote["icon"], LucideIcon> = {
  sparkles: Sparkles,
  board: Columns3,
  ticket: Ticket,
  question: MessageCircleQuestion,
  link: Link2,
  coins: Coins,
  folder: FolderTree,
  bell: Bell,
  wrench: Wrench,
};

/** How long an opening that would get in the way waits before it tries again. */
const AUTO_OPEN_RETRY_MS = 2_000;

interface Display {
  notes: ReleaseNote[];
  /** New to this browser; otherwise the latest notes, asked for by hand. */
  fresh: boolean;
}

/**
 * The What's new dialog: the release notes compiled into this build
 * (release-notes/) that this browser has not been shown, newest first and
 * grouped by area. It opens by itself once after a page load that brings such
 * notes, waiting while another dialog is open or a field is being typed in,
 * and from the header button, where with nothing new it lists the latest
 * notes. Closing it, by Got it, Esc, the overlay or a note's link, records
 * the notes it showed as seen (lib/release-notes.ts).
 */
export function WhatsNew({
  notes = bundledNotes,
  store: given,
}: {
  notes?: ReleaseNote[];
  store?: SeenStore;
}) {
  const [store] = useState(() => given ?? browserSeenStore());
  const [open, setOpen] = useState(false);
  // Kept after closing, so that the dialog does not change while it fades.
  const [display, setDisplay] = useState<Display | null>(null);
  const gotIt = useRef<HTMLButtonElement | null>(null);

  useEffect(() => {
    // Without storage the same notes would open on every load.
    if (!store.usable()) return;
    let timer: number;
    const attempt = () => {
      const fresh = unseenNotes(notes, store.read());
      if (fresh.length === 0) return;
      if (autoOpenBlocked(document)) {
        timer = window.setTimeout(attempt, AUTO_OPEN_RETRY_MS);
        return;
      }
      setDisplay({ notes: fresh, fresh: true });
      setOpen(true);
    };
    timer = window.setTimeout(attempt, 0);
    return () => window.clearTimeout(timer);
  }, [notes, store]);

  const openByHand = useCallback(() => {
    const fresh = store.usable() ? unseenNotes(notes, store.read()) : [];
    setDisplay(
      fresh.length > 0 ? { notes: fresh, fresh: true } : { notes: latestNotes(notes), fresh: false },
    );
    setOpen(true);
  }, [notes, store]);
  useEffect(() => onWhatsNewRequest(openByHand), [openByHand]);

  const onOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next && display?.fresh) store.write(seenAfter(display.notes, store.read(), notes));
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        // The notes scroll between the heading and Got it, which stay in view.
        bodyClassName="grid-rows-[auto_minmax(0,1fr)_auto]"
        onOpenAutoFocus={(event) => {
          // Start on Got it, not on the first note's link.
          event.preventDefault();
          gotIt.current?.focus();
        }}
      >
        <DialogHeader>
          <DialogTitle>What's new in Hadron</DialogTitle>
          <DialogDescription>
            {display === null || display.fresh
              ? "What changed since you last looked."
              : "Nothing new since you last looked. The latest changes:"}
          </DialogDescription>
        </DialogHeader>
        <div ref={keyboardScroll} role="group" aria-label="What changed" className="-mr-2 grid content-start gap-5 overflow-y-auto pr-2">
          {groupByArea(display?.notes ?? []).map((group) => (
            <section key={group.area} aria-label={group.area} className="grid gap-2">
              <h3 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                {group.area}
              </h3>
              <ul className="grid gap-3">
                {group.notes.map((note) => {
                  const Icon = ICONS[note.icon];
                  return (
                    <li key={note.id} className="flex gap-3">
                      <Icon aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-primary" />
                      <div className="grid gap-0.5 text-sm">
                        <span className="font-medium">{note.title}</span>
                        <span className="text-muted-foreground">{note.summary}</span>
                        {note.link && (
                          <Link
                            to={note.link}
                            onClick={() => onOpenChange(false)}
                            className="w-fit text-primary underline underline-offset-2"
                          >
                            Learn more<span className="sr-only">: {note.title}</span>
                          </Link>
                        )}
                      </div>
                    </li>
                  );
                })}
              </ul>
            </section>
          ))}
        </div>
        <DialogFooter>
          <Button ref={gotIt} onClick={() => onOpenChange(false)}>
            Got it
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** The header button that opens What's new. */
export function WhatsNewButton() {
  return (
    <Button
      variant="ghost"
      size="sm"
      className="h-8 w-8 p-0"
      onClick={requestWhatsNew}
      title="What's new"
      aria-label="What's new"
    >
      <Gift className="h-4 w-4" />
    </Button>
  );
}
