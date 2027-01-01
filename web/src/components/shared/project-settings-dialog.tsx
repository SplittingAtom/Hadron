import { useState } from "react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Separator } from "@/components/ui/separator";
import { Switch } from "@/components/ui/switch";
import {
  useUpdateProject,
  useSetDefaultAgentCap,
} from "@/hooks/use-projects";
import { ApiKeys } from "@/components/shared/api-keys";
import { AuditLogDialog } from "@/components/shared/audit-log";
import { Members } from "@/components/shared/members";
import { ArchiveProject } from "@/components/shared/project-archive";
import { useMay } from "@/hooks/use-role";
import { AgentCapEditor } from "@/components/shared/agent-cap-editor";
import {
  RUN_ROLES,
  defaultAgentCap,
  workflowForm,
  workflowSettings,
  type RunRole,
} from "@/lib/project-settings";
import type { Project } from "@/lib/types";
import {
  Settings,
  Check,
  GitMerge,
} from "lucide-react";

const RUN_ROLE_LABELS: Record<RunRole, string> = {
  implementer: "Implementer",
  reviewer: "Reviewer",
  chore: "Chore",
  other: "Other",
};

export function ProjectSettingsDialog({ project }: { project: Project }) {
  const may = useMay(project.slug);
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(project.name);
  const [description, setDescription] = useState(project.description ?? "");
  const [repository, setRepository] = useState(project.repository ?? "");
  const [defaultBranch, setDefaultBranch] = useState(project.default_branch);
  const [saved, setSaved] = useState(false);

  // Workflow settings: closing on merge and the thresholds
  const [workflow, setWorkflow] = useState(() => workflowForm(project.settings));
  const [workflowSaved, setWorkflowSaved] = useState(false);

  const updateMutation = useUpdateProject(project.slug);
  // A mutation of its own, so that a refused setting is shown beside the
  // settings and not beside the project's name.
  const workflowMutation = useUpdateProject(project.slug);
  const workflowToSend = workflowSettings(workflow);
  const defaultCapMutation = useSetDefaultAgentCap(project.slug);

  function handleOpenChange(next: boolean) {
    setOpen(next);
    if (next) {
      setName(project.name);
      setDescription(project.description ?? "");
      setRepository(project.repository ?? "");
      setDefaultBranch(project.default_branch);
      setSaved(false);
      setWorkflow(workflowForm(project.settings));
      setWorkflowSaved(false);
      workflowMutation.reset();
      updateMutation.reset();
    }
  }

  function handleSave() {
    setSaved(false);
    updateMutation.mutate(
      {
        name: name.trim(),
        description: description.trim(),
        repository: repository.trim(),
        default_branch: defaultBranch.trim(),
      },
      { onSuccess: () => setSaved(true) },
    );
  }

  function handleSaveWorkflow() {
    if (!workflowToSend) return;
    setWorkflowSaved(false);
    workflowMutation.mutate(
      { settings: workflowToSend },
      { onSuccess: () => setWorkflowSaved(true) },
    );
  }

  function changeWorkflow(change: Partial<typeof workflow>) {
    setWorkflow((current) => ({ ...current, ...change }));
    setWorkflowSaved(false);
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        <button className="rounded-md p-2 hover:bg-accent" aria-label="Project settings">
          <Settings className="h-5 w-5 text-muted-foreground" />
        </button>
      </DialogTrigger>
      <DialogContent className="max-h-[85vh] sm:max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Project Settings</DialogTitle>
          <DialogDescription>
            <span className="font-mono">{project.slug}</span>
            {project.code && (
              <>
                {" · tickets prefixed "}
                <span className="font-mono">{project.code}-</span>
              </>
            )}
          </DialogDescription>
        </DialogHeader>

        <div className="min-w-0 space-y-4">
          <div>
            <p className="mb-1 text-sm font-medium">Name</p>
            <Input aria-label="Name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div>
            <p className="mb-1 text-sm font-medium">Description</p>
            <Textarea
              aria-label="Description"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="What is this project about?"
              rows={3}
            />
          </div>
          <div className="grid grid-cols-2 gap-4">
            <div>
              <p className="mb-1 text-sm font-medium">Repository</p>
              <Input
                aria-label="Repository"
                value={repository}
                onChange={(e) => setRepository(e.target.value)}
                placeholder="github.com/org/repo"
              />
            </div>
            <div>
              <p className="mb-1 text-sm font-medium">Default Branch</p>
              <Input
                aria-label="Default Branch"
                value={defaultBranch}
                onChange={(e) => setDefaultBranch(e.target.value)}
                placeholder="main"
              />
            </div>
          </div>

          {updateMutation.isError && (
            <p className="text-sm text-destructive">
              Failed to save: {updateMutation.error.message}
            </p>
          )}

          <div className="flex items-center justify-end gap-2">
            {saved && (
              <span className="flex items-center gap-1 text-sm text-muted-foreground">
                <Check className="h-4 w-4" /> Saved
              </span>
            )}
            <Button
              onClick={handleSave}
              disabled={updateMutation.isPending || name.trim() === ""}
            >
              {updateMutation.isPending ? "Saving..." : "Save Changes"}
            </Button>
          </div>

          {may.signedIn && (
            <>
              <Separator />
              <Members slug={project.slug} />
            </>
          )}

          <Separator />

          {/* Closing on merge, and when lanes and runs count as late */}
          <div className="space-y-3">
            <p className="flex items-center gap-1.5 text-sm font-medium">
              <GitMerge className="h-4 w-4" />
              Workflow
            </p>
            <div className="flex items-start gap-3">
              <Switch
                id="merged-means-done"
                className="mt-0.5"
                aria-labelledby="merged-means-done-label"
                aria-describedby="merged-means-done-help"
                checked={workflow.mergedMeansDone}
                onCheckedChange={(checked) => changeWorkflow({ mergedMeansDone: checked })}
              />
              <div>
                <p id="merged-means-done-label" className="text-sm font-medium">
                  Close tickets when their pull request merges
                </p>
                <p id="merged-means-done-help" className="text-xs text-muted-foreground">
                  When on, a reported pull request moves its ticket from in
                  progress to in review and a reported merge closes it as
                  done.{" "}
                  {may.signedIn ? (
                    "You can reopen a ticket closed by mistake."
                  ) : (
                    <>
                      A ticket closed by mistake is reopened with an owner key (
                      <span className="font-mono">hadron reopen</span>).
                    </>
                  )}
                </p>
              </div>
            </div>

            <div className="flex items-start gap-3">
              <Switch
                id="coordinator-notes"
                className="mt-0.5"
                aria-labelledby="coordinator-notes-label"
                aria-describedby="coordinator-notes-help"
                checked={workflow.coordinatorNotes}
                onCheckedChange={(checked) => changeWorkflow({ coordinatorNotes: checked })}
              />
              <div>
                <p id="coordinator-notes-label" className="text-sm font-medium">
                  Keep coordinator's notes
                </p>
                <p id="coordinator-notes-help" className="text-xs text-muted-foreground">
                  When on, what agents remember becomes notes that somebody
                  reviews, edits and pins on a Notes page, and each briefing
                  starts with the pinned ones. Switching it off loses nothing.
                </p>
              </div>
            </div>

            <div>
              <label htmlFor="lane-stale-minutes" className="mb-1 block text-sm font-medium">
                Lane is stale after (minutes)
              </label>
              <Input
                id="lane-stale-minutes"
                className="w-32"
                type="number"
                inputMode="numeric"
                min={1}
                step={1}
                value={workflow.laneStale}
                onChange={(e) => changeWorkflow({ laneStale: e.target.value })}
              />
              <p className="mt-1 text-xs text-muted-foreground">
                How long after a lane's last heartbeat its coordinator stops
                counting as live.
              </p>
            </div>

            <div>
              <p className="mb-1 text-sm font-medium">Agent run is overdue after (minutes)</p>
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                {RUN_ROLES.map((role) => (
                  <div key={role}>
                    <label
                      htmlFor={`run-overdue-${role}`}
                      className="mb-1 block text-xs text-muted-foreground"
                    >
                      {RUN_ROLE_LABELS[role]}
                    </label>
                    <Input
                      id={`run-overdue-${role}`}
                      type="number"
                      inputMode="numeric"
                      min={1}
                      step={1}
                      value={workflow.overdue[role]}
                      onChange={(e) =>
                        changeWorkflow({
                          overdue: { ...workflow.overdue, [role]: e.target.value },
                        })
                      }
                    />
                  </div>
                ))}
              </div>
            </div>

            {/* The owner's setting: shown, and changed only with an owner key */}
            <div>
              <p className="text-sm font-medium">
                Default agent cap:{" "}
                <span data-testid="default-agent-cap" className="font-mono">
                  {defaultAgentCap(project.settings)}
                </span>
              </p>
              <p className="mt-1 text-xs text-muted-foreground">
                How many agents a new lane may run at once. Lanes that exist
                keep their caps.
                {!may.signedIn && (
                  <>
                    {" "}
                    Only the project's owner changes it, with an owner key: here, or with{" "}
                    <span className="font-mono">hadron settings set default-agent-cap N</span>.
                  </>
                )}
              </p>
              <AgentCapEditor
                slug={project.slug}
                what="new lanes"
                current={defaultAgentCap(project.settings)}
                save={(cap) => defaultCapMutation.mutateAsync(cap)}
              />
            </div>

            {/* Also the owner's: shown here, changed only with the CLI */}
            <div>
              <p className="text-sm font-medium">
                GitHub sync:{" "}
                <span data-testid="github-sync" className="font-mono">
                  {project.settings?.github_sync ? "on" : "off"}
                </span>
              </p>
              <p className="mt-1 text-xs text-muted-foreground">
                When on, and this Hadron runs its GitHub sync job, pull
                requests in the project's repository that name a ticket
                record its milestones without an agent reporting them, and
                with the switch above a merge closes the ticket.
                {!may.signedIn && (
                  <>
                    {" "}
                    Only the project's owner changes it, with an owner key:{" "}
                    <span className="font-mono">
                      hadron settings set github-sync {project.settings?.github_sync ? "off" : "on"}
                    </span>
                    .
                  </>
                )}
              </p>
              {may.signedIn && (
                <Button
                  variant="outline"
                  size="sm"
                  className="mt-1"
                  disabled={workflowMutation.isPending}
                  onClick={() => workflowMutation.mutate({ settings: { github_sync: !project.settings?.github_sync } })}
                >
                  Turn GitHub sync {project.settings?.github_sync ? "off" : "on"}
                </Button>
              )}
            </div>

            {!workflowToSend && (
              <p className="text-sm text-destructive">
                Every threshold needs a number of minutes.
              </p>
            )}
            {workflowMutation.isError && (
              <p className="text-sm text-destructive">
                Failed to save: {workflowMutation.error.message}
              </p>
            )}

            <div className="flex items-center justify-end gap-2">
              {workflowSaved && (
                <span className="flex items-center gap-1 text-sm text-muted-foreground">
                  <Check className="h-4 w-4" /> Workflow saved
                </span>
              )}
              <Button
                variant="outline"
                onClick={handleSaveWorkflow}
                disabled={workflowMutation.isPending || !workflowToSend}
              >
                {workflowMutation.isPending ? "Saving..." : "Save Workflow"}
              </Button>
            </div>
          </div>

          <Separator />

          {may.signedIn ? (
            <p className="text-sm text-muted-foreground">
              API keys, and the text that connects an agent, are under the key button beside these settings.
            </p>
          ) : (
            <ApiKeys project={project} />
          )}
          {may.signedIn && (
            <>
              <Separator />
              <section aria-labelledby="audit-log" className="space-y-2">
                <h3 id="audit-log" className="text-sm font-medium">
                  Audit log
                </h3>
                <p className="text-xs text-muted-foreground">
                  Who changed members, keys and settings, decided gates and reopened tickets here.
                </p>
                <AuditLogDialog slug={project.slug} />
              </section>
            </>
          )}
          {may.site && (
            <>
              <Separator />
              <ArchiveProject project={project} />
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
