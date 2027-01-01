import { useState } from "react";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ScrollArea } from "@/components/ui/scroll-area";
import { LogKindBadge } from "@/components/shared/log-kind-badge";
import { LogPages } from "@/components/shared/log-pages";
import { TextWithReferences } from "@/components/shared/ticket-references";
import { useTicketLog } from "@/hooks/use-tickets";

// How many log entries one page holds.
const PAGE_SIZE = 50;

const moment = (at: string) => new Date(at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" });

// A ticket's log, newest first, a page at a time.
export function TicketLog({ slug, ticketId, live }: { slug: string; ticketId: string; live: boolean }) {
  const [page, setPage] = useState(1);
  const log = useTicketLog(slug, ticketId, page, PAGE_SIZE, live);
  const total = log.data?.pagination.total;

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
        <CardTitle className="text-base">Execution Log{total !== undefined && ` (${total})`}</CardTitle>
        <LogPages page={page} pages={log.data?.pagination.pages ?? 1} onPage={setPage} />
      </CardHeader>
      <CardContent>
        {log.error ? (
          <p role="alert" className="text-sm text-status-error">
            The log could not be read: {log.error.message}
          </p>
        ) : !log.data ? (
          <p className="text-sm text-muted-foreground">Loading the log...</p>
        ) : log.data.items.length === 0 ? (
          <p className="text-sm text-muted-foreground">No log entries yet.</p>
        ) : (
          <ScrollArea key={page} label="Execution log" className="h-64">
            <div className="space-y-2">
              {log.data.items.map((entry) => (
                <div key={entry.id} className="flex flex-wrap gap-x-3 gap-y-1 text-sm">
                  <time dateTime={entry.timestamp} className="shrink-0 font-mono text-xs text-muted-foreground">
                    {moment(entry.timestamp)}
                  </time>
                  <Badge variant="secondary" className="shrink-0 text-xs">
                    {entry.event_type}
                  </Badge>
                  <LogKindBadge kind={entry.kind} />
                  <span className="min-w-0 flex-1 basis-60">
                    <TextWithReferences slug={slug} text={entry.message} references={entry.references} />
                    {typeof entry.metadata?.agent === "string" && (
                      <span className="text-xs text-muted-foreground"> by {entry.metadata.agent}</span>
                    )}
                  </span>
                </div>
              ))}
            </div>
          </ScrollArea>
        )}
      </CardContent>
    </Card>
  );
}
