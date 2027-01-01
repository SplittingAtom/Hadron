import { usePageTitle } from "@/hooks/use-page-title";
import { useMay } from "@/hooks/use-role";
import { useState } from "react";
import { useParams } from "react-router-dom";
import {
  useSubProjects,
  useCreateSubProject,
  useUpdateSubProject,
  useDeleteSubProject,
} from "@/hooks/use-sub-projects";
import { Card, CardContent } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Loading } from "@/components/shared/loading";
import { ErrorMessage } from "@/components/shared/error-message";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Plus, Pencil, Trash2, FolderTree } from "lucide-react";
import { isValidSubProjectSlug, slugFromName, SUB_PROJECT_SLUG_RULE } from "@/lib/sub-project-slug";
import type { SubProject } from "@/lib/types";

export function SubProjectsPage() {
  usePageTitle("Sub-Projects");
  const { slug } = useParams<{ slug: string }>();
  const { data: subProjectList, isLoading, error, refetch } = useSubProjects(slug!);
  const may = useMay(slug!);
  const createMutation = useCreateSubProject();
  const updateMutation = useUpdateSubProject();
  const deleteMutation = useDeleteSubProject();

  const [createOpen, setCreateOpen] = useState(false);
  const [editItem, setEditItem] = useState<SubProject | null>(null);
  const [deleteItem, setDeleteItem] = useState<SubProject | null>(null);

  const [name, setName] = useState("");
  const [spSlug, setSpSlug] = useState("");
  const [description, setDescription] = useState("");
  const [path, setPath] = useState("");

  // A sub-project has a name and, when it is created, a slug of the server's
  // shape. A form that lacks either is not sent.
  const nameGiven = name.trim() !== "";
  const slugValid = isValidSubProjectSlug(spSlug);

  function resetForm() {
    setName("");
    setSpSlug("");
    setDescription("");
    setPath("");
  }

  function openEdit(sp: SubProject) {
    updateMutation.reset();
    setName(sp.name);
    setSpSlug(sp.slug);
    setDescription(sp.description ?? "");
    setPath(sp.path ?? "");
    setEditItem(sp);
  }

  function handleCreate() {
    if (!nameGiven || !slugValid) return;
    createMutation.mutate(
      { slug: slug!, data: { name: name.trim(), slug: spSlug, description, path } },
      {
        onSuccess: () => {
          setCreateOpen(false);
          resetForm();
        },
      },
    );
  }

  function handleUpdate() {
    if (!editItem || !nameGiven) return;
    updateMutation.mutate(
      { slug: slug!, subSlug: editItem.slug, data: { name: name.trim(), description, path } },
      {
        onSuccess: () => {
          setEditItem(null);
          resetForm();
        },
      },
    );
  }

  function handleDelete() {
    if (!deleteItem) return;
    deleteMutation.mutate(
      { slug: slug!, subSlug: deleteItem.slug },
      {
        onSuccess: () => setDeleteItem(null),
      },
    );
  }

  function autoSlug(value: string) {
    setName(value);
    if (!editItem) {
      setSpSlug(slugFromName(value));
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <FolderTree className="h-5 w-5" />
          <h2 className="text-xl font-semibold">Sub-Projects</h2>
        </div>
        {may.work && (
        <Dialog open={createOpen} onOpenChange={(open) => { setCreateOpen(open); createMutation.reset(); if (!open) resetForm(); }}>
          <DialogTrigger asChild>
            <Button size="sm">
              <Plus className="mr-2 h-4 w-4" />
              New Sub-Project
            </Button>
          </DialogTrigger>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Create Sub-Project</DialogTitle>
            </DialogHeader>
            <SubProjectForm
              name={name}
              spSlug={spSlug}
              description={description}
              path={path}
              onNameChange={autoSlug}
              onSlugChange={setSpSlug}
              onDescriptionChange={setDescription}
              onPathChange={setPath}
              slugEditable
              error={createMutation.isError ? createMutation.error.message : undefined}
            />
            <Button
              onClick={handleCreate}
              disabled={!nameGiven || !slugValid || createMutation.isPending}
              className="w-full"
            >
              {createMutation.isPending ? "Creating..." : "Create"}
            </Button>
          </DialogContent>
        </Dialog>
        )}
      </div>

      {isLoading ? (
        <Loading message="Loading sub-projects..." />
      ) : error ? (
        <ErrorMessage message={error.message} onRetry={() => refetch()} />
      ) : !subProjectList?.length ? (
        <Card>
          <CardContent className="flex flex-col items-center py-12">
            <FolderTree className="mb-4 h-12 w-12 text-muted-foreground" />
            <p className="text-lg font-medium">No sub-projects yet</p>
            <p className="text-sm text-muted-foreground">
              Sub-projects let you group tickets by module or service.
            </p>
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-2">
          {subProjectList.map((sp) => (
            <Card key={sp.id}>
              <CardContent className="flex items-center justify-between gap-4 py-4">
                <div className="min-w-0">
                  <p className="font-medium">{sp.name}</p>
                  <p className="text-sm text-muted-foreground">
                    <span className="font-mono">{sp.slug}</span>
                    {sp.path && <span> &middot; {sp.path}</span>}
                    {sp.description && <span> &middot; {sp.description}</span>}
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  {may.work && (
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={`Edit ${sp.name || sp.slug}`}
                    title="Edit"
                    onClick={() => openEdit(sp)}
                  >
                    <Pencil className="h-4 w-4" aria-hidden="true" />
                  </Button>
                  )}
                  {may.admin && (
                  <Button
                    size="sm"
                    variant="destructive"
                    aria-label={`Delete ${sp.name || sp.slug}`}
                    title="Delete"
                    onClick={() => { deleteMutation.reset(); setDeleteItem(sp); }}
                  >
                    <Trash2 className="h-4 w-4" aria-hidden="true" />
                  </Button>
                  )}
                </div>
              </CardContent>
            </Card>
          ))}
        </div>
      )}

      {/* Edit Dialog */}
      <Dialog open={!!editItem} onOpenChange={(open) => { if (!open) { setEditItem(null); resetForm(); } }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Edit Sub-Project</DialogTitle>
          </DialogHeader>
          <SubProjectForm
            name={name}
            spSlug={spSlug}
            description={description}
            path={path}
            onNameChange={setName}
            onSlugChange={setSpSlug}
            onDescriptionChange={setDescription}
            onPathChange={setPath}
            slugEditable={false}
            error={updateMutation.isError ? updateMutation.error.message : undefined}
          />
          <Button
            onClick={handleUpdate}
            disabled={!nameGiven || updateMutation.isPending}
            className="w-full"
          >
            {updateMutation.isPending ? "Saving..." : "Save"}
          </Button>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation */}
      <Dialog open={!!deleteItem} onOpenChange={(open) => { if (!open) setDeleteItem(null); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete Sub-Project</DialogTitle>
          </DialogHeader>
          <p className="text-sm text-muted-foreground">
            Are you sure you want to delete "{deleteItem?.name}"? Tickets assigned to this
            sub-project will have their sub-project unset.
          </p>
          {deleteMutation.isError && (
            <p role="alert" className="text-sm text-destructive">
              {deleteMutation.error.message}
            </p>
          )}
          <div className="flex justify-end gap-2 pt-4">
            <Button variant="ghost" onClick={() => setDeleteItem(null)}>
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={handleDelete}
              disabled={deleteMutation.isPending}
            >
              {deleteMutation.isPending ? "Deleting..." : "Delete"}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function SubProjectForm({
  name,
  spSlug,
  description,
  path,
  onNameChange,
  onSlugChange,
  onDescriptionChange,
  onPathChange,
  slugEditable,
  error,
}: {
  name: string;
  spSlug: string;
  description: string;
  path: string;
  onNameChange: (v: string) => void;
  onSlugChange: (v: string) => void;
  onDescriptionChange: (v: string) => void;
  onPathChange: (v: string) => void;
  slugEditable: boolean;
  // The server's refusal of the last attempt, in its own words.
  error?: string;
}) {
  const slugRefused = slugEditable && spSlug !== "" && !isValidSubProjectSlug(spSlug);
  return (
    <div className="space-y-4">
      <div>
        <label htmlFor="sub-project-name" className="mb-1 block text-sm font-medium">Name</label>
        <Input
          id="sub-project-name"
          value={name}
          onChange={(e) => onNameChange(e.target.value)}
          placeholder="Backend API"
          maxLength={255}
          required
        />
      </div>
      <div>
        <label htmlFor="sub-project-slug" className="mb-1 block text-sm font-medium">Slug</label>
        <Input
          id="sub-project-slug"
          aria-invalid={slugRefused}
          aria-describedby="sub-project-slug-rule"
          required
          value={spSlug}
          onChange={(e) => onSlugChange(e.target.value)}
          placeholder="backend-api"
          disabled={!slugEditable}
          className={!slugEditable ? "font-mono opacity-60" : "font-mono"}
        />
        <p
          id="sub-project-slug-rule"
          className={slugRefused ? "mt-1 text-xs text-destructive" : "mt-1 text-xs text-muted-foreground"}
        >
          {slugEditable
            ? `Required. The sub-project's address in the API. ${SUB_PROJECT_SLUG_RULE}`
            : "A sub-project keeps the slug it was created with."}
        </p>
      </div>
      <div>
        <label htmlFor="sub-project-description" className="mb-1 block text-sm font-medium">Description (optional)</label>
        <Input id="sub-project-description" value={description} onChange={(e) => onDescriptionChange(e.target.value)} placeholder="Go API server" />
      </div>
      <div>
        <label htmlFor="sub-project-path" className="mb-1 block text-sm font-medium">Path (optional)</label>
        <Input id="sub-project-path" value={path} onChange={(e) => onPathChange(e.target.value)} placeholder="internal/" maxLength={500} />
      </div>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
