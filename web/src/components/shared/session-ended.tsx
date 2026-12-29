import { useEffect } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useSessionEnded } from "@/hooks/use-session";
import { account } from "@/lib/api";
import { SIGNED_IN_PAGE, signInAddress } from "@/lib/session";

/**
 * Covers the page when the person's session has ended, until they are signed
 * in again. The page under it stays as it is, with whatever was typed.
 */
export function SessionEnded({ checkEvery = 2000 }: { checkEvery?: number }) {
  const ended = useSessionEnded();
  const client = useQueryClient();

  useEffect(() => {
    if (!ended) return;
    let stopped = false;
    async function look() {
      if (document.visibilityState === "hidden") return;
      const me = await account.me().catch(() => undefined);
      // account.me() has ended the wait of every read when somebody is there.
      if (me?.user && !stopped) client.setQueryData(["me"], me);
    }
    const timer = setInterval(look, checkEvery);
    window.addEventListener("focus", look);
    return () => {
      stopped = true;
      clearInterval(timer);
      window.removeEventListener("focus", look);
    };
  }, [ended, client, checkEvery]);

  return (
    <Dialog open={ended}>
      <DialogContent showCloseButton={false} className="z-[70]">
        <DialogHeader>
          <DialogTitle>Your session has ended</DialogTitle>
          <DialogDescription className="text-foreground">
            Sign in again to go on. It opens in a new tab, and this page stays as it is, with anything you typed.
          </DialogDescription>
        </DialogHeader>
        <Button asChild>
          <a href={signInAddress(SIGNED_IN_PAGE)} target="_blank" rel="opener">
            Sign in again (opens a new tab)
          </a>
        </Button>
      </DialogContent>
    </Dialog>
  );
}
