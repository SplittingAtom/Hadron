import { UserRoundX } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { useUnsignedCallers } from "@/hooks/use-unsigned-callers";
import { formatDate } from "@/lib/api-keys";
import type { UnsignedCaller } from "@/lib/types";

// Who still calls Hadron with neither a session nor a key, and would be refused
// where sign-in is required. For Hadron Admins.

/** The clients the server does not call by a name they sent. */
const CLIENT: Record<string, string> = {
  browser: "Web browser",
  unnamed: "No name given",
  other: "Other programs",
};

const times = (n: number) => `${n.toLocaleString()} ${n === 1 ? "request" : "requests"}`;

/** The rows of each client together, the client seen last first, as the server sorts them. */
function byClient(callers: UnsignedCaller[]): [client: string, rows: UnsignedCaller[]][] {
  const groups = new Map<string, UnsignedCaller[]>();
  for (const c of callers) groups.set(c.client, [...(groups.get(c.client) ?? []), c]);
  return [...groups];
}

function UnsignedCallers() {
  const { data: report, error } = useUnsignedCallers();

  if (error) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {error.message}
      </p>
    );
  }
  if (!report) return <p className="text-xs text-muted-foreground">Loading requests…</p>;
  return (
    // min-w-0: a dialog is a grid, and a long route would widen it.
    <div className="min-w-0 space-y-4">
      <p className="text-sm">
        {report.sign_in === "required"
          ? "Sign-in is required on this server. Such requests are refused and no longer counted; these came before."
          : "Sign-in is optional on this server. These requests are served now, and would be refused if it were required."}
      </p>
      {report.callers.length === 0 && (
        <p className="text-sm text-muted-foreground">None in the last {report.days} days.</p>
      )}
      <ul className="space-y-2">
        {byClient(report.callers).map(([client, rows]) => (
          <li key={client} className="rounded-md border p-3">
            <div className="flex items-baseline justify-between gap-3">
              <h3 className="min-w-0 break-words text-sm font-medium">
                {Object.hasOwn(CLIENT, client) ? CLIENT[client] : client}
              </h3>
              <span className="shrink-0 text-xs text-muted-foreground">
                {times(rows.reduce((sum, r) => sum + r.requests, 0))}
              </span>
            </div>
            <ul className="mt-2 space-y-2 text-xs">
              {rows.map((r) => (
                <li key={`${r.method} ${r.route}`}>
                  <p className="break-all font-mono">
                    {r.method} {r.route.replace(/^\/api\/v1/, "")}
                  </p>
                  <p className="text-muted-foreground">
                    {times(r.requests)} · first {formatDate(r.first_seen)} · last {formatDate(r.last_seen)}
                  </p>
                </li>
              ))}
            </ul>
          </li>
        ))}
      </ul>
      {report.total > report.callers.length && (
        <p className="text-xs text-muted-foreground">
          The latest {report.callers.length} of {report.total} are shown.
        </p>
      )}
      <p className="text-xs text-muted-foreground">
        Programs name themselves, so take a name as a hint. Give one you recognise an API key. A web browser is
        somebody using Hadron without signing in, or this page before they did. A program that has not called for{" "}
        {report.days} days leaves the list.
      </p>
    </div>
  );
}

export function UnsignedCallersDialog() {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" title="Requests with neither a signed-in person nor an API key">
          <UserRoundX className="mr-2 h-4 w-4" />
          Unsigned Callers
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Unsigned Callers</DialogTitle>
          <DialogDescription>
            Requests that came with neither a signed-in person nor an API key, by the program that sent them. No
            person, address, project or key is recorded.
          </DialogDescription>
        </DialogHeader>
        <UnsignedCallers />
      </DialogContent>
    </Dialog>
  );
}
