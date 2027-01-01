import { Routes, Route, Navigate } from "react-router-dom";
import { ProjectListPage } from "@/pages/project-list";
import { ProjectLayout } from "@/pages/project-layout";
import { DashboardPage } from "@/pages/dashboard";
import { SpecListPage } from "@/pages/spec-list";
import { SpecDetailPage } from "@/pages/spec-detail";
import { BoardPage } from "@/pages/board";
import { SubProjectsPage } from "@/pages/sub-projects";
import { TicketDetailPage } from "@/pages/ticket-detail";
import { ActivityPage } from "@/pages/activity";
import { AgentActivityPage } from "@/pages/agent-activity";
import { AnalyticsPage } from "@/pages/analytics";
import { DecisionsPage } from "@/pages/decisions";
import { LanesPage } from "@/pages/lanes";
import { LaneDetailPage } from "@/pages/lane-detail";
import { NotesPage } from "@/pages/notes";
import { OnboardingPage } from "@/pages/onboarding";
import { SuggestionsPage } from "@/pages/suggestions";
import { DocsLayout } from "@/pages/docs/docs-layout";
import { DocsPage } from "@/pages/docs/docs-page";
import { SignInPage, SignInWhereRequired, SignedInPage } from "@/pages/sign-in";
import { SessionEnded } from "@/components/shared/session-ended";
import { UpdateNotice } from "@/components/shared/update-notice";
import { WhatsNew } from "@/components/shared/whats-new";

export function App() {
  return (
    <div className="min-h-screen bg-background">
      <Routes>
        <Route path="/" element={<Navigate to="/projects" replace />} />
        <Route path="/onboarding" element={<OnboardingPage />} />
        <Route path="/sign-in" element={<SignInPage />} />
        <Route path="/signed-in" element={<SignedInPage />} />
        <Route path="/docs" element={<DocsLayout />}>
          <Route index element={<DocsPage />} />
          <Route path="onboarding" element={<DocsPage />} />
          <Route path="specs-and-tickets" element={<DocsPage />} />
          <Route path="lanes" element={<DocsPage />} />
          <Route path="analytics" element={<DocsPage />} />
        </Route>
        <Route element={<SignInWhereRequired />}>
          <Route path="/projects" element={<ProjectListPage />} />
          <Route path="/suggestions" element={<SuggestionsPage />} />
          <Route path="/activity" element={<AgentActivityPage />} />
          <Route path="/projects/:slug" element={<ProjectLayout />}>
            <Route index element={<DashboardPage />} />
            <Route path="specs" element={<SpecListPage />} />
            <Route path="specs/:specId" element={<SpecDetailPage />} />
            <Route path="board" element={<BoardPage />} />
            <Route path="sub-projects" element={<SubProjectsPage />} />
            <Route path="tickets/:ticketId" element={<TicketDetailPage />} />
            <Route path="activity" element={<ActivityPage />} />
            <Route path="analytics" element={<AnalyticsPage />} />
            <Route path="lanes" element={<LanesPage />} />
            <Route path="lanes/:laneId" element={<LaneDetailPage />} />
            <Route path="decisions" element={<DecisionsPage />} />
            <Route path="notes" element={<NotesPage />} />
          </Route>
        </Route>
      </Routes>
      <WhatsNew />
      <UpdateNotice />
      <SessionEnded />
    </div>
  );
}
