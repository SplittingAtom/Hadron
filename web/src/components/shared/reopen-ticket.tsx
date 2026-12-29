import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Textarea } from "@/components/ui/textarea";
import { OwnerKeyDialog } from "@/components/shared/owner-key";
import { useReopenTicket } from "@/hooks/use-tickets";
import { useOwnerPrompt } from "@/hooks/use-owner-key";
import { useMay } from "@/hooks/use-role";
import type { Ticket } from "@/lib/types";

// ReopenTicket is the notice on a done or cancelled ticket. Reopening is the
// owner's: the button asks for the owner key, then for the reason the server
// requires, and the ticket returns to ready. The command line does the same.
// A signed-in Project Admin needs no key, and others are told who can.
export function ReopenTicket({ slug, ticket }: { slug: string; ticket: Ticket }) {
  const owner = useOwnerPrompt(slug);
  const may = useMay(slug);
  const reopen = useReopenTicket(slug);
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const name = ticket.display_id ?? ticket.id;
  const why = reason.trim();

  function start() {
    owner.withKey(() => {
      reopen.reset();
      setReason("");
      setOpen(true);
    });
  }

  if (!may.admin) {
    return (
      <p role="note" className="text-sm text-muted-foreground">
        This ticket is closed. A Project Admin can reopen it.
      </p>
    );
  }

  return (
    <div role="note" className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
      {owner.signedIn ? (
        <p>This ticket is closed.</p>
      ) : (
        <p>
          This ticket is closed. Reopening it needs an owner API key:{" "}
          <code className="font-mono text-xs">hadron reopen {name} --reason="..."</code>
        </p>
      )}
      <Button variant="outline" size="sm" onClick={start}>
        Reopen...
      </Button>

      <OwnerKeyDialog {...owner.prompt} />

      <Dialog open={open} onOpenChange={(next) => (next || !reopen.isPending) && setOpen(next)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Reopen {name}?</DialogTitle>
            <DialogDescription>
              "{ticket.title}" returns to ready, loses its assignment and blocks again whatever waits
              on it. The reason is written to its log.
            </DialogDescription>
          </DialogHeader>
          <div>
            <label htmlFor="reopen-reason" className="mb-1 block text-sm font-medium">
              Reason (required)
            </label>
            <Textarea
              id="reopen-reason"
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              rows={3}
              placeholder="Why is this ticket open again?"
            />
          </div>
          {reopen.error && (
            <p role="alert" className="whitespace-pre-wrap break-words text-sm text-status-error">
              {reopen.error.message}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setOpen(false)} disabled={reopen.isPending}>
              Keep closed
            </Button>
            {owner.ready ? (
              <Button
                disabled={why === "" || reopen.isPending}
                onClick={() => reopen.mutate({ ticketId: ticket.id, reason: why }, { onSuccess: () => setOpen(false) })}
              >
                {reopen.isPending ? "Reopening..." : "Reopen ticket"}
              </Button>
            ) : (
              <Button onClick={() => owner.withKey(() => reopen.reset())}>Enter the owner key</Button>
            )}
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
