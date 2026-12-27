import { useRef, useState, type FormEvent } from "react";
import { KeyRound } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useOwnerKey } from "@/hooks/use-owner-key";
import { ownerKey } from "@/lib/api";
import { forgetOwnerKey, OWNER_KEY_IDLE_MS } from "@/lib/owner-key";
import { pill } from "@/lib/tones";
import { cn } from "@/lib/utils";

const idleMinutes = OWNER_KEY_IDLE_MS / 60_000;

// OwnerKeyDialog asks the owner for the project's owner key, has the server
// check it, and holds it for the tab when it is an owner key (lib/owner-key).
//
// The key is typed into a password field that React does not control: its
// value is read once, on submit, handed to the API client and wiped from the
// field. It is never put in state, shown, logged or placed in a message, and
// a key the server refuses is not kept.
export function OwnerKeyDialog({
  slug,
  open,
  onOpenChange,
  onHeld,
}: {
  slug: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  // Called once the server has accepted the key and it is held.
  onHeld?: () => void;
}) {
  const field = useRef<HTMLInputElement>(null);
  const [checking, setChecking] = useState(false);
  const [refusal, setRefusal] = useState("");

  function change(next: boolean) {
    if (!next) setRefusal("");
    onOpenChange(next);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    const input = field.current;
    if (!input || checking) return;
    const entered = input.value;
    input.value = "";
    setRefusal("");
    setChecking(true);
    try {
      await ownerKey.enter(slug, entered);
      onHeld?.();
    } catch (err) {
      // Every message enter() throws is written without the key.
      setRefusal(err instanceof Error ? err.message : "The key could not be checked.");
      input.focus();
    } finally {
      setChecking(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={change}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Enter the owner key</DialogTitle>
          <DialogDescription>
            This action is the project owner's. The server allows it only with an owner API key
            of this project, and refuses an agent key.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="space-y-3" autoComplete="off">
          <div>
            <label htmlFor="owner-key" className="mb-1 block text-sm font-medium">
              Owner key
            </label>
            <Input
              ref={field}
              id="owner-key"
              name="hadron-owner-key"
              type="password"
              autoComplete="off"
              autoCapitalize="off"
              autoCorrect="off"
              spellCheck={false}
              data-1p-ignore
              data-lpignore="true"
              autoFocus
              aria-describedby="owner-key-holding"
            />
          </div>
          <ul id="owner-key-holding" className="list-disc space-y-1 pl-5 text-xs text-muted-foreground">
            <li>The server checks the key now. A key that is not an owner key is refused here and not kept.</li>
            <li>
              The key is kept in this tab's memory only and is never saved in the browser. It is forgotten
              when you reload or close the tab, after {idleMinutes} minutes without use, or when you
              choose <strong>Forget the key</strong> at the top of the page.
            </li>
            <li>It is sent only to this Hadron server, and only with the actions that need it.</li>
            <li>On a shared computer, decline if the browser offers to save it, and forget the key when you are done.</li>
          </ul>
          {refusal && (
            <p role="alert" className="whitespace-pre-wrap break-words text-sm text-status-error">
              {refusal}
            </p>
          )}
          <div className="flex justify-end gap-2 pt-1">
            <Button type="button" variant="ghost" onClick={() => change(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={checking}>
              {checking ? "Checking..." : "Use this key"}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

// OwnerKeyIndicator is shown in the project's header for as long as the tab
// holds an owner key, with the control that forgets it. It names the key and
// never shows it.
export function OwnerKeyIndicator({ slug }: { slug: string }) {
  const key = useOwnerKey(slug);
  if (!key) return null;
  return (
    <div role="status" aria-label="Owner key" className="flex items-center gap-1">
      <span
        className={cn("flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium", pill.violet)}
        title={`This tab holds the owner key "${key.name}" until you reload, forget it, or ${idleMinutes} minutes pass without use.`}
      >
        <KeyRound aria-hidden className="h-3.5 w-3.5" />
        Owner key held: {key.name}
      </span>
      <Button variant="outline" size="sm" onClick={() => forgetOwnerKey(slug)}>
        Forget the key
      </Button>
    </div>
  );
}
