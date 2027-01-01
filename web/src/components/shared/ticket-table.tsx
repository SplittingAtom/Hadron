import { memo, useState } from "react";
import { Link } from "react-router-dom";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { PriorityIndicator } from "@/components/shared/priority-indicator";
import { TicketStatusBadge } from "@/components/shared/status-badge";
import { TypeBadge } from "@/components/shared/type-badge";
import type { TicketGroup } from "@/lib/tags";
import type { SubProject, Ticket } from "@/lib/types";

const COLUMNS = 6;

interface Shared {
  slug: string;
  subProjects?: SubProject[];
}

function Header() {
  return (
    <TableHeader>
      <TableRow>
        <TableHead className="w-24">ID</TableHead>
        <TableHead className="w-32">Sub-Project</TableHead>
        <TableHead className="w-28">Type</TableHead>
        <TableHead>Title</TableHead>
        <TableHead className="w-32">Priority</TableHead>
        <TableHead className="w-36">Status</TableHead>
      </TableRow>
    </TableHeader>
  );
}

function Row({ slug, subProjects, ticket }: Shared & { ticket: Ticket }) {
  const to = `/projects/${slug}/tickets/${ticket.display_id ?? ticket.id}`;
  const subProject = subProjects?.find((s) => s.id === ticket.sub_project_id);
  return (
    <TableRow className="cursor-pointer hover:bg-accent">
      <TableCell>
        <Link to={to} className="tap font-mono text-xs text-primary hover:underline">
          {ticket.display_id ?? ticket.id.slice(0, 8)}
        </Link>
      </TableCell>
      <TableCell>
        {subProject ? (
          <Badge variant="outline" title={subProject.name} className="inline-block max-w-40 truncate text-xs">
            {subProject.name}
          </Badge>
        ) : (
          <span className="text-xs text-muted-foreground">-</span>
        )}
      </TableCell>
      <TableCell>
        <TypeBadge type={ticket.ticket_type} />
      </TableCell>
      <TableCell className="min-w-64 whitespace-normal [overflow-wrap:anywhere]">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <Link to={to} className="tap min-w-0 text-sm hover:underline">
            {ticket.title}
          </Link>
          {[...new Set(ticket.labels ?? [])].map((tag) => (
            <Badge key={tag} variant="secondary" className="max-w-full">
              <span className="truncate">{tag}</span>
            </Badge>
          ))}
        </div>
      </TableCell>
      <TableCell>
        <PriorityIndicator priority={ticket.priority} />
      </TableCell>
      <TableCell>
        <TicketStatusBadge status={ticket.status} />
      </TableCell>
    </TableRow>
  );
}

export function TicketTable({ tickets, ...shared }: Shared & { tickets: Ticket[] }) {
  return (
    <Table>
      <Header />
      <TableBody>
        {tickets.map((ticket) => (
          <Row key={ticket.id} ticket={ticket} {...shared} />
        ))}
      </TableBody>
    </Table>
  );
}

// The same table in groups, each under a heading that counts its tickets and
// folds them away. It can hold every ticket of a project, so typing in the
// search beside it does not render it again.
export const GroupedTicketTable = memo(function GroupedTicketTable({ groups, ...shared }: Shared & { groups: TicketGroup[] }) {
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());

  function toggle(key: string) {
    const next = new Set(closed);
    if (!next.delete(key)) next.add(key);
    setClosed(next);
  }

  return (
    <Table>
      <Header />
      {groups.map((group) => {
        const open = !closed.has(group.key);
        const Chevron = open ? ChevronDown : ChevronRight;
        return (
          <TableBody key={group.key}>
            <TableRow className="bg-muted/50">
              <TableHead scope="rowgroup" colSpan={COLUMNS}>
                <button
                  type="button"
                  aria-expanded={open}
                  onClick={() => toggle(group.key)}
                  className="flex w-full items-center gap-2 py-1 text-left"
                >
                  <Chevron className="h-4 w-4 shrink-0" />
                  <span className={group.priority ? "capitalize" : undefined}>{group.title}</span>
                  <span className="font-normal text-muted-foreground">({group.tickets.length})</span>
                </button>
              </TableHead>
            </TableRow>
            {open &&
              group.tickets.map((ticket) => <Row key={ticket.id} ticket={ticket} {...shared} />)}
          </TableBody>
        );
      })}
    </Table>
  );
});
