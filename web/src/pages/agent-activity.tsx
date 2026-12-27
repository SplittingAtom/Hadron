import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { useGlobalActivity } from "@/hooks/use-global-activity";
import { useProjects } from "@/hooks/use-projects";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { TicketStatusBadge } from "@/components/shared/status-badge";
import { CostDisplay } from "@/components/shared/cost-display";
import { ThemeToggle } from "@/components/shared/theme-toggle";
import { WhatsNewButton } from "@/components/shared/whats-new";
import { Loading } from "@/components/shared/loading";
import { ErrorMessage } from "@/components/shared/error-message";
import {
  Atom,
  Radio,
  Bot,
  Play,
  CheckCircle2,
  MessageSquare,
  AlertTriangle,
  CircleDot,
  RefreshCw,
  Ticket as TicketIcon,
  FolderOpen,
} from "lucide-react";
import { formatDistanceToNow } from "date-fns";
import type { ActivityEvent, ActivityTicket, ActiveAgent } from "@/lib/types";

const REFRESH_OPTIONS = [
  { value: "5000", label: "Every 5s" },
  { value: "15000", label: "Every 15s" },
  { value: "60000", label: "Every 60s" },
  { value: "off", label: "Paused" },
];

export function AgentActivityPage() {
  const [refresh, setRefresh] = useState("5000");
  const interval = refresh === "off" ? false : Number(refresh);

  // Project filter — a set of project slugs the user has toggled OFF. Empty
  // means "show all", so a newly added project shows up automatically. Options
  // come from the full project list, so even a currently-quiet project can be
  // selected, and the feed is filtered server-side per selection.
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const { data: projectList } = useProjects();

  const projectOptions = useMemo(
    () =>
      (projectList ?? [])
        .map((p) => ({ slug: p.slug, name: p.name }))
        .sort((a, b) => a.name.localeCompare(b.name)),
    [projectList],
  );

  const includedSlugs = useMemo(
    () => projectOptions.filter((p) => !hidden.has(p.slug)).map((p) => p.slug),
    [projectOptions, hidden],
  );
  const filterActive = hidden.size > 0;
  // Send the included slugs only when a filter is active; undefined = all.
  const projectsParam = filterActive ? includedSlugs : undefined;

  const { data, isLoading, isFetching, error, refetch, dataUpdatedAt } =
    useGlobalActivity(interval, projectsParam);

  function toggleProject(slug: string) {
    setHidden((prev) => {
      const next = new Set(prev);
      if (next.has(slug)) next.delete(slug);
      else next.add(slug);
      return next;
    });
  }

  const events = data?.events ?? [];
  const recentTickets = data?.tickets ?? [];
  const agents = data?.agents ?? [];

  const uniqueAgents = new Set(agents.map((a) => a.name)).size;
  const ticketsInFlight = agents.reduce((sum, a) => sum + a.active_tickets, 0);
  const activeProjects = new Set(recentTickets.map((t) => t.project_slug)).size;

  return (
    <div className="mx-auto max-w-7xl px-6 py-8">
      {/* Header */}
      <div className="mb-6 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <Link to="/projects" className="flex items-center gap-2 font-display text-lg font-bold">
            <Atom className="h-6 w-6 text-primary" />
            Hadron
          </Link>
          <span className="text-muted-foreground">/</span>
          <div className="flex items-center gap-2">
            <Radio className="h-5 w-5" />
            <h1 className="text-xl font-bold">Agent Activity</h1>
            {interval !== false && (
              <span className="flex items-center gap-1.5 rounded-full bg-status-success/10 px-2.5 py-0.5 text-xs font-medium text-status-success">
                <span className="relative flex h-2 w-2">
                  <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-status-success opacity-75" />
                  <span className="relative inline-flex h-2 w-2 rounded-full bg-status-success" />
                </span>
                Live
              </span>
            )}
          </div>
        </div>
        <div className="flex items-center gap-2">
          {dataUpdatedAt > 0 && (
            <span className="text-xs text-muted-foreground">
              Updated {new Date(dataUpdatedAt).toLocaleTimeString()}
            </span>
          )}
          <Select value={refresh} onValueChange={setRefresh}>
            <SelectTrigger className="w-32">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {REFRESH_OPTIONS.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button
            variant="outline"
            size="sm"
            onClick={() => refetch()}
            disabled={isFetching}
          >
            <RefreshCw className={`h-4 w-4 ${isFetching ? "animate-spin" : ""}`} />
          </Button>
          <WhatsNewButton />
          <ThemeToggle />
        </div>
      </div>

      {isLoading ? (
        <Loading message="Loading agent activity..." />
      ) : error ? (
        <ErrorMessage
          message="Failed to load agent activity."
          onRetry={() => refetch()}
        />
      ) : (
        <>
          {/* Project filter */}
          {projectOptions.length > 1 && (
            <ProjectFilterBar
              projects={projectOptions}
              hidden={hidden}
              onToggle={toggleProject}
              onShowAll={() => setHidden(new Set())}
            />
          )}

          {/* Stats */}
          <div className="mb-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <StatCard
              icon={Bot}
              label="Active Agents"
              value={uniqueAgents}
            />
            <StatCard
              icon={TicketIcon}
              label="Tickets In Flight"
              value={ticketsInFlight}
            />
            <StatCard
              icon={FolderOpen}
              label="Projects With Activity"
              value={activeProjects}
            />
            <StatCard
              icon={MessageSquare}
              label="Recent Log Events"
              value={events.length}
            />
          </div>

          <div className="grid gap-6 lg:grid-cols-3">
            {/* Event feed */}
            <Card className="lg:col-span-2">
              <CardHeader className="pb-3">
                <CardTitle className="flex items-center gap-2 text-base">
                  <MessageSquare className="h-4 w-4" />
                  Agent Log Feed
                </CardTitle>
              </CardHeader>
              <CardContent className="p-0">
                {events.length === 0 ? (
                  <p className="px-6 py-12 text-center text-sm text-muted-foreground">
                    {filterActive
                      ? "No log entries for the selected projects."
                      : "No agent log entries yet. Events appear here as agents claim, work on, and complete tickets."}
                  </p>
                ) : (
                  <ScrollArea className="h-[620px]">
                    <div className="divide-y">
                      {events.map((e) => (
                        <EventRow key={e.id} event={e} />
                      ))}
                    </div>
                  </ScrollArea>
                )}
              </CardContent>
            </Card>

            {/* Sidebar */}
            <div className="space-y-6">
              <Card>
                <CardHeader className="pb-3">
                  <CardTitle className="flex items-center gap-2 text-base">
                    <Bot className="h-4 w-4" />
                    Active Agents
                  </CardTitle>
                </CardHeader>
                <CardContent className="p-0">
                  {agents.length === 0 ? (
                    <p className="px-6 pb-6 text-sm text-muted-foreground">
                      {filterActive
                        ? "No active agents for the selected projects."
                        : "No agents are working right now."}
                    </p>
                  ) : (
                    <div className="divide-y">
                      {agents.map((a) => (
                        <AgentRow key={`${a.name}-${a.project_slug}`} agent={a} />
                      ))}
                    </div>
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-3">
                  <CardTitle className="flex items-center gap-2 text-base">
                    <TicketIcon className="h-4 w-4" />
                    Recently Updated Tickets
                  </CardTitle>
                </CardHeader>
                <CardContent className="p-0">
                  {recentTickets.length === 0 ? (
                    <p className="px-6 pb-6 text-sm text-muted-foreground">
                      {filterActive
                        ? "No ticket updates for the selected projects."
                        : "No ticket updates yet."}
                    </p>
                  ) : (
                    <ScrollArea className="h-[400px]">
                      <div className="divide-y">
                        {recentTickets.map((t) => (
                          <TicketRow key={t.id} ticket={t} />
                        ))}
                      </div>
                    </ScrollArea>
                  )}
                </CardContent>
              </Card>
            </div>
          </div>
        </>
      )}
    </div>
  );
}

function ProjectFilterBar({
  projects,
  hidden,
  onToggle,
  onShowAll,
}: {
  projects: { slug: string; name: string }[];
  hidden: Set<string>;
  onToggle: (slug: string) => void;
  onShowAll: () => void;
}) {
  const shownCount = projects.length - projects.filter((p) => hidden.has(p.slug)).length;
  return (
    <div className="mb-6 flex flex-wrap items-center gap-2">
      <span className="flex items-center gap-1.5 text-sm font-medium text-muted-foreground">
        <FolderOpen className="h-4 w-4" />
        Projects
        <span className="text-xs">
          ({shownCount}/{projects.length})
        </span>
      </span>
      {projects.map((p) => {
        const active = !hidden.has(p.slug);
        return (
          <button
            key={p.slug}
            type="button"
            onClick={() => onToggle(p.slug)}
            aria-pressed={active}
            className={`rounded-full border px-2.5 py-0.5 text-xs font-medium transition-colors ${
              active
                ? "border-transparent bg-primary text-primary-foreground hover:bg-primary/90"
                : "border-border bg-transparent text-muted-foreground line-through hover:bg-accent"
            }`}
          >
            {p.name}
          </button>
        );
      })}
      {hidden.size > 0 && (
        <Button variant="ghost" size="sm" className="h-6 px-2 text-xs" onClick={onShowAll}>
          Show all
        </Button>
      )}
    </div>
  );
}

function StatCard({
  icon: Icon,
  label,
  value,
}: {
  icon: typeof Bot;
  label: string;
  value: number;
}) {
  return (
    <Card>
      <CardContent className="flex items-center gap-3 p-4">
        <div className="rounded-md bg-muted p-2">
          <Icon className="h-5 w-5 text-muted-foreground" />
        </div>
        <div>
          <p className="text-2xl font-bold leading-tight">{value}</p>
          <p className="text-xs text-muted-foreground">{label}</p>
        </div>
      </CardContent>
    </Card>
  );
}

function eventIcon(eventType: string) {
  switch (eventType) {
    case "started":
      return <Play className="h-4 w-4 text-status-info" />;
    case "completed":
      return <CheckCircle2 className="h-4 w-4 text-status-success" />;
    case "progress":
      return <MessageSquare className="h-4 w-4 text-muted-foreground" />;
    case "error":
    case "failed":
    case "blocked":
      return <AlertTriangle className="h-4 w-4 text-status-error" />;
    default:
      return <CircleDot className="h-4 w-4 text-muted-foreground" />;
  }
}

function ticketUrl(projectSlug: string, displayId: string | undefined, id: string) {
  return `/projects/${projectSlug}/tickets/${displayId ?? id}`;
}

function EventRow({ event }: { event: ActivityEvent }) {
  return (
    <div className="flex gap-3 px-4 py-3">
      <div className="mt-0.5 shrink-0">{eventIcon(event.event_type)}</div>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <Badge variant="outline" className="text-xs">
            {event.project_name}
          </Badge>
          <Link
            to={ticketUrl(event.project_slug, event.ticket_display_id, event.ticket_id)}
            className="font-mono text-xs text-muted-foreground hover:text-foreground hover:underline"
          >
            {event.ticket_display_id ?? event.ticket_id.slice(0, 8)}
          </Link>
          <span className="truncate text-sm font-medium">{event.ticket_title}</span>
        </div>
        <p className="mt-1 whitespace-pre-wrap break-words text-sm text-muted-foreground">
          {event.message}
        </p>
        <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span className="capitalize">{event.event_type.replace(/_/g, " ")}</span>
          {event.assigned_to && (
            <span className="flex items-center gap-1">
              <Bot className="h-3 w-3" />
              {event.assigned_to}
            </span>
          )}
          <span>
            {formatDistanceToNow(new Date(event.timestamp), { addSuffix: true })}
          </span>
        </div>
      </div>
      <div className="shrink-0">
        <TicketStatusBadge status={event.ticket_status} />
      </div>
    </div>
  );
}

function AgentRow({ agent }: { agent: ActiveAgent }) {
  return (
    <Link
      to={`/projects/${agent.project_slug}/board`}
      className="flex items-center justify-between px-4 py-3 hover:bg-accent"
    >
      <div className="min-w-0">
        <p className="flex items-center gap-1.5 truncate text-sm font-medium">
          <Bot className="h-3.5 w-3.5 shrink-0" />
          {agent.name}
        </p>
        <p className="text-xs text-muted-foreground">
          {agent.project_name} ·{" "}
          {formatDistanceToNow(new Date(agent.last_activity), { addSuffix: true })}
        </p>
      </div>
      <Badge variant="secondary" className="shrink-0">
        {agent.active_tickets} active
      </Badge>
    </Link>
  );
}

function TicketRow({ ticket }: { ticket: ActivityTicket }) {
  return (
    <Link
      to={ticketUrl(ticket.project_slug, ticket.display_id, ticket.id)}
      className="block px-4 py-3 hover:bg-accent"
    >
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            {ticket.display_id && (
              <span className="font-mono text-xs text-muted-foreground">
                {ticket.display_id}
              </span>
            )}
            <span className="truncate text-sm font-medium">{ticket.title}</span>
          </div>
          <p className="mt-0.5 flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
            <span>{ticket.project_name}</span>
            {ticket.assigned_to && (
              <span className="flex items-center gap-1">
                <Bot className="h-3 w-3" />
                {ticket.assigned_to}
              </span>
            )}
            <span>
              {formatDistanceToNow(new Date(ticket.updated_at), { addSuffix: true })}
            </span>
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <CostDisplay cost={ticket.cost} />
          <TicketStatusBadge status={ticket.status} />
        </div>
      </div>
    </Link>
  );
}
