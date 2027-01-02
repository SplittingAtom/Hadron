import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { BenchmarkLink } from "@/components/benchmarks/link";
import { QuestionRow } from "@/components/benchmarks/question-row";
import { DecisionCard, type AnswerOutcome } from "@/components/shared/decisions";
import { useDecision } from "@/hooks/use-decisions";
import { decisions } from "@/lib/api";
import type { Benchmark, BenchmarkWaiting } from "@/lib/types";

// How many questions are shown before the rest is asked for, so that the
// benchmarks are not far below them.
const FIRST_QUESTIONS = 5;

/** What needs the owner, as the server lists it, a row each that opens to the card of the Decisions tab. */
export function NeedsOwner({ slug, waiting, list }: { slug: string; waiting: BenchmarkWaiting[]; list: Benchmark[] }) {
  const [all, setAll] = useState(false);
  const byID = new Map(list.map((b) => [b.display_id, b]));
  // One of a benchmark that was made since the list was read comes with the next list.
  const known = waiting.filter((w) => byID.has(w.benchmark_display_id));
  const [notice, onOutcome] = useNotice(slug);
  return (
    <>
      {notice}
      {known.length > 0 && (
        <ul className="divide-y">
          {(all ? known : known.slice(0, FIRST_QUESTIONS)).map((w) => {
            const b = byID.get(w.benchmark_display_id)!;
            return (
              <QuestionRow key={w.decision_key} slug={slug} waiting={w} benchmark={b} startOpen={known.length === 1}>
                <Question slug={slug} decisionKey={w.decision_key} name={b.name} onOutcome={onOutcome} />
              </QuestionRow>
            );
          })}
        </ul>
      )}
      {!all && known.length > FIRST_QUESTIONS && (
        <Button variant="outline" size="sm" onClick={() => setAll(true)}>
          Show all {known.length}
        </Button>
      )}
    </>
  );
}

/** The same on the page of one benchmark, where each is open. */
export function OwnQuestions({ slug, waiting }: { slug: string; waiting: BenchmarkWaiting[] }) {
  const [notice, onOutcome] = useNotice(slug);
  return (
    <>
      {notice}
      {waiting.map((w) => (
        <Question key={w.decision_key} slug={slug} decisionKey={w.decision_key} onOutcome={onOutcome} />
      ))}
    </>
  );
}

/** One question, read by its key: open, or answered with an acceptance that has ended. */
function Question({ slug, decisionKey, name, onOutcome }: { slug: string; decisionKey: string; name?: string; onOutcome: (o: AnswerOutcome) => void }) {
  const { data, error } = useDecision(slug, decisionKey);
  if (!data) {
    return error ? (
      <p role="alert" className="text-sm text-status-error">
        {decisionKey}: {error.message}
      </p>
    ) : (
      <p className="text-sm text-muted-foreground">Loading {decisionKey}...</p>
    );
  }
  const ended = data.status === "decided" && /^accept/i.test(data.chosen ?? "");
  return (
    <div className="space-y-1">
      {ended && <p className="text-sm">Its acceptance has ended, and it is still worse or off target. Change the answer below.</p>}
      <DecisionCard slug={slug} decision={data} about={<BenchmarkLink slug={slug} decision={data} name={name} />} onOutcome={onOutcome} />
    </div>
  );
}

/**
 * What became of the last answer, in a line that takes the focus: the question
 * leaves the page with its form once it is answered, by this person or another.
 */
function useNotice(slug: string) {
  const [said, setSaid] = useState<{ text: string; refused: boolean }>();
  const line = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    if (said) line.current?.focus();
  }, [said]);

  async function onOutcome({ decision, chosen, recorded, error }: AnswerOutcome) {
    if (recorded) {
      const ticket = recorded.benchmark_ticket ? ` Its ticket is ${recorded.benchmark_ticket}.` : "";
      setSaid({ text: `${decision.key} is answered: ${recorded.chosen}.${ticket}`, refused: false });
      return;
    }
    const lost = `Your answer to ${decision.key}, "${chosen}", was not recorded`;
    try {
      const now = await decisions.get(slug, decision.key);
      // The question is still there, and its card says what is wrong.
      if (now.status === decision.status && (now.status === "open" || now.id === decision.id)) return setSaid(undefined);
      setSaid({
        text: now.status === "open" ? `${lost}: the question was asked anew.` : `${lost}: ${now.decided_by} had answered "${now.chosen}".`,
        refused: true,
      });
    } catch {
      setSaid({ text: `${lost}: ${error?.message}`, refused: true });
    }
  }
  const notice = said && (
    <p
      ref={line}
      tabIndex={-1}
      role="status"
      className={`rounded-md border px-3 py-2 text-sm [overflow-wrap:anywhere] focus-visible:outline-2 focus-visible:outline-ring ${said.refused ? "border-status-error/50 text-status-error" : ""}`}
    >
      {said.text}
    </p>
  );
  return [notice, onOutcome] as const;
}
