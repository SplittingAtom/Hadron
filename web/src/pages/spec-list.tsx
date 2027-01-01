import { usePageTitle } from "@/hooks/use-page-title";
import { useMay } from "@/hooks/use-role";
import { useMe } from "@/hooks/use-session";
import { useMemo, useState, type FormEvent } from "react";
import { useParams, Link, useNavigate } from "react-router-dom";
import { useSpecs, useCreateSpec } from "@/hooks/use-specs";
import { useAllTickets } from "@/hooks/use-tickets";
import { TicketStatusStrip } from "@/components/shared/ticket-status-strip";
import type { SpecStatus, Ticket } from "@/lib/types";
import { Card, CardContent } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Loading } from "@/components/shared/loading";
import { ErrorMessage } from "@/components/shared/error-message";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { SpecStatusBadge } from "@/components/shared/status-badge";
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
import { Plus, FileText } from "lucide-react";

const statusOptions: Array<{ value: SpecStatus | "all"; label: string }> = [
  { value: "all", label: "All Statuses" },
  { value: "draft", label: "Draft" },
  { value: "review", label: "Review" },
  { value: "approved", label: "Approved" },
  { value: "in_progress", label: "In Progress" },
  { value: "complete", label: "Complete" },
];

// One list for every spec without tickets: a new one each time would render its strip again.
const noTickets: Ticket[] = [];

export function SpecListPage() {
  usePageTitle("Specs");
  const { slug } = useParams<{ slug: string }>();
  const navigate = useNavigate();
  const [statusFilter, setStatusFilter] = useState<SpecStatus | "all">("all");
  const params = statusFilter !== "all" ? { status: statusFilter } : undefined;
  const { data: specList, isLoading, error, refetch } = useSpecs(slug!, params);
  const { data: allTickets, error: ticketsError } = useAllTickets(slug!);
  const createMutation = useCreateSpec();
  const may = useMay(slug!);
  const { data: me } = useMe();
  const myName = me?.user?.display_name || me?.user?.email;

  const ticketsBySpec = useMemo(() => {
    const grouped = new Map<string, Ticket[]>();
    for (const t of allTickets ?? []) {
      if (!t.spec_id) continue;
      grouped.set(t.spec_id, [...(grouped.get(t.spec_id) ?? []), t]);
    }
    return grouped;
  }, [allTickets]);

  const [open, setOpen] = useState(false);
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [author, setAuthor] = useState("");

  // The server requires a title, a description and an author.
  const canCreate = !!title.trim() && !!description.trim() && !createMutation.isPending;

  function handleOpenChange(next: boolean) {
    setOpen(next);
    // A refusal from an earlier attempt does not belong to a reopened form.
    if (next) createMutation.reset();
  }

  function handleCreate(e: FormEvent) {
    e.preventDefault();
    if (!canCreate) return;
    createMutation.mutate(
      {
        slug: slug!,
        data: {
          title: title.trim(),
          description: description.trim(),
          goals: [],
          architecture: "",
          acceptance_criteria: [],
          author: myName || author.trim() || "unknown",
        },
      },
      {
        onSuccess: (spec) => {
          setOpen(false);
          setTitle("");
          setDescription("");
          setAuthor("");
          navigate(`/projects/${slug}/specs/${spec.id}`);
        },
      },
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
        <h2 className="text-xl font-semibold">Specifications</h2>
        <div className="flex items-center gap-2">
          <Select value={statusFilter} onValueChange={(v) => setStatusFilter(v as SpecStatus | "all")}>
            <SelectTrigger className="w-40" aria-label="Status">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {statusOptions.map((opt) => (
                <SelectItem key={opt.value} value={opt.value}>
                  {opt.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {may.work && (
          <Dialog open={open} onOpenChange={handleOpenChange}>
            <DialogTrigger asChild>
              <Button size="sm">
                <Plus className="mr-2 h-4 w-4" />
                New Spec
              </Button>
            </DialogTrigger>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>Create Specification</DialogTitle>
              </DialogHeader>
              <form onSubmit={handleCreate} className="space-y-4">
                <Input
                  aria-label="Title"
                  placeholder="Spec title"
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                />
                <Textarea
                  aria-label="Description"
                  placeholder="What this spec is for"
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                />
                {/* Somebody signed in is the author. */}
                {!myName && (
                  <Input aria-label="Author" placeholder="Author" value={author} onChange={(e) => setAuthor(e.target.value)} />
                )}
                {createMutation.isError && (
                  <p role="alert" className="text-sm text-destructive">
                    {createMutation.error.message}
                  </p>
                )}
                <Button type="submit" disabled={!canCreate} className="w-full">
                  Create
                </Button>
              </form>
            </DialogContent>
          </Dialog>
          )}
        </div>
      </div>

      {ticketsError && !allTickets && (
        <p role="alert" className="text-sm text-status-error">
          The tickets of the specs could not be read: {ticketsError.message}
        </p>
      )}
      {isLoading ? (
        <Loading message="Loading specs..." />
      ) : error ? (
        <ErrorMessage message={error.message} onRetry={() => refetch()} />
      ) : !specList?.length ? (
        <Card>
          <CardContent className="flex flex-col items-center py-12">
            <FileText className="mb-4 h-12 w-12 text-muted-foreground" />
            <p className="text-lg font-medium">No specs yet</p>
            <p className="text-sm text-muted-foreground">
              Create a specification to plan your work.
            </p>
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-2">
          {specList.map((spec) => (
            <Link key={spec.id} to={`/projects/${slug}/specs/${spec.id}`} className="block">
              <Card>
                <CardContent className="flex items-start justify-between gap-4 py-4 sm:items-center">
                  <div className="min-w-0 space-y-1.5">
                    <p className="font-medium">{spec.title}</p>
                    <p className="text-sm text-muted-foreground">
                      <span className="font-mono">{spec.display_id}</span> &middot; by {spec.author} &middot;{" "}
                      {new Date(spec.updated_at).toLocaleDateString()}
                    </p>
                    <TicketStatusStrip
                      tickets={ticketsBySpec.get(spec.id) ?? noTickets}
                      slug={slug!}
                    />
                  </div>
                  <SpecStatusBadge status={spec.status} />
                </CardContent>
              </Card>
            </Link>
          ))}
        </div>
      )}
    </div>
  );
}
