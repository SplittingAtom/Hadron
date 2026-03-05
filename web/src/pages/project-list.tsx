import { useState } from "react";
import { Link } from "react-router-dom";
import { useProjects, useCreateProject } from "@/hooks/use-projects";
import { setApiKey } from "@/lib/api";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Atom, Plus, FolderOpen, BookOpen } from "lucide-react";

export function ProjectListPage() {
  const { data: projectList, isLoading } = useProjects();
  const createMutation = useCreateProject();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [apiKeyInput, setApiKeyInput] = useState("");
  const [createdKey, setCreatedKey] = useState("");

  function handleCreate() {
    createMutation.mutate(
      { name, slug: slug || name.toLowerCase().replace(/\s+/g, "-") },
      {
        onSuccess: (res) => {
          setCreatedKey(res.api_key);
          setApiKey(res.api_key);
          setName("");
          setSlug("");
        },
      },
    );
  }

  function handleSetApiKey() {
    setApiKey(apiKeyInput);
    setApiKeyInput("");
    window.location.reload();
  }

  return (
    <div className="mx-auto max-w-4xl px-6 py-12">
      <div className="mb-8 flex items-center justify-between">
        <div className="flex items-center gap-3">
          <Atom className="h-8 w-8" />
          <h1 className="text-3xl font-bold">Hadron</h1>
        </div>
        <div className="flex gap-2">
          <Link to="/onboarding">
            <Button variant="ghost" size="sm">
              <BookOpen className="mr-2 h-4 w-4" />
              Guide
            </Button>
          </Link>
          <Dialog>
            <DialogTrigger asChild>
              <Button variant="outline" size="sm">Set API Key</Button>
            </DialogTrigger>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>Set API Key</DialogTitle>
              </DialogHeader>
              <div className="space-y-4">
                <Input
                  placeholder="hdn_proj_..."
                  value={apiKeyInput}
                  onChange={(e) => setApiKeyInput(e.target.value)}
                />
                <Button onClick={handleSetApiKey} className="w-full">Save</Button>
              </div>
            </DialogContent>
          </Dialog>
          <Dialog open={open} onOpenChange={setOpen}>
            <DialogTrigger asChild>
              <Button size="sm">
                <Plus className="mr-2 h-4 w-4" />
                New Project
              </Button>
            </DialogTrigger>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>Create Project</DialogTitle>
              </DialogHeader>
              {createdKey ? (
                <div className="space-y-4">
                  <p className="text-sm text-muted-foreground">
                    Project created. Save this API key — it will only be shown once:
                  </p>
                  <code className="block break-all rounded bg-muted p-3 text-sm">
                    {createdKey}
                  </code>
                  <Button
                    onClick={() => {
                      setCreatedKey("");
                      setOpen(false);
                    }}
                    className="w-full"
                  >
                    Done
                  </Button>
                </div>
              ) : (
                <div className="space-y-4">
                  <Input
                    placeholder="Project name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                  />
                  <Input
                    placeholder="Slug (auto-generated)"
                    value={slug}
                    onChange={(e) => setSlug(e.target.value)}
                  />
                  <Button
                    onClick={handleCreate}
                    disabled={!name || createMutation.isPending}
                    className="w-full"
                  >
                    Create
                  </Button>
                </div>
              )}
            </DialogContent>
          </Dialog>
        </div>
      </div>

      {isLoading ? (
        <p className="text-muted-foreground">Loading projects...</p>
      ) : !projectList?.length ? (
        <Card>
          <CardContent className="flex flex-col items-center py-12">
            <FolderOpen className="mb-4 h-12 w-12 text-muted-foreground" />
            <p className="text-lg font-medium">No projects yet</p>
            <p className="text-sm text-muted-foreground">
              Create your first project to get started.
            </p>
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2">
          {projectList.map((p) => (
            <Link key={p.id} to={`/projects/${p.slug}`}>
              <Card className="transition-shadow hover:shadow-md">
                <CardHeader>
                  <CardTitle>{p.name}</CardTitle>
                </CardHeader>
                <CardContent>
                  <p className="text-sm text-muted-foreground">
                    {p.description || p.slug}
                  </p>
                  {p.repository && (
                    <p className="mt-1 truncate text-xs text-muted-foreground">
                      {p.repository}
                    </p>
                  )}
                </CardContent>
              </Card>
            </Link>
          ))}
        </div>
      )}
    </div>
  );
}
