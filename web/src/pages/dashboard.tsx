import { useMay } from "@/hooks/use-role";
import { useState, useMemo } from "react";
import { useParams, Link, useNavigate, useSearchParams } from "react-router-dom";
import { useAnalytics } from "@/hooks/use-analytics";
import { useAllTickets, useTicketsPaginated, useCreateTicket } from "@/hooks/use-tickets";
import { useSubProjects } from "@/hooks/use-sub-projects";
import { useSpecs } from "@/hooks/use-specs";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { SpecStatusBadge } from "@/components/shared/status-badge";
import { TagInput } from "@/components/shared/tag-input";
import { GroupedTicketTable, TicketTable } from "@/components/shared/ticket-table";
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  Ticket as TicketIcon,
  FileText,
  Bot,
  DollarSign,
  Search,
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
  Plus,
} from "lucide-react";
import { allTicketStatuses, openTicketStatuses } from "@/lib/ticket-status";
import { formatCost } from "@/lib/cost";
import { groupByPriority, groupByTag, parseGrouping } from "@/lib/tags";
import type {
  TicketType,
  PriorityLevel,
  CostBreakdown,
  StatusCount,
  DailyCostPoint,
  TicketCreateRequest,
  TicketFilterParams,
} from "@/lib/types";

const PER_PAGE = 25;

const allStatuses = allTicketStatuses;
const allTypes: TicketType[] = ["feature", "enhancement", "optimization", "bug"];
const allPriorities: PriorityLevel[] = ["critical", "high", "medium", "low"];

export function DashboardPage() {
  const { slug } = useParams<{ slug: string }>();
  const navigate = useNavigate();
  const { data: summary, isLoading: analyticsLoading, error: analyticsError, refetch: refetchAnalytics } = useAnalytics(slug!);
  const { data: subProjectList } = useSubProjects(slug!);
  const { data: specList } = useSpecs(slug!);

  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [searchInput, setSearchInput] = useState("");
  // A link can open the table on one status: /projects/<slug>?status=done.
  const [searchParams, setSearchParams] = useSearchParams();
  const [statusFilter, setStatusFilter] = useState<string>(() => {
    const asked = searchParams.get("status") ?? "";
    return (allStatuses as string[]).includes(asked) ? asked : "all";
  });
  // And on a grouping: /projects/<slug>?group=priority. The address follows
  // the control, so that going back from a ticket finds the same groups.
  const grouping = parseGrouping(searchParams.get("group"));
  const [typeFilter, setTypeFilter] = useState<string>("all");
  const [subProjectFilter, setSubProjectFilter] = useState<string>("all");
  const [hideDone, setHideDone] = useState(true);
  const [activePanel, setActivePanel] = useState<"tickets" | "specs">("tickets");

  // Create ticket dialog state
  const [createOpen, setCreateOpen] = useState(false);
  const [newTitle, setNewTitle] = useState("");
  const [newDescription, setNewDescription] = useState("");
  const [newType, setNewType] = useState<TicketType>("feature");
  const [newPriority, setNewPriority] = useState<PriorityLevel>("medium");
  const [newSpecId, setNewSpecId] = useState<string>("none");
  const [newSubProjectId, setNewSubProjectId] = useState<string>("none");
  const [newTagList, setNewTagList] = useState<string[]>([]);
  const createMutation = useCreateTicket();
  const may = useMay(slug!);

  const filters = useMemo(() => {
    const p: TicketFilterParams = {
      sort: "updated_at",
      order: "desc",
    };
    if (search) p.search = search;
    if (statusFilter !== "all") {
      p.status = statusFilter;
    } else if (hideDone) {
      p.status = openTicketStatuses.join(",");
    }
    if (typeFilter !== "all") p.ticket_type = typeFilter;
    if (subProjectFilter !== "all") p.sub_project_id = subProjectFilter;
    return p;
  }, [search, statusFilter, typeFilter, subProjectFilter, hideDone]);

  // Groups are made of every ticket the filters select: one page of them would
  // show part of each group. Without groups the table reads a page at a time.
  const grouped = grouping !== "none";
  const paged = useTicketsPaginated(
    slug!,
    { page: String(page), per_page: String(PER_PAGE), ...filters },
    !grouped,
  );
  const all = useAllTickets(slug!, filters, grouped);
  const { isLoading: ticketsLoading, error: ticketsError, refetch: refetchTickets } = grouped ? all : paged;
  const groups = useMemo(() => {
    if (!all.data) return [];
    return grouping === "tag" ? groupByTag(all.data) : groupByPriority(all.data);
  }, [all.data, grouping]);

  function handleGrouping(value: string) {
    setPage(1);
    setSearchParams(
      (current) => {
        const next = new URLSearchParams(current);
        if (value === "none") next.delete("group");
        else next.set("group", value);
        return next;
      },
      { replace: true },
    );
  }

  function handleSearch(e: React.FormEvent) {
    e.preventDefault();
    setSearch(searchInput);
    setPage(1);
  }

  function handleFilterChange(setter: (v: string) => void) {
    return (v: string) => {
      setter(v);
      setPage(1);
    };
  }

  function handleCreateTicket() {
    const data: TicketCreateRequest = {
      title: newTitle,
      description: newDescription,
      ticket_type: newType,
      priority: newPriority,
    };
    if (newTagList.length > 0) data.labels = newTagList;
    if (newSpecId !== "none") data.spec_id = newSpecId;
    if (newSubProjectId !== "none") data.sub_project_id = newSubProjectId;

    createMutation.mutate(
      { slug: slug!, data },
      {
        onSuccess: (ticket) => {
          setCreateOpen(false);
          setNewTitle("");
          setNewDescription("");
          setNewType("feature");
          setNewPriority("medium");
          setNewSpecId("none");
          setNewSubProjectId("none");
          setNewTagList([]);
          refetchTickets();
          refetchAnalytics();
          navigate(`/projects/${slug}/tickets/${ticket.display_id ?? ticket.id}`);
        },
      },
    );
  }

  if (analyticsLoading) return <Loading message="Loading dashboard..." />;
  if (analyticsError) return <ErrorMessage message={analyticsError.message} onRetry={() => refetchAnalytics()} />;
  if (!summary) return null;

  const { overview } = summary;
  const tickets = (grouped ? all.data : paged.data?.items) ?? [];
  const pagination = grouped ? undefined : paged.data?.pagination;
  const total = grouped ? all.data?.length : pagination?.total;
  const totalPages = pagination?.pages ?? 1;

  return (
    <div className="space-y-6">
      {/* Summary cards */}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
        {/* Specs card — selects the specs list panel */}
        <Card
          onClick={() => setActivePanel("specs")}
          className={`cursor-pointer ${activePanel === "specs" ? "glow-active" : ""}`}
        >
          <CardContent className="pt-6">
            <div className="flex items-start justify-between">
              <div>
                <p className="text-sm text-muted-foreground">Specs</p>
                <p className="mt-1 text-xl font-bold">{overview.specs_total}</p>
                <p className="text-sm text-muted-foreground">
                  Active: {overview.specs_active} / Draft: {overview.specs_draft}
                </p>
              </div>
              <FileText className="h-5 w-5 shrink-0 text-muted-foreground" />
            </div>
          </CardContent>
        </Card>

        {/* Tickets card — selects the tickets list panel */}
        <Card
          onClick={() => setActivePanel("tickets")}
          className={`cursor-pointer ${activePanel === "tickets" ? "glow-active" : ""}`}
        >
          <CardContent className="pt-6">
            <div className="flex items-start justify-between">
              <div className="min-w-0">
                <p className="text-sm text-muted-foreground">Tickets</p>
                <p className="mt-1 text-xl font-bold">{overview.tickets_total}</p>
              </div>
              <TicketIcon className="h-5 w-5 shrink-0 text-muted-foreground" />
            </div>
            {overview.tickets_by_status && overview.tickets_by_status.length > 0 && (
              <StatusBreakdown items={overview.tickets_by_status} />
            )}
          </CardContent>
        </Card>

        {/* Active Agents card */}
        <Card>
          <CardContent className="pt-6">
            <div className="flex items-start justify-between">
              <div>
                <p className="text-sm text-muted-foreground">Active Agents</p>
                <p className="mt-1 text-xl font-bold">{overview.active_agents}</p>
              </div>
              <Bot className="h-5 w-5 shrink-0 text-muted-foreground" />
            </div>
          </CardContent>
        </Card>

        {/* Total Cost card with type breakdown */}
        <Card>
          <CardContent className="pt-6">
            <div className="flex items-start justify-between">
              <div className="min-w-0">
                <p className="text-sm text-muted-foreground">Total Cost</p>
                <p className="mt-1 text-xl font-bold">{formatCost(overview.total_cost, overview.total_tokens)}</p>
              </div>
              <DollarSign className="h-5 w-5 shrink-0 text-muted-foreground" />
            </div>
            {overview.total_cost_by_type && overview.total_cost_by_type.length > 0 && (
              <CostTypeBreakdown items={overview.total_cost_by_type} />
            )}
          </CardContent>
        </Card>

        {/* This Week card with type breakdown */}
        <Card>
          <CardContent className="pt-6">
            <div className="flex items-start justify-between">
              <div className="min-w-0">
                <p className="text-sm text-muted-foreground">This Week</p>
                <p className="mt-1 text-xl font-bold">{formatCost(overview.weekly_cost, overview.weekly_tokens)}</p>
              </div>
              <DollarSign className="h-5 w-5 shrink-0 text-muted-foreground" />
            </div>
            {overview.weekly_cost_by_day && overview.weekly_cost_by_day.length > 0 && (
              <WeekSpendHeatmap days={overview.weekly_cost_by_day} />
            )}
          </CardContent>
        </Card>
      </div>

      {/* Tickets table */}
      {activePanel === "tickets" && (
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <CardTitle className="text-base">
              Tickets {total !== undefined ? `(${total})` : ""}
            </CardTitle>
            {may.work && (
            <Dialog open={createOpen} onOpenChange={setCreateOpen}>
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
                  <div>
                    <p className="mb-1 text-sm font-medium">Title</p>
                    <Input
                      value={newTitle}
                      onChange={(e) => setNewTitle(e.target.value)}
                      placeholder="Ticket title"
                    />
                  </div>
                  <div>
                    <p className="mb-1 text-sm font-medium">Description</p>
                    <Textarea
                      value={newDescription}
                      onChange={(e) => setNewDescription(e.target.value)}
                      placeholder="Describe the work..."
                      rows={4}
                    />
                  </div>
                  <div className="grid grid-cols-2 gap-4">
                    <div>
                      <p className="mb-1 text-sm font-medium">Type</p>
                      <Select value={newType} onValueChange={(v) => setNewType(v as TicketType)}>
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {allTypes.map((t) => (
                            <SelectItem key={t} value={t}>{t}</SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                    <div>
                      <p className="mb-1 text-sm font-medium">Priority</p>
                      <Select value={newPriority} onValueChange={(v) => setNewPriority(v as PriorityLevel)}>
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {allPriorities.map((p) => (
                            <SelectItem key={p} value={p}>{p}</SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  </div>
                  {specList && specList.length > 0 && (
                    <div>
                      <p className="mb-1 text-sm font-medium">Spec (optional)</p>
                      <Select value={newSpecId} onValueChange={setNewSpecId}>
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="none">No spec</SelectItem>
                          {specList.map((s) => (
                            <SelectItem key={s.id} value={s.id}>{s.title}</SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  )}
                  {subProjectList && subProjectList.length > 0 && (
                    <div>
                      <p className="mb-1 text-sm font-medium">Sub-project (optional)</p>
                      <Select value={newSubProjectId} onValueChange={setNewSubProjectId}>
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="none">No sub-project</SelectItem>
                          {subProjectList.map((sp) => (
                            <SelectItem key={sp.id} value={sp.id}>{sp.name}</SelectItem>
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
                    onClick={handleCreateTicket}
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

          {/* Search and filters */}
          <div className="flex flex-wrap items-end gap-3 pt-2">
            <form onSubmit={handleSearch} className="flex max-w-full items-center gap-2">
              <div className="relative w-64 min-w-0">
                <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
                <Input
                  value={searchInput}
                  onChange={(e) => setSearchInput(e.target.value)}
                  placeholder="Search tickets..."
                  className="pl-9"
                />
              </div>
              <Button type="submit" size="sm" variant="secondary">Search</Button>
              {search && (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => { setSearch(""); setSearchInput(""); setPage(1); }}
                >
                  Clear
                </Button>
              )}
            </form>

            <div className="flex flex-wrap items-center gap-2">
              <Select value={statusFilter} onValueChange={handleFilterChange(setStatusFilter)}>
                <SelectTrigger className="w-40">
                  <SelectValue placeholder="Status" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All statuses</SelectItem>
                  {allStatuses.map((s) => (
                    <SelectItem key={s} value={s}>{s.replace(/_/g, " ")}</SelectItem>
                  ))}
                </SelectContent>
              </Select>

              <Select value={typeFilter} onValueChange={handleFilterChange(setTypeFilter)}>
                <SelectTrigger className="w-40">
                  <SelectValue placeholder="Type" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All types</SelectItem>
                  {allTypes.map((t) => (
                    <SelectItem key={t} value={t}>{t}</SelectItem>
                  ))}
                </SelectContent>
              </Select>

              {subProjectList && subProjectList.length > 0 && (
                <Select value={subProjectFilter} onValueChange={handleFilterChange(setSubProjectFilter)}>
                  <SelectTrigger className="w-44">
                    <SelectValue placeholder="Sub-project" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">All sub-projects</SelectItem>
                    {subProjectList.map((sp) => (
                      <SelectItem key={sp.id} value={sp.id}>{sp.name}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}

              <Select value={grouping} onValueChange={handleGrouping}>
                <SelectTrigger className="w-44" aria-label="Group by">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">No grouping</SelectItem>
                  <SelectItem value="priority">Group by priority</SelectItem>
                  <SelectItem value="tag">Group by tag</SelectItem>
                </SelectContent>
              </Select>

              <div className="flex items-center gap-2 pl-2">
                <Switch
                  id="hide-done"
                  checked={hideDone}
                  disabled={statusFilter !== "all"}
                  onCheckedChange={(v) => { setHideDone(v); setPage(1); }}
                />
                <label
                  htmlFor="hide-done"
                  className={`text-sm ${statusFilter !== "all" ? "text-muted-foreground/50" : "text-muted-foreground"}`}
                >
                  Hide closed
                </label>
              </div>
            </div>
          </div>
        </CardHeader>
        <CardContent>
          {ticketsLoading ? (
            <Loading message="Loading tickets..." />
          ) : ticketsError ? (
            <ErrorMessage message={ticketsError.message} onRetry={() => refetchTickets()} />
          ) : tickets.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted-foreground">
              {search || statusFilter !== "all" || typeFilter !== "all" || subProjectFilter !== "all" || hideDone
                ? "No tickets match the current filters."
                : "No tickets yet."}
            </p>
          ) : (
            <>
              {grouped ? (
                <GroupedTicketTable
                  key={grouping}
                  groups={groups}
                  slug={slug!}
                  subProjects={subProjectList}
                />
              ) : (
                <TicketTable tickets={tickets} slug={slug!} subProjects={subProjectList} />
              )}

              {/* Pagination */}
              {totalPages > 1 && (
                <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t pt-4">
                  <p className="text-sm text-muted-foreground">
                    Page {page} of {totalPages} ({pagination?.total ?? 0} tickets)
                  </p>
                  <div className="flex items-center gap-1">
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => setPage(1)}
                      disabled={page <= 1}
                    >
                      <ChevronsLeft className="h-4 w-4" />
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => setPage(page - 1)}
                      disabled={page <= 1}
                    >
                      <ChevronLeft className="h-4 w-4" />
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => setPage(page + 1)}
                      disabled={page >= totalPages}
                    >
                      <ChevronRight className="h-4 w-4" />
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => setPage(totalPages)}
                      disabled={page >= totalPages}
                    >
                      <ChevronsRight className="h-4 w-4" />
                    </Button>
                  </div>
                </div>
              )}
            </>
          )}
        </CardContent>
      </Card>
      )}

      {/* Specs list */}
      {activePanel === "specs" && (
        <Card>
          <CardHeader>
            <div className="flex flex-wrap items-center justify-between gap-4">
              <CardTitle className="text-base">
                Specs {specList ? `(${specList.length})` : ""}
              </CardTitle>
              <Link to={`/projects/${slug}/specs`}>
                <Button size="sm" variant="outline">
                  <FileText className="mr-2 h-4 w-4" />
                  Open Specs Page
                </Button>
              </Link>
            </div>
          </CardHeader>
          <CardContent>
            {!specList ? (
              <Loading message="Loading specs..." />
            ) : specList.length === 0 ? (
              <p className="py-8 text-center text-sm text-muted-foreground">No specs yet.</p>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Title</TableHead>
                    <TableHead className="w-40">Author</TableHead>
                    <TableHead className="w-36">Updated</TableHead>
                    <TableHead className="w-32">Status</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {specList.map((spec) => (
                    <TableRow key={spec.id} className="cursor-pointer hover:bg-accent">
                      <TableCell className="min-w-64 whitespace-normal [overflow-wrap:anywhere]">
                        <Link
                          to={`/projects/${slug}/specs/${spec.id}`}
                          className="text-sm hover:underline"
                        >
                          {spec.title}
                        </Link>
                      </TableCell>
                      <TableCell className="text-sm text-muted-foreground">{spec.author}</TableCell>
                      <TableCell className="text-sm text-muted-foreground">
                        {new Date(spec.updated_at).toLocaleDateString()}
                      </TableCell>
                      <TableCell>
                        <SpecStatusBadge status={spec.status} />
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </CardContent>
        </Card>
      )}
    </div>
  );
}

function StatusBreakdown({ items }: { items: StatusCount[] }) {
  return (
    <div className="mt-3 space-y-1">
      {items.map((item) => (
        <div key={item.status} className="flex items-center justify-between text-xs">
          <span className="capitalize text-muted-foreground">
            {item.status.replace(/_/g, " ")}
          </span>
          <span className="font-medium">{item.count}</span>
        </div>
      ))}
    </div>
  );
}

// WeekSpendHeatmap renders the last 7 days of spend as a calendar-style
// heatmap: one cell per day, shaded on a sequential blue ramp (light = little
// spend, dark = the week's peak). Exact amounts are on hover.
function WeekSpendHeatmap({ days }: { days: DailyCostPoint[] }) {
  // Shaded by dollars, or by tokens in a week with no dollars reported.
  const inTokens = days.every((d) => d.dollars <= 0);
  const spend = (d: DailyCostPoint) => (inTokens ? (d.tokens ?? 0) : d.dollars);
  const max = days.reduce((m, d) => Math.max(m, spend(d)), 0);

  function level(amount: number): number {
    if (amount <= 0) return 0;
    return Math.min(5, Math.max(1, Math.ceil((amount / max) * 5)));
  }

  // Parse "YYYY-MM-DD" as a local date so the weekday label doesn't shift by tz.
  function localDate(iso: string): Date {
    const [y, m, d] = iso.split("-").map(Number);
    return new Date(y, m - 1, d);
  }

  return (
    <div className="mt-3">
      <div className="grid grid-cols-7 gap-1">
        {days.map((d) => (
          <div
            key={d.date}
            className="aspect-square rounded-[3px] border border-border/60"
            data-level={level(spend(d))}
            style={{ backgroundColor: `var(--heat-${level(spend(d))})` }}
            title={`${localDate(d.date).toLocaleDateString(undefined, {
              weekday: "long",
              month: "short",
              day: "numeric",
            })}: ${formatCost(d.dollars, d.tokens)}`}
          />
        ))}
      </div>
      <div className="mt-1 grid grid-cols-7 gap-1">
        {days.map((d) => (
          <span
            key={d.date}
            className="text-center text-[10px] tabular-nums text-muted-foreground"
          >
            {localDate(d.date).toLocaleDateString(undefined, { weekday: "narrow" })}
          </span>
        ))}
      </div>
      <div className="mt-2 flex items-center justify-end gap-1">
        <span className="text-[10px] text-muted-foreground">less</span>
        {[1, 2, 3, 4, 5].map((l) => (
          <span
            key={l}
            className="h-2.5 w-2.5 rounded-[2px] border border-border/60"
            style={{ backgroundColor: `var(--heat-${l})` }}
          />
        ))}
        <span className="text-[10px] text-muted-foreground">more</span>
      </div>
    </div>
  );
}

function CostTypeBreakdown({ items }: { items: CostBreakdown[] }) {
  return (
    <div className="mt-3 space-y-1">
      {items.map((item) => (
        <div key={item.label} className="flex items-baseline justify-between gap-2 text-xs">
          <span className="capitalize text-muted-foreground">{item.label}</span>
          <span className="text-right font-medium">{formatCost(item.dollars, item.tokens)}</span>
        </div>
      ))}
    </div>
  );
}
