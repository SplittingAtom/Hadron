import { Outlet, NavLink, Link, useLocation } from "react-router-dom";
import { Atom, BookOpen, FileText, BarChart3, Rocket, Waves } from "lucide-react";
import { usePageTitle } from "@/hooks/use-page-title";
import { PageArea } from "@/components/shared/page-area";

const sidebarItems = [
  { to: "/docs", icon: BookOpen, label: "Overview", end: true },
  { to: "/docs/onboarding", icon: Rocket, label: "Getting Started" },
  { to: "/docs/specs-and-tickets", icon: FileText, label: "Specs & Tickets" },
  { to: "/docs/lanes", icon: Waves, label: "Lanes" },
  { to: "/docs/analytics", icon: BarChart3, label: "Analytics" },
];

export function DocsLayout() {
  const { pathname } = useLocation();
  const page = sidebarItems.slice(1).find((item) => pathname.startsWith(item.to));
  usePageTitle(page ? `${page.label} · Documentation` : "Documentation");
  return (
    <div className="flex min-h-screen flex-col">
      <header className="border-b bg-card">
        <div className="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-x-6 gap-y-1 px-4 py-3 sm:px-6">
          <div className="flex items-center gap-3">
            <Link to="/projects" className="flex items-center gap-2 text-lg font-bold">
              <Atom className="h-6 w-6" />
              Hadron
            </Link>
            <span className="text-muted-foreground">/</span>
            <span className="font-semibold">Documentation</span>
          </div>
          <Link to="/projects" className="flex items-center text-sm text-muted-foreground hover:text-foreground pointer-coarse:min-h-10">
            Back to App
          </Link>
        </div>
      </header>

      <div className="mx-auto flex w-full max-w-7xl flex-1 flex-col md:flex-row">
        <aside className="shrink-0 border-b px-2 py-2 md:w-56 md:border-r md:border-b-0 md:px-4 md:py-6">
          <nav aria-label="Documentation" className="flex flex-wrap gap-1 md:flex-col">
            {sidebarItems.map((item) => (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.end}
                className={({ isActive }) =>
                  `flex items-center gap-2 rounded-md px-3 py-2 text-sm font-medium transition-colors pointer-coarse:min-h-10 ${
                    isActive
                      ? "bg-accent text-foreground"
                      : "text-muted-foreground hover:bg-accent/50 hover:text-foreground"
                  }`
                }
              >
                <item.icon className="h-4 w-4" />
                {item.label}
              </NavLink>
            ))}
          </nav>
        </aside>

        <main className="min-w-0 flex-1 px-4 py-6 sm:px-8">
          <PageArea>
            <Outlet />
          </PageArea>
        </main>
      </div>
    </div>
  );
}
