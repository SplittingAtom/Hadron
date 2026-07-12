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
import { useUpdateProject, useRotateKey } from "@/hooks/use-projects";
import type { Project } from "@/lib/types";
import { Settings, Check, Copy, KeyRound } from "lucide-react";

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
    try {
      await navigator.clipboard.writeText(newKey);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      // Clipboard unavailable (e.g. non-HTTPS); key stays visible for manual copy.
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        <button className="rounded-md p-2 hover:bg-accent" aria-label="Project settings">
          <Settings className="h-5 w-5 text-muted-foreground" />
        </button>
      </DialogTrigger>
      <DialogContent className="max-w-lg">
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

        <div className="space-y-4">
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
        </div>
      </DialogContent>
    </Dialog>
  );
}
