import { Trash2 } from "lucide-react";

// Shown at the top of a ticket or spec that has been deleted and was opened
// by its link. A deleted record is kept for reference and cannot be changed.
export function DeletedNotice({
  kind,
  deletedAt,
  deletedBy,
}: {
  kind: "ticket" | "spec";
  deletedAt: string;
  deletedBy?: string;
}) {
  return (
    <div
      role="status"
      className="flex items-center gap-3 rounded-md border border-border bg-muted px-4 py-3 text-sm text-muted-foreground"
    >
      <Trash2 className="h-4 w-4 shrink-0" />
      <span>
        This {kind} was deleted on {new Date(deletedAt).toLocaleDateString()}
        {deletedBy && ` by ${deletedBy}`}. It is kept for reference and cannot be changed.
      </span>
    </div>
  );
}
