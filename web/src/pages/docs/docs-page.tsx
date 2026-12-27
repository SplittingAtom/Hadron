import { useLocation } from "react-router-dom";
import { Markdown } from "@/components/shared/markdown";
import { docsIndex, onboarding, specsAndTickets, analytics, lanes } from "./content";

const pages: Record<string, string> = {
  "/docs": docsIndex,
  "/docs/onboarding": onboarding,
  "/docs/specs-and-tickets": specsAndTickets,
  "/docs/lanes": lanes,
  "/docs/analytics": analytics,
};

export function DocsPage() {
  const { pathname } = useLocation();
  const content = pages[pathname] ?? docsIndex;

  return (
    <div className="mx-auto max-w-3xl">
      <Markdown>{content}</Markdown>
    </div>
  );
}
