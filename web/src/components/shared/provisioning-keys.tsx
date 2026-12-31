import { useState } from "react";
import { KeyRound, Plus, Trash2 } from "lucide-react";
import { CopyButton, Pill } from "@/components/shared/api-keys";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useCreateProvisioningKey, useProvisioningKeys, useRevokeProvisioningKey } from "@/hooks/use-provisioning-keys";
import { expiryFromDateInput, formatDate, isKeyExpired, todayDateInput } from "@/lib/api-keys";
import type { ProvisioningKeyWithSecret } from "@/lib/types";

// The keys for scripts that set up projects. Only a Hadron Admin has them.

function ProvisioningKeys() {
  const { data: keys, error } = useProvisioningKeys();
  const create = useCreateProvisioningKey();
  const revoke = useRevokeProvisioningKey();
  const [name, setName] = useState("");
  const [expiry, setExpiry] = useState("");
  const [asked, setAsked] = useState<string | null>(null);
  // The key that was just made, whose secret is shown this once.
  const [made, setMade] = useState<ProvisioningKeyWithSecret | null>(null);
  const failed = error ?? create.error ?? revoke.error;

  function submit() {
    if (name.trim() === "" || create.isPending) return;
    create.mutate(
      { name: name.trim(), expires_at: expiryFromDateInput(expiry) },
      {
        onSuccess: (key) => {
          setMade(key);
          setName("");
          setExpiry("");
        },
      },
    );
  }

  function confirm(id: string) {
    revoke.mutate(id, {
      onSuccess: () => {
        setAsked(null);
        if (made?.id === id) setMade(null);
      },
    });
  }

  return (
    // min-w-0: a dialog is a grid, and a long key name would widen it.
    <div className="min-w-0 space-y-4">
      {!keys && !error && <p className="text-xs text-muted-foreground">Loading keys…</p>}
      {keys?.length === 0 && <p className="text-sm text-muted-foreground">There are no provisioning keys.</p>}
      <ul className="space-y-2">
        {keys?.map((k) => {
          const expired = isKeyExpired(k);
          return (
            <li key={k.id} className="rounded-md border p-3">
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0 text-xs text-muted-foreground">
                  <div className="flex items-center gap-2">
                    <p className="truncate text-sm font-medium text-foreground">{k.name}</p>
                    {expired && <Pill tone="danger">expired</Pill>}
                  </div>
                  <p className="truncate font-mono">{k.key_prefix}…</p>
                  <p className="mt-0.5">
                    Created {formatDate(k.created_at)}
                    {k.created_by_name && ` by ${k.created_by_name}`}
                    {" · "}
                    {k.last_used_at ? `last used ${formatDate(k.last_used_at)}` : "never used"}
                    {" · "}
                    {k.expires_at ? `${expired ? "expired" : "expires"} ${formatDate(k.expires_at)}` : "no expiry"}
                  </p>
                </div>
                <div className="flex shrink-0 gap-1">
                  {asked === k.id ? (
                    <>
                      <Button variant="ghost" size="sm" onClick={() => setAsked(null)}>
                        Cancel
                      </Button>
                      <Button variant="destructive" size="sm" disabled={revoke.isPending} onClick={() => confirm(k.id)}>
                        {revoke.isPending ? "Revoking…" : "Revoke"}
                      </Button>
                    </>
                  ) : (
                    <Button
                      variant="outline"
                      size="sm"
                      title="Revoke key"
                      aria-label={`Revoke ${k.name}`}
                      onClick={() => {
                        revoke.reset();
                        setAsked(k.id);
                      }}
                    >
                      <Trash2 className="h-4 w-4" />
                    </Button>
                  )}
                </div>
              </div>
              {made?.id === k.id && (
                <div className="mt-3 space-y-1">
                  <div className="flex items-center gap-2">
                    <code className="min-w-0 flex-1 overflow-x-auto rounded-md bg-muted px-2 py-1.5 font-mono text-xs">
                      {made.provisioning_key}
                    </code>
                    <CopyButton text={made.provisioning_key} label="Copy the key" />
                  </div>
                  <p className="text-xs text-muted-foreground">
                    Copy this now. It cannot be shown again. Keep it where the script keeps its secrets.
                  </p>
                </div>
              )}
            </li>
          );
        })}
      </ul>
      <form
        className="flex flex-wrap items-start gap-2"
        aria-label="Create a provisioning key"
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <Input
          className="min-w-48 flex-1"
          aria-label="Name of the provisioning key"
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Name (e.g. workspace setup)"
          maxLength={100}
        />
        <Input
          className="w-40"
          type="date"
          aria-label="Expires on"
          title="Expires on (optional)"
          value={expiry}
          min={todayDateInput()}
          onChange={(e) => setExpiry(e.target.value)}
        />
        <Button type="submit" disabled={name.trim() === "" || create.isPending}>
          <Plus className="mr-1 h-4 w-4" />
          {create.isPending ? "Creating…" : "Create Key"}
        </Button>
      </form>
      <p className="text-xs text-muted-foreground">Without a date the key works until it is revoked.</p>
      {failed && (
        <p role="alert" className="text-sm text-destructive">
          {failed.message}
        </p>
      )}
    </div>
  );
}

export function ProvisioningKeysDialog() {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" title="Keys for scripts that set up projects">
          <KeyRound className="mr-2 h-4 w-4" />
          Provisioning Keys
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Provisioning Keys</DialogTitle>
          <DialogDescription>
            For a script that sets up projects. Such a key creates projects, each with its first API key, and
            revokes the keys it made. It cannot read or change any project. Revoking it leaves its projects and
            their keys as they are.
          </DialogDescription>
        </DialogHeader>
        <ProvisioningKeys />
      </DialogContent>
    </Dialog>
  );
}
