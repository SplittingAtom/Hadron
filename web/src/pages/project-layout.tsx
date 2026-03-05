import { Outlet, NavLink, useParams, Link } from "react-router-dom";
import { useProject } from "@/hooks/use-projects";
import {
  LayoutDashboard,
  FileText,
  Columns3,
  Activity,
  BarChart3,
  FolderTree,
  Settings,
  Atom,
} from "lucide-react";

const navItems = [
  { to: "", icon: LayoutDashboard, label: "Dashboard", end: true },
  { to: "specs", icon: FileText, label: "Specs" },
  { to: "board", icon: Columns3, label: "Board" },
  { to: "sub-projects", icon: FolderTree, label: "Sub-Projects" },
  { to: "activity", icon: Activity, label: "Activity" },
  { to: "analytics", icon: BarChart3, label: "Analytics" },
];

export function ProjectLayout() {
  const { slug } = useParams<{ slug: string }>();
  const { data: project } = useProject(slug!);

  return (
    <div className="flex min-h-screen flex-col">
      {/* Header */}
      <header className="border-b bg-card">
        <div className="mx-auto flex max-w-7xl items-center justify-between px-6 py-3">
          <div className="flex items-center gap-3">
            <Link to="/projects" className="flex items-center gap-2 text-lg font-bold">
              <Atom className="h-6 w-6" />
              Hadron
            </Link>
            {project && (
              <>
                <span className="text-muted-foreground">/</span>
                <span className="font-semibold">{project.name}</span>
              </>
            )}
          </div>
          <button className="rounded-md p-2 hover:bg-accent">
            <Settings className="h-5 w-5 text-muted-foreground" />
          </button>
        </div>

        {/* Navigation tabs */}
        <nav className="mx-auto max-w-7xl px-6">
          <div className="flex gap-1">
            {navItems.map((item) => (
              <NavLink
                key={item.label}
                to={item.to}
                end={item.end}
                className={({ isActive }) =>
                  `flex items-center gap-2 border-b-2 px-4 py-2.5 text-sm font-medium transition-colors ${
                    isActive
                      ? "border-primary text-foreground"
                      : "border-transparent text-muted-foreground hover:text-foreground"
                  }`
                }
              >
                <item.icon className="h-4 w-4" />
                {item.label}
              </NavLink>
            ))}
          </div>
        </nav>
      </header>

      {/* Content */}
      <main className="mx-auto w-full max-w-7xl flex-1 px-6 py-6">
        <Outlet />
      </main>
    </div>
  );
}
