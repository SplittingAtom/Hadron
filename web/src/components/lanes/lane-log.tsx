import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { LaneLogKindBadge } from "@/components/lanes/badges";
import { LaneNext } from "@/components/lanes/lane-facts";
import { useLaneLog } from "@/hooks/use-lanes";
import { ago, exact, logActor } from "@/lib/lanes";
import type { LaneDetail } from "@/lib/types";

// How many log entries one page holds.
export const LOG_PAGE_SIZE = 50;

// The lane log, newest first, a page at a time, under the lane's current
// next. Each entry says what kind it is in words: a note, a plan change, a
// new next, a status change, a decision or an agent started over the cap.
export function LaneLog({ slug, lane }: { slug: string; lane: LaneDetail }) {
  const [page, setPage] = useState(1);
  const log = useLaneLog(slug, lane.display_id, page, LOG_PAGE_SIZE);
  const entries = log.data?.items ?? [];
  const total = log.data?.pagination.total ?? 0;
  const pages = Math.max(1, log.data?.pagination.pages ?? 1);
  const waveNames = new Map((lane.waves ?? []).map((w) => [w.id, w.display_id]));

  return (
    <div className="space-y-4">
      <Card role="region" aria-label="Next" className="glow-active py-4">
        <CardContent>
          <LaneNext lane={lane} />
        </CardContent>
      </Card>

      <Card role="region" aria-labelledby="lane-log-title" className="gap-4 py-5">
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
          <h3 id="lane-log-title" className="text-base font-semibold">
            Log <span className="tabular-nums text-muted-foreground">({total})</span>
          </h3>
          {pages > 1 && (
            <nav aria-label="Log pages" className="flex items-center gap-2 text-sm tabular-nums">
              <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => setPage(page - 1)}>
                Newer
              </Button>
              <span aria-live="polite">
                Page {page} of {pages}
              </span>
              <Button variant="outline" size="sm" disabled={page >= pages} onClick={() => setPage(page + 1)}>
                Older
              </Button>
            </nav>
          )}
        </CardHeader>
        <CardContent>
          {log.error ? (
            <p role="alert" className="text-sm text-status-error">
              The log could not be read: {log.error.message}
            </p>
          ) : log.isLoading ? (
            <p className="text-sm text-muted-foreground">Loading the log...</p>
          ) : entries.length === 0 ? (
            <p className="text-sm text-muted-foreground">Nothing has been logged in this lane yet.</p>
          ) : (
            <ol aria-label="Lane log, newest first" className="divide-y">
              {entries.map((e) => {
                const actor = logActor(e.metadata);
                const wave = e.wave_id ? waveNames.get(e.wave_id) : undefined;
                return (
                  <li key={e.id} className="flex flex-wrap items-start gap-x-3 gap-y-1 py-2.5 text-sm">
                    <time
                      dateTime={e.at}
                      title={exact(e.at)}
                      className="w-24 shrink-0 text-xs tabular-nums text-muted-foreground"
                    >
                      {ago(e.at)}
                    </time>
                    <span className="w-28 shrink-0">
                      <LaneLogKindBadge kind={e.kind} />
                    </span>
                    <div className="min-w-0 flex-1 basis-64 space-y-0.5">
                      <p className="whitespace-pre-wrap break-words">{e.message}</p>
                      {e.reason && (
                        <p className="whitespace-pre-wrap break-words text-xs text-muted-foreground">
                          Reason: {e.reason}
                        </p>
                      )}
                      {(wave || actor) && (
                        <p className="text-xs text-muted-foreground">
                          {wave && <span className="font-mono">{wave}</span>}
                          {wave && actor && " · "}
                          {actor && <>by {actor}</>}
                        </p>
                      )}
                    </div>
                  </li>
                );
              })}
            </ol>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
