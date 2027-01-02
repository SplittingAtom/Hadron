import { usePageTitle } from "@/hooks/use-page-title";
import { useMay } from "@/hooks/use-role";
import { useEffect, useState, useMemo } from "react";
import { useParams, Link, useNavigate, useSearchParams } from "react-router-dom";
import { useAnalytics } from "@/hooks/use-analytics";
import { useBenchmarkSummary } from "@/hooks/use-benchmarks";
import { dueText } from "@/lib/benchmarks";
import { count } from "@/lib/telemetry";
import { useAllTickets, useTicketsPaginated } from "@/hooks/use-tickets";
import { useSubProjects } from "@/hooks/use-sub-projects";
import { useSpecs } from "@/hooks/use-specs";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { SpecStatusBadge } from "@/components/shared/status-badge";
import { NewTicketDialog } from "@/components/shared/new-ticket-dialog";
import { GroupedTicketTable, TicketTable } from "@/components/shared/ticket-table";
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
  Gauge,
  Bot,
  DollarSign,
  Search,
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
} from "lucide-react";
import { allTicketStatuses, allTicketTypes, openTicketStatuses } from "@/lib/ticket-status";
import { formatCost } from "@/lib/cost";
import { groupByPriority, groupByTag } from "@/lib/tags";
import { changeTicketView, readTicketView, type TicketView } from "@/lib/ticket-view";
import type {
  CostBreakdown,
  StatusCount,
  DailyCostPoint,
  TicketFilterParams,
} from "@/lib/types";

const PER_PAGE = 25;

// One line, when results are due, a benchmark question waits, or there are none.
function BenchmarkLine({ slug }: { slug: string }) {
  const { data } = useBenchmarkSummary(slug);
  if (!data) return null;
  const asked = data.waiting.length - data.flagged - data.proposed;
  const waiting = [
    data.flagged > 0 && `${data.flagged} flagged`,
    data.proposed > 0 && `${data.proposed} proposed`,
    asked > 0 && count(asked, "question"),
  ].filter(Boolean);
  const says = [
    data.results_due && `Benchmark results are due: ${dueText(data)}.`,
    waiting.length > 0 && `Benchmarks wait for the owner: ${waiting.join(", ")}.`,
    data.total === 0 && !data.not_needed && "No benchmarks yet.",
  ].filter(Boolean);
  if (says.length === 0) return null;
  return (
    <p className="flex items-start gap-2 text-sm [overflow-wrap:anywhere]">
      <Gauge aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
      <span>
        {says.join(" ")}{" "}
        <Link to={`/projects/${slug}/benchmarks`} className="tap text-primary underline">
          Open Benchmarks
        </Link>
      </span>
    </p>
  );
}

export function DashboardPage() {
  usePageTitle("Dashboard");
  const { slug } = useParams<{ slug: string }>();
  const navigate = useNavigate();
  const { data: summary, isLoading: analyticsLoading, error: analyticsError, refetch: refetchAnalytics } = useAnalytics(slug!);
  const { data: subProjectList, error: subProjectsError, refetch: refetchSubProjects } = useSubProjects(slug!);

  // What the table shows is in the address and nowhere else (lib/ticket-view.ts).
  const [address, setAddress] = useSearchParams();
  const view = readTicketView(address);
  const { search, status, type, hideClosed, group: grouping, page } = view;
  const change = (to: Partial<TicketView>) =>
    setAddress((now) => changeTicketView(now, to), { replace: true });

  // The search as typed, until it is submitted. Another search in the address,
  // after Back or a link, takes its place.
  const [typed, setTyped] = useState({ text: search, after: search });
  if (typed.after !== search) setTyped({ text: search, after: search });

  // The address names a sub-project by its slug, and the list knows its id.
  const askedSubProject = view.subProject === "all" ? undefined : view.subProject;
  const subProject = subProjectList?.find((sp) => sp.slug === askedSubProject);
  // Until the list is here the tickets of every sub-project would be shown.
  const subProjectUnknown = askedSubProject !== undefined && !subProjectList;

  const [activePanel, setActivePanel] = useState<"tickets" | "specs">("tickets");
  const { data: specList, error: specsError, refetch: refetchSpecs } = useSpecs(slug!, undefined, activePanel === "specs");

  const may = useMay(slug!);

  const filters = useMemo(() => {
    const p: TicketFilterParams = {
      sort: "updated_at",
      order: "desc",
    };
    if (search) p.search = search;
    if (status !== "all") {
      p.status = status;
    } else if (hideClosed) {
      p.status = openTicketStatuses.join(",");
    }
    if (type !== "all") p.ticket_type = type;
    if (subProject) p.sub_project_id = subProject.id;
    return p;
  }, [search, status, type, subProject, hideClosed]);

  // Groups are made of every ticket the filters select: one page of them would
  // show part of each group. Without groups the table reads a page at a time.
  const grouped = grouping !== "none";
  const paged = useTicketsPaginated(
    slug!,
    { page: String(page), per_page: String(PER_PAGE), ...filters },
    !grouped && !subProjectUnknown,
  );
  const all = useAllTickets(slug!, filters, grouped && !subProjectUnknown);
  const table = grouped ? all : paged;
  const ticketsError = subProjectUnknown ? subProjectsError : table.error;
  const groups = useMemo(() => {
    if (!all.data) return [];
    return grouping === "tag" ? groupByTag(all.data) : groupByPriority(all.data);
  }, [all.data, grouping]);

  // Tickets leave a list, and a link can be old: a page after the last is the last.
  const pages = grouped || paged.isPlaceholderData ? undefined : paged.data?.pagination.pages;
  const lastPage = pages !== undefined && page > Math.max(1, pages) ? Math.max(1, pages) : undefined;
  useEffect(() => {
    if (lastPage) setAddress((now) => changeTicketView(now, { page: lastPage }), { replace: true });
  }, [lastPage, setAddress]);

  function handleSearch(e: React.FormEvent) {
    e.preventDefault();
    const text = typed.text.trim();
    setTyped({ text, after: search });
    change({ search: text });
  }

  if (analyticsLoading) return <Loading message="Loading dashboard..." />;
  const problem = analyticsError && (
    <ErrorMessage message={analyticsError.message} onRetry={() => refetchAnalytics()} />
  );
  // Figures that were read stay, with the form somebody may be filling in.
  if (problem && !summary) return problem;
  if (!summary) return null;

  const { overview } = summary;
  const tickets = (grouped ? all.data : paged.data?.items) ?? [];
  const pagination = grouped ? undefined : paged.data?.pagination;
  const total = grouped ? all.data?.length : pagination?.total;
  const totalPages = pagination?.pages ?? 1;

  return (
    <div className="space-y-6">
      {problem}
      <BenchmarkLine slug={slug!} />
      {/* Summary cards */}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
        {/* Specs card — selects the specs list panel */}
        <Card className={`relative ${activePanel === "specs" ? "glow-active" : ""}`}>
          <CardContent className="pt-6">
            <div className="flex items-start justify-between">
              <div>
                <PanelButton active={activePanel === "specs"} onClick={() => setActivePanel("specs")}>Specs</PanelButton>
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
        <Card className={`relative ${activePanel === "tickets" ? "glow-active" : ""}`}>
          <CardContent className="pt-6">
            <div className="flex items-start justify-between">
              <div className="min-w-0">
                <PanelButton active={activePanel === "tickets"} onClick={() => setActivePanel("tickets")}>Tickets</PanelButton>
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

      {/* Tickets table. Hidden and not removed, so that a new ticket half typed stays. */}
      <Card hidden={activePanel !== "tickets"}>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <CardTitle className="text-base">
              Tickets {total !== undefined ? `(${total})` : ""}
            </CardTitle>
            {may.work && (
              <NewTicketDialog
                slug={slug!}
                onCreated={(ticket) => navigate(`/projects/${slug}/tickets/${ticket.display_id ?? ticket.id}`)}
              />
            )}
          </div>

          {/* Search and filters */}
          <div className="flex flex-wrap items-end gap-3 pt-2">
            <form onSubmit={handleSearch} className="flex w-full items-center gap-2 sm:w-auto">
              <div className="relative min-w-0 flex-1 sm:w-64 sm:flex-none">
                <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
                <Input
                  value={typed.text}
                  onChange={(e) => setTyped({ text: e.target.value, after: search })}
                  aria-label="Search tickets"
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
                  onClick={() => change({ search: "" })}
                >
                  Clear
                </Button>
              )}
            </form>

            <div className="flex flex-wrap items-center gap-2">
              <Select value={status} onValueChange={(v) => change({ status: v as TicketView["status"] })}>
                <SelectTrigger className="w-40" aria-label="Status">
                  <SelectValue placeholder="Status" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All statuses</SelectItem>
                  {allTicketStatuses.map((s) => (
                    <SelectItem key={s} value={s}>{s.replace(/_/g, " ")}</SelectItem>
                  ))}
                </SelectContent>
              </Select>

              <Select value={type} onValueChange={(v) => change({ type: v as TicketView["type"] })}>
                <SelectTrigger className="w-40" aria-label="Type">
                  <SelectValue placeholder="Type" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All types</SelectItem>
                  {allTicketTypes.map((t) => (
                    <SelectItem key={t} value={t}>{t}</SelectItem>
                  ))}
                </SelectContent>
              </Select>

              {subProjectList && subProjectList.length > 0 && (
                <Select value={subProject?.slug ?? "all"} onValueChange={(v) => change({ subProject: v })}>
                  <SelectTrigger className="w-44" aria-label="Sub-project">
                    <SelectValue placeholder="Sub-project" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">All sub-projects</SelectItem>
                    {subProjectList.map((sp) => (
                      <SelectItem key={sp.id} value={sp.slug}>{sp.name}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}

              <Select value={grouping} onValueChange={(v) => change({ group: v as TicketView["group"] })}>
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
                  checked={hideClosed}
                  disabled={status !== "all"}
                  onCheckedChange={(v) => change({ hideClosed: v })}
                />
                <label
                  htmlFor="hide-done"
                  className={`text-sm ${status !== "all" ? "text-muted-foreground/50" : "text-muted-foreground"}`}
                >
                  Hide closed
                </label>
              </div>
            </div>
          </div>
        </CardHeader>
        <CardContent>
          {ticketsError ? (
            <ErrorMessage
              message={ticketsError.message}
              onRetry={() => (subProjectUnknown ? refetchSubProjects() : table.refetch())}
            />
          ) : !table.data || lastPage ? (
            <Loading message="Loading tickets..." />
          ) : tickets.length === 0 ? (
            <p className="py-8 text-center text-sm text-muted-foreground">
              {search || status !== "all" || type !== "all" || subProject || hideClosed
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
                // The page before stays until the next one is here.
                <div aria-busy={paged.isPlaceholderData} className="transition-opacity aria-busy:opacity-60">
                  <TicketTable tickets={tickets} slug={slug!} subProjects={subProjectList} />
                </div>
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
                      aria-label="First page"
                      onClick={() => change({ page: 1 })}
                      disabled={page <= 1}
                    >
                      <ChevronsLeft className="h-4 w-4" />
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      aria-label="Previous page"
                      onClick={() => change({ page: page - 1 })}
                      disabled={page <= 1}
                    >
                      <ChevronLeft className="h-4 w-4" />
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      aria-label="Next page"
                      onClick={() => change({ page: page + 1 })}
                      disabled={page >= totalPages}
                    >
                      <ChevronRight className="h-4 w-4" />
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      aria-label="Last page"
                      onClick={() => change({ page: totalPages })}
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
            {specsError && !specList ? (
              <ErrorMessage message={specsError.message} onRetry={() => refetchSpecs()} />
            ) : !specList ? (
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
                    <TableRow key={spec.id} className="hover:bg-accent">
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

// Names a card that chooses the list below. The whole card is its target.
function PanelButton({ active, onClick, children }: { active: boolean; onClick: () => void; children: string }) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className="block cursor-pointer text-sm text-muted-foreground outline-none after:absolute after:inset-0 after:rounded-xl focus-visible:after:ring-[3px] focus-visible:after:ring-ring/50"
    >
      {children}
    </button>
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
