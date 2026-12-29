import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { OwnerKeyDialog } from "@/components/shared/owner-key";
import { useOwnerPrompt } from "@/hooks/use-owner-key";
import { useMay } from "@/hooks/use-role";

// AgentCapEditor lets the owner change an agent cap: a lane's, or the
// project's default for new lanes. Change asks for the owner key first; the
// number is then sent with it, and the server's refusal is shown as it is.
// A signed-in Project Admin needs no key, and nobody below that is offered it.
// The range (1 to 100) is the server's rule and is not repeated here.
export function AgentCapEditor({
  slug,
  what,
  current,
  save,
}: {
  slug: string;
  // What the cap belongs to, for the field's name: "lane HDN-L2", "new lanes".
  what: string;
  current: number;
  // Sends the new cap with the owner key; rejects with the server's refusal.
  save: (cap: number) => Promise<unknown>;
}) {
  const owner = useOwnerPrompt(slug);
  const may = useMay(slug);
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const cap = Number(text);
  const sendable = text.trim() !== "" && Number.isInteger(cap) && cap !== current;

  function open() {
    owner.withKey(() => {
      setText(String(current));
      setError("");
      setEditing(true);
    });
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    // The submit is the dialog's own: it must not save a form around it.
    event.stopPropagation();
    if (!sendable || saving) return;
    setSaving(true);
    setError("");
    try {
      await save(cap);
      setEditing(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : "The cap could not be changed.");
    } finally {
      setSaving(false);
    }
  }

  if (!may.admin) return null;

  return (
    <>
      {editing ? (
        <form onSubmit={submit} className="mt-1 flex flex-wrap items-center gap-2">
          <Input
            type="number"
            inputMode="numeric"
            min={1}
            step={1}
            className="w-24"
            aria-label={`Agent cap of ${what}`}
            value={text}
            onChange={(e) => setText(e.target.value)}
            autoFocus
          />
          <Button type="submit" size="sm" disabled={!sendable || saving}>
            {saving ? "Saving..." : "Save cap"}
          </Button>
          <Button type="button" size="sm" variant="ghost" onClick={() => setEditing(false)} disabled={saving}>
            Cancel
          </Button>
          {error && (
            <p role="alert" className="w-full whitespace-pre-wrap break-words text-sm text-status-error">
              {error}
            </p>
          )}
        </form>
      ) : (
        <Button type="button" variant="outline" size="sm" onClick={open} aria-label={`Change the agent cap of ${what}`}>
          Change...
        </Button>
      )}
      <OwnerKeyDialog {...owner.prompt} />
    </>
  );
}
