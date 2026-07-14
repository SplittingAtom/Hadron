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
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useUpdateProject, useRotateKey } from "@/hooks/use-projects";
import { buildAgentOnboarding, type OnboardingMode } from "@/lib/agent-onboarding";
import { copyText } from "@/lib/clipboard";
import type { Project } from "@/lib/types";
import { Settings, Check, Copy, KeyRound, Bot } from "lucide-react";

export function ProjectSettingsDialog({ project }: { project: Project }) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(project.name);
  const [description, setDescription] = useState(project.description ?? "");
  const [repository, setRepository] = useState(project.repository ?? "");
  const [defaultBranch, setDefaultBranch] = useState(project.default_branch);
  const [saved, setSaved] = useState(false);

  const [confirmRotate, setConfirmRotate] = useState(false);
  const [newKey, setNewKey] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [copiedSnippet, setCopiedSnippet] = useState(false);
  const [onboardingMode, setOnboardingMode] = useState<OnboardingMode>("mcp");
  const [copyFailed, setCopyFailed] = useState(false);
  const contentRef = useRef<HTMLDivElement>(null);

  const updateMutation = useUpdateProject(project.slug);
  const rotateMutation = useRotateKey(project.slug);

  function handleOpenChange(next: boolean) {
    setOpen(next);
    if (next) {
      setName(project.name);
      setDescription(project.description ?? "");
      setRepository(project.repository ?? "");
      setDefaultBranch(project.default_branch);
      setSaved(false);
      setConfirmRotate(false);
      setNewKey(null);
      setCopied(false);
      updateMutation.reset();
      rotateMutation.reset();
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

  function handleRotate() {
    rotateMutation.mutate(undefined, {
      onSuccess: (data) => {
        setNewKey(data.api_key);
        setConfirmRotate(false);
      },
    });
  }

  async function handleCopy() {
    if (!newKey) return;
    if (await copyText(newKey, contentRef.current)) {
      setCopyFailed(false);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } else {
      setCopyFailed(true);
    }
  }

  const onboardingSnippet = buildAgentOnboarding(project, newKey, onboardingMode);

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
            <Input value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div>
            <p className="mb-1 text-sm font-medium">Description</p>
            <Textarea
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
                value={repository}
                onChange={(e) => setRepository(e.target.value)}
                placeholder="github.com/org/repo"
              />
            </div>
            <div>
              <p className="mb-1 text-sm font-medium">Default Branch</p>
              <Input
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

          <Separator />

          <div className="space-y-2">
            <p className="text-sm font-medium">API Key</p>
            {newKey ? (
              <div className="space-y-2">
                <div className="flex items-center gap-2">
                  <code className="flex-1 overflow-x-auto rounded-md bg-muted px-2 py-1.5 font-mono text-xs">
                    {newKey}
                  </code>
                  <Button variant="outline" size="sm" onClick={handleCopy}>
                    {copied ? <Check className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
                  </Button>
                </div>
                <p className="text-xs text-muted-foreground">
                  Copy this key now — it cannot be shown again. Update
                  HADRON_API_KEY wherever agents use this project.
                </p>
              </div>
            ) : (
              <div className="flex items-center justify-between gap-4">
                <p className="text-xs text-muted-foreground">
                  Rotating generates a new key and immediately invalidates the
                  old one. Agents using the old key will stop working.
                </p>
                {confirmRotate ? (
                  <div className="flex shrink-0 gap-2">
                    <Button variant="outline" size="sm" onClick={() => setConfirmRotate(false)}>
                      Cancel
                    </Button>
                    <Button
                      variant="destructive"
                      size="sm"
                      onClick={handleRotate}
                      disabled={rotateMutation.isPending}
                    >
                      {rotateMutation.isPending ? "Rotating..." : "Confirm Rotate"}
                    </Button>
                  </div>
                ) : (
                  <Button
                    variant="outline"
                    size="sm"
                    className="shrink-0"
                    onClick={() => setConfirmRotate(true)}
                  >
                    <KeyRound className="mr-1 h-4 w-4" />
                    Rotate Key
                  </Button>
                )}
              </div>
            )}
            {rotateMutation.isError && (
              <p className="text-sm text-destructive">
                Failed to rotate key: {rotateMutation.error.message}
              </p>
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
                    <TabsTrigger value="mcp" className="px-3 text-xs">
                      MCP
                    </TabsTrigger>
                    <TabsTrigger value="rest" className="px-3 text-xs">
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
                ? " MCP registers 16 Hadron tools with Claude Code."
                : " REST is curl-only — lowest token overhead, nothing to install."}
              {!newKey && " Rotate the key above first to embed a working API key."}
            </p>
            <Textarea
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
        </div>
      </DialogContent>
    </Dialog>
  );
}
