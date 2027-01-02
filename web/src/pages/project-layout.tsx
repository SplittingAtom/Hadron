import { Outlet, NavLink, useLocation, useParams, Link } from "react-router-dom";
import { useProject } from "@/hooks/use-projects";
import { useBenchmarkSummary } from "@/hooks/use-benchmarks";
import { useDecisions } from "@/hooks/use-decisions";
import { useLanes } from "@/hooks/use-lanes";
import { useMay } from "@/hooks/use-role";
import { Badge } from "@/components/ui/badge";
import { keepsNotes } from "@/lib/project-settings";
import { pill } from "@/lib/tones";
import { ThemeToggle } from "@/components/shared/theme-toggle";
import { ApiKeysDialog } from "@/components/shared/api-keys";
import { AccountMenu } from "@/components/shared/account-menu";
import { WhatsNewButton } from "@/components/shared/whats-new";
import { OwnerKeyIndicator } from "@/components/shared/owner-key";
import { ScrollRow } from "@/components/shared/scroll-row";
import { PageArea } from "@/components/shared/page-area";
import { ArchivedNotice } from "@/components/shared/project-archive";
import { ProjectSettingsDialog } from "@/components/shared/project-settings-dialog";
import {
  LayoutDashboard,
  FileText,
  Gauge,
  Columns3,
  Activity,
  BarChart3,
  FolderTree,
  Atom,
  BookOpen,
  Lightbulb,
  Radio,
  MessageCircleQuestion,
  StickyNote,
  Waves,
} from "lucide-react";

const navItems = [
  { to: "", icon: LayoutDashboard, label: "Dashboard", end: true },
  { to: "specs", icon: FileText, label: "Specs" },
  { to: "board", icon: Columns3, label: "Board" },
  { to: "lanes", icon: Waves, label: "Lanes" },
  { to: "sub-projects", icon: FolderTree, label: "Sub-Projects" },
  { to: "decisions", icon: MessageCircleQuestion, label: "Decisions" },
  { to: "benchmarks", icon: Gauge, label: "Benchmarks" },
  { to: "notes", icon: StickyNote, label: "Notes" },
  { to: "activity", icon: Activity, label: "Activity" },
  { to: "analytics", icon: BarChart3, label: "Analytics" },
];

export function ProjectLayout() {
  const { slug } = useParams<{ slug: string }>();
  const { pathname } = useLocation();
  const { data: project } = useProject(slug!);
  const may = useMay(slug!);
  // The questions waiting for the owner, counted on the Decisions tab.
  const { data: openQuestions } = useDecisions(slug!, { status: "open" });
  const waiting = openQuestions?.length ?? 0;
  // What the Benchmarks page lists, by the server's one rule for it.
  const aboutBenchmarks = useBenchmarkSummary(slug!).data?.waiting.length ?? 0;
  // A lane is at its gate exactly while the gate waits for the owner; they
  // are counted on the Lanes tab.
  const { data: lanesAtGate } = useLanes(slug!, { status: "at_gate" });
  const gatesWaiting = lanesAtGate?.length ?? 0;

  return (
    <div className="flex min-h-screen flex-col">
      {/* Header */}
      <header className="border-b bg-card">
        <div className="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-x-6 gap-y-1 px-4 py-2 sm:px-6 sm:py-3">
          <div className="flex min-w-0 flex-1 basis-64 items-center gap-3">
            <Link to="/projects" className="flex shrink-0 items-center gap-2 font-display text-lg font-bold pointer-coarse:min-h-10">
              <Atom className="h-6 w-6 text-primary" />
              Hadron
            </Link>
            {project && (
              <>
                <span className="text-muted-foreground">/</span>
                <span title={project.name} className="line-clamp-2 min-w-0 font-semibold [overflow-wrap:anywhere]">
                  {project.name}
                </span>
              </>
            )}
          </div>
          <div className="-mx-2 flex flex-wrap items-center gap-x-1 sm:mx-0 sm:gap-2">
            <OwnerKeyIndicator slug={slug!} />
            <Link
              to="/activity"
              title="Agent activity across all projects"
              className="flex items-center justify-center gap-1 rounded-md px-3 py-2 text-sm text-muted-foreground hover:bg-accent hover:text-foreground pointer-coarse:min-h-10 pointer-coarse:min-w-10"
            >
              <Radio className="h-4 w-4" />
              <span className="max-sm:sr-only">Live</span>
            </Link>
            <Link to="/suggestions" title="Suggestions" className="flex items-center justify-center gap-1 rounded-md px-3 py-2 text-sm text-muted-foreground hover:bg-accent hover:text-foreground pointer-coarse:min-h-10 pointer-coarse:min-w-10">
              <Lightbulb className="h-4 w-4" />
              <span className="max-sm:sr-only">Suggestions</span>
            </Link>
            <Link to="/docs" title="Docs" className="flex items-center justify-center gap-1 rounded-md px-3 py-2 text-sm text-muted-foreground hover:bg-accent hover:text-foreground pointer-coarse:min-h-10 pointer-coarse:min-w-10">
              <BookOpen className="h-4 w-4" />
              <span className="max-sm:sr-only">Docs</span>
            </Link>
            <WhatsNewButton />
            <ThemeToggle />
            <AccountMenu />
            {project && may.keys && <ApiKeysDialog project={project} />}
            {project && may.admin && <ProjectSettingsDialog project={project} />}
          </div>
        </div>

        {/* Navigation tabs */}
        <nav aria-label="Project" className="mx-auto max-w-7xl sm:px-6">
          <ScrollRow current={pathname}>
            <div className="flex xl:gap-1">
              {navItems.filter((item) => item.to !== "notes" || keepsNotes(project?.settings)).map((item) => (
                <NavLink
                  key={item.label}
                  to={item.to}
                  end={item.end}
                  className={({ isActive }) =>
                    `flex shrink-0 items-center gap-2 border-b-2 px-3 py-2.5 whitespace-nowrap lg:gap-1.5 lg:px-2.5 xl:gap-2 xl:px-4 text-sm font-medium transition-colors ${
                      isActive
                        ? "border-primary text-foreground"
                        : "border-transparent text-muted-foreground hover:text-foreground"
                    }`
                  }
                >
                  <item.icon className="h-4 w-4" />
                  {item.label}
                  {item.to === "decisions" && waiting > 0 && (
                    <Badge
                      variant="secondary"
                      className={pill.attention}
                      aria-label={`${waiting} open ${waiting === 1 ? "question" : "questions"}`}
                    >
                      {waiting}
                    </Badge>
                  )}
                  {item.to === "benchmarks" && aboutBenchmarks > 0 && (
                    <Badge
                      variant="secondary"
                      className={pill.attention}
                      aria-label={`${aboutBenchmarks} about benchmarks ${aboutBenchmarks === 1 ? "waits" : "wait"} for the owner`}
                    >
                      {aboutBenchmarks}
                    </Badge>
                  )}
                  {item.to === "lanes" && gatesWaiting > 0 && (
                    <Badge
                      variant="secondary"
                      className={pill.attention}
                      aria-label={`${gatesWaiting} ${gatesWaiting === 1 ? "gate" : "gates"} awaiting the owner`}
                    >
                      {gatesWaiting}
                    </Badge>
                  )}
                </NavLink>
              ))}
            </div>
          </ScrollRow>
        </nav>
      </header>

      {/* Content */}
      <main className="mx-auto w-full max-w-7xl flex-1 px-4 py-6 sm:px-6">
        {project?.archived_at && <ArchivedNotice project={project} />}
        <PageArea>
          <Outlet />
        </PageArea>
      </main>
    </div>
  );
}
