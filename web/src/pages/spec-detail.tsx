import { useState, type FormEvent } from "react";
import { useParams, Link } from "react-router-dom";
import { usePageTitle } from "@/hooks/use-page-title";
import { useSpec, useSpecTickets, useUpdateSpec, useTransitionSpec } from "@/hooks/use-specs";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { SpecStatusBadge, TicketStatusBadge } from "@/components/shared/status-badge";
import { TypeBadge } from "@/components/shared/type-badge";
import { CostDisplay } from "@/components/shared/cost-display";
import { Markdown } from "@/components/shared/markdown";
import { ErrorMessage } from "@/components/shared/error-message";
import { DeletedNotice } from "@/components/shared/deleted-notice";
import { TargetDecisions } from "@/components/shared/decisions";
import { ApiError } from "@/lib/api";
import { useMay } from "@/hooks/use-role";
import { Save, ArrowRight } from "lucide-react";
import type { Spec, SpecStatus, SpecUpdateRequest } from "@/lib/types";

const transitions: Record<SpecStatus, SpecStatus[]> = {
  draft: ["review"],
  review: ["draft", "approved"],
  approved: ["in_progress"],
  in_progress: ["complete"],
  complete: [],
};

// Each spec has a page of its own: the key keeps what is typed about one spec
// from being saved onto the next.
export function SpecDetailPage() {
  const { slug, specId } = useParams<{ slug: string; specId: string }>();
  return <SpecBody key={`${slug}/${specId}`} slug={slug!} specId={specId!} />;
}

function SpecBody({ slug, specId }: { slug: string; specId: string }) {
  const { data: spec, isLoading, error, refetch } = useSpec(slug, specId);
  const missing = error instanceof ApiError && error.status === 404;
  usePageTitle(spec ? `${spec.display_id ?? "Spec"} ${spec.title}` : missing ? "Spec not found" : "Spec");
  const { data: linkedTickets, error: linkedError } = useSpecTickets(slug, specId);
  const may = useMay(slug);
  const updateMutation = useUpdateSpec();
  const transitionMutation = useTransitionSpec();

  // The spec as it was when the form opened, which a save is compared with.
  const [opened, setOpened] = useState<Spec | null>(null);
  const editing = opened !== null;
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [architecture, setArchitecture] = useState("");
  // With nobody signed in the approver gives a name, which the server records.
  // Somebody signed in is the approver.
  const [approving, setApproving] = useState(false);
  const [approver, setApprover] = useState("");

  function startEditing() {
    if (!spec) return;
    setTitle(spec.title);
    setDescription(spec.description);
    setArchitecture(spec.architecture ?? "");
    // A refusal from an earlier save does not belong to a reopened form.
    updateMutation.reset();
    setOpened(spec);
  }

  // A spec always has a title; the server refuses a blank one.
  const titleGiven = title.trim() !== "";

  // Only what the person changed is sent.
  function handleSave() {
    if (!opened || !titleGiven) return;
    const data: SpecUpdateRequest = {};
    if (title !== opened.title) data.title = title.trim();
    if (description !== opened.description) data.description = description;
    if (architecture !== (opened.architecture ?? "")) data.architecture = architecture;

    if (Object.keys(data).length === 0) {
      setOpened(null);
      return;
    }
    updateMutation.mutate({ slug, specId, data }, { onSuccess: () => setOpened(null) });
  }

  function handleTransition(status: SpecStatus) {
    if (status === "approved" && !may.signedIn) {
      setApproving(true);
      return;
    }
    setApproving(false);
    transitionMutation.mutate({ slug, specId, status });
  }

  function handleApprove(e: FormEvent) {
    e.preventDefault();
    const approvedBy = approver.trim();
    if (!approvedBy) return;
    transitionMutation.mutate(
      { slug, specId, status: "approved", approvedBy },
      { onSuccess: () => setApproving(false) },
    );
  }

  if (isLoading) return <p className="text-muted-foreground">Loading spec...</p>;
  if (!spec) {
    return missing ? (
      <p className="text-muted-foreground">Spec not found.</p>
    ) : (
      <ErrorMessage message={error?.message ?? "The spec could not be read."} onRetry={() => refetch()} />
    );
  }

  // A deleted spec is shown as it was and offers nothing that would change it.
  const deleted = Boolean(spec.deleted_at);
  const nextStatuses =
    deleted || !may.work ? [] : (transitions[spec.status] ?? []).filter((s) => s !== "approved" || may.admin);

  return (
    <div className="space-y-6">
      {spec.deleted_at && (
        <DeletedNotice kind="spec" deletedAt={spec.deleted_at} deletedBy={spec.deleted_by} />
      )}
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="min-w-0 flex-1 basis-80">
          <h2 className="text-xl font-semibold">
            {editing ? (
              <Input
                aria-label="Title"
                aria-invalid={!titleGiven}
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                className="text-xl font-semibold"
              />
            ) : (
              spec.title
            )}
          </h2>
          <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
            <span className="font-mono">{spec.display_id}</span> &middot; by {spec.author} &middot; Updated {new Date(spec.updated_at).toLocaleDateString()}
            {spec.approved_by && <> &middot; Approved by {spec.approved_by}</>}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <SpecStatusBadge status={spec.status} />
          {nextStatuses.map((s) => (
            <Button
              key={s}
              size="sm"
              variant="outline"
              onClick={() => handleTransition(s)}
              disabled={transitionMutation.isPending}
            >
              <ArrowRight className="mr-1 h-3 w-3" />
              {s.replace(/_/g, " ")}
            </Button>
          ))}
          {deleted || !may.work ? null : editing ? (
            <>
              <Button size="sm" onClick={handleSave} disabled={!titleGiven || updateMutation.isPending}>
                <Save className="mr-1 h-4 w-4" />
                Save
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setOpened(null)}>
                Cancel
              </Button>
            </>
          ) : (
            <Button size="sm" variant="outline" onClick={startEditing}>
              Edit
            </Button>
          )}
        </div>
      </div>

      {approving && (
        <form onSubmit={handleApprove} className="flex flex-wrap items-center gap-2">
          <Input
            aria-label="Approved by"
            placeholder="Your name, recorded as the approver"
            value={approver}
            onChange={(e) => setApprover(e.target.value)}
            className="max-w-xs"
            autoFocus
          />
          <Button type="submit" size="sm" disabled={!approver.trim() || transitionMutation.isPending}>
            Approve
          </Button>
          <Button type="button" size="sm" variant="ghost" onClick={() => setApproving(false)}>
            Cancel
          </Button>
        </form>
      )}
      {editing && !titleGiven && <p className="text-sm text-status-error">A spec needs a title.</p>}
      {editing && updateMutation.error && (
        <p role="alert" className="text-sm text-status-error">
          {updateMutation.error.message}
        </p>
      )}
      {transitionMutation.isError && (
        <p role="alert" className="text-sm text-destructive">
          {transitionMutation.error.message}
        </p>
      )}

      {/* Content: split pane for editing, single view for reading */}
      <div className={editing ? "grid gap-6 lg:grid-cols-2" : "space-y-6"}>
        {/* Editor / Description */}
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Description</CardTitle>
          </CardHeader>
          <CardContent>
            {editing ? (
              <Textarea
                aria-label="Description"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                rows={15}
                className="font-mono text-sm"
                placeholder="Markdown description..."
              />
            ) : spec.description ? (
              <Markdown>{spec.description}</Markdown>
            ) : (
              <p className="text-sm text-muted-foreground">No description yet.</p>
            )}
          </CardContent>
        </Card>

        {/* Architecture (shown in edit mode as second pane, or as separate card) */}
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Architecture</CardTitle>
          </CardHeader>
          <CardContent>
            {editing ? (
              <Textarea
                aria-label="Architecture"
                value={architecture}
                onChange={(e) => setArchitecture(e.target.value)}
                rows={15}
                className="font-mono text-sm"
                placeholder="Architecture notes, diagrams..."
              />
            ) : spec.architecture ? (
              <Markdown>{spec.architecture}</Markdown>
            ) : (
              <p className="text-sm text-muted-foreground">No architecture notes yet.</p>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Goals */}
      {spec.goals?.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Goals</CardTitle>
          </CardHeader>
          <CardContent>
            <ul className="list-inside list-disc space-y-1 text-sm">
              {spec.goals.map((g, i) => (
                <li key={i}>{g}</li>
              ))}
            </ul>
          </CardContent>
        </Card>
      )}

      {/* Acceptance Criteria */}
      {spec.acceptance_criteria?.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Acceptance Criteria</CardTitle>
          </CardHeader>
          <CardContent>
            <ul className="space-y-2">
              {spec.acceptance_criteria.map((ac) => (
                <li key={ac.id} className="flex items-start gap-2 text-sm">
                  <span className="max-w-28 shrink-0 font-mono text-xs text-muted-foreground">{ac.id}</span>
                  <span className="min-w-0">{ac.description}</span>
                </li>
              ))}
            </ul>
          </CardContent>
        </Card>
      )}

      <TargetDecisions slug={slug} specId={spec.id} readOnly={deleted} />

      <Separator />

      {/* Linked Tickets */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">
            Linked Tickets{linkedTickets && ` (${linkedTickets.length})`}
          </CardTitle>
        </CardHeader>
        <CardContent>
          {linkedError && !linkedTickets ? (
            <p role="alert" className="text-sm text-status-error">
              The tickets could not be read: {linkedError.message}
            </p>
          ) : !linkedTickets ? (
            <p className="text-sm text-muted-foreground">Loading tickets...</p>
          ) : linkedTickets.length === 0 ? (
            <p className="text-sm text-muted-foreground">No tickets linked to this spec.</p>
          ) : (
            <div className="space-y-2">
              {linkedTickets.map((t) => (
                <Link
                  key={t.id}
                  to={`/projects/${slug}/tickets/${t.display_id ?? t.id}`}
                  className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 rounded-md p-2 hover:bg-accent"
                >
                  <div className="flex min-w-0 flex-1 basis-72 items-center gap-2">
                    {t.display_id && (
                      <span className="shrink-0 font-mono text-xs text-muted-foreground">{t.display_id}</span>
                    )}
                    <TypeBadge type={t.ticket_type} />
                    <span className="min-w-0 text-sm">{t.title}</span>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    <CostDisplay cost={t.cost} />
                    <TicketStatusBadge status={t.status} />
                  </div>
                </Link>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
