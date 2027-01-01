import { useState } from "react";
import { Link } from "react-router-dom";
import { X } from "lucide-react";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { TicketStatusBadge } from "@/components/shared/status-badge";
import { useMay } from "@/hooks/use-role";
import { useChangeDependency } from "@/hooks/use-tickets";
import type { Ticket, TicketDependency } from "@/lib/types";

type Direction = TicketDependency["direction"];

const directionLabels: Record<Direction, string> = {
  blocked_by: "Blocked by",
  blocks: "Blocks",
};

// TicketDependencies lists what a ticket waits on and what waits on it, and
// lets a dependency be added or removed. The server decides what is allowed
// (no self-dependency, no cycle, same project); its refusal is shown as is.
export function TicketDependencies({
  slug,
  ticket,
  readOnly: deleted,
}: {
  slug: string;
  ticket: Ticket;
  readOnly?: boolean;
}) {
  const may = useMay(slug);
  const readOnly = deleted || !may.work;
  const mutation = useChangeDependency();
  const [direction, setDirection] = useState<Direction>("blocked_by");
  const [other, setOther] = useState("");

  const dependencies = ticket.dependencies ?? [];
  const ticketId = ticket.display_id ?? ticket.id;
  const ref = other.trim();

  // A deleted ticket with no dependencies has nothing to show or to change.
  if (readOnly && dependencies.length === 0) return null;

  function add() {
    mutation.mutate(
      { slug, ticketId, direction, other: ref, add: true },
      { onSuccess: () => setOther("") },
    );
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Dependencies</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {dependencies.length === 0 && (
          <p className="text-sm text-muted-foreground">
            This ticket waits on nothing, and nothing waits on it.
          </p>
        )}
        {dependencies.map((dep) => {
          const name = dep.display_id ?? dep.ticket_id.slice(0, 8);
          return (
            <div
              key={`${dep.direction}-${dep.ticket_id}`}
              className="flex items-center gap-2 text-sm"
            >
              <span className="w-28 shrink-0 text-muted-foreground">
                {directionLabels[dep.direction]}
              </span>
              <Link
                to={`/projects/${slug}/tickets/${dep.display_id ?? dep.ticket_id}`}
                className="tap shrink-0 font-mono text-xs text-primary hover:underline"
              >
                {name}
              </Link>
              <span className="min-w-0 truncate">{dep.title}</span>
              {dep.deleted ? (
                <span className="text-xs text-muted-foreground">deleted</span>
              ) : (
                <TicketStatusBadge status={dep.status} />
              )}
              {!dep.blocking && (
                <span className="text-xs text-muted-foreground">no longer blocking</span>
              )}
              {!readOnly && (
                <Button
                  size="sm"
                  variant="ghost"
                  className="ml-auto"
                  aria-label={`Remove ${directionLabels[dep.direction].toLowerCase()} ${name}`}
                  disabled={mutation.isPending}
                  onClick={() =>
                    mutation.mutate({
                      slug,
                      ticketId,
                      direction: dep.direction,
                      other: dep.ticket_id,
                      add: false,
                    })
                  }
                >
                  <X className="h-4 w-4" />
                </Button>
              )}
            </div>
          );
        })}

        {!readOnly && (
          <form
            className="flex flex-wrap items-center gap-2 pt-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (ref) add();
            }}
          >
            <select
              aria-label="Dependency direction"
              value={direction}
              onChange={(e) => setDirection(e.target.value as Direction)}
              className="h-9 rounded-md border border-input bg-background px-2 text-sm text-foreground"
            >
              <option value="blocked_by">This ticket is blocked by</option>
              <option value="blocks">This ticket blocks</option>
            </select>
            <Input
              aria-label="Other ticket"
              value={other}
              onChange={(e) => setOther(e.target.value)}
              placeholder={ticket.display_id ? "Ticket id, such as " + ticket.display_id.replace(/\d+$/, "12") : "Ticket id"}
              className="w-56"
            />
            <Button type="submit" size="sm" variant="outline" disabled={!ref || mutation.isPending}>
              Add dependency
            </Button>
          </form>
        )}
        {mutation.error && (
          <p role="alert" className="text-sm text-status-error">
            {mutation.error.message}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
