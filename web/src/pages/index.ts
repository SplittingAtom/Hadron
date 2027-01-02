import type { ComponentType } from "react";
import { loadMarkdown } from "@/lib/markdown-part";
import { pagePart } from "@/lib/page-parts";

// The pages that are fetched when they are first shown. The layouts and the
// sign-in pages are in the first load. A page opened before the others are
// here costs one request more, so nothing else imports a page's file.

/** What loadWhenIdle fetches, in this order. */
export const otherParts: (() => Promise<unknown>)[] = [];

function page(fetchPage: () => Promise<ComponentType>): ComponentType {
  const part = pagePart(fetchPage);
  otherParts.push(part.load);
  return part.Page;
}

// The text is the page, so it waits for the renderer.
const withMarkdown = async (fetchPage: Promise<ComponentType>) => (await Promise.all([fetchPage, loadMarkdown()]))[0];
// The text is a part of the page: the renderer is asked for at the same time and not waited for.
const startingMarkdown = (fetchPage: Promise<ComponentType>) => {
  void loadMarkdown();
  return fetchPage;
};

export const ProjectListPage = page(() => import("./project-list").then((m) => m.ProjectListPage));
export const DashboardPage = page(() => import("./dashboard").then((m) => m.DashboardPage));
export const BoardPage = page(() => import("./board").then((m) => m.BoardPage));
export const TicketDetailPage = page(() =>
  startingMarkdown(import("./ticket-detail").then((m) => m.TicketDetailPage)),
);
export const SpecListPage = page(() => import("./spec-list").then((m) => m.SpecListPage));
export const SpecDetailPage = page(() => startingMarkdown(import("./spec-detail").then((m) => m.SpecDetailPage)));
export const LanesPage = page(() => import("./lanes").then((m) => m.LanesPage));
export const LaneDetailPage = page(() => import("./lane-detail").then((m) => m.LaneDetailPage));
export const DecisionsPage = page(() => import("./decisions").then((m) => m.DecisionsPage));
export const SubProjectsPage = page(() => import("./sub-projects").then((m) => m.SubProjectsPage));
export const BenchmarksPage = page(() => import("./benchmarks").then((m) => m.BenchmarksPage));
export const BenchmarkDetailPage = page(() => import("./benchmark-detail").then((m) => m.BenchmarkDetailPage));
export const NotesPage = page(() => import("./notes").then((m) => m.NotesPage));
export const ActivityPage = page(() => import("./activity").then((m) => m.ActivityPage));
export const AnalyticsPage = page(() => import("./analytics").then((m) => m.AnalyticsPage));
export const AgentActivityPage = page(() => import("./agent-activity").then((m) => m.AgentActivityPage));
export const SuggestionsPage = page(() => import("./suggestions").then((m) => m.SuggestionsPage));
export const NotFoundPage = page(() => import("./not-found").then((m) => m.NotFoundPage));
export const DocsPage = page(() => withMarkdown(import("./docs/docs-page").then((m) => m.DocsPage)));
export const OnboardingPage = page(() => withMarkdown(import("./onboarding").then((m) => m.OnboardingPage)));

// Not a page: the charts that a lane and the Lanes page show (components/telemetry/telemetry.tsx).
otherParts.push(() => import("@/components/telemetry/telemetry-view"));
