import { useState, useMemo } from "react";
import { useParams, Link } from "react-router-dom";
import { useAnalytics } from "@/hooks/use-analytics";
import { useTicketsPaginated } from "@/hooks/use-tickets";
import { useSubProjects } from "@/hooks/use-sub-projects";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { TicketStatusBadge } from "@/components/shared/status-badge";
import { TypeBadge } from "@/components/shared/type-badge";
import { Loading } from "@/components/shared/loading";
import { ErrorMessage } from "@/components/shared/error-message";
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
} from "lucide-react";
import type { TicketStatus, TicketType, SubProject } from "@/lib/types";

const PER_PAGE = 25;

const allStatuses: TicketStatus[] = [
  "backlog", "ready", "assigned", "in_progress", "in_review", "done", "blocked", "changes_requested",
];
const allTypes: TicketType[] = ["feature", "enhancement", "optimization", "bug"];

export function DashboardPage() {
  const { slug } = useParams<{ slug: string }>();
  const { data: summary, isLoading: analyticsLoading, error: analyticsError, refetch: refetchAnalytics } = useAnalytics(slug!);
  const { data: subProjectList } = useSubProjects(slug!);

  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [searchInput, setSearchInput] = useState("");
  const [statusFilter, setStatusFilter] = useState<string>("all");
  const [typeFilter, setTypeFilter] = useState<string>("all");
  const [subProjectFilter, setSubProjectFilter] = useState<string>("all");

  const params = useMemo(() => {
    const p: Record<string, string> = {
      page: String(page),
      per_page: String(PER_PAGE),
      sort: "updated_at",
      order: "desc",
    };
    if (search) p.search = search;
    if (statusFilter !== "all") p.status = statusFilter;
    if (typeFilter !== "all") p.ticket_type = typeFilter;
    if (subProjectFilter !== "all") p.sub_project_id = subProjectFilter;
    return p;
  }, [page, search, statusFilter, typeFilter, subProjectFilter]);

  const { data: ticketData, isLoading: ticketsLoading, error: ticketsError, refetch: refetchTickets } = useTicketsPaginated(slug!, params);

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

  if (analyticsLoading) return <Loading message="Loading dashboard..." />;
  if (analyticsError) return <ErrorMessage message={analyticsError.message} onRetry={() => refetchAnalytics()} />;
  if (!summary) return null;

  const { overview } = summary;
  const tickets = ticketData?.items ?? [];
  const pagination = ticketData?.pagination;
  const totalPages = pagination?.pages ?? 1;

  return (
    <div className="space-y-6">
      {/* Summary cards */}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
        <SummaryCard
          icon={TicketIcon}
          title="Tickets"
          primary={`Open: ${overview.tickets_open}`}
          secondary={`Done: ${overview.tickets_done}`}
        />
        <SummaryCard
          icon={FileText}
          title="Specs"
          primary={`Active: ${overview.specs_active}`}
          secondary={`Draft: ${overview.specs_draft}`}
        />
        <SummaryCard
          icon={Bot}
          title="Active Agents"
          primary={String(overview.active_agents)}
        />
        <SummaryCard
          icon={DollarSign}
          title="Total Cost"
          primary={`$${overview.total_cost.toFixed(2)}`}
        />
        <SummaryCard
          icon={DollarSign}
          title="This Week"
          primary={`$${overview.weekly_cost.toFixed(2)}`}
        />
      </div>

      {/* Tickets table */}
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <CardTitle className="text-base">
              Tickets {pagination ? `(${pagination.total})` : ""}
            </CardTitle>
          </div>

          {/* Search and filters */}
          <div className="flex flex-wrap items-end gap-3 pt-2">
            <form onSubmit={handleSearch} className="flex items-center gap-2">
              <div className="relative">
                <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
                <Input
                  value={searchInput}
                  onChange={(e) => setSearchInput(e.target.value)}
                  placeholder="Search tickets..."
                  className="pl-9 w-64"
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

            <div className="flex items-center gap-2">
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
              {search || statusFilter !== "all" || typeFilter !== "all" || subProjectFilter !== "all"
                ? "No tickets match the current filters."
                : "No tickets yet."}
            </p>
          ) : (
            <>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-24">ID</TableHead>
                    <TableHead className="w-32">Sub-Project</TableHead>
                    <TableHead className="w-28">Type</TableHead>
                    <TableHead>Title</TableHead>
                    <TableHead className="w-36">Status</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {tickets.map((ticket) => (
                    <TableRow key={ticket.id} className="cursor-pointer hover:bg-accent">
                      <TableCell>
                        <Link
                          to={`/projects/${slug}/tickets/${ticket.id}`}
                          className="font-mono text-xs text-primary hover:underline"
                        >
                          {ticket.display_id ?? ticket.id.slice(0, 8)}
                        </Link>
                      </TableCell>
                      <TableCell>
                        <SubProjectCell subProjectId={ticket.sub_project_id} subProjects={subProjectList} />
                      </TableCell>
                      <TableCell>
                        <TypeBadge type={ticket.ticket_type} />
                      </TableCell>
                      <TableCell>
                        <Link
                          to={`/projects/${slug}/tickets/${ticket.id}`}
                          className="text-sm hover:underline"
                        >
                          {ticket.title}
                        </Link>
                      </TableCell>
                      <TableCell>
                        <TicketStatusBadge status={ticket.status} />
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>

              {/* Pagination */}
              {totalPages > 1 && (
                <div className="flex items-center justify-between border-t pt-4 mt-4">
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
    </div>
  );
}

function SummaryCard({
  icon: Icon,
  title,
  primary,
  secondary,
}: {
  icon: React.ComponentType<{ className?: string }>;
  title: string;
  primary: string;
  secondary?: string;
}) {
  return (
    <Card>
      <CardContent className="pt-6">
        <div className="flex items-start justify-between">
          <div>
            <p className="text-sm text-muted-foreground">{title}</p>
            <p className="mt-1 text-xl font-bold">{primary}</p>
            {secondary && (
              <p className="text-sm text-muted-foreground">{secondary}</p>
            )}
          </div>
          <Icon className="h-5 w-5 text-muted-foreground" />
        </div>
      </CardContent>
    </Card>
  );
}

function SubProjectCell({ subProjectId, subProjects }: { subProjectId?: string; subProjects?: SubProject[] }) {
  if (!subProjectId || !subProjects) return <span className="text-xs text-muted-foreground">-</span>;
  const sp = subProjects.find((s) => s.id === subProjectId);
  if (!sp) return <span className="text-xs text-muted-foreground">-</span>;
  return <Badge variant="outline" className="text-xs">{sp.name}</Badge>;
}
