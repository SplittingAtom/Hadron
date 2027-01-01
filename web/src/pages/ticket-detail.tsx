import { useState } from "react";
import { useParams, Link, useNavigate } from "react-router-dom";
import {
  useChangeTags,
  useTicket,
  useTicketLog,
  useUpdateTicket,
  useTransitionTicket,
  useDeleteTicket,
} from "@/hooks/use-tickets";
import { useSubProjects } from "@/hooks/use-sub-projects";
import { useSpecs } from "@/hooks/use-specs";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { ScrollArea } from "@/components/ui/scroll-area";
import { TicketStatusBadge } from "@/components/shared/status-badge";
import { TagInput } from "@/components/shared/tag-input";
import { TypeBadge } from "@/components/shared/type-badge";
import { ErrorMessage } from "@/components/shared/error-message";
import { StageBadge } from "@/components/shared/stage-badge";
import { PriorityIndicator } from "@/components/shared/priority-indicator";
import { CostDisplay } from "@/components/shared/cost-display";
import { LogKindBadge } from "@/components/shared/log-kind-badge";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Markdown } from "@/components/shared/markdown";
import { TextWithReferences } from "@/components/shared/ticket-references";
import { CancelTicketDialog } from "@/components/shared/cancel-ticket-dialog";
import { ReopenTicket } from "@/components/shared/reopen-ticket";
import { DeletedNotice } from "@/components/shared/deleted-notice";
import { TicketDependencies } from "@/components/shared/ticket-dependencies";
import { TargetDecisions } from "@/components/shared/decisions";
import { ApiError } from "@/lib/api";
import { allPriorities, allTicketTypes, statusLabel, ticketTransitions } from "@/lib/ticket-status";
import {
  CheckCircle2,
  Circle,
  GitBranch,
  ExternalLink,
  Clock,
  Bot,
  Save,
  ArrowRight,
  Pencil,
  Trash2,
  Plus,
  X,
} from "lucide-react";
import { useMay } from "@/hooks/use-role";
import { formatDistanceToNow } from "date-fns";
import type {
  TicketStatus,
  TicketType,
  PriorityLevel,
  EffortLevel,
  AcceptanceCriterion,
  Ticket,
  TicketLink,
  TicketUpdateRequest,
} from "@/lib/types";

const linkLabels: Record<TicketLink["type"], { out: string; in: string }> = {
  duplicates: { out: "Duplicates", in: "Duplicated by" },
  supersedes: { out: "Supersedes", in: "Superseded by" },
  related: { out: "Related to", in: "Related to" },
};

const efforts: EffortLevel[] = ["trivial", "small", "medium", "large", "epic"];

// Each ticket has a page of its own: the key keeps what is typed about one
// ticket from being saved onto the next.
export function TicketDetailPage() {
  const { slug, ticketId } = useParams<{ slug: string; ticketId: string }>();
  return <TicketBody key={`${slug}/${ticketId}`} slug={slug!} ticketId={ticketId!} />;
}

function TicketBody({ slug, ticketId }: { slug: string; ticketId: string }) {
  const navigate = useNavigate();
  const { data: ticket, isLoading, error, refetch } = useTicket(slug, ticketId);
  const { data: logEntries } = useTicketLog(slug, ticketId);
  const may = useMay(slug);
  const updateMutation = useUpdateTicket();
  const transitionMutation = useTransitionTicket();
  const deleteMutation = useDeleteTicket();
  const tagsMutation = useChangeTags(slug, ticketId);
  const { data: subProjectList } = useSubProjects(slug);
  const { data: specList } = useSpecs(slug);

  // The ticket as it was when the form opened. The page's own copy is refreshed
  // while somebody types, so a save is compared with this one.
  const [opened, setOpened] = useState<Ticket | null>(null);
  const editing = opened !== null;
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [ticketType, setTicketType] = useState<TicketType>("feature");
  const [priority, setPriority] = useState<PriorityLevel>("medium");
  const [effort, setEffort] = useState<EffortLevel | "">("");
  const [criteria, setCriteria] = useState<AcceptanceCriterion[]>([]);
  const [subProjectId, setSubProjectId] = useState<string>("none");
  const [specId, setSpecId] = useState<string>("none");
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [cancelOpen, setCancelOpen] = useState(false);

  function startEditing() {
    if (!ticket) return;
    setTitle(ticket.title);
    setDescription(ticket.description);
    setTicketType(ticket.ticket_type);
    setPriority(ticket.priority);
    setEffort(ticket.effort ?? "");
    setCriteria(ticket.acceptance_criteria ?? []);
    setSubProjectId(ticket.sub_project_id ?? "none");
    setSpecId(ticket.spec_id ?? "none");
    // A refusal from an earlier save does not belong to a reopened form.
    updateMutation.reset();
    setOpened(ticket);
  }

  // Only what the person changed is sent: an agent may have changed the rest
  // since the form opened.
  function handleSave() {
    if (!opened) return;
    const data: TicketUpdateRequest = {};
    if (title !== opened.title) data.title = title;
    if (description !== opened.description) data.description = description;
    if (ticketType !== opened.ticket_type) data.ticket_type = ticketType;
    if (priority !== opened.priority) data.priority = priority;
    if (effort && effort !== opened.effort) data.effort = effort;
    if (JSON.stringify(criteria) !== JSON.stringify(opened.acceptance_criteria ?? [])) {
      data.acceptance_criteria = criteria;
    }
    // null takes the ticket out of the sub-project or the spec it is in.
    if (subProjectId !== (opened.sub_project_id ?? "none")) {
      data.sub_project_id = subProjectId === "none" ? null : subProjectId;
    }
    if (specId !== (opened.spec_id ?? "none")) data.spec_id = specId === "none" ? null : specId;

    if (Object.keys(data).length === 0) {
      setOpened(null);
      return;
    }
    updateMutation.mutate({ slug, ticketId, data }, { onSuccess: () => setOpened(null) });
  }

  function handleTransition(status: TicketStatus) {
    // Cancelling needs a reason, so it goes through a dialog.
    if (status === "cancelled") {
      setCancelOpen(true);
      return;
    }
    transitionMutation.mutate({ slug, ticketId, status });
  }

  function handleCancel(reason: string) {
    transitionMutation.mutate(
      { slug, ticketId, status: "cancelled", reason },
      { onSuccess: () => setCancelOpen(false) },
    );
  }

  function handleDelete() {
    deleteMutation.mutate(
      { slug, ticketId },
      { onSuccess: () => navigate(`/projects/${slug}/board`) },
    );
  }

  function addCriterion() {
    // One more than the highest number, counting the criteria just removed: an
    // agent's result is kept by id, and a new criterion must not inherit one.
    const used = [...criteria, ...(opened?.acceptance_criteria ?? [])].map((c) =>
      Number(/^ac-(\d+)$/i.exec(c.id)?.[1] ?? 0),
    );
    setCriteria([...criteria, { id: `ac-${Math.max(0, ...used) + 1}`, description: "" }]);
  }

  function updateCriterion(index: number, field: keyof AcceptanceCriterion, value: string) {
    setCriteria(criteria.map((c, i) => (i === index ? { ...c, [field]: value } : c)));
  }

  function removeCriterion(index: number) {
    setCriteria(criteria.filter((_, i) => i !== index));
  }

  if (isLoading) return <p className="text-muted-foreground">Loading ticket...</p>;
  if (!ticket) {
    return error instanceof ApiError && error.status === 404 ? (
      <p className="text-muted-foreground">Ticket not found.</p>
    ) : (
      <ErrorMessage message={error?.message ?? "The ticket could not be read."} onRetry={() => refetch()} />
    );
  }

  // A deleted ticket is shown as it was and offers nothing that would change it.
  const deleted = Boolean(ticket.deleted_at);
  const tags = [...new Set(ticket.labels ?? [])];
  // The moves offered are the ones the server allows from this status
  // (ticketTransitions is the server's table). The server still decides: what
  // it refuses, for a ticket that changed meanwhile or a blocker this page has
  // not seen, is shown below the header.
  // Somebody whose role only reads is offered none.
  const nextStatuses = deleted || !may.work ? [] : (ticketTransitions[ticket.status] ?? []);
  // A ticket with unfinished blockers cannot be started; the server refuses it too.
  const openBlockers = (ticket.dependencies ?? []).filter(
    (d) => d.direction === "blocked_by" && d.blocking,
  );

  return (
    <div className="space-y-6">
      {ticket.deleted_at && (
        <DeletedNotice kind="ticket" deletedAt={ticket.deleted_at} deletedBy={ticket.deleted_by} />
      )}
      {/* Reopening is the owner's: the notice asks for the owner key. */}
      {!deleted && (ticket.status === "done" || ticket.status === "cancelled") && (
        <ReopenTicket slug={slug} ticket={ticket} />
      )}
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0 flex-1 basis-80">
          {editing ? (
            <Input
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              className="text-xl font-semibold"
            />
          ) : (
            <div className="flex flex-wrap items-center gap-3">
              {ticket.display_id && (
                <span className="font-mono text-sm text-muted-foreground">{ticket.display_id}</span>
              )}
              <h2 className="min-w-0 text-xl font-semibold">{ticket.title}</h2>
              <TypeBadge type={ticket.ticket_type} />
              <TicketStatusBadge status={ticket.status} />
              <StageBadge stage={ticket.stage} />
            </div>
          )}
          <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {ticket.assigned_to && (
              <span className="flex items-center gap-1">
                <Bot className="h-4 w-4 shrink-0" /> {ticket.assigned_to}
              </span>
            )}
            {ticket.attempts > 0 && <span>Attempt: {ticket.attempts}</span>}
            {ticket.spec_id && (
              <Link
                to={`/projects/${slug}/specs/${ticket.spec_id}`}
                className="tap text-primary hover:underline"
              >
                View Spec
              </Link>
            )}
            <CostDisplay cost={ticket.cost} />
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {nextStatuses.length > 0 && (
            <div role="group" aria-label="Move ticket" className="flex flex-wrap items-center gap-2">
              {nextStatuses.map((s) => (
                <Button
                  key={s}
                  size="sm"
                  variant="outline"
                  onClick={() => handleTransition(s)}
                  disabled={
                    transitionMutation.isPending || (s === "in_progress" && openBlockers.length > 0)
                  }
                >
                  <ArrowRight className="mr-1 h-3 w-3" />
                  {s === "cancelled" ? "cancel" : statusLabel(s)}
                </Button>
              ))}
            </div>
          )}
          <CancelTicketDialog
            open={cancelOpen}
            onOpenChange={setCancelOpen}
            ticketTitle={ticket.title}
            pending={transitionMutation.isPending}
            error={cancelOpen ? transitionMutation.error?.message : undefined}
            onConfirm={handleCancel}
          />
          {deleted || !may.work ? null : editing ? (
            <>
              <Button size="sm" onClick={handleSave} disabled={updateMutation.isPending}>
                <Save className="mr-1 h-4 w-4" />
                Save
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setOpened(null)}>
                Cancel
              </Button>
            </>
          ) : (
            <>
              <Button size="sm" variant="outline" onClick={startEditing}>
                <Pencil className="mr-1 h-4 w-4" />
                Edit
              </Button>
              {may.admin && (
              <Dialog
                open={deleteOpen}
                onOpenChange={(next) => {
                  setDeleteOpen(next);
                  if (next) deleteMutation.reset();
                }}
              >
                <DialogTrigger asChild>
                  <Button size="sm" variant="destructive">
                    <Trash2 className="mr-1 h-4 w-4" />
                    Delete
                  </Button>
                </DialogTrigger>
                <DialogContent>
                  <DialogHeader>
                    <DialogTitle>Delete Ticket</DialogTitle>
                  </DialogHeader>
                  <p className="text-sm text-muted-foreground">
                    Are you sure you want to delete "{ticket.title}"? It leaves the board and
                    every list, and this cannot be undone.
                    {ticket.display_id && ` ${ticket.display_id} is not used again.`}
                  </p>
                  {deleteMutation.error && (
                    <p role="alert" className="text-sm text-status-error">
                      {deleteMutation.error.message}
                    </p>
                  )}
                  <div className="flex justify-end gap-2 pt-4">
                    <Button variant="ghost" onClick={() => setDeleteOpen(false)}>
                      Cancel
                    </Button>
                    <Button
                      variant="destructive"
                      onClick={handleDelete}
                      disabled={deleteMutation.isPending}
                    >
                      {deleteMutation.isPending ? "Deleting..." : "Delete"}
                    </Button>
                  </div>
                </DialogContent>
              </Dialog>
              )}
            </>
          )}
        </div>
      </div>

      {/* A save the server refused: the form stays open with what was typed. */}
      {editing && updateMutation.error && (
        <p role="alert" className="text-sm text-status-error">
          {updateMutation.error.message}
        </p>
      )}
      {!cancelOpen && transitionMutation.error && (
        <p role="alert" className="text-sm text-status-error">
          {transitionMutation.error.message}
        </p>
      )}
      {!deleted && openBlockers.length > 0 && !ticket.closed_at && (
        <p role="note" className="text-sm text-muted-foreground">
          Blocked by {openBlockers.map((d) => d.display_id ?? d.ticket_id.slice(0, 8)).join(", ")}:
          this ticket cannot be started until {openBlockers.length === 1 ? "it is" : "they are"} done
          or cancelled.
        </p>
      )}

      {/* Priority (read mode) or Type/Priority/Effort selectors (edit mode) */}
      {editing ? (
        <div className="grid grid-cols-3 gap-4">
          <div>
            <label className="mb-1 block text-sm font-medium">Type</label>
            <Select value={ticketType} onValueChange={(v) => setTicketType(v as TicketType)}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {allTicketTypes.map((t) => (
                  <SelectItem key={t} value={t}>
                    {t.replace(/_/g, " ")}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div>
            <label className="mb-1 block text-sm font-medium">Priority</label>
            <Select value={priority} onValueChange={(v) => setPriority(v as PriorityLevel)}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {allPriorities.map((p) => (
                  <SelectItem key={p} value={p}>
                    {p}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div>
            <label className="mb-1 block text-sm font-medium">Effort</label>
            <Select value={effort} onValueChange={(v) => setEffort(v as EffortLevel)}>
              <SelectTrigger>
                <SelectValue placeholder="None" />
              </SelectTrigger>
              <SelectContent>
                {efforts.map((e) => (
                  <SelectItem key={e} value={e}>
                    {e}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
      ) : (
        <PriorityIndicator priority={ticket.priority} />
      )}

      {/* Sub-project and spec (edit mode) */}
      {editing && (
        <div className="grid grid-cols-2 gap-4">
          {subProjectList && subProjectList.length > 0 && (
            <div>
              <label className="mb-1 block text-sm font-medium">Sub-Project</label>
              <Select value={subProjectId} onValueChange={setSubProjectId}>
                <SelectTrigger aria-label="Sub-project">
                  <SelectValue placeholder="No sub-project" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">No sub-project</SelectItem>
                  {subProjectList.map((sp) => (
                    <SelectItem key={sp.id} value={sp.id}>
                      {sp.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          {specList && specList.length > 0 && (
            <div>
              <label className="mb-1 block text-sm font-medium">Spec</label>
              <Select value={specId} onValueChange={setSpecId}>
                <SelectTrigger aria-label="Spec">
                  <SelectValue placeholder="No spec" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">No spec</SelectItem>
                  {/* A spec that was deleted is not in the list. */}
                  {ticket.spec_id && !specList.some((sp) => sp.id === ticket.spec_id) && (
                    <SelectItem value={ticket.spec_id}>Current spec</SelectItem>
                  )}
                  {specList.map((sp) => (
                    <SelectItem key={sp.id} value={sp.id}>
                      {sp.title}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
        </div>
      )}

      {/* Sub-project (read mode) and tags, which are changed here in both modes */}
      <div className="flex flex-wrap items-center gap-2">
        {!editing && ticket.sub_project_id && subProjectList && (
          <Badge variant="outline" className="inline-block max-w-full truncate">
            {subProjectList.find((sp) => sp.id === ticket.sub_project_id)?.name ?? "Sub-project"}
          </Badge>
        )}
        {deleted || !may.work ? (
          tags.map((tag) => (
            <Badge key={tag} variant="secondary" className="inline-block max-w-full truncate">
              {tag}
            </Badge>
          ))
        ) : (
          <TagInput
            slug={slug}
            tags={tags}
            onAdd={(add) => tagsMutation.mutate({ add })}
            onRemove={(tag) => tagsMutation.mutate({ remove: [tag] })}
          />
        )}
      </div>
      {tagsMutation.error && (
        <p role="alert" className="text-sm text-status-error">
          {tagsMutation.error.message}
        </p>
      )}

      {/* Description */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Description</CardTitle>
        </CardHeader>
        <CardContent>
          {editing ? (
            <Textarea
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              rows={10}
              className="font-mono text-sm"
              placeholder="Describe the ticket..."
            />
          ) : ticket.description ? (
            <Markdown slug={slug} references={ticket.references}>{ticket.description}</Markdown>
          ) : (
            <p className="text-sm text-muted-foreground">No description.</p>
          )}
        </CardContent>
      </Card>

      {/* Acceptance Criteria */}
      <Card>
        <CardHeader>
          <div className="flex items-center justify-between">
            <CardTitle className="text-base">Acceptance Criteria</CardTitle>
            {editing && (
              <Button size="sm" variant="outline" onClick={addCriterion}>
                <Plus className="mr-1 h-3 w-3" />
                Add
              </Button>
            )}
          </div>
        </CardHeader>
        <CardContent>
          {editing ? (
            criteria.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                No criteria yet. Click "Add" to create one.
              </p>
            ) : (
              <div className="space-y-2">
                {criteria.map((ac, i) => (
                  <div key={i} className="flex items-center gap-2">
                    <Input
                      value={ac.id}
                      onChange={(e) => updateCriterion(i, "id", e.target.value)}
                      className="w-24 shrink-0 font-mono text-xs"
                      placeholder="ac-1"
                    />
                    <Input
                      value={ac.description}
                      onChange={(e) => updateCriterion(i, "description", e.target.value)}
                      placeholder="Criterion description"
                      className="flex-1"
                    />
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => removeCriterion(i)}
                    >
                      <X className="h-4 w-4" />
                    </Button>
                  </div>
                ))}
              </div>
            )
          ) : !ticket.acceptance_criteria?.length ? (
            <p className="text-sm text-muted-foreground">No acceptance criteria.</p>
          ) : (
            <ul className="space-y-2">
              {ticket.acceptance_criteria.map((ac) => {
                const result = ticket.criteria_results?.find(
                  (r) => r.criterion_id === ac.id,
                );
                return (
                  <li key={ac.id} className="flex items-start gap-2">
                    {result ? (
                      result.passed ? (
                        <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-status-success" />
                      ) : (
                        <Circle className="mt-0.5 h-4 w-4 shrink-0 text-status-error" />
                      )
                    ) : (
                      <Circle className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
                    )}
                    <div className="min-w-0">
                      <span className="text-sm">
                        <span className="font-mono text-xs text-muted-foreground mr-1">
                          {ac.id}:
                        </span>
                        {ac.description}
                      </span>
                      {result?.notes && (
                        <p className="mt-0.5 text-xs text-muted-foreground">
                          {result.notes}
                        </p>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </CardContent>
      </Card>

      {/* Agent Notes */}
      {ticket.agent_notes && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Agent Notes</CardTitle>
          </CardHeader>
          <CardContent>
            <Markdown slug={slug} references={ticket.references}>{ticket.agent_notes}</Markdown>
          </CardContent>
        </Card>
      )}

      {/* Execution Log */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">
            Execution Log ({logEntries?.length ?? 0})
          </CardTitle>
        </CardHeader>
        <CardContent>
          {!logEntries?.length ? (
            <p className="text-sm text-muted-foreground">No log entries yet.</p>
          ) : (
            <ScrollArea className="h-64">
              <div className="space-y-2">
                {logEntries.map((entry) => (
                  <div key={entry.id} className="flex flex-wrap gap-x-3 gap-y-1 text-sm">
                    <span className="shrink-0 font-mono text-xs text-muted-foreground">
                      {new Date(entry.timestamp).toLocaleTimeString()}
                    </span>
                    <Badge variant="secondary" className="shrink-0 text-xs">
                      {entry.event_type}
                    </Badge>
                    <LogKindBadge kind={entry.kind} />
                    <span className="min-w-0 flex-1 basis-60">
                      <TextWithReferences
                        slug={slug}
                        text={entry.message}
                        references={entry.references}
                      />
                      {typeof entry.metadata?.agent === "string" && (
                        <span className="text-xs text-muted-foreground"> by {entry.metadata.agent}</span>
                      )}
                    </span>
                  </div>
                ))}
              </div>
            </ScrollArea>
          )}
        </CardContent>
      </Card>

      {/* Completion Evidence */}
      {(ticket.completion_summary || ticket.commit_sha || ticket.verification || !!ticket.evidence?.length) && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Completion Evidence</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            {ticket.completion_summary && (
              <Markdown slug={slug} references={ticket.references}>
                {ticket.completion_summary}
              </Markdown>
            )}
            {ticket.verification && (
              <div className="text-sm">
                <span className="text-muted-foreground">Verification: </span>
                <TextWithReferences
                  slug={slug}
                  text={ticket.verification}
                  references={ticket.references}
                />
              </div>
            )}
            {ticket.commit_sha && (
              <div className="text-sm">
                <span className="text-muted-foreground">Commit: </span>
                <span className="font-mono">{ticket.commit_sha}</span>
              </div>
            )}
            {!!ticket.evidence?.length && (
              <ul className="space-y-3 border-t pt-3" aria-label="Evidence">
                {ticket.evidence.map((item, i) => (
                  <li key={i} className="min-w-0 overflow-x-auto break-words">
                    <Markdown slug={slug} references={ticket.references}>
                      {item}
                    </Markdown>
                  </li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>
      )}

      <TicketDependencies slug={slug} ticket={ticket} readOnly={deleted} />
      <TargetDecisions slug={slug} ticketId={ticket.display_id ?? ticket.id} specId={ticket.spec_id} readOnly={deleted} />

      {/* Linked Tickets */}
      {ticket.links && ticket.links.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Linked Tickets</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            {ticket.links.map((link) => (
              <div
                key={`${link.type}-${link.direction}-${link.ticket_id}`}
                className="flex items-center gap-2 text-sm"
              >
                <span className="w-28 shrink-0 text-muted-foreground">
                  {linkLabels[link.type][link.direction]}
                </span>
                <Link
                  to={`/projects/${slug}/tickets/${link.display_id ?? link.ticket_id}`}
                  className="tap shrink-0 font-mono text-xs text-primary hover:underline"
                >
                  {link.display_id ?? link.ticket_id.slice(0, 8)}
                </Link>
                <span className="truncate">{link.title}</span>
                {link.deleted ? (
                  <span className="text-xs text-muted-foreground">deleted</span>
                ) : (
                  <TicketStatusBadge status={link.status} />
                )}
              </div>
            ))}
          </CardContent>
        </Card>
      )}

      {/* Git Info */}
      {(ticket.branch || ticket.pull_request_url) && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Git</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            {ticket.branch && (
              <div className="flex items-center gap-2">
                <GitBranch className="h-4 w-4 text-muted-foreground" />
                <span className="min-w-0 font-mono">{ticket.branch}</span>
              </div>
            )}
            {ticket.pull_request_url && (
              <div className="flex items-center gap-2">
                <ExternalLink className="h-4 w-4 text-muted-foreground" />
                <a
                  href={ticket.pull_request_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="tap text-primary hover:underline"
                >
                  Pull Request
                </a>
              </div>
            )}
            {ticket.target_branch && (
              <span className="text-muted-foreground">
                Target: {ticket.target_branch}
              </span>
            )}
          </CardContent>
        </Card>
      )}

      {/* Timestamps */}
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span className="flex items-center gap-1">
          <Clock className="h-3 w-3" />
          Created{" "}
          {formatDistanceToNow(new Date(ticket.created_at), { addSuffix: true })}
        </span>
        {ticket.started_at && (
          <span>
            Started{" "}
            {formatDistanceToNow(new Date(ticket.started_at), { addSuffix: true })}
          </span>
        )}
        {ticket.completed_at && (
          <span>
            Completed{" "}
            {formatDistanceToNow(new Date(ticket.completed_at), { addSuffix: true })}
          </span>
        )}
        {ticket.closed_at && (
          <span>
            {ticket.status === "cancelled" ? "Cancelled" : "Closed"}{" "}
            {formatDistanceToNow(new Date(ticket.closed_at), { addSuffix: true })}
            {ticket.closed_by && ` by ${ticket.closed_by}`}
          </span>
        )}
      </div>
    </div>
  );
}
