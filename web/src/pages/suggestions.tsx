import { useState } from "react";
import { Link } from "react-router-dom";
import { usePageTitle } from "@/hooks/use-page-title";
import { useSuggestions, useUpdateSuggestionStatus } from "@/hooks/use-suggestions";
import { useProjects } from "@/hooks/use-projects";
import { useMe } from "@/hooks/use-session";
import type { Suggestion } from "@/lib/types";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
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
import { LogPages } from "@/components/shared/log-pages";
import { Loading } from "@/components/shared/loading";
import { ErrorMessage } from "@/components/shared/error-message";
import { Atom, Lightbulb, Check, X } from "lucide-react";

export function SuggestionsPage() {
  usePageTitle("Suggestions");
  const [statusFilter, setStatusFilter] = useState<Suggestion["status"] | "all">("open");
  const [page, setPage] = useState(1);
  const { data, isLoading, isPlaceholderData, error, refetch } = useSuggestions({
    ...(statusFilter !== "all" && { status: statusFilter }),
    page: String(page),
  });
  const pages = Math.max(1, data?.pagination.pages ?? 1);
  // Answering the last ones of the last page leaves it empty.
  if (data && !isPlaceholderData && page > pages) setPage(pages);
  const updateStatus = useUpdateSuggestionStatus();
  // Somebody signed in answers the suggestions of the projects they work in.
  const signedIn = Boolean(useMe().data?.user);
  const { data: mine } = useProjects(signedIn);
  const mayAnswer = (project: string) =>
    !signedIn || mine?.some((p) => p.slug === project && (p.your_role === "contributor" || p.your_role === "admin"));

  const items = data?.items ?? [];

  function choose(status: typeof statusFilter) {
    setStatusFilter(status);
    setPage(1);
  }

  function formatDate(dateStr: string) {
    return new Date(dateStr).toLocaleDateString("en-US", {
      month: "short",
      day: "numeric",
      year: "numeric",
    });
  }

  function statusBadge(status: string) {
    const variants: Record<string, "default" | "secondary" | "destructive" | "outline"> = {
      open: "default",
      accepted: "secondary",
      dismissed: "outline",
    };
    return <Badge variant={variants[status] ?? "outline"}>{status}</Badge>;
  }

  return (
    <div className="mx-auto max-w-5xl px-4 py-6 sm:px-6 sm:py-12">
      <div className="mb-8 flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <Link to="/projects" className="flex items-center gap-2 text-lg font-bold">
            <Atom className="h-6 w-6" />
            Hadron
          </Link>
          <span className="text-muted-foreground">/</span>
          <div className="flex items-center gap-2">
            <Lightbulb className="h-5 w-5" />
            <h1 className="text-xl font-bold">Suggestions</h1>
          </div>
        </div>
        <Select value={statusFilter} onValueChange={(v) => choose(v as typeof statusFilter)}>
          <SelectTrigger className="w-36" aria-label="Status">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All</SelectItem>
            <SelectItem value="open">Open</SelectItem>
            <SelectItem value="accepted">Accepted</SelectItem>
            <SelectItem value="dismissed">Dismissed</SelectItem>
          </SelectContent>
        </Select>
      </div>

      {updateStatus.error && (
        <p role="alert" className="mb-4 text-sm text-status-error">
          The suggestion was not {updateStatus.variables.status}: {updateStatus.error.message}
        </p>
      )}
      {isLoading ? (
        <Loading message="Loading suggestions..." />
      ) : error ? (
        <ErrorMessage message={error.message} onRetry={() => refetch()} />
      ) : items.length === 0 ? (
        <Card>
          <CardContent className="flex flex-col items-center py-12">
            <Lightbulb className="mb-4 h-12 w-12 text-muted-foreground" />
            {statusFilter === "all" ? (
              <>
                <p className="text-lg font-medium">No suggestions yet</p>
                <p className="text-sm text-muted-foreground">
                  Project teams can submit suggestions via the API.
                </p>
              </>
            ) : (
              <>
                <p className="mb-3 text-lg font-medium">No {statusFilter} suggestions</p>
                <Button size="sm" variant="outline" onClick={() => choose("all")}>
                  Show all suggestions
                </Button>
              </>
            )}
          </CardContent>
        </Card>
      ) : (
        <Card>
          <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
            <CardTitle className="text-base">
              {data?.pagination.total} {data?.pagination.total === 1 ? "suggestion" : "suggestions"}
            </CardTitle>
            <LogPages label="Suggestion pages" page={page} pages={pages} onPage={setPage} />
          </CardHeader>
          <CardContent aria-busy={isPlaceholderData} className="transition-opacity aria-busy:opacity-60">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="w-36">Project</TableHead>
                  <TableHead>Suggestion</TableHead>
                  <TableHead className="w-28">Author</TableHead>
                  <TableHead className="w-28">Status</TableHead>
                  <TableHead className="w-28">Date</TableHead>
                  <TableHead className="w-24">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {items.map((s) => (
                  <TableRow key={s.id}>
                    <TableCell>
                      <Link
                        to={`/projects/${s.project_slug}`}
                        className="text-sm font-medium text-primary hover:underline"
                      >
                        {s.project_name}
                      </Link>
                    </TableCell>
                    <TableCell className="min-w-64 text-sm whitespace-normal [overflow-wrap:anywhere]">{s.body}</TableCell>
                    <TableCell className="text-sm text-muted-foreground">
                      {s.author || "-"}
                    </TableCell>
                    <TableCell>{statusBadge(s.status)}</TableCell>
                    <TableCell className="text-xs text-muted-foreground">
                      {formatDate(s.created_at)}
                    </TableCell>
                    <TableCell>
                      {s.status === "open" && mayAnswer(s.project_slug) && (
                        <div className="flex gap-1">
                          <Button
                            size="sm"
                            variant="ghost"
                            className="h-7 w-7 p-0"
                            title="Accept"
                            aria-label={`Accept: ${s.body.slice(0, 80)}`}
                            onClick={() => updateStatus.mutate({ id: s.id, status: "accepted" })}
                          >
                            <Check className="h-4 w-4 text-status-success" />
                          </Button>
                          <Button
                            size="sm"
                            variant="ghost"
                            className="h-7 w-7 p-0"
                            title="Dismiss"
                            aria-label={`Dismiss: ${s.body.slice(0, 80)}`}
                            onClick={() => updateStatus.mutate({ id: s.id, status: "dismissed" })}
                          >
                            <X className="h-4 w-4 text-status-error" />
                          </Button>
                        </div>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      )}
    </div>
  );
}
