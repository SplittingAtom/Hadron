import { Link, Navigate, Outlet, useLocation, useSearchParams } from "react-router-dom";
import { Atom } from "lucide-react";
import { usePageTitle } from "@/hooks/use-page-title";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { PageArea } from "@/components/shared/page-area";
import { Loading } from "@/components/shared/loading";
import { useMe } from "@/hooks/use-session";
import { signInAddress } from "@/lib/session";

// Why the person is here, by the code the server sends them with.
const REASON: Record<string, { title: string; text: string[] }> = {
  refused: {
    title: "You do not have access to Hadron",
    text: [
      "You signed in, but your Catalyst account is not in a group that may use Hadron. Ask your Catalyst administrator to add you to the Hadron users group, then sign in again.",
      "If you meant to use another account, sign out of Catalyst first.",
    ],
  },
  expired: {
    title: "That sign-in was not finished",
    text: ["It took too long, was already used, or started in another browser. Sign in again."],
  },
  cancelled: { title: "Sign-in was cancelled", text: ["Nothing was changed. Sign in when you are ready."] },
  unavailable: {
    title: "Catalyst is not answering",
    text: ["Hadron signs you in with your Catalyst account and cannot reach Catalyst right now. Try again in a few minutes."],
  },
  failed: { title: "Something went wrong", text: ["Hadron could not sign you in. Try again; if it keeps happening, tell whoever runs Hadron."] },
  signed_out: { title: "You are signed out", text: ["You may still be signed in to Catalyst in this browser."] },
};

const WELCOME = { title: "Sign in to Hadron", text: ["Hadron uses your Catalyst account."] };

/** Where a person signs in, and where the server sends one it could not sign in. */
export function SignInPage() {
  const { data: me, isLoading } = useMe();
  const [params] = useSearchParams();
  const code = params.get("problem") ?? "";
  const { title, text } = Object.hasOwn(REASON, code) ? REASON[code] : WELCOME;

  if (isLoading) return <Loading message="Loading..." />;
  // Nobody signs in here, or this person already has.
  if (me?.sign_in === "off" || (me?.user && code === "")) return <Navigate to="/projects" replace />;

  return (
    <Message title={title} text={text}>
      <Button asChild className="w-full">
        <a href={signInAddress("/projects")}>Sign in with Catalyst</a>
      </Button>
    </Message>
  );
}

/**
 * The pages that show data. Where sign-in is required, somebody who has not
 * signed in is asked to in their place, and comes back to the page they opened.
 */
export function SignInWhereRequired() {
  const { data: me } = useMe();
  const { pathname, search } = useLocation();
  if (me?.sign_in !== "required" || me.user) {
    // An area of its own: who is signed in is asked while the page's part is on its way, not after it.
    return (
      <PageArea>
        <Outlet />
      </PageArea>
    );
  }
  return (
    <Message title={WELCOME.title} text={WELCOME.text}>
      <Button asChild className="w-full">
        <a href={signInAddress(pathname + search)}>Sign in with Catalyst</a>
      </Button>
    </Message>
  );
}

/** The tab opened to sign in again ends here; the page the person left goes on by itself. */
export function SignedInPage() {
  return (
    <Message title="You are signed in" text={["Go back to the tab you were working in. You can close this one."]}>
      <Button variant="outline" asChild className="w-full">
        <Link to="/projects">Go to projects</Link>
      </Button>
    </Message>
  );
}

function Message({ title, text, children }: { title: string; text: string[]; children: React.ReactNode }) {
  usePageTitle(title);
  return (
    <main className="mx-auto flex min-h-screen max-w-md flex-col justify-center px-6 py-12">
      <Card>
        <CardHeader>
          <p className="flex items-center gap-2 font-display text-lg font-bold">
            <Atom className="h-6 w-6 text-primary" aria-hidden="true" />
            Hadron
          </p>
          <h1 className="text-xl font-semibold">{title}</h1>
        </CardHeader>
        <CardContent className="space-y-4">
          {text.map((paragraph) => (
            <p key={paragraph} className="text-sm">
              {paragraph}
            </p>
          ))}
          {children}
        </CardContent>
      </Card>
    </main>
  );
}
