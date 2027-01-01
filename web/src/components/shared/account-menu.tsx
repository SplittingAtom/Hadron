import { useState } from "react";
import { useLocation } from "react-router-dom";
import { CircleUser, LogIn, LogOut } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useMe } from "@/hooks/use-session";
import { account } from "@/lib/api";
import { signInAddress } from "@/lib/session";
import type { SiteRole } from "@/lib/types";

const ROLE: Record<SiteRole, string> = { admin: "Hadron Admin", user: "Hadron User" };

/**
 * Who is signed in, with a way out, or a way in when nobody is. It shows
 * nothing on a server where people do not sign in.
 */
export function AccountMenu({ leave = (to: string) => window.location.assign(to) }: { leave?: (to: string) => void }) {
  const { data: me } = useMe();
  const { pathname, search } = useLocation();
  const [failed, setFailed] = useState(false);

  if (!me || me.sign_in === "off") return null;
  if (!me.user) {
    return (
      <Button variant="ghost" size="sm" asChild>
        <a href={signInAddress(pathname + search)}>
          <LogIn className="mr-2 h-4 w-4" aria-hidden="true" />
          Sign in
        </a>
      </Button>
    );
  }

  const { display_name, email, site_role } = me.user;
  const name = display_name || email;

  async function signOut() {
    setFailed(false);
    try {
      await account.signOut();
    } catch {
      setFailed(true);
      return;
    }
    // A new page, so nothing read as this person stays in memory.
    leave("/sign-in?problem=signed_out");
  }

  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="sm" aria-label={`Account: ${name}, ${ROLE[site_role]}`}>
          <CircleUser className="h-4 w-4 sm:mr-2" aria-hidden="true" />
          <span className="max-w-40 truncate max-sm:sr-only">{name}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-w-72">
        <DropdownMenuLabel>
          <span className="block truncate">{name}</span>
          {name !== email && <span className="block truncate text-xs font-normal">{email}</span>}
          <span className="block text-xs font-normal">{ROLE[site_role]}</span>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          onSelect={(event) => {
            event.preventDefault(); // stays open, to say so when it fails
            void signOut();
          }}
        >
          <LogOut className="mr-2 h-4 w-4" aria-hidden="true" />
          {failed ? "Could not sign out. You are still signed in. Try again" : "Sign out"}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
