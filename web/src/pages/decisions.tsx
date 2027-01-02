import { useState, type FormEvent } from "react";
import { Link, useParams } from "react-router-dom";
import { Search } from "lucide-react";
import { usePageTitle } from "@/hooks/use-page-title";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { DecisionCard } from "@/components/shared/decisions";
import { openFirst } from "@/lib/decisions";
import { useDecisions } from "@/hooks/use-decisions";
import { useSpecs } from "@/hooks/use-specs";
import type { Decision, Spec } from "@/lib/types";

// What a decision is about, as a link to its page.
function Target({ slug, decision, specs }: { slug: string; decision: Decision; specs: Spec[] }) {
  if (decision.ticket_id) {
    const name = decision.ticket_display_id || decision.ticket_id.slice(0, 8);
    return (
      <Link
        to={`/projects/${slug}/tickets/${decision.ticket_display_id || decision.ticket_id}`}
        className="tap font-mono text-xs text-primary hover:underline"
      >
        {name}
      </Link>
    );
  }
  if (decision.spec_id) {
    const title = specs.find((s) => s.id === decision.spec_id)?.title;
    return (
      <Link to={`/projects/${slug}/specs/${decision.spec_id}`} className="tap text-xs text-primary hover:underline">
        Spec{title ? `: ${title}` : ""}
      </Link>
    );
  }
  // Benchmarks have no page to link to yet.
  if (decision.benchmark_id) {
    return (
      <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
        Benchmark {decision.benchmark_display_id}
        {decision.benchmark_environment && ` in ${decision.benchmark_environment}`}
      </span>
    );
  }
  const lane = decision.lane_display_id || decision.lane_id;
  return (
    <Link to={`/projects/${slug}/lanes/${lane}?tab=decisions`} className="tap font-mono text-xs text-primary hover:underline">
      Lane {decision.lane_display_id || decision.lane_id?.slice(0, 8)}
    </Link>
  );
}

// DecisionsPage is the project's list of decisions: every open question, the
// one that has waited longest first, each with the form that answers it; and
// below, the decisions already made, which can be searched.
export function DecisionsPage() {
  usePageTitle("Decisions");
  const { slug } = useParams<{ slug: string }>();
  const [typed, setTyped] = useState("");
  const [q, setQ] = useState("");
  const open = useDecisions(slug!, { status: "open" });
  const decided = useDecisions(slug!, q ? { status: "decided", q } : { status: "decided" });

  function search(e: FormEvent) {
    e.preventDefault();
    setQ(typed.trim());
  }

  const questions = openFirst(open.data ?? []);
  const made = decided.data ?? [];
  // The specs are read for their titles alone.
  const { data: specs } = useSpecs(slug!, undefined, [...questions, ...made].some((d) => d.spec_id));
  const list = (items: Decision[]) =>
    items.map((d) => (
      <DecisionCard
        key={d.id}
        slug={slug!}
        decision={d}
        about={<Target slug={slug!} decision={d} specs={specs ?? []} />}
      />
    ));

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Open questions ({questions.length})</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          {open.error && (
            <p role="alert" className="text-sm text-status-error">
              {open.error.message}
            </p>
          )}
          {open.isLoading ? (
            <p className="text-sm text-muted-foreground">Loading questions...</p>
          ) : (
            questions.length === 0 &&
            !open.error && (
              <p className="text-sm text-muted-foreground">
                No question is waiting for an answer. Agents ask through the API; a question can
                also be asked from a ticket's or a spec's page.
              </p>
            )
          )}
          {list(questions)}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
          <CardTitle className="text-base">Decided ({made.length})</CardTitle>
          <form onSubmit={search} className="flex w-full max-w-84 items-center gap-2" role="search">
            <Input
              aria-label="Search decisions"
              placeholder="Search key, question, answer, note..."
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              className="flex-1"
            />
            <Button type="submit" size="sm" variant="outline" aria-label="Search">
              <Search className="h-4 w-4" />
            </Button>
          </form>
        </CardHeader>
        <CardContent className="space-y-3">
          {decided.error && (
            <p role="alert" className="text-sm text-status-error">
              {decided.error.message}
            </p>
          )}
          {decided.isLoading ? (
            <p className="text-sm text-muted-foreground">Loading decisions...</p>
          ) : (
            made.length === 0 &&
            !decided.error && (
              <p className="text-sm text-muted-foreground">
                {q ? `No decision matches "${q}".` : "No decision has been recorded yet."}
              </p>
            )
          )}
          {list(made)}
        </CardContent>
      </Card>
    </div>
  );
}
