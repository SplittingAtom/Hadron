import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";

// CancelTicketDialog asks why a ticket is being cancelled. The server refuses
// a cancel without a reason, so the dialog does not offer one.
export function CancelTicketDialog({
  open,
  onOpenChange,
  ticketTitle,
  pending,
  error,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  ticketTitle: string;
  pending?: boolean;
  error?: string;
  onConfirm: (reason: string) => void;
}) {
  const [reason, setReason] = useState("");
  const trimmed = reason.trim();

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Cancel ticket</DialogTitle>
        </DialogHeader>
        <p className="text-sm text-muted-foreground">
          "{ticketTitle}" will be closed as not done. A cancelled ticket cannot be worked on, and it
          stops blocking the tickets that wait on it.
        </p>
        <div>
          <label htmlFor="cancel-reason" className="mb-1 block text-sm font-medium">
            Reason
          </label>
          <Textarea
            id="cancel-reason"
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder="Why will this work not be done?"
            rows={3}
          />
        </div>
        {error && <p className="text-sm text-status-error">{error}</p>}
        <div className="flex justify-end gap-2 pt-2">
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            Keep ticket
          </Button>
          <Button
            variant="destructive"
            onClick={() => onConfirm(trimmed)}
            disabled={!trimmed || pending}
          >
            {pending ? "Cancelling..." : "Cancel ticket"}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
