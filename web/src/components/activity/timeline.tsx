import { useState } from "react";
import { Link } from "react-router-dom";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { TicketStatusBadge } from "@/components/shared/status-badge";
import { pill } from "@/lib/tones";
import {
  AlertTriangle,
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  CircleDot,
  Flag,
  MessageSquare,
  Play,
  Route,
  Square,
} from "lucide-react";
import { formatDistanceToNow } from "date-fns";
import type {
  ActivityAttention,
  ActivityItem,
  ActivityOverdueRun,
  ActivityStaleLane,
} from "@/lib/types";

// The cross-project feed: what happened, newest first, and what stands out
// now. The server merges log entries, milestone events, run starts and ends
// and lane entries into `timeline`, and folds a burst about one ticket into
// one row whose `earlier` holds the rest; this file only draws it.

export function ticketPath(projectSlug: string, ticket: string) {
  return `/projects/${projectSlug}/tickets/${ticket}`;
}

export function lanePath(projectSlug: string, laneDisplayId: string) {
  return `/projects/${projectSlug}/lanes/${laneDisplayId}`;
}

// A length of time in the largest unit that fits: 45 s, 12 min, 3 h, 2 d.
export function formatSpan(seconds: number) {
  if (seconds < 60) return `${Math.max(0, Math.floor(seconds))} s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min`;
  if (seconds < 48 * 3600) return `${Math.floor(seconds / 3600)} h`;
  return `${Math.floor(seconds / 86400)} d`;
}

const KIND_LABEL: Record<ActivityItem["kind"], string> = {
  log: "Log",
  milestone: "Milestone",
  run_started: "Run",
  run_ended: "Run",
  lane: "Lane",
};

function itemIcon(item: ActivityItem) {
  const tone = item.attention ? "text-status-warning" : "text-muted-foreground";
  switch (item.kind) {
    case "run_started":
      return <Play className={`h-4 w-4 ${item.attention ? tone : "text-status-info"}`} />;
    case "run_ended":
      return item.event === "succeeded" ? (
        <CheckCircle2 className="h-4 w-4 text-status-success" />
      ) : (
        <Square className="h-4 w-4 text-status-error" />
      );
    case "milestone":
      return <Flag className={`h-4 w-4 ${tone}`} />;
    case "lane":
      return <Route className={`h-4 w-4 ${tone}`} />;
    default:
      switch (item.event) {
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
}

// What the row is about, as a link: its ticket, or its lane when it has no
// ticket.
function ItemTarget({ item }: { item: ActivityItem }) {
  const linkClass = "font-mono text-xs text-muted-foreground hover:text-foreground hover:underline";
  if (item.ticket_id) {
    const ref = item.ticket_display_id || item.ticket_id;
    return (
      <>
        <Link to={ticketPath(item.project_slug, ref)} className={linkClass}>
          {item.ticket_display_id || item.ticket_id.slice(0, 8)}
        </Link>
        <span className="truncate text-sm font-medium">{item.ticket_title}</span>
      </>
    );
  }
  if (item.lane_display_id) {
    return (
      <>
        <Link to={lanePath(item.project_slug, item.lane_display_id)} className={linkClass}>
          {item.lane_display_id}
        </Link>
        <span className="truncate text-sm font-medium">{item.lane_name}</span>
      </>
    );
  }
  return <span className="text-sm font-medium text-muted-foreground">No ticket or lane</span>;
}

function when(at: string) {
  return formatDistanceToNow(new Date(at), { addSuffix: true });
}

export function TimelineRow({ item }: { item: ActivityItem }) {
  const [open, setOpen] = useState(false);
  const earlier = item.earlier ?? [];
  // A row stands out when anything in its burst needs a look.
  const marked = item.attention || earlier.some((e) => e.attention);
  return (
    <div
      className={`flex gap-3 px-4 py-3 ${marked ? "border-l-2 border-status-warning" : ""}`}
      data-kind={item.kind}
    >
      <div className="mt-0.5 shrink-0">{itemIcon(item)}</div>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <Badge variant="outline" className="text-xs">
            {item.project_name}
          </Badge>
          <ItemTarget item={item} />
        </div>
        <p className="mt-1 whitespace-pre-wrap break-words text-sm">{item.summary}</p>
        {item.detail && (
          <p className="mt-1 whitespace-pre-wrap break-words text-sm text-muted-foreground">
            {item.detail}
          </p>
        )}
        <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span>
            {KIND_LABEL[item.kind]}
            {item.kind === "log" ? `: ${item.event.replace(/_/g, " ")}` : ""}
          </span>
          {item.run && (
            <span className="flex items-center gap-1">
              <Bot className="h-3 w-3" />
              {item.run.role}
              {item.run.model ? ` · ${item.run.model}` : ""}
            </span>
          )}
          {item.run?.overdue && (
            <span className={`rounded-full border px-1.5 ${pill.attention}`}>Overdue</span>
          )}
          {item.attention && !item.run?.overdue && (
            <span className={`rounded-full border px-1.5 ${pill.attention}`}>Needs a look</span>
          )}
          {item.actor && <span>{item.actor}</span>}
          {item.ticket_id && item.lane_display_id && (
            <Link
              to={lanePath(item.project_slug, item.lane_display_id)}
              className="font-mono hover:text-foreground hover:underline"
            >
              {item.wave_display_id || item.lane_display_id}
            </Link>
          )}
          <span>{when(item.at)}</span>
        </div>
        {earlier.length > 0 && (
          <div className="mt-1">
            <button
              type="button"
              onClick={() => setOpen((v) => !v)}
              aria-expanded={open}
              className="flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
            >
              {open ? <ChevronDown className="h-3 w-3" /> : <ChevronRight className="h-3 w-3" />}
              {earlier.length} earlier in this burst
            </button>
            {open && (
              <ul className="mt-1 space-y-1 border-l pl-3">
                {earlier.map((e) => (
                  <li key={e.id} className="text-xs text-muted-foreground">
                    <span className={e.attention ? "text-status-warning" : ""}>{e.summary}</span>
                    {e.run ? ` (${e.run.role}${e.run.model ? `, ${e.run.model}` : ""})` : ""}
                    {" · "}
                    {when(e.at)}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>
      {item.ticket_status && (
        <div className="shrink-0">
          <TicketStatusBadge status={item.ticket_status} />
        </div>
      )}
    </div>
  );
}

function StaleLaneRow({ lane }: { lane: ActivityStaleLane }) {
  return (
    <Link
      to={lanePath(lane.project_slug, lane.display_id)}
      className="block px-4 py-3 hover:bg-accent"
    >
      <p className="flex items-center gap-2 text-sm font-medium">
        <span className={`rounded-full border px-1.5 text-xs ${pill.attention}`}>Stale lane</span>
        <span className="font-mono text-xs text-muted-foreground">{lane.display_id}</span>
        <span className="truncate">{lane.name}</span>
      </p>
      <p className="mt-0.5 text-xs text-muted-foreground">
        {lane.project_name} ·{" "}
        {lane.heartbeat_age_seconds === undefined
          ? "never written to"
          : `no write for ${formatSpan(lane.heartbeat_age_seconds)}`}{" "}
        (stale after {formatSpan(lane.stale_after_seconds)}) ·{" "}
        {lane.coordinator ? `coordinator ${lane.coordinator}` : "no coordinator named"}
      </p>
    </Link>
  );
}

function OverdueRunRow({ run }: { run: ActivityOverdueRun }) {
  const to = run.ticket_display_id
    ? ticketPath(run.project_slug, run.ticket_display_id)
    : run.lane_display_id
      ? lanePath(run.project_slug, run.lane_display_id)
      : `/projects/${run.project_slug}`;
  return (
    <Link to={to} className="block px-4 py-3 hover:bg-accent">
      <p className="flex items-center gap-2 text-sm font-medium">
        <span className={`rounded-full border px-1.5 text-xs ${pill.attention}`}>Overdue run</span>
        <span className="font-mono text-xs text-muted-foreground">
          {run.ticket_display_id || run.lane_display_id || run.id.slice(0, 8)}
        </span>
        <span className="truncate">{run.ticket_title || run.label || run.role}</span>
      </p>
      <p className="mt-0.5 text-xs text-muted-foreground">
        {run.project_name} · {run.role}
        {run.model ? ` · ${run.model}` : ""} · running {formatSpan(run.running_seconds)}, overdue by{" "}
        {formatSpan(run.overdue_by_seconds)}
        {run.ticket_display_id && run.lane_display_id ? ` · ${run.lane_display_id}` : ""}
      </p>
    </Link>
  );
}

// The stale lanes and overdue runs as they stand now. Nothing is drawn when
// there are none.
export function AttentionCard({ attention }: { attention?: ActivityAttention }) {
  const lanes = attention?.stale_lanes ?? [];
  const runs = attention?.overdue_runs ?? [];
  if (lanes.length === 0 && runs.length === 0) return null;
  return (
    <Card className="mb-6 border-status-warning/60">
      <CardHeader className="pb-3">
        <CardTitle className="flex items-center gap-2 text-base">
          <AlertTriangle className="h-4 w-4 text-status-warning" />
          Needs attention
          <span className="text-xs font-normal text-muted-foreground">
            {lanes.length} stale {lanes.length === 1 ? "lane" : "lanes"}, {runs.length} overdue{" "}
            {runs.length === 1 ? "run" : "runs"}
          </span>
        </CardTitle>
      </CardHeader>
      <CardContent className="p-0">
        <div className="divide-y">
          {lanes.map((l) => (
            <StaleLaneRow key={`${l.project_slug}-${l.display_id}`} lane={l} />
          ))}
          {runs.map((r) => (
            <OverdueRunRow key={r.id} run={r} />
          ))}
        </div>
      </CardContent>
    </Card>
  );
}
