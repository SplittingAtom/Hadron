import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Archive } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useArchiveProject, useDeleteProject } from "@/hooks/use-projects";
import { useMay } from "@/hooks/use-role";
import type { Project } from "@/lib/types";

// Archiving, restoring and deleting a project, for a Hadron Admin who is
// signed in. A project is archived before it can be deleted, so the first is
// in Project Settings and the other two are on the archived project's pages.

function Refusal({ error }: { error: Error | null }) {
  return error ? (
    <p role="alert" className="whitespace-pre-wrap break-words text-sm text-status-error">
      {error.message}
    </p>
  ) : null;
}

export function ArchiveProject({ project }: { project: Project }) {
  const archive = useArchiveProject(project.slug);
  const [asked, setAsked] = useState(false);
  return (
    <section aria-labelledby="archive-project" className="space-y-2">
      <h3 id="archive-project" className="flex items-center gap-1.5 text-sm font-medium">
        <Archive aria-hidden className="h-4 w-4" />
        Archive this project
      </h3>
      <p className="text-xs text-muted-foreground">
        It becomes read-only, for its agents and their keys too, and leaves the lists. Nothing in it is
        lost, and a Hadron Admin can restore it.
      </p>
      <Refusal error={archive.error} />
      {asked ? (
        <div className="flex flex-wrap items-center gap-2">
          <p className="text-sm">Agents at work here are stopped from writing at once.</p>
          <Button variant="destructive" size="sm" disabled={archive.isPending} onClick={() => archive.mutate(true)}>
            {archive.isPending ? "Archiving..." : "Archive now"}
          </Button>
          <Button variant="ghost" size="sm" disabled={archive.isPending} onClick={() => setAsked(false)}>
            Cancel
          </Button>
        </div>
      ) : (
        <Button variant="outline" size="sm" onClick={() => setAsked(true)}>
          Archive...
        </Button>
      )}
    </section>
  );
}

/** Says on every page of an archived project that it is one, and what can be done. */
export function ArchivedNotice({ project }: { project: Project }) {
  const may = useMay(project.slug);
  const restore = useArchiveProject(project.slug);
  const remove = useDeleteProject(project.slug);
  const navigate = useNavigate();
  const [deleting, setDeleting] = useState(false);
  const [typed, setTyped] = useState("");
  return (
    <div role="note" className="mb-4 space-y-2 rounded-md border border-status-warning/60 bg-card p-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
        <p>
          <span className="font-medium">This project is archived and read-only.</span>{" "}
          {!may.site && <span className="text-muted-foreground">A Hadron Admin can restore it.</span>}
        </p>
        {may.site && (
          <>
            <Button variant="outline" size="sm" disabled={restore.isPending} onClick={() => restore.mutate(false)}>
              {restore.isPending ? "Restoring..." : "Restore"}
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                remove.reset();
                setTyped("");
                setDeleting(true);
              }}
            >
              Delete for good...
            </Button>
          </>
        )}
      </div>
      <Refusal error={restore.error} />

      <Dialog open={deleting} onOpenChange={(next) => !remove.isPending && setDeleting(next)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete {project.name}?</DialogTitle>
            <DialogDescription>
              Its tickets, specs, lanes, decisions, costs and keys are deleted with it. This cannot be undone.
            </DialogDescription>
          </DialogHeader>
          <div>
            <label htmlFor="delete-project-name" className="mb-1 block text-sm font-medium">
              Type the project's name, <span className="font-mono">{project.name}</span>, to delete it
            </label>
            <Input id="delete-project-name" autoComplete="off" value={typed} onChange={(e) => setTyped(e.target.value)} />
          </div>
          <Refusal error={remove.error} />
          <div className="flex justify-end gap-2">
            <Button variant="ghost" disabled={remove.isPending} onClick={() => setDeleting(false)}>
              Keep it
            </Button>
            <Button
              variant="destructive"
              disabled={typed !== project.name || remove.isPending}
              onClick={() => remove.mutate(typed, { onSuccess: () => navigate("/projects") })}
            >
              {remove.isPending ? "Deleting..." : "Delete project"}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
