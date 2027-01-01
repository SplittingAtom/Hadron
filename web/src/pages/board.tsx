import { useState } from "react";
import { useMay } from "@/hooks/use-role";
import { useParams, Link } from "react-router-dom";
import {
  useAllTickets,
  useCreateTicket,
  useTicketCount,
  useTicketSummary,
  useTransitionTicket,
} from "@/hooks/use-tickets";
import { allTicketStatuses, statusLabel } from "@/lib/ticket-status";
import { useSpecs } from "@/hooks/use-specs";
import { useSubProjects } from "@/hooks/use-sub-projects";
import { Card, CardContent } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { TagInput } from "@/components/shared/tag-input";
import { TypeBadge } from "@/components/shared/type-badge";
import { PriorityIndicator } from "@/components/shared/priority-indicator";
import { StageBadge } from "@/components/shared/stage-badge";
import { CostDisplay } from "@/components/shared/cost-display";
import { hasCost } from "@/lib/cost";
import { swatch, ticketStatusTone } from "@/lib/tones";
import { Loading } from "@/components/shared/loading";
import { ErrorMessage } from "@/components/shared/error-message";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Columns3, Plus } from "lucide-react";
import type { Ticket, TicketStatus, TicketType, PriorityLevel, SubProject } from "@/lib/types";

// How far back the Done column goes.
const DONE_DAYS = 14;

// The columns follow the status flow. Blocked stands beside In Progress,
// which is the only status a ticket is blocked from; Changes requested stands
// beside Review, which is the only status that sends a ticket back. The
// server decides which moves are allowed (ValidTicketTransitions in
// internal/models/ticket.go): a drop it refuses is shown above the board.
const columns: Array<{ status: TicketStatus; label: string; note?: string }> = [
  { status: "backlog", label: "Backlog" },
  { status: "ready", label: "Ready" },
  { status: "assigned", label: "Assigned" },
  { status: "in_progress", label: "In Progress" },
  // The status, set on work that was started and cannot go on. A ticket that
  // waits on another ticket (a dependency) keeps its own status and column.
  { status: "blocked", label: "Blocked", note: "Started and stuck." },
  { status: "in_review", label: "Review" },
  { status: "changes_requested", label: "Changes requested", note: "Sent back from review." },
  { status: "done", label: "Done", note: `Closed in the last ${DONE_DAYS} days.` },
];

// The board reads every open ticket that has a column, however many there
// are. Done grows without bound, so it reads only the tickets closed lately
// and asks the server to count the older ones.
const boardStatuses = columns.map((c) => c.status);
const openFilter = { status: boardStatuses.filter((s) => s !== "done").join(",") };
const statusesWithoutColumn = allTicketStatuses.filter((s) => !boardStatuses.includes(s));

// The day the Done column starts at, as a date (midnight UTC), so that it is
// the same for every request of the day.
function doneSince(): string {
  return new Date(Date.now() - DONE_DAYS * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
}

const ticketTypes: TicketType[] = ["feature", "enhancement", "optimization", "bug"];
const priorities: PriorityLevel[] = ["critical", "high", "medium", "low"];

export function BoardPage() {
  const { slug } = useParams<{ slug: string }>();
  const [since] = useState(doneSince);
  const openTickets = useAllTickets(slug!, openFilter);
  const done = useAllTickets(slug!, {
    status: "done",
    closed_after: since,
    sort: "closed_at",
    order: "desc",
  });
  // Done tickets closed before that day: counted, not read.
  const { data: olderDone } = useTicketCount(slug!, { status: "done", closed_before: since });
  const { data: summary } = useTicketSummary(slug!);
  const { data: specList } = useSpecs(slug!);
  const { data: subProjectList } = useSubProjects(slug!);
  const may = useMay(slug!);
  const transitionMutation = useTransitionTicket();
  const createMutation = useCreateTicket();

  const [open, setOpen] = useState(false);
  const [newTitle, setNewTitle] = useState("");
  const [newDescription, setNewDescription] = useState("");
  const [newType, setNewType] = useState<TicketType>("feature");
  const [newPriority, setNewPriority] = useState<PriorityLevel>("medium");
  const [newSpecId, setNewSpecId] = useState<string>("");
  const [newTagList, setNewTagList] = useState<string[]>([]);
  const [newSubProjectId, setNewSubProjectId] = useState<string>("");

  if (openTickets.isLoading || done.isLoading) return <Loading message="Loading board..." />;
  const error = openTickets.error ?? done.error;
  if (error) {
    return (
      <ErrorMessage
        message={error.message}
        onRetry={() => {
          openTickets.refetch();
          done.refetch();
        }}
      />
    );
  }

  const ticketList = [...(openTickets.data ?? []), ...(done.data ?? [])];

  function ticketsInColumn(status: TicketStatus): Ticket[] {
    return ticketList.filter((t) => t.status === status);
  }

  // Cancelled tickets have no column. They are not left out silently: the
  // board says how many there are.
  const withoutColumn = statusesWithoutColumn
    .map((status) => ({ status, count: summary?.by_status?.[status] ?? 0 }))
    .filter((s) => s.count > 0);

  function handleDrop(ticketId: string, newStatus: TicketStatus) {
    // A card dropped on its own column has not moved.
    const dropped = ticketList.find((t) => (t.display_id ?? t.id) === ticketId);
    if (dropped?.status === newStatus) return;
    transitionMutation.mutate({ slug: slug!, ticketId, status: newStatus });
  }

  function handleCreate() {
    createMutation.mutate(
      {
        slug: slug!,
        data: {
          title: newTitle,
          description: newDescription,
          ticket_type: newType,
          priority: newPriority,
          ...(newTagList.length > 0 ? { labels: newTagList } : {}),
          ...(newSpecId && newSpecId !== "none" ? { spec_id: newSpecId } : {}),
          ...(newSubProjectId && newSubProjectId !== "none" ? { sub_project_id: newSubProjectId } : {}),
        },
      },
      {
        onSuccess: () => {
          setOpen(false);
          setNewTitle("");
          setNewDescription("");
          setNewType("feature");
          setNewPriority("medium");
          setNewSpecId("");
          setNewTagList([]);
          setNewSubProjectId("");
        },
      },
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Columns3 className="h-5 w-5" />
          <h2 className="text-xl font-semibold">Board</h2>
        </div>
        {may.work && (
        <Dialog open={open} onOpenChange={setOpen}>
          <DialogTrigger asChild>
            <Button size="sm">
              <Plus className="mr-2 h-4 w-4" />
              New Ticket
            </Button>
          </DialogTrigger>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Create Ticket</DialogTitle>
            </DialogHeader>
            <div className="space-y-4">
              <Input
                placeholder="Ticket title"
                value={newTitle}
                onChange={(e) => setNewTitle(e.target.value)}
              />
              <Textarea
                placeholder="Description"
                value={newDescription}
                onChange={(e) => setNewDescription(e.target.value)}
                rows={4}
              />
              <div className="grid grid-cols-2 gap-4">
                <div>
                  <label className="mb-1 block text-sm font-medium">Type</label>
                  <Select value={newType} onValueChange={(v) => setNewType(v as TicketType)}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {ticketTypes.map((t) => (
                        <SelectItem key={t} value={t}>
                          {t.replace(/_/g, " ")}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div>
                  <label className="mb-1 block text-sm font-medium">Priority</label>
                  <Select value={newPriority} onValueChange={(v) => setNewPriority(v as PriorityLevel)}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {priorities.map((p) => (
                        <SelectItem key={p} value={p}>
                          {p}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </div>
              {subProjectList && subProjectList.length > 0 && (
                <div>
                  <label className="mb-1 block text-sm font-medium">Sub-Project (optional)</label>
                  <Select value={newSubProjectId} onValueChange={setNewSubProjectId}>
                    <SelectTrigger>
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
                  <label className="mb-1 block text-sm font-medium">Spec (optional)</label>
                  <Select value={newSpecId} onValueChange={setNewSpecId}>
                    <SelectTrigger>
                      <SelectValue placeholder="No spec" />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="none">No spec</SelectItem>
                      {specList.map((s) => (
                        <SelectItem key={s.id} value={s.id}>
                          {s.title}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              )}
              <div>
                <p className="mb-1 text-sm font-medium">Tags (optional)</p>
                <TagInput
                  slug={slug!}
                  tags={newTagList}
                  onAdd={(added) => setNewTagList((tags) => [...tags, ...added])}
                  onRemove={(tag) => setNewTagList((tags) => tags.filter((t) => t !== tag))}
                />
              </div>
              <Button
                onClick={handleCreate}
                disabled={!newTitle || createMutation.isPending}
                className="w-full"
              >
                {createMutation.isPending ? "Creating..." : "Create Ticket"}
              </Button>
            </div>
          </DialogContent>
        </Dialog>
        )}
      </div>

      {withoutColumn.length > 0 && (
        <p role="note" className="text-sm text-muted-foreground">
          Not shown, because the board has no column for them:{" "}
          {withoutColumn.map((s) => `${s.count} ${statusLabel(s.status)}`).join(", ")}.
        </p>
      )}

      {/* A move the server refused: one the status flow does not allow (the
          answer names the statuses that are allowed), or starting a ticket
          whose blocker is unfinished (the answer names the blockers). */}
      {transitionMutation.error && (
        <p role="alert" className="text-sm text-status-error">
          {transitionMutation.variables?.ticketId} was not moved: {transitionMutation.error.message}
        </p>
      )}

      {ticketList.length === 0 && withoutColumn.length === 0 && !olderDone ? (
        <Card>
          <CardContent className="py-12 text-center">
            <p className="text-muted-foreground">No tickets yet.{may.work && ' Click "New Ticket" to create one.'}</p>
          </CardContent>
        </Card>
      ) : (
        // Eight columns do not fit a laptop's width: each keeps a width a
        // card can be read at, and the board scrolls sideways.
        <div
          role="group"
          aria-label="Board columns"
          tabIndex={0}
          className="grid grid-flow-col auto-cols-[minmax(13rem,1fr)] gap-3 overflow-x-auto pb-2"
        >
          {columns.map((col) => {
            const colTickets = ticketsInColumn(col.status);
            return (
              <section
                key={col.status}
                aria-label={`${col.label}, ${colTickets.length} ${colTickets.length === 1 ? "ticket" : "tickets"}`}
                className="rounded-lg bg-muted/50 p-2"
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => {
                  const ticketId = e.dataTransfer.getData("ticketId");
                  if (ticketId) handleDrop(ticketId, col.status);
                }}
              >
                <h3 className="flex items-center gap-1.5 text-sm font-medium text-muted-foreground">
                  <span
                    aria-hidden="true"
                    className={`h-2 w-2 shrink-0 rounded-full ${swatch[ticketStatusTone[col.status]]}`}
                  />
                  {col.label} ({colTickets.length})
                </h3>
                <p className="mb-2 min-h-4 text-xs text-muted-foreground">
                  {col.note}
                  {col.status === "done" && olderDone !== undefined && olderDone > 0 && (
                    <>
                      {" "}
                      <Link to={`/projects/${slug}?status=done`} className="underline hover:text-foreground">
                        {olderDone} older done {olderDone === 1 ? "ticket" : "tickets"}
                      </Link>{" "}
                      {olderDone === 1 ? "is" : "are"} on the dashboard.
                    </>
                  )}
                </p>
                <div className="space-y-2">
                  {colTickets.map((ticket) => (
                    <TicketCard key={ticket.id} ticket={ticket} slug={slug!} subProjects={subProjectList} movable={may.work} />
                  ))}
                </div>
              </section>
            );
          })}
        </div>
      )}
    </div>
  );
}

function TicketCard({ ticket, slug, subProjects, movable }: { ticket: Ticket; slug: string; subProjects?: SubProject[]; movable: boolean }) {
  const subProjectName = ticket.sub_project_id && subProjects
    ? subProjects.find((sp) => sp.id === ticket.sub_project_id)?.name
    : undefined;

  return (
    <Link to={`/projects/${slug}/tickets/${ticket.display_id ?? ticket.id}`} className="block">
      <Card
        draggable={movable}
        onDragStart={(e) => e.dataTransfer.setData("ticketId", ticket.display_id ?? ticket.id)}
        className={movable ? "cursor-grab active:cursor-grabbing" : ""}
      >
        <CardContent className="space-y-2 p-3">
          {ticket.display_id && (
            <span className="font-mono text-xs text-muted-foreground">{ticket.display_id}</span>
          )}
          <p className="text-sm font-medium leading-tight">{ticket.title}</p>
          <div className="flex flex-wrap items-center gap-2">
            <TypeBadge type={ticket.ticket_type} />
            <StageBadge stage={ticket.stage} />
            {subProjectName && (
              <Badge variant="outline" className="inline-block max-w-full truncate text-xs">{subProjectName}</Badge>
            )}
          </div>
          <PriorityIndicator priority={ticket.priority} />
          {ticket.assigned_to && (
            <p className="text-xs text-muted-foreground">{ticket.assigned_to}</p>
          )}
          {hasCost(ticket.cost) && (
            <CostDisplay cost={ticket.cost} />
          )}
        </CardContent>
      </Card>
    </Link>
  );
}
