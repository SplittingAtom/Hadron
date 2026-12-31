import { useEffect, useState } from "react";
import { Download, ScrollText, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useAudit } from "@/hooks/use-audit";
import { audit } from "@/lib/api";
import { AUDIT_ACTIONS, detailPairs, startOfDay } from "@/lib/audit";
import type { AuditAction, AuditEntry, AuditFilter } from "@/lib/types";

// The audit log: a project's for its Admins, and all of it for Hadron Admins.

const EMPTY = { person: "", project: "", action: "", from: "", to: "" };

// The browser draws the calendar button, dark on dark unless told.
const dateStyle = "dark:[color-scheme:dark]";

const moment = (iso: string) => new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" });

function Entry({ entry, site, onPerson }: { entry: AuditEntry; site: boolean; onPerson: (id: string, name: string) => void }) {
  const { user_id: id, actor } = entry;
  const details = detailPairs(entry.detail);
  return (
    <li className="space-y-1 p-3">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <span className="text-sm font-medium">{AUDIT_ACTIONS[entry.action] ?? entry.action}</span>
        <time dateTime={entry.at} className="text-xs text-muted-foreground">
          {moment(entry.at)}
        </time>
      </div>
      <p className="break-words text-xs">
        {id ? (
          <button type="button" className="text-left text-primary hover:underline" title="Show only this person" onClick={() => onPerson(id, actor)}>
            {actor || id}
          </button>
        ) : (
          actor || "Nobody known"
        )}
        {site && entry.project_slug && (
          <span className="text-muted-foreground">
            {" in "}
            <span className="font-mono">{entry.project_slug}</span>
          </span>
        )}
      </p>
      {details.length > 0 && (
        <dl className="text-xs text-muted-foreground">
          {details.map(([name, value]) => (
            <div key={name} className="flex gap-1">
              <dt className="shrink-0">{name}:</dt>
              <dd className="min-w-0 [overflow-wrap:anywhere]">{value}</dd>
            </div>
          ))}
        </dl>
      )}
    </li>
  );
}

function AuditLog({ slug }: { slug?: string }) {
  const site = !slug;
  const [typed, setTyped] = useState(EMPTY);
  // Somebody chosen from an entry: by id, since two people can have one name.
  const [chosen, setChosen] = useState<{ id: string; name: string } | null>(null);
  const [text, setText] = useState({ person: "", project: "" });
  const [page, setPage] = useState(1);

  // One request for what was typed, once typing pauses.
  const { person, project } = typed;
  useEffect(() => {
    const timer = setTimeout(() => setText({ person: person.trim(), project: project.trim() }), 300);
    return () => clearTimeout(timer);
  }, [person, project]);

  const filter: AuditFilter = {
    person: chosen?.id ?? (text.person || undefined),
    project: text.project || undefined,
    action: (typed.action as AuditAction) || undefined,
    after: startOfDay(typed.from),
    before: startOfDay(typed.to, 1),
  };
  const { data, error, isPlaceholderData } = useAudit(slug, filter, page);
  const filtered = Object.values(filter).some(Boolean);

  function change(what: Partial<typeof EMPTY>) {
    setTyped((now) => ({ ...now, ...what }));
    setPage(1);
  }
  function choose(who: typeof chosen) {
    setChosen(who);
    change({ person: "" });
  }

  const field = (name: "person" | "project" | "from" | "to", label: string, more: React.ComponentProps<typeof Input>) => (
    <div className="min-w-0">
      <label htmlFor={`audit-${name}`} className="mb-1 block text-xs font-medium">
        {label}
      </label>
      <Input id={`audit-${name}`} value={typed[name]} onChange={(e) => change({ [name]: e.target.value })} {...more} />
    </div>
  );

  const pagination = data?.pagination;
  return (
    // min-w-0: a dialog is a grid, and a long name would widen it.
    <div className="min-w-0 space-y-4">
      <div className="grid gap-3 sm:grid-cols-2">
        {chosen ? (
          <div className="min-w-0">
            <p className="mb-1 text-xs font-medium">Person</p>
            <Button variant="outline" className="w-full justify-between" onClick={() => choose(null)}>
              <span className="truncate">{chosen.name || chosen.id}</span>
              <X aria-hidden className="h-4 w-4" />
              <span className="sr-only">: show everybody</span>
            </Button>
          </div>
        ) : (
          field("person", "Person", { placeholder: "Part of a name", maxLength: 100, autoComplete: "off" })
        )}
        <div className="min-w-0">
          <label htmlFor="audit-action" className="mb-1 block text-xs font-medium">
            Action
          </label>
          <select
            id="audit-action"
            className="h-9 w-full rounded-md border border-input bg-background px-2 text-sm"
            value={typed.action}
            onChange={(e) => change({ action: e.target.value })}
          >
            <option value="">Any</option>
            {Object.entries(AUDIT_ACTIONS).map(([action, label]) => (
              <option key={action} value={action}>
                {label}
              </option>
            ))}
          </select>
        </div>
        {field("from", "From", { type: "date", className: dateStyle, max: typed.to || undefined })}
        {field("to", "To", { type: "date", className: dateStyle, min: typed.from || undefined })}
        {site && field("project", "Project", { placeholder: "Slug or id, also of a deleted one", maxLength: 100, autoComplete: "off" })}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <p aria-live="polite" className="text-xs text-muted-foreground">
          {pagination && `${pagination.total.toLocaleString()} ${pagination.total === 1 ? "entry" : "entries"}`}
        </p>
        <Button asChild variant="outline" size="sm">
          <a href={audit.exportUrl(slug, filter)} download="audit-log.csv">
            <Download aria-hidden className="mr-2 h-4 w-4" />
            Export CSV
          </a>
        </Button>
      </div>

      {error ? (
        <p role="alert" className="text-sm text-status-error">
          {error.message}
        </p>
      ) : !data ? (
        <p className="text-xs text-muted-foreground">Loading entries…</p>
      ) : data.items.length === 0 ? (
        <p className="text-sm text-muted-foreground">{filtered ? "No entry matches." : "Nothing is recorded yet."}</p>
      ) : (
        <ul aria-label="Audit entries" aria-busy={isPlaceholderData} className="divide-y rounded-md border">
          {data.items.map((entry) => (
            <Entry key={entry.id} entry={entry} site={site} onPerson={(id, name) => choose({ id, name })} />
          ))}
        </ul>
      )}

      {!error && pagination && (pagination.pages > 1 || page > 1) && (
        <div className="flex items-center justify-between gap-2">
          <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => setPage(page - 1)}>
            Newer
          </Button>
          <span className="text-xs text-muted-foreground">
            Page {page} of {pagination.pages}
          </span>
          <Button variant="outline" size="sm" disabled={page >= pagination.pages} onClick={() => setPage(page + 1)}>
            Older
          </Button>
        </div>
      )}
      <p className="text-xs text-muted-foreground">
        Entries cannot be changed. Old ones are removed after the time this server keeps them, a year unless
        whoever runs it chose another.
      </p>
    </div>
  );
}

/** The button that opens the log: of a project, or of all of Hadron without a slug. */
export function AuditLogDialog({ slug }: { slug?: string }) {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          <ScrollText className="mr-2 h-4 w-4" />
          {slug ? "Open the audit log" : "Audit Log"}
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Audit Log</DialogTitle>
          <DialogDescription>
            {slug ? (
              <>
                What people did in <span className="font-mono">{slug}</span> beyond the work itself, the latest first.
              </>
            ) : (
              "What people did in all of Hadron beyond the work itself, the latest first. Deleted projects are included."
            )}
          </DialogDescription>
        </DialogHeader>
        <AuditLog slug={slug} />
      </DialogContent>
    </Dialog>
  );
}
