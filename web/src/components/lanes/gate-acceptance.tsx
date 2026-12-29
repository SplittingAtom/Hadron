import { useEffect, useId, useRef, useState } from "react";
import { CircleCheck, CircleX, ExternalLink, MinusCircle } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { TicketLink } from "@/components/lanes/lane-plan";
import { OwnerKeyDialog } from "@/components/shared/owner-key";
import { useMarkAcceptance } from "@/hooks/use-lanes";
import { useOwnerPrompt } from "@/hooks/use-owner-key";
import { useMay } from "@/hooks/use-role";
import { acceptanceProgress, lastFound, linkOf } from "@/lib/acceptance";
import { ago, exact } from "@/lib/lanes";
import { pill } from "@/lib/tones";
import type { AcceptanceItem, AcceptanceMark, AcceptanceResult, Gate } from "@/lib/types";

const icons = { passed: CircleCheck, failed: CircleX, skipped: MinusCircle };
const tones = { passed: pill.success, failed: pill.danger, skipped: pill.neutral };

function Found({ mark, before }: { mark: AcceptanceMark; before?: boolean }) {
  const Icon = icons[mark.result];
  return (
    <div className="space-y-1 text-sm">
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-muted-foreground">
        {before && <span>Last time:</span>}
        <Badge variant="secondary" className={before ? pill.neutral : tones[mark.result]}>
          <Icon aria-hidden />
          {mark.result}
        </Badge>
        <span className="break-words">
          by {mark.marked_by},{" "}
          <time dateTime={mark.marked_at} title={exact(mark.marked_at)}>
            {ago(mark.marked_at)}
          </time>
        </span>
      </p>
      {mark.note && <p className="whitespace-pre-wrap break-words">{mark.note}</p>}
    </div>
  );
}

const asks: Record<"failed" | "skipped", { label: string; save: string }> = {
  failed: { label: "What went wrong?", save: "Save as failed" },
  skipped: { label: "Why can it not be tried?", save: "Save as skipped" },
};

// One thing to try. Pass saves at once; Fail and Skip ask for a note first.
function Item({ slug, gate, item, number }: { slug: string; gate: Gate; item: AcceptanceItem; number: number }) {
  const may = useMay(slug);
  const owner = useOwnerPrompt(slug);
  const save = useMarkAcceptance(slug);
  const [asking, setAsking] = useState<"failed" | "skipped" | null>(null);
  const [note, setNote] = useState("");
  const id = useId();
  // The note's form and Clear go away when they are used. The keyboard's
  // focus then goes to this item's buttons, not to the top of the page.
  const buttons = useRef<HTMLDivElement>(null);
  const refocus = useRef(false);
  useEffect(() => {
    if (!refocus.current || !buttons.current) return;
    refocus.current = false;
    buttons.current.focus();
  });
  const submitted = gate.status === "submitted";
  const before = lastFound(gate, item);
  const url = linkOf(item);
  const about = `${id}-step`;

  function closeNote() {
    refocus.current = true;
    setAsking(null);
  }

  function mark(result: AcceptanceResult | null, said = "") {
    if (save.isPending) return;
    owner.withKey(() =>
      save.mutate(
        { itemId: item.id, submission: gate.submission, result, note: said },
        { onSuccess: () => (result === "passed" ? undefined : closeNote()) },
      ),
    );
  }

  function ask(result: "failed" | "skipped") {
    save.reset();
    setNote(item.mark?.result === result ? (item.mark.note ?? "") : "");
    setAsking(result);
  }

  const chosen = (result: AcceptanceResult) => (item.mark?.result === result ? "secondary" : "outline");

  return (
    <li className="space-y-3 rounded-md border bg-background p-4">
      <div className="space-y-1">
        <p id={about} className="whitespace-pre-wrap break-words text-sm font-medium">
          <span className="mr-2 tabular-nums text-muted-foreground">{number}.</span>
          {item.step}
        </p>
        <p className="whitespace-pre-wrap break-words text-sm">
          <span className="text-muted-foreground">You should see: </span>
          {item.expect}
        </p>
        {(url || item.source_ticket_id) && (
          <p className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
            {url && (
              <a
                href={url}
                target="_blank"
                rel="noopener noreferrer"
                aria-describedby={about}
                className="inline-flex items-center gap-1 py-1 text-primary hover:underline"
              >
                Open the page <ExternalLink aria-hidden className="size-3.5" />
                <span className="sr-only">(in a new tab)</span>
              </a>
            )}
            {item.source_ticket_id && (
              <TicketLink slug={slug} id={item.source_ticket_id} displayId={item.source_ticket_display_id} />
            )}
          </p>
        )}
      </div>

      {item.mark && item.mark !== before && <Found mark={item.mark} />}
      {before && <Found mark={before} before />}

      {submitted && may.work && asking === null && (
        <div
          ref={buttons}
          tabIndex={-1}
          role="group"
          aria-labelledby={about}
          aria-busy={save.isPending}
          className="flex flex-wrap gap-2 rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Button
            variant={chosen("passed")}
            aria-pressed={item.mark?.result === "passed"}
            onClick={() => mark("passed")}
          >
            <CircleCheck aria-hidden /> Pass
          </Button>
          <Button
            variant={chosen("failed")}
            aria-pressed={item.mark?.result === "failed"}
            onClick={() => ask("failed")}
          >
            <CircleX aria-hidden /> Fail...
          </Button>
          {may.admin && (
            <Button
              variant={chosen("skipped")}
              aria-pressed={item.mark?.result === "skipped"}
              onClick={() => ask("skipped")}
            >
              <MinusCircle aria-hidden /> Skip...
            </Button>
          )}
          {item.mark && (
            <Button variant="ghost" onClick={() => mark(null)}>
              Clear
            </Button>
          )}
        </div>
      )}

      {submitted && may.work && asking !== null && (
        <form
          className="space-y-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (note.trim()) mark(asking, note.trim());
          }}
        >
          <label htmlFor={`${id}-note`} className="block text-sm font-medium">
            {asks[asking].label}
          </label>
          <Textarea
            id={`${id}-note`}
            aria-describedby={about}
            autoFocus
            required
            rows={3}
            maxLength={2000}
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
          <div className="flex flex-wrap gap-2">
            <Button type="submit" disabled={!note.trim() || save.isPending}>
              {save.isPending ? "Saving..." : asks[asking].save}
            </Button>
            <Button type="button" variant="ghost" disabled={save.isPending} onClick={closeNote}>
              Cancel
            </Button>
          </div>
        </form>
      )}

      {save.error && (
        <p role="alert" className="break-words text-sm text-status-error">
          Not saved. {save.error.message}
        </p>
      )}
      <OwnerKeyDialog {...owner.prompt} />
    </li>
  );
}

// The user acceptance list of a gate: what a person tries in the running
// application before the gate is approved. Whether somebody may mark an item
// is the server's to decide; the page keeps away what it would refuse.
export function GateAcceptanceList({ slug, gate }: { slug: string; gate: Gate }) {
  const titleId = useId();
  const list = gate.acceptance;
  if (list.total === 0) return null;
  const counted = gate.status === "submitted" || gate.status === "approved";
  return (
    <section aria-labelledby={titleId} className="space-y-2">
      <h4 id={titleId} className="text-sm font-medium">
        User acceptance
      </h4>
      <p role="status" className="text-sm tabular-nums text-muted-foreground">
        {counted
          ? `${acceptanceProgress(list)}.`
          : `${list.total} to try once the gate is submitted.`}
      </p>
      <ol className="space-y-3">
        {list.items.map((item, i) => (
          <Item key={item.id} slug={slug} gate={gate} item={item} number={i + 1} />
        ))}
      </ol>
    </section>
  );
}
