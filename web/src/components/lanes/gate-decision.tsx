import { useId, useState } from "react";
import { Link } from "react-router-dom";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Textarea } from "@/components/ui/textarea";
import { OwnerKeyDialog } from "@/components/shared/owner-key";
import { useDecideGate } from "@/hooks/use-lanes";
import { useOwnerPrompt } from "@/hooks/use-owner-key";
import { useMay } from "@/hooks/use-role";
import { acceptanceMissing, acceptanceProgress, rejectionDraft } from "@/lib/acceptance";
import { ago } from "@/lib/lanes";
import type { Gate, GateDecideRequest, GateItem, Lane } from "@/lib/types";

type Choice = "approve" | "reject";

function count(items: GateItem[], state: GateItem["state"]) {
  return items.filter((i) => i.state === state).length;
}

// GateDecision is the owner's part of a gate panel: Approve and Reject for a
// gate that is submitted, and a line saying why there is nothing to decide
// for one that is not.
//
// It is not what keeps an agent from approving. The server refuses a decision
// without an owner key of the project or a signed-in Project Admin; this only
// asks the owner for the key, or shows the controls to whom they are for,
// restates what is being decided, and shows the server's answer.
export function GateDecision({ slug, lane, gate }: { slug: string; lane: Lane; gate: Gate }) {
  const owner = useOwnerPrompt(slug);
  const may = useMay(slug);
  const decide = useDecideGate(slug);
  const [choice, setChoice] = useState<Choice | null>(null);
  const [notes, setNotes] = useState("");
  const [without, setWithout] = useState("");
  const missingId = useId();
  const flaggedId = useId();

  if (gate.status !== "submitted") {
    const why =
      gate.status === "open"
        ? "Nothing to decide yet: the owner approves or rejects this gate once the coordinator has submitted it."
        : gate.status === "rejected"
          ? "Nothing to decide now: the gate was rejected and can be decided again once the coordinator submits it again."
          : "";
    return why ? (
      <p role="note" className="text-sm text-muted-foreground">
        {why}
      </p>
    ) : null;
  }

  if (!may.admin) {
    return (
      <p role="note" className="rounded-md border bg-background p-4 text-sm">
        <span className="font-medium">This gate is waiting for a Project Admin</span>, who approves or
        rejects it.
      </p>
    );
  }

  function start(next: Choice) {
    owner.withKey(() => {
      decide.reset();
      setNotes(next === "reject" ? rejectionDraft(gate.acceptance) : "");
      setWithout("");
      setChoice(next);
    });
  }

  function close() {
    if (decide.isPending) return;
    setChoice(null);
  }

  const items = gate.items ?? [];
  const openItems = items.filter((i) => i.state === "open");
  const waived = items.filter((i) => i.state === "waived");
  const unblocks = gate.unblocks ?? [];
  const missing = acceptanceMissing(gate.acceptance);
  const skipped = gate.acceptance.items.filter((i) => i.mark?.result === "skipped");
  const approving = choice === "approve";
  const comment = notes.trim();
  const flagged = gate.benchmarks?.flagged ?? [];
  const unmeasured = gate.benchmarks?.missing ?? [];
  const reason = without.trim();
  const needsReason = choice === "approve" && unmeasured.length > 0 && reason === "";
  const needsComment = choice === "reject" && comment === "";

  function confirm() {
    if (!choice || needsComment || needsReason) return;
    const data: GateDecideRequest = { decision: choice };
    if (comment) data.notes = comment;
    if (approving && reason) data.without_results = reason;
    decide.mutate(
      { gateId: gate.id, data },
      { onSuccess: () => setChoice(null) },
    );
  }

  return (
    <div className="space-y-2 rounded-md border bg-background p-4">
      <p className="text-sm">
        <span className="font-medium">
          {owner.signedIn ? "This gate is waiting for a Project Admin." : "This gate is waiting for the owner."}
        </span>{" "}
        <span className="text-muted-foreground">
          Approving closes lane {lane.display_id}; rejecting returns it to the coordinator.
          {!owner.signedIn &&
            ` Either takes the project's owner key${owner.key ? "" : ", which you are asked for first"}.`}
        </span>
      </p>
      <div className="flex flex-wrap gap-2">
        <Button
          onClick={() => start("approve")}
          disabled={missing !== "" || flagged.length > 0}
          aria-describedby={[missing && missingId, flagged.length > 0 && flaggedId].filter(Boolean).join(" ") || undefined}
        >
          Approve...
        </Button>
        <Button variant="outline" onClick={() => start("reject")}>
          Reject...
        </Button>
      </div>

      {missing && (
        <p id={missingId} className="text-sm">
          Approving waits for the user acceptance list: {missing}.
        </p>
      )}

      {flagged.length > 0 && (
        <div id={flaggedId} className="text-sm">
          <p>
            Approving waits for these benchmarks. Each has to be fixed and
            measured again, or accepted on the{" "}
            <Link to={`/projects/${slug}/decisions`} className="tap text-primary hover:underline">
              Decisions
            </Link>{" "}
            tab. A filed ticket does not change it.
          </p>
          <ul className="list-disc pl-5">
            {flagged.map((f) => (
              <li key={f.display_id} className="break-words">
                {f.display_id} {f.name}: {[f.worse && "worse", f.over_target && "over target"].filter(Boolean).join(" and ")} in {f.environment}
                {f.decision_key ? `, decision ${f.decision_key}` : ". Nobody was asked yet: the next run there, or a change to the benchmark, asks"}
                {f.ticket_display_id && `, ticket ${f.ticket_display_id}`}
              </li>
            ))}
          </ul>
        </div>
      )}

      <OwnerKeyDialog {...owner.prompt} />

      <Dialog open={choice !== null} onOpenChange={(next) => !next && close()}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>
              {approving ? "Approve" : "Reject"} gate {gate.display_id}?
            </DialogTitle>
            <DialogDescription>
              {approving
                ? `Approving closes lane ${lane.display_id}. An approved gate and a closed lane are final.`
                : `Rejecting returns lane ${lane.display_id} to active. The coordinator reads your comment, makes the changes and submits the gate again as round ${gate.round + 1}.`}
            </DialogDescription>
          </DialogHeader>

          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
            <dt className="text-muted-foreground">Lane</dt>
            <dd>
              <span className="font-mono text-xs">{lane.display_id}</span> {lane.name}
            </dd>
            <dt className="text-muted-foreground">Gate</dt>
            <dd>
              <span className="font-mono text-xs">{gate.display_id}</span> {gate.title}
            </dd>
            <dt className="text-muted-foreground">Round</dt>
            <dd className="tabular-nums">
              {gate.round}
              {gate.submitted_at && (
                <span className="text-muted-foreground">
                  , submitted by {gate.submitted_by || "an unnamed agent"} {ago(gate.submitted_at)}
                </span>
              )}
            </dd>
            <dt className="text-muted-foreground">Checklist</dt>
            <dd className="space-y-1">
              <p className="tabular-nums">
                {items.length === 0
                  ? "No items."
                  : `${items.length} ${items.length === 1 ? "item" : "items"}: ${count(items, "done")} done, ${waived.length} waived, ${openItems.length} open.`}
              </p>
              {openItems.length > 0 && (
                <div className="text-status-warning">
                  <p className="font-medium">Still open:</p>
                  <ul className="list-disc pl-5">
                    {openItems.map((i) => (
                      <li key={i.id} className="break-words">
                        {i.text}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              {waived.length > 0 && (
                <div>
                  <p className="text-muted-foreground">Waived, so the gate passes without them:</p>
                  <ul className="list-disc pl-5">
                    {waived.map((i) => (
                      <li key={i.id} className="break-words">
                        {i.text}
                        {i.waive_note && <span className="text-muted-foreground"> ({i.waive_note})</span>}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </dd>
            {gate.acceptance.total > 0 && (
              <>
                <dt className="text-muted-foreground">User acceptance</dt>
                <dd className="space-y-1">
                  <p className="tabular-nums">{acceptanceProgress(gate.acceptance)}.</p>
                  {skipped.length > 0 && (
                    <div>
                      <p className="text-muted-foreground">Skipped, so nobody tried them:</p>
                      <ul className="list-disc pl-5">
                        {skipped.map((i) => (
                          <li key={i.id} className="break-words">
                            {i.step} <span className="text-muted-foreground">({i.mark?.note})</span>
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                </dd>
              </>
            )}
            {approving && unblocks.length > 0 && (
              <>
                <dt className="text-muted-foreground">Lets start</dt>
                <dd>{unblocks.map((l) => `${l.display_id} ${l.name}`).join(", ")}</dd>
              </>
            )}
          </dl>

          {approving && unmeasured.length > 0 && (
            <div className="space-y-2 text-sm">
              <p>
                These benchmarks have no result in {gate.benchmarks?.environment}{" "}
                {gate.benchmarks?.version ? `for version ${gate.benchmarks.version}` : "for this gate, which names no version"}:
              </p>
              <ul className="max-h-40 list-disc overflow-y-auto pl-5">
                {unmeasured.map((m) => (
                  <li key={m.display_id} className="break-words">
                    {m.display_id} {m.name}
                    {m.error && <span className="text-muted-foreground"> (failed: {m.error})</span>}
                  </li>
                ))}
              </ul>
              <label htmlFor="gate-without-results" className="block font-medium">
                Why approve without them (required)
              </label>
              <Textarea
                id="gate-without-results"
                value={without}
                onChange={(e) => setWithout(e.target.value)}
                maxLength={2000}
                rows={2}
                aria-required
                placeholder="Kept with the gate, in your name"
              />
            </div>
          )}

          <div>
            <label htmlFor="gate-decision-notes" className="mb-1 block text-sm font-medium">
              {approving ? "Comment (optional)" : "What has to change (required)"}
            </label>
            <Textarea
              id="gate-decision-notes"
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              rows={4}
              aria-required={!approving}
              placeholder={
                approving
                  ? "Anything to record with the approval"
                  : "The coordinator reads this to know what to change before submitting again"
              }
            />
            {needsComment && (
              <p className="mt-1 text-xs text-muted-foreground">A rejection needs a comment.</p>
            )}
          </div>

          {decide.error && (
            <div role="alert" className="space-y-1 rounded-md border border-status-error/40 p-3 text-sm">
              <p className="font-medium text-status-error">
                The gate was not {approving ? "approved" : "rejected"}. The server said:
              </p>
              <p className="whitespace-pre-wrap break-words">{decide.error.message}</p>
            </div>
          )}

          <p className="text-xs text-muted-foreground">
            {owner.signedIn
              ? "The decision is recorded in your name."
              : owner.key
                ? `The decision is sent with the owner key "${owner.key.name}".`
                : "No owner key is held now. Enter it to decide."}
          </p>

          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={close} disabled={decide.isPending}>
              Cancel
            </Button>
            {owner.ready ? (
              <Button
                variant={approving ? "default" : "destructive"}
                onClick={confirm}
                disabled={needsComment || needsReason || decide.isPending}
              >
                {decide.isPending
                  ? approving
                    ? "Approving..."
                    : "Rejecting..."
                  : approving
                    ? "Approve gate"
                    : "Reject gate"}
              </Button>
            ) : (
              <Button onClick={() => owner.withKey(() => decide.reset())}>Enter the owner key</Button>
            )}
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
