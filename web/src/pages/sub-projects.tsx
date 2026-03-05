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
import type { SubProject } from "@/lib/types";

export function SubProjectsPage() {
  const { slug } = useParams<{ slug: string }>();
  const { data: subProjectList, isLoading, error, refetch } = useSubProjects(slug!);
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

  function resetForm() {
    setName("");
    setSpSlug("");
    setDescription("");
    setPath("");
  }

  function openEdit(sp: SubProject) {
    setName(sp.name);
    setSpSlug(sp.slug);
    setDescription(sp.description ?? "");
    setPath(sp.path ?? "");
    setEditItem(sp);
  }

  function handleCreate() {
    createMutation.mutate(
      { slug: slug!, data: { name, slug: spSlug, description, path } },
      {
        onSuccess: () => {
          setCreateOpen(false);
          resetForm();
        },
      },
    );
  }

  function handleUpdate() {
    if (!editItem) return;
    updateMutation.mutate(
      { slug: slug!, subSlug: editItem.slug, data: { name, description, path } },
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
      setSpSlug(
        value
          .toLowerCase()
          .replace(/[^a-z0-9]+/g, "-")
          .replace(/(^-|-$)/g, ""),
      );
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <FolderTree className="h-5 w-5" />
          <h2 className="text-xl font-semibold">Sub-Projects</h2>
        </div>
        <Dialog open={createOpen} onOpenChange={(open) => { setCreateOpen(open); if (!open) resetForm(); }}>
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
            />
            <Button
              onClick={handleCreate}
              disabled={!name || !spSlug || createMutation.isPending}
              className="w-full"
            >
              {createMutation.isPending ? "Creating..." : "Create"}
            </Button>
          </DialogContent>
        </Dialog>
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
              <CardContent className="flex items-center justify-between py-4">
                <div>
                  <p className="font-medium">{sp.name}</p>
                  <p className="text-sm text-muted-foreground">
                    <span className="font-mono">{sp.slug}</span>
                    {sp.path && <span> &middot; {sp.path}</span>}
                    {sp.description && <span> &middot; {sp.description}</span>}
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <Button size="sm" variant="outline" onClick={() => openEdit(sp)}>
                    <Pencil className="h-4 w-4" />
                  </Button>
                  <Button size="sm" variant="destructive" onClick={() => setDeleteItem(sp)}>
                    <Trash2 className="h-4 w-4" />
                  </Button>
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
          />
          <Button
            onClick={handleUpdate}
            disabled={!name || updateMutation.isPending}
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
}) {
  return (
    <div className="space-y-4">
      <div>
        <label className="mb-1 block text-sm font-medium">Name</label>
        <Input value={name} onChange={(e) => onNameChange(e.target.value)} placeholder="Backend API" />
      </div>
      <div>
        <label className="mb-1 block text-sm font-medium">Slug</label>
        <Input
          value={spSlug}
          onChange={(e) => onSlugChange(e.target.value)}
          placeholder="backend-api"
          disabled={!slugEditable}
          className={!slugEditable ? "opacity-60" : ""}
        />
      </div>
      <div>
        <label className="mb-1 block text-sm font-medium">Description (optional)</label>
        <Input value={description} onChange={(e) => onDescriptionChange(e.target.value)} placeholder="Go API server" />
      </div>
      <div>
        <label className="mb-1 block text-sm font-medium">Path (optional)</label>
        <Input value={path} onChange={(e) => onPathChange(e.target.value)} placeholder="internal/" />
      </div>
    </div>
  );
}
