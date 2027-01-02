import { useMay } from "@/hooks/use-role";
import { useMe } from "@/hooks/use-session";
import { useId, useState, type FormEvent, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { OwnerKeyDialog } from "@/components/shared/owner-key";
import { useOwnerPrompt } from "@/hooks/use-owner-key";
import { useAnswerDecision, useAskDecision, useDecision, useDecisions } from "@/hooks/use-decisions";
import { ApiError } from "@/lib/api";
import { openFirst, ownerAnswers, readDecidedBy, rememberDecidedBy } from "@/lib/decisions";
import { decisionStatusTone, pill } from "@/lib/tones";
import type { Decision, DecisionAnswerRequest, DecisionCreateRequest, DecisionStatus } from "@/lib/types";

const statusLabels: Record<DecisionStatus, string> = {
  open: "open question",
  decided: "decided",
  superseded: "superseded",
};

function day(at?: string) {
  return at ? new Date(at).toLocaleDateString() : "";
}

export function DecisionStatusBadge({ status }: { status: DecisionStatus }) {
  return (
    <Badge variant="secondary" className={pill[decisionStatusTone[status]]}>
      {statusLabels[status]}
    </Badge>
  );
}

// The answer of a record: what was chosen, who decided and when, who entered
// it when that is someone else, and the note.
function DecisionAnswer({ decision }: { decision: Decision }) {
  if (!decision.chosen) return null;
  return (
    <div className="space-y-1 text-sm">
      <p>
        <span className="text-muted-foreground">Answer: </span>
        <span className="font-medium">{decision.chosen}</span>
      </p>
      <p className="text-xs text-muted-foreground">
        Decided by {decision.decided_by} on {day(decision.decided_at)}
        {decision.recorded_by && decision.recorded_by !== decision.decided_by && (
          <>, recorded by {decision.recorded_by}</>
        )}
      </p>
      {decision.note && <p className="whitespace-pre-wrap text-muted-foreground">{decision.note}</p>}
    </div>
  );
}

// The records a decision replaced, most recent first, read when shown.
function DecisionHistory({ slug, decision }: { slug: string; decision: Decision }) {
  const { data, isLoading, error } = useDecision(slug, decision.id);
  if (isLoading) return <p className="text-sm text-muted-foreground">Loading history...</p>;
  if (error) {
    return (
      <p role="alert" className="text-sm text-status-error">
        {error.message}
      </p>
    );
  }
  const history = data?.history ?? [];
  return (
    <ol aria-label={`History of ${decision.key}`} className="space-y-2 border-l pl-3">
      {history.map((old) => (
        <li key={old.id} className="space-y-1">
          <p className="text-xs text-muted-foreground">
            Replaced on {day(old.superseded_at)}
            {old.key !== decision.key && <>, as {old.key}</>}
          </p>
          {old.question !== decision.question && <p className="text-sm">{old.question}</p>}
          {old.chosen ? (
            <DecisionAnswer decision={old} />
          ) : (
            <p className="text-sm text-muted-foreground">Not answered.</p>
          )}
        </li>
      ))}
    </ol>
  );
}

/** What became of an answer: the record as the server keeps it, or why it was refused. */
export interface AnswerOutcome {
  decision: Decision;
  chosen: string;
  recorded?: Decision;
  error?: Error;
}

const OTHER = "\u0000other";

// The answer to a decision: one of its options or any other text, a note, and
// who decided. The server never guesses who decided, so the form asks; the
// last name given in this browser is offered, or the name of whoever is signed in.
function AnswerForm({
  decision,
  pending,
  refusal,
  onAnswer,
  onCancel,
}: {
  decision: Decision;
  // The server's last refusal, null for none.
  refusal: Error | null;
  pending: boolean;
  onAnswer: (answer: { chosen: string; note: string; decidedBy: string }) => void;
  onCancel?: () => void;
}) {
  const id = useId();
  const options = decision.options ?? [];
  const [picked, setPicked] = useState(options.length > 0 ? "" : OTHER);
  // After a conflict the choice is made again, by what the question is now. What
  // was typed stays.
  const [refused, setRefused] = useState(refusal);
  if (refusal !== refused) {
    setRefused(refusal);
    if (refusal instanceof ApiError && refusal.status === 409 && options.length > 0) setPicked("");
  }
  const [other, setOther] = useState("");
  const [note, setNote] = useState("");
  const { data: me } = useMe();
  // Somebody signed in decides as themselves: the server names them.
  const myName = me?.user?.display_name || me?.user?.email;
  const [decidedBy, setDecidedBy] = useState(readDecidedBy);

  // An option that is no longer offered is not chosen.
  const chosen = (picked === OTHER ? other : options.includes(picked) ? picked : "").trim();
  const by = myName || decidedBy.trim();

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!chosen || !by) return;
    onAnswer({ chosen, note: note.trim(), decidedBy: by });
  }

  return (
    <form onSubmit={submit} className="space-y-3 rounded-md border p-3" aria-label={`Answer ${decision.key}`}>
      {options.length > 0 && (
        <fieldset className="min-w-0 space-y-1">
          <legend className="text-xs font-medium text-muted-foreground">Answer</legend>
          {[...options, OTHER].map((option) => (
            <label key={option} className="flex items-center gap-2 text-sm [overflow-wrap:anywhere] pointer-coarse:min-h-8">
              <input
                type="radio"
                name={`${id}-chosen`}
                checked={picked === option}
                onChange={() => setPicked(option)}
                className="shrink-0 accent-primary"
              />
              {option === OTHER ? "Another answer" : option}
            </label>
          ))}
        </fieldset>
      )}
      {picked === OTHER && (
        <Input
          aria-label={options.length > 0 ? "Another answer" : "Answer"}
          placeholder="What was decided"
          value={other}
          onChange={(e) => setOther(e.target.value)}
        />
      )}
      <Textarea
        aria-label="Note"
        placeholder="Why, or anything the answer depends on (optional)"
        value={note}
        onChange={(e) => setNote(e.target.value)}
        rows={2}
      />
      <div className="flex flex-wrap items-center gap-2">
        {myName ? (
          <span className="text-xs text-muted-foreground">Decided by {myName}</span>
        ) : (
          <Input
            aria-label="Decided by"
            placeholder="Who decided: a name"
            value={decidedBy}
            onChange={(e) => setDecidedBy(e.target.value)}
            className="max-w-xs"
          />
        )}
        <Button type="submit" size="sm" disabled={!chosen || !by || pending}>
          Record answer
        </Button>
        {onCancel && (
          <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
            Cancel
          </Button>
        )}
      </div>
    </form>
  );
}

// DecisionCard shows one current decision: the question, its options, the
// answer, and on request the records it replaced. An open question carries
// the form that answers it; a decided one can have its answer replaced, which
// the server keeps as a new record. The server's refusal is shown as is.
export function DecisionCard({
  slug,
  decision,
  about,
  historyOpen = false,
  onOutcome,
}: {
  slug: string;
  decision: Decision;
  // What the decision is about, where the page does not already say.
  about?: ReactNode;
  historyOpen?: boolean;
  // For a page that the question leaves once it is answered.
  onOutcome?: (outcome: AnswerOutcome) => void;
}) {
  const may = useMay(slug);
  const mutation = useAnswerDecision();
  const owner = useOwnerPrompt(slug);
  const [showHistory, setShowHistory] = useState(historyOpen);
  const [changing, setChanging] = useState(false);
  const options = decision.options ?? [];
  const open = decision.status === "open";

  function answer({ chosen, note, decidedBy }: { chosen: string; note: string; decidedBy: string }) {
    const data: DecisionAnswerRequest = { chosen, decided_by: decidedBy };
    if (note) data.note = note;
    if (!open) data.supersede = true;
    const asOwner = ownerAnswers(decision, chosen);
    const send = () =>
      mutation.mutate(
        { slug, decisionId: decision.id, data, asOwner },
        {
          onSuccess: (recorded) => {
            rememberDecidedBy(decidedBy);
            setChanging(false);
            onOutcome?.({ decision, chosen, recorded });
          },
          onError: (error) => onOutcome?.({ decision, chosen, error }),
        },
      );
    if (asOwner) owner.withKey(send);
    else send();
  }

  return (
    <article aria-label={`Decision ${decision.key}`} className="space-y-2 rounded-md border p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 font-mono text-xs font-semibold">{decision.key}</span>
        <DecisionStatusBadge status={decision.status} />
        {about}
        <span className="ml-auto text-xs text-muted-foreground">
          Asked by {decision.asked_by} on {day(decision.created_at)}
        </span>
      </div>
      <p className="whitespace-pre-wrap text-sm">{decision.question}</p>
      {options.length > 0 && !open && (
        <p className="text-xs text-muted-foreground">Options: {options.join(" / ")}</p>
      )}
      <DecisionAnswer decision={decision} />
      {decision.benchmark_ticket && (
        <p className="text-sm">
          <span className="text-muted-foreground">Ticket: </span>
          <Link
            to={`/projects/${slug}/tickets/${decision.benchmark_ticket}`}
            className="tap font-mono text-xs text-primary hover:underline"
          >
            {decision.benchmark_ticket}
          </Link>
        </p>
      )}
      <OwnerKeyDialog {...owner.prompt} />

      {open && may.work && <AnswerForm decision={decision} pending={mutation.isPending} refusal={mutation.error} onAnswer={answer} />}
      {decision.status === "decided" && may.work &&
        (changing ? (
          <AnswerForm
            decision={decision}
            pending={mutation.isPending}
            refusal={mutation.error}
            onAnswer={answer}
            onCancel={() => setChanging(false)}
          />
        ) : (
          <Button size="sm" variant="ghost" onClick={() => setChanging(true)}>
            Change the answer
          </Button>
        ))}
      {mutation.error && (
        <p role="alert" className="text-sm text-status-error">
          {mutation.error.message}
        </p>
      )}

      {decision.supersedes_id && (
        <div className="space-y-2">
          <Button
            size="sm"
            variant="ghost"
            aria-expanded={showHistory}
            onClick={() => setShowHistory(!showHistory)}
          >
            {showHistory ? "Hide history" : "Show history"}
          </Button>
          {showHistory && <DecisionHistory slug={slug} decision={decision} />}
        </div>
      )}
    </article>
  );
}

// A new open question about one ticket or spec.
function AskForm({
  slug,
  target,
  onDone,
}: {
  slug: string;
  target: Pick<DecisionCreateRequest, "ticket_id" | "spec_id">;
  onDone: () => void;
}) {
  const mutation = useAskDecision();
  const [key, setKey] = useState("");
  const [question, setQuestion] = useState("");
  const [options, setOptions] = useState("");

  function submit(e: FormEvent) {
    e.preventDefault();
    const data: DecisionCreateRequest = { ...target, key: key.trim(), question: question.trim() };
    const list = options
      .split("\n")
      .map((o) => o.trim())
      .filter(Boolean);
    if (list.length > 0) data.options = list;
    mutation.mutate({ slug, data }, { onSuccess: onDone });
  }

  return (
    <form onSubmit={submit} className="space-y-2 rounded-md border p-3" aria-label="Ask a question">
      <Input
        aria-label="Key"
        placeholder="A short name, such as CR-4"
        value={key}
        onChange={(e) => setKey(e.target.value)}
        className="max-w-xs"
      />
      <Textarea
        aria-label="Question"
        placeholder="The question for the owner"
        value={question}
        onChange={(e) => setQuestion(e.target.value)}
        rows={2}
      />
      <Textarea
        aria-label="Options"
        placeholder="Options, one per line (optional)"
        value={options}
        onChange={(e) => setOptions(e.target.value)}
        rows={2}
      />
      <div className="flex items-center gap-2">
        <Button type="submit" size="sm" disabled={!key.trim() || !question.trim() || mutation.isPending}>
          Ask
        </Button>
        <Button type="button" size="sm" variant="ghost" onClick={onDone}>
          Cancel
        </Button>
      </div>
      {mutation.error && (
        <p role="alert" className="text-sm text-status-error">
          {mutation.error.message}
        </p>
      )}
    </form>
  );
}

// TargetDecisions is the "Decisions" section of a ticket page or a spec page:
// the current decisions about that ticket or spec, open questions first, each
// with its history. A ticket page (ticketId set) also lists the decisions
// about the ticket's spec, marked as such, since they bind the ticket too.
export function TargetDecisions({
  slug,
  ticketId,
  specId,
  readOnly: deleted,
}: {
  slug: string;
  // The ticket, by display id or UUID, on a ticket page.
  ticketId?: string;
  // The spec of a spec page, or the spec of the ticket on a ticket page.
  specId?: string;
  readOnly?: boolean;
}) {
  const [asking, setAsking] = useState(false);
  const may = useMay(slug);
  const readOnly = deleted || !may.work;
  const own = useDecisions(slug, ticketId ? { ticket_id: ticketId } : { spec_id: specId });
  const fromSpec = useDecisions(slug, { spec_id: specId }, Boolean(ticketId && specId));

  const what = ticketId ? "ticket" : "spec";
  const mine = openFirst(own.data ?? []);
  const inherited = ticketId ? openFirst(fromSpec.data ?? []) : [];
  const error = own.error ?? fromSpec.error;
  const total = mine.length + inherited.length;

  // A deleted ticket or spec with no decisions has nothing to show or to ask.
  if (readOnly && total === 0 && !error) return null;

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between">
        <CardTitle className="text-base">Decisions{total > 0 ? ` (${total})` : ""}</CardTitle>
        {!readOnly && !asking && (
          <Button size="sm" variant="outline" onClick={() => setAsking(true)}>
            Ask a question
          </Button>
        )}
      </CardHeader>
      <CardContent className="space-y-3">
        {own.isLoading && <p className="text-sm text-muted-foreground">Loading decisions...</p>}
        {error && (
          <p role="alert" className="text-sm text-status-error">
            {error.message}
          </p>
        )}
        {!own.isLoading && !error && total === 0 && (
          <p className="text-sm text-muted-foreground">
            No questions have been asked about this {what}, and no decisions recorded.
          </p>
        )}
        {mine.map((d) => (
          <DecisionCard key={d.id} slug={slug} decision={d} historyOpen />
        ))}
        {inherited.map((d) => (
          <DecisionCard
            key={d.id}
            slug={slug}
            decision={d}
            historyOpen
            about={<Badge variant="outline">about this ticket's spec</Badge>}
          />
        ))}
        {asking && (
          <AskForm
            slug={slug}
            target={ticketId ? { ticket_id: ticketId } : { spec_id: specId }}
            onDone={() => setAsking(false)}
          />
        )}
      </CardContent>
    </Card>
  );
}
