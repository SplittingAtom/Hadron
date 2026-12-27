import { useState } from "react";
import { useParams, Link } from "react-router-dom";
import {
  useAllTickets,
  useCreateTicket,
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
import { TypeBadge } from "@/components/shared/type-badge";
import { PriorityIndicator } from "@/components/shared/priority-indicator";
import { StageBadge } from "@/components/shared/stage-badge";
import { CostDisplay } from "@/components/shared/cost-display";
import { hasCost } from "@/lib/cost";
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

const columns: Array<{ status: TicketStatus; label: string }> = [
  { status: "backlog", label: "Backlog" },
  { status: "ready", label: "Ready" },
  { status: "assigned", label: "Assigned" },
  { status: "in_progress", label: "In Progress" },
  { status: "in_review", label: "Review" },
  { status: "done", label: "Done" },
];

// The board reads every ticket in a status that has a column, however many
// there are, and asks the server only to count the rest.
const boardStatuses = columns.map((c) => c.status);
const boardFilter = { status: boardStatuses.join(",") };
const statusesWithoutColumn = allTicketStatuses.filter((s) => !boardStatuses.includes(s));

const ticketTypes: TicketType[] = ["feature", "enhancement", "optimization", "bug"];
const priorities: PriorityLevel[] = ["critical", "high", "medium", "low"];

export function BoardPage() {
  const { slug } = useParams<{ slug: string }>();
  const { data: allTickets, isLoading, error, refetch } = useAllTickets(slug!, boardFilter);
  const { data: summary } = useTicketSummary(slug!);
  const { data: specList } = useSpecs(slug!);
  const { data: subProjectList } = useSubProjects(slug!);
  const transitionMutation = useTransitionTicket();
  const createMutation = useCreateTicket();

  const [open, setOpen] = useState(false);
  const [newTitle, setNewTitle] = useState("");
  const [newDescription, setNewDescription] = useState("");
  const [newType, setNewType] = useState<TicketType>("feature");
  const [newPriority, setNewPriority] = useState<PriorityLevel>("medium");
  const [newSpecId, setNewSpecId] = useState<string>("");
  const [newSubProjectId, setNewSubProjectId] = useState<string>("");

  if (isLoading) return <Loading message="Loading board..." />;
  if (error) return <ErrorMessage message={error.message} onRetry={() => refetch()} />;

  const ticketList = allTickets ?? [];

  function ticketsInColumn(status: TicketStatus): Ticket[] {
    return ticketList.filter((t) => t.status === status);
  }

  // Blocked, changes-requested and cancelled tickets have no column. They
  // are not left out silently: the board says how many there are of each.
  const withoutColumn = statusesWithoutColumn
    .map((status) => ({ status, count: summary?.by_status?.[status] ?? 0 }))
    .filter((s) => s.count > 0);

  function handleDrop(ticketId: string, newStatus: TicketStatus) {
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
          setNewSubProjectId("");
        },
      },
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <Columns3 className="h-5 w-5" />
          <h2 className="text-xl font-semibold">Board</h2>
        </div>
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
      </div>

      {withoutColumn.length > 0 && (
        <p role="note" className="text-sm text-muted-foreground">
          Not shown, because the board has no column for them:{" "}
          {withoutColumn.map((s) => `${s.count} ${statusLabel(s.status)}`).join(", ")}.
        </p>
      )}

      {/* A move the server refused, such as starting a blocked ticket. */}
      {transitionMutation.error && (
        <p role="alert" className="text-sm text-status-error">
          {transitionMutation.error.message}
        </p>
      )}

      {ticketList.length === 0 && withoutColumn.length === 0 ? (
        <Card>
          <CardContent className="py-12 text-center">
            <p className="text-muted-foreground">No tickets yet. Click "New Ticket" to create one.</p>
          </CardContent>
        </Card>
      ) : (
        <div className="grid grid-cols-6 gap-3 overflow-x-auto">
          {columns.map((col) => {
            const colTickets = ticketsInColumn(col.status);
            return (
              <div
                key={col.status}
                className="min-w-[180px] rounded-lg bg-muted/50 p-2"
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => {
                  const ticketId = e.dataTransfer.getData("ticketId");
                  if (ticketId) handleDrop(ticketId, col.status);
                }}
              >
                <h3 className="mb-2 text-sm font-medium text-muted-foreground">
                  {col.label} ({colTickets.length})
                </h3>
                <div className="space-y-2">
                  {colTickets.map((ticket) => (
                    <TicketCard key={ticket.id} ticket={ticket} slug={slug!} subProjects={subProjectList} />
                  ))}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

function TicketCard({ ticket, slug, subProjects }: { ticket: Ticket; slug: string; subProjects?: SubProject[] }) {
  const subProjectName = ticket.sub_project_id && subProjects
    ? subProjects.find((sp) => sp.id === ticket.sub_project_id)?.name
    : undefined;

  return (
    <Link to={`/projects/${slug}/tickets/${ticket.display_id ?? ticket.id}`}>
      <Card
        draggable
        onDragStart={(e) => e.dataTransfer.setData("ticketId", ticket.display_id ?? ticket.id)}
        className="cursor-grab active:cursor-grabbing"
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
              <Badge variant="outline" className="text-xs">{subProjectName}</Badge>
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
