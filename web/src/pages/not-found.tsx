import { Link, useParams } from "react-router-dom";
import { Atom, SearchX } from "lucide-react";
import { usePageTitle } from "@/hooks/use-page-title";
import { EmptyState } from "@/components/shared/empty-state";

// What an address without a page shows. In a project it stands under the
// project's own header, and elsewhere under the way back.
export function NotFoundPage() {
  usePageTitle("Page not found");
  const { slug } = useParams<{ slug: string }>();
  return (
    <div className={slug ? undefined : "mx-auto max-w-4xl px-4 py-12 sm:px-6"}>
      {!slug && (
        <Link to="/projects" className="mb-8 inline-flex items-center gap-2 font-display text-lg font-bold">
          <Atom className="h-6 w-6 text-primary" />
          Hadron
        </Link>
      )}
      <EmptyState
        icon={SearchX}
        title="There is no page at this address"
        description="The link may be old or mistyped."
      />
      <p className="mt-4 text-center text-sm">
        <Link to="/projects" className="text-primary hover:underline">
          All projects
        </Link>
      </p>
    </div>
  );
}
