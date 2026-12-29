import { useCallback, useRef, useState, useSyncExternalStore } from "react";
import { useMe } from "@/hooks/use-session";
import { forgetOwnerKey, heldOwnerKey, subscribeOwnerKey, type HeldOwnerKey } from "@/lib/owner-key";

// What is held for the project: the key's name and listed prefix, never the
// secret. undefined when no key is held. It follows the key being entered,
// forgotten or timing out, wherever that happens on the page.
export function useOwnerKey(slug: string): HeldOwnerKey | undefined {
  return useSyncExternalStore(subscribeOwnerKey, () => heldOwnerKey(slug));
}

// For a control that starts an owner-only action. withKey runs `then` at once
// when a key is held; otherwise it opens the prompt for the key (the caller
// renders <OwnerKeyDialog {...prompt} />) and runs `then` when the server has
// accepted one. Closing the prompt without a key runs nothing. Somebody signed
// in needs no key: their role decides, and the prompt never opens.
export function useOwnerPrompt(slug: string) {
  const key = useOwnerKey(slug);
  const signedIn = Boolean(useMe().data?.user);
  const [open, setOpen] = useState(false);
  const pending = useRef<(() => void) | null>(null);

  const withKey = useCallback(
    (then: () => void) => {
      if (signedIn || heldOwnerKey(slug)) {
        then();
        return;
      }
      pending.current = then;
      setOpen(true);
    },
    [slug, signedIn],
  );

  const onOpenChange = useCallback((next: boolean) => {
    if (!next) pending.current = null;
    setOpen(next);
  }, []);

  const onHeld = useCallback(() => {
    const then = pending.current;
    pending.current = null;
    setOpen(false);
    then?.();
  }, []);

  const forget = useCallback(() => forgetOwnerKey(slug), [slug]);

  // ready: the action can be sent now.
  return { key, signedIn, ready: signedIn || key !== undefined, withKey, forget, prompt: { slug, open, onOpenChange, onHeld } };
}
