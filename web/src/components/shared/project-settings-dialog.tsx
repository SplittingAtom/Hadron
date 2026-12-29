import { useRef, useState } from "react";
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
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  useUpdateProject,
  useProjectKeys,
  useCreateKey,
  useUpdateKey,
  useRotateKey,
  useDeleteKey,
  useSetDefaultAgentCap,
} from "@/hooks/use-projects";
import { Members } from "@/components/shared/members";
import { ArchiveProject } from "@/components/shared/project-archive";
import { useMay } from "@/hooks/use-role";
import { AgentCapEditor } from "@/components/shared/agent-cap-editor";
import { buildAgentOnboarding, type OnboardingMode } from "@/lib/agent-onboarding";
import { copyText } from "@/lib/clipboard";
import {
  TOOL_SETS,
  expiryFromDateInput,
  isKeyExpired,
  keyRoleTone,
  ownerKeyCommand,
  todayDateInput,
} from "@/lib/api-keys";
import {
  RUN_ROLES,
  defaultAgentCap,
  workflowForm,
  workflowSettings,
  type RunRole,
} from "@/lib/project-settings";
import { pill } from "@/lib/tones";
import { cn } from "@/lib/utils";
import type { ApiKeyWithSecret, Project, ToolSet } from "@/lib/types";
import {
  Settings,
  Check,
  Copy,
  KeyRound,
  Bot,
  GitMerge,
  Plus,
  RotateCw,
  Trash2,
} from "lucide-react";

const MAX_KEYS = 10;

const RUN_ROLE_LABELS: Record<RunRole, string> = {
  implementer: "Implementer",
  reviewer: "Reviewer",
  chore: "Chore",
  other: "Other",
};

function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
  });
}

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

  // API keys
  const [newKeyName, setNewKeyName] = useState("");
  const [newKeyAgent, setNewKeyAgent] = useState("");
  const [newKeyTools, setNewKeyTools] = useState<ToolSet>("core");
  const [newKeyExpiry, setNewKeyExpiry] = useState("");
  const [revealed, setRevealed] = useState<ApiKeyWithSecret | null>(null);
  const [copiedSecret, setCopiedSecret] = useState(false);
  const [confirmRotateId, setConfirmRotateId] = useState<string | null>(null);
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);

  // Agent onboarding
  const [copiedSnippet, setCopiedSnippet] = useState(false);
  const [copyFailed, setCopyFailed] = useState(false);
  const [onboardingMode, setOnboardingMode] = useState<OnboardingMode>("mcp");
  const contentRef = useRef<HTMLDivElement>(null);

  const updateMutation = useUpdateProject(project.slug);
  // A mutation of its own, so that a refused setting is shown beside the
  // settings and not beside the project's name.
  const workflowMutation = useUpdateProject(project.slug);
  const workflowToSend = workflowSettings(workflow);
  const keysQuery = useProjectKeys(project.slug, open);
  const createKeyMutation = useCreateKey(project.slug);
  const updateKeyMutation = useUpdateKey(project.slug);
  const rotateKeyMutation = useRotateKey(project.slug);
  const deleteKeyMutation = useDeleteKey(project.slug);
  const defaultCapMutation = useSetDefaultAgentCap(project.slug);

  const keys = keysQuery.data ?? [];
  const atCap = keys.length >= MAX_KEYS;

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
      setNewKeyName("");
      setNewKeyAgent("");
      setNewKeyExpiry("");
      setRevealed(null);
      setConfirmRotateId(null);
      setConfirmDeleteId(null);
      updateMutation.reset();
      createKeyMutation.reset();
      rotateKeyMutation.reset();
      deleteKeyMutation.reset();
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

  function handleCreateKey() {
    const trimmed = newKeyName.trim();
    if (!trimmed) return;
    createKeyMutation.mutate(
      {
        name: trimmed,
        agent_id: newKeyAgent.trim() || undefined,
        tool_set: newKeyTools,
        expires_at: expiryFromDateInput(newKeyExpiry),
      },
      {
        onSuccess: (data) => {
          setRevealed(data);
          setNewKeyName("");
          setNewKeyAgent("");
          setNewKeyTools("core");
          setNewKeyExpiry("");
        },
      },
    );
  }

  function handleRotate(id: string) {
    rotateKeyMutation.mutate(id, {
      onSuccess: (data) => {
        setRevealed(data);
        setConfirmRotateId(null);
      },
    });
  }

  function handleDelete(id: string) {
    deleteKeyMutation.mutate(id, {
      onSuccess: () => {
        setConfirmDeleteId(null);
        if (revealed?.id === id) setRevealed(null);
      },
    });
  }

  async function handleCopySecret() {
    if (!revealed) return;
    if (await copyText(revealed.api_key, contentRef.current)) {
      setCopyFailed(false);
      setCopiedSecret(true);
      setTimeout(() => setCopiedSecret(false), 2000);
    } else {
      setCopyFailed(true);
    }
  }

  const onboardingSnippet = buildAgentOnboarding(
    project,
    revealed?.api_key ?? null,
    onboardingMode,
  );

  async function handleCopySnippet() {
    if (await copyText(onboardingSnippet, contentRef.current)) {
      setCopyFailed(false);
      setCopiedSnippet(true);
      setTimeout(() => setCopiedSnippet(false), 2000);
    } else {
      setCopyFailed(true);
    }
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

        <div ref={contentRef} className="space-y-4">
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

          {/* API keys — up to 10 named keys so each agent gets its own */}
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <p className="flex items-center gap-1.5 text-sm font-medium">
                <KeyRound className="h-4 w-4" />
                API Keys
              </p>
              <span className="text-xs text-muted-foreground">
                {keys.length} / {MAX_KEYS}
              </span>
            </div>
            <p className="text-xs text-muted-foreground">
              Give each agent its own named key. A secret is shown only once —
              when created or rotated. Rotating invalidates the old secret;
              revoking disables the key immediately. A key past its expiry is
              refused; rotating does not extend it.
            </p>

            {keysQuery.isLoading && (
              <p className="text-xs text-muted-foreground">Loading keys…</p>
            )}
            {keysQuery.isError && (
              <p className="text-sm text-destructive">
                Failed to load keys: {keysQuery.error.message}
              </p>
            )}

            <div className="space-y-2">
              {keys.map((k) => {
                const isRevealed = revealed?.id === k.id;
                const expired = isKeyExpired(k);
                return (
                  <div key={k.id} className="rounded-md border p-3">
                    <div className="flex items-start justify-between gap-3">
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <p className="truncate text-sm font-medium">{k.name}</p>
                          <span
                            className={cn(
                              "shrink-0 rounded-full border border-transparent px-2 py-0.5 text-xs font-medium",
                              pill[keyRoleTone[k.role] ?? "neutral"],
                            )}
                            title={`Role: ${k.role}`}
                          >
                            {k.role}
                          </span>
                          {expired && (
                            <span
                              className={cn(
                                "shrink-0 rounded-full border border-transparent px-2 py-0.5 text-xs font-medium",
                                pill.danger,
                              )}
                            >
                              expired
                            </span>
                          )}
                        </div>
                        <p className="truncate font-mono text-xs text-muted-foreground">
                          {k.key_prefix}…
                        </p>
                        <p className="mt-0.5 text-xs text-muted-foreground">
                          Created {formatDate(k.created_at)}
                          {" · "}
                          {k.last_used_at
                            ? `last used ${formatDate(k.last_used_at)}`
                            : "never used"}
                        </p>
                        <p className="mt-0.5 text-xs text-muted-foreground">
                          {k.agent_id ? (
                            <>
                              Agent <span className="font-mono">{k.agent_id}</span>
                            </>
                          ) : (
                            "No agent label"
                          )}
                          {" · "}
                          {k.expires_at
                            ? `${expired ? "expired" : "expires"} ${formatDate(k.expires_at)}`
                            : "no expiry"}
                        </p>
                        {k.role === "owner" ? (
                          <p className="mt-0.5 text-xs text-muted-foreground">
                            MCP tools: {k.tool_set}
                          </p>
                        ) : (
                          <label className="mt-1 flex items-center gap-1.5 text-xs text-muted-foreground">
                            MCP tools
                            <select
                              className="h-7 rounded-md border border-input bg-transparent px-1 text-xs disabled:opacity-50"
                              aria-label={`MCP tools of ${k.name}`}
                              value={k.tool_set}
                              disabled={updateKeyMutation.isPending}
                              onChange={(e) =>
                                updateKeyMutation.mutate({ id: k.id, tool_set: e.target.value as ToolSet })
                              }
                            >
                              {TOOL_SETS.map((set) => (
                                <option key={set.value} value={set.value}>
                                  {set.label}
                                </option>
                              ))}
                            </select>
                          </label>
                        )}
                      </div>
                      <div className="flex shrink-0 gap-1">
                        {confirmRotateId === k.id ? (
                          <>
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() => setConfirmRotateId(null)}
                            >
                              Cancel
                            </Button>
                            <Button
                              variant="destructive"
                              size="sm"
                              onClick={() => handleRotate(k.id)}
                              disabled={rotateKeyMutation.isPending}
                            >
                              {rotateKeyMutation.isPending
                                ? "Rotating…"
                                : "Confirm"}
                            </Button>
                          </>
                        ) : confirmDeleteId === k.id ? (
                          <>
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() => setConfirmDeleteId(null)}
                            >
                              Cancel
                            </Button>
                            <Button
                              variant="destructive"
                              size="sm"
                              onClick={() => handleDelete(k.id)}
                              disabled={deleteKeyMutation.isPending}
                            >
                              {deleteKeyMutation.isPending
                                ? "Revoking…"
                                : "Revoke"}
                            </Button>
                          </>
                        ) : k.role === "owner" && !may.signedIn ? (
                          // The web UI sends no key, and only an owner key
                          // may rotate or revoke an owner key.
                          <p className="max-w-40 text-right text-xs text-muted-foreground">
                            Rotated and revoked through the API, with an owner key
                          </p>
                        ) : (
                          <>
                            {/* Nobody gets the secret of an owner key here. */}
                            {k.role !== "owner" && (
                            <Button
                              variant="outline"
                              size="sm"
                              title="Rotate secret"
                              onClick={() => {
                                setConfirmDeleteId(null);
                                setConfirmRotateId(k.id);
                              }}
                            >
                              <RotateCw className="h-4 w-4" />
                            </Button>
                            )}
                            <Button
                              variant="outline"
                              size="sm"
                              title={
                                keys.length <= 1
                                  ? "A project must keep at least one key"
                                  : "Revoke key"
                              }
                              disabled={keys.length <= 1}
                              onClick={() => {
                                setConfirmRotateId(null);
                                setConfirmDeleteId(k.id);
                              }}
                            >
                              <Trash2 className="h-4 w-4" />
                            </Button>
                          </>
                        )}
                      </div>
                    </div>

                    {isRevealed && (
                      <div className="mt-3 space-y-1">
                        <div className="flex items-center gap-2">
                          <code className="flex-1 overflow-x-auto rounded-md bg-muted px-2 py-1.5 font-mono text-xs">
                            {revealed.api_key}
                          </code>
                          <Button variant="outline" size="sm" onClick={handleCopySecret}>
                            {copiedSecret ? (
                              <Check className="h-4 w-4" />
                            ) : (
                              <Copy className="h-4 w-4" />
                            )}
                          </Button>
                        </div>
                        <p className="text-xs text-muted-foreground">
                          Copy this now — it cannot be shown again. Set it as
                          HADRON_API_KEY for this agent.
                        </p>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>

            {(updateKeyMutation.isError || rotateKeyMutation.isError || deleteKeyMutation.isError) && (
              <p className="text-sm text-destructive">
                {(updateKeyMutation.error ?? rotateKeyMutation.error ?? deleteKeyMutation.error)?.message}
              </p>
            )}

            {/* Create a new named key. Keys made here are agent keys. */}
            <div className="flex flex-wrap items-start gap-2">
              <Input
                className="min-w-48 flex-1"
                aria-label="New key name"
                value={newKeyName}
                onChange={(e) => setNewKeyName(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") {
                    e.preventDefault();
                    handleCreateKey();
                  }
                }}
                placeholder={atCap ? "Key limit reached" : "New key name (e.g. planner-agent)"}
                maxLength={100}
                disabled={atCap}
              />
              <Input
                className="w-40"
                aria-label="Agent label"
                value={newKeyAgent}
                onChange={(e) => setNewKeyAgent(e.target.value)}
                placeholder="Agent label (optional)"
                maxLength={100}
                disabled={atCap}
              />
              <select
                className="h-9 rounded-md border border-input bg-transparent px-2 text-sm disabled:opacity-50"
                aria-label="MCP tools of the new key"
                title="The Hadron tools an agent with this key sees over MCP"
                value={newKeyTools}
                onChange={(e) => setNewKeyTools(e.target.value as ToolSet)}
                disabled={atCap}
              >
                {TOOL_SETS.map((set) => (
                  <option key={set.value} value={set.value}>
                    {set.label}
                  </option>
                ))}
              </select>
              <Input
                className="w-40"
                type="date"
                aria-label="Expires on"
                title="Expires on (optional)"
                value={newKeyExpiry}
                min={todayDateInput()}
                onChange={(e) => setNewKeyExpiry(e.target.value)}
                disabled={atCap}
              />
              <Button
                onClick={handleCreateKey}
                disabled={atCap || newKeyName.trim() === "" || createKeyMutation.isPending}
              >
                <Plus className="mr-1 h-4 w-4" />
                {createKeyMutation.isPending ? "Creating…" : "Create Key"}
              </Button>
            </div>
            {atCap && (
              <p className="text-xs text-muted-foreground">
                This project has the maximum of {MAX_KEYS} keys. Revoke one to
                add another.
              </p>
            )}
            {createKeyMutation.isError && (
              <p className="text-sm text-destructive">
                {createKeyMutation.error.message}
              </p>
            )}
            {!may.signedIn && (
            <>
            <p className="text-xs text-muted-foreground">
              Keys created here are agent keys. An owner key, which the
              owner-only actions ask for, cannot be created in the browser:
              the first one is created on the server, and an owner key can
              create more through the API.
            </p>
            <code className="block overflow-x-auto rounded-md bg-muted px-2 py-1.5 font-mono text-xs">
              {ownerKeyCommand(project.slug)}
            </code>
            </>
            )}
          </div>

          <Separator />

          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <p className="flex items-center gap-1.5 text-sm font-medium">
                <Bot className="h-4 w-4" />
                Agent Onboarding
              </p>
              <div className="flex items-center gap-2">
                <Tabs
                  value={onboardingMode}
                  onValueChange={(v) => setOnboardingMode(v as OnboardingMode)}
                >
                  <TabsList className="h-8">
                    <TabsTrigger value="mcp" aria-controls="agent-setup" className="px-3 text-xs">
                      MCP
                    </TabsTrigger>
                    <TabsTrigger value="rest" aria-controls="agent-setup" className="px-3 text-xs">
                      REST API
                    </TabsTrigger>
                  </TabsList>
                </Tabs>
                <Button variant="outline" size="sm" onClick={handleCopySnippet}>
                  {copiedSnippet ? (
                    <>
                      <Check className="mr-1 h-4 w-4" /> Copied
                    </>
                  ) : (
                    <>
                      <Copy className="mr-1 h-4 w-4" /> Copy
                    </>
                  )}
                </Button>
              </div>
            </div>
            <p className="text-xs text-muted-foreground">
              Paste this into a coding agent's prompt or CLAUDE.md to connect
              it to this project.
              {onboardingMode === "mcp"
                ? " MCP gives the agent Hadron's tools, with nothing to install."
                : " REST is curl-only — lowest token overhead, nothing to install."}
              {!revealed && " Create or rotate a key above to embed a working API key."}
            </p>
            <Textarea
              id="agent-setup"
              aria-label="Setup text for a coding agent"
              readOnly
              value={onboardingSnippet}
              onFocus={(e) => e.target.select()}
              rows={12}
              className="font-mono text-xs"
            />
            {copyFailed && (
              <p className="text-sm text-destructive">
                Copy was blocked by the browser — click the text box (it
                selects everything) and press Ctrl+C.
              </p>
            )}
          </div>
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
