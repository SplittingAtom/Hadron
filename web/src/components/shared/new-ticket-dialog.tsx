import { useState, type FormEvent } from "react";
import { Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { RecordSelect } from "@/components/shared/record-select";
import { TagInput } from "@/components/shared/tag-input";
import { useSpecs } from "@/hooks/use-specs";
import { useSubProjects } from "@/hooks/use-sub-projects";
import { useCreateTicket } from "@/hooks/use-tickets";
import { allPriorities, allTicketTypes } from "@/lib/ticket-status";
import type { PriorityLevel, Ticket, TicketType } from "@/lib/types";

const empty = {
  title: "",
  description: "",
  type: "feature" as TicketType,
  priority: "medium" as PriorityLevel,
  specId: "none",
  subProjectId: "none",
  tags: [] as string[],
};

// The New Ticket button and its form. What was typed stays when the server
// refuses it and when the dialog is closed, until the ticket is created.
export function NewTicketDialog({ slug, onCreated }: { slug: string; onCreated?: (ticket: Ticket) => void }) {
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState(empty);
  const create = useCreateTicket();
  const specs = useSpecs(slug, undefined, open);
  const subProjects = useSubProjects(slug, open);

  const title = form.title.trim();
  const description = form.description.trim();
  const canCreate = title !== "" && description !== "" && !create.isPending;
  const change = (what: Partial<typeof empty>) => setForm((now) => ({ ...now, ...what }));

  function handleOpenChange(next: boolean) {
    setOpen(next);
    // A refusal from an earlier attempt does not belong to a reopened form.
    if (next) create.reset();
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!canCreate) return;
    create.mutate(
      {
        slug,
        data: {
          title,
          description,
          ticket_type: form.type,
          priority: form.priority,
          ...(form.tags.length > 0 ? { labels: form.tags } : {}),
          ...(form.specId !== "none" ? { spec_id: form.specId } : {}),
          ...(form.subProjectId !== "none" ? { sub_project_id: form.subProjectId } : {}),
        },
      },
      {
        onSuccess: (ticket) => {
          setOpen(false);
          setForm(empty);
          onCreated?.(ticket);
        },
      },
    );
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        <Button size="sm">
          <Plus className="mr-2 h-4 w-4" />
          New Ticket
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Create Ticket</DialogTitle>
        </DialogHeader>
        <form onSubmit={submit} className="space-y-4">
          <div>
            <label htmlFor="new-ticket-title" className="mb-1 block text-sm font-medium">
              Title (required)
            </label>
            <Input
              id="new-ticket-title"
              value={form.title}
              onChange={(e) => change({ title: e.target.value })}
              placeholder="Ticket title"
            />
          </div>
          <div>
            <label htmlFor="new-ticket-description" className="mb-1 block text-sm font-medium">
              Description (required)
            </label>
            <Textarea
              id="new-ticket-description"
              value={form.description}
              onChange={(e) => change({ description: e.target.value })}
              placeholder="Describe the work..."
              rows={4}
            />
          </div>
          <div className="grid grid-cols-2 gap-4">
            <div>
              <p className="mb-1 text-sm font-medium">Type</p>
              <Select value={form.type} onValueChange={(v) => change({ type: v as TicketType })}>
                <SelectTrigger aria-label="Type">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {allTicketTypes.map((t) => (
                    <SelectItem key={t} value={t}>{t}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div>
              <p className="mb-1 text-sm font-medium">Priority</p>
              <Select value={form.priority} onValueChange={(v) => change({ priority: v as PriorityLevel })}>
                <SelectTrigger aria-label="Priority">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {allPriorities.map((p) => (
                    <SelectItem key={p} value={p}>{p}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
          <RecordSelect
            what="spec"
            optional
            choices={specs.data?.map((s) => ({ id: s.id, name: s.title }))}
            error={specs.error}
            onRetry={() => specs.refetch()}
            value={form.specId}
            onChange={(specId) => change({ specId })}
          />
          <RecordSelect
            what="sub-project"
            optional
            choices={subProjects.data}
            error={subProjects.error}
            onRetry={() => subProjects.refetch()}
            value={form.subProjectId}
            onChange={(subProjectId) => change({ subProjectId })}
          />
          <div>
            <p className="mb-1 text-sm font-medium">Tags (optional)</p>
            <TagInput
              slug={slug}
              tags={form.tags}
              onAdd={(added) => setForm((now) => ({ ...now, tags: [...now.tags, ...added] }))}
              onRemove={(tag) => setForm((now) => ({ ...now, tags: now.tags.filter((t) => t !== tag) }))}
            />
          </div>
          {create.error && (
            <p role="alert" className="text-sm text-status-error">
              {create.error.message}
            </p>
          )}
          <Button type="submit" disabled={!canCreate} className="w-full">
            {create.isPending ? "Creating..." : "Create Ticket"}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  );
}
