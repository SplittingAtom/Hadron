import { Routes, Route, Navigate } from "react-router-dom";
import {
  ProjectListPage,
  DashboardPage,
  SpecListPage,
  SpecDetailPage,
  BoardPage,
  BenchmarksPage,
  BenchmarkDetailPage,
  SubProjectsPage,
  TicketDetailPage,
  ActivityPage,
  AgentActivityPage,
  AnalyticsPage,
  DecisionsPage,
  LanesPage,
  LaneDetailPage,
  NotesPage,
  NotFoundPage,
  OnboardingPage,
  SuggestionsPage,
  DocsPage,
} from "@/pages";
import { ProjectLayout } from "@/pages/project-layout";
import { DocsLayout } from "@/pages/docs/docs-layout";
import { SignInPage, SignInWhereRequired, SignedInPage } from "@/pages/sign-in";
import { PageArea } from "@/components/shared/page-area";
import { PageLoading } from "@/components/shared/page-loading";
import { SessionEnded } from "@/components/shared/session-ended";
import { UpdateNotice } from "@/components/shared/update-notice";
import { WhatsNew } from "@/components/shared/whats-new";
import { useOtherPagesWhenIdle } from "@/hooks/use-other-pages";

export function App() {
  useOtherPagesWhenIdle();
  return (
    <div className="min-h-screen bg-background">
      <PageArea>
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
              <Route path="benchmarks" element={<BenchmarksPage />} />
              <Route path="benchmarks/:benchmarkRef" element={<BenchmarkDetailPage />} />
              <Route path="notes" element={<NotesPage />} />
              <Route path="*" element={<NotFoundPage />} />
            </Route>
          </Route>
          <Route path="*" element={<NotFoundPage />} />
        </Routes>
      </PageArea>
      {/* Outside the area, so that they stay when a page cannot be shown. */}
      <PageLoading />
      <WhatsNew />
      <UpdateNotice />
      <SessionEnded />
    </div>
  );
}
