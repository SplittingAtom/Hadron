import { Outlet, NavLink, useParams, Link } from "react-router-dom";
import { useProject } from "@/hooks/use-projects";
import { ThemeToggle } from "@/components/shared/theme-toggle";
import { ProjectSettingsDialog } from "@/components/shared/project-settings-dialog";
import {
  LayoutDashboard,
  FileText,
  Columns3,
  Activity,
  BarChart3,
  FolderTree,
  Atom,
  BookOpen,
  Lightbulb,
  Radio,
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
            <Link to="/projects" className="flex items-center gap-2 font-display text-lg font-bold">
              <Atom className="h-6 w-6 text-primary" />
              Hadron
            </Link>
            {project && (
              <>
                <span className="text-muted-foreground">/</span>
                <span className="font-semibold">{project.name}</span>
              </>
            )}
          </div>
          <div className="flex items-center gap-2">
            <Link
              to="/activity"
              title="Agent activity across all projects"
              className="flex items-center gap-1 rounded-md px-3 py-2 text-sm text-muted-foreground hover:bg-accent hover:text-foreground"
            >
              <Radio className="h-4 w-4" />
              Live
            </Link>
            <Link to="/suggestions" className="flex items-center gap-1 rounded-md px-3 py-2 text-sm text-muted-foreground hover:bg-accent hover:text-foreground">
              <Lightbulb className="h-4 w-4" />
              Suggestions
            </Link>
            <Link to="/docs" className="flex items-center gap-1 rounded-md px-3 py-2 text-sm text-muted-foreground hover:bg-accent hover:text-foreground">
              <BookOpen className="h-4 w-4" />
              Docs
            </Link>
            <ThemeToggle />
            {project && <ProjectSettingsDialog project={project} />}
          </div>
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
