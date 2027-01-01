// @vitest-environment jsdom
import type { ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { listTickets, ticket, ticketsIn } from "@/test/fixtures";
import { note } from "@/test/note-fixtures";
import { gate, laneDetail, minutesAgo } from "@/test/lane-fixtures";
import { emptyTelemetry } from "@/test/telemetry-fixtures";
import { paginate, strictServer, type Call } from "@/test/strict-server";
import { session } from "@/lib/session";
import type { Decision, Project, ProjectRole } from "@/lib/types";
import { BoardPage } from "./board";
import { DashboardPage } from "./dashboard";
import { DecisionsPage } from "./decisions";
import { LaneDetailPage } from "./lane-detail";
import { LanesPage } from "./lanes";
import { NotesPage } from "./notes";
import { ProjectLayout } from "./project-layout";
import { SpecDetailPage } from "./spec-detail";
import { SpecListPage } from "./spec-list";
import { SubProjectsPage } from "./sub-projects";
import { SuggestionsPage } from "./suggestions";
import { TicketDetailPage } from "./ticket-detail";

// Every page that can change something, as each role and with nobody signed
// in. The buttons that change something are listed by the least role they
// take; a button that is on no list fails the test, so a new one is put on
// the right one. What a role may do is the server's rule (internal/policy).

const reads = [
  /^(What's new|Theme|Switch|Account|Toggle)/i, /^(Specs|Tickets)$/, /^(Search|Previous|Next|Show|Hide|Copy|Clear|Refresh)/,
];
const contributor = [
  "New Ticket", "Edit", "New Spec", "New Sub-Project", "Edit Backend", "Ask a question", "Add dependency", "Remove blocked by HDN-7",
  "Record answer", "Change the answer", "Accept: An idea", "Dismiss: An idea", "cancel", "backlog", "ready", "assigned", "in progress", "draft", "blocked",
  "Accept HDN-N1", "Edit HDN-N1", "Remove... HDN-N1", "Unpin HDN-N2", "Edit HDN-N2", "Remove... HDN-N2", "Restore HDN-N3",
];
// Everybody signed in has keys of their own; with nobody signed in the project's
// are in its settings.
const ownKeys = "API keys";
const admin = [
  "Project settings", "Delete", "Delete Backend", "approved", "Approve...", "Reject...", "Reopen...", "Change the agent cap of lane HDN-L2",
  "Erase... HDN-N1", "Erase... HDN-N2", "Erase... HDN-N3",
];

const at = minutesAgo(60);
const spec = {
  id: "s1", display_id: "HDN-S1", title: "A spec", description: "x", goals: [], architecture: "", acceptance_criteria: [],
  status: "review", author: "ada", created_at: at, updated_at: at,
};
const decision = (over: Partial<Decision>) =>
  ({ id: "d1", project_id: "p", key: "CR-1", question: "Which?", options: ["a", "b"], status: "open", asked_by: "x", created_at: at, updated_at: at, ...over }) as Decision;
const decisions = [decision({}), decision({ id: "d2", key: "CR-2", status: "decided", chosen: "a", decided_by: "ada", decided_at: at })];

const pages: [name: string, path: string, pattern: string, page: ReactElement][] = [
  ["dashboard", "", "", <DashboardPage />],
  ["board", "board", "board", <BoardPage />],
  ["spec list", "specs", "specs", <SpecListPage />],
  ["spec", "specs/s1", "specs/:specId", <SpecDetailPage />],
  ["ticket", "tickets/HDN-1", "tickets/:ticketId", <TicketDetailPage />],
  ["closed ticket", "tickets/HDN-2", "tickets/:ticketId", <TicketDetailPage />],
  ["sub-projects", "sub-projects", "sub-projects", <SubProjectsPage />],
  ["decisions", "decisions", "decisions", <DecisionsPage />],
  ["notes", "notes", "notes", <NotesPage />],
  ["lanes", "lanes", "lanes", <LanesPage />],
  ["lane at its gate", "lanes/HDN-L2?tab=gate", "lanes/:laneId", <LaneDetailPage />],
];

let client: QueryClient;
beforeEach(() => {
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  session.reset();
  vi.unstubAllGlobals();
});

type Who = ProjectRole | "nobody signed in" | "archived";

function open(who: Who, address: string, routes: ReactElement) {
  const project = {
    id: "p", name: "Demo", slug: "p", code: "HDN", default_branch: "main", created_at: at, updated_at: at,
    settings: { coordinator_notes: true },
    ...(who === "archived" ? { your_role: "admin", archived_at: at } : who !== "nobody signed in" && { your_role: who }),
  } as Project;
  const submitted = gate({ status: "submitted", round: 1, evidence: "x", submitted_by: "lead", submitted_at: at, items: [] });
  const lane = laneDetail({ status: "at_gate", gates: [submitted] });
  const dependencies = [{ ticket_id: "t7", display_id: "HDN-7", title: "First", status: "ready", direction: "blocked_by", blocking: true }];
  const server = strictServer({
    "GET /me":
      who === "nobody signed in"
        ? { sign_in: "off" }
        : { sign_in: "optional", user: { id: "u", email: "a@example.com", display_name: "Ada", site_role: "user" } },
    "GET /projects": ({ query }: Call) => paginate([project], query),
    "GET /projects/{slug}": project,
    "GET /projects/{slug}/analytics": {
      overview: { tickets_total: 1, tickets_by_status: [], specs_total: 1, specs_active: 1, specs_draft: 0, active_agents: 0, total_cost: 0, total_cost_by_type: [], weekly_cost: 0, weekly_cost_by_type: [], weekly_cost_by_day: [] },
      velocity: [], cost_by_type: [], cost_by_agent: [], agents: [], spec_progress: [], acceptance_rate: 0, total_done: 0, first_attempt_done: 0,
    },
    "GET /projects/{slug}/telemetry": emptyTelemetry({ scope: "project", lane: undefined }),
    "GET /projects/{slug}/tickets": listTickets(ticketsIn("ready", 2, 1)),
    "GET /projects/{slug}/tickets/count": { count: 0 },
    "GET /projects/{slug}/tickets/summary": { total: 2, by_status: { ready: 2 }, by_label: {} },
    "GET /projects/{slug}/tickets/{ticketID}": ({ params }: Call) =>
      ticket({ display_id: params.ticketID, status: params.ticketID === "HDN-2" ? "done" : "ready", dependencies: dependencies as never }),
    "GET /projects/{slug}/tickets/{ticketID}/log": ({ query }: Call) => paginate([], query),
    "GET /projects/{slug}/specs": ({ query }: Call) => paginate([spec], query),
    "GET /projects/{slug}/specs/{specID}": spec,
    "GET /projects/{slug}/specs/{specID}/tickets": [],
    "GET /projects/{slug}/sub-projects": ({ query }: Call) => paginate([{ id: "sp", name: "Backend", slug: "backend" }], query),
    "GET /projects/{slug}/decisions": ({ query }: Call) => paginate(decisions.filter((d) => !query.get("status") || d.status === query.get("status")), query),
    "GET /projects/{slug}/memories": [note(1), note(2, { status: "accepted", pinned: true }), note(3, { status: "removed" })],
    "GET /projects/{slug}/memories/counts": { unreviewed: 1, accepted: 1, removed: 1, pinned: 1, out_of_date: 0 },
    "GET /projects/{slug}/lanes": ({ query }: Call) => paginate([{ ...lane, waves: undefined, gates: undefined, deploys: undefined }], query),
    "GET /projects/{slug}/lanes/{laneID}": lane,
    "GET /projects/{slug}/lanes/{laneID}/telemetry": emptyTelemetry({ scope: "lane" }),
    "GET /projects/{slug}/runs": ({ query }: Call) => paginate([], query),
    "GET /suggestions": ({ query }: Call) =>
      paginate([{ id: "g1", project_id: "p", body: "An idea", author: "x", status: "open", created_at: at, updated_at: at, project_name: "Demo", project_slug: "p" }], query),
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[address]}>
        <Routes>{routes}</Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

async function buttons(server: ReturnType<typeof strictServer>) {
  await waitFor(() => {
    expect(server.calls.length).toBeGreaterThan(1);
    expect(client.isFetching()).toBe(0);
  });
  return screen
    .queryAllByRole("button")
    .map((b) => (b.getAttribute("aria-label") ?? b.textContent ?? "").trim() || b.title)
    .filter((name) => !reads.some((r) => r.test(name)));
}

const allowed: Record<Who, string[]> = {
  viewer: [ownKeys],
  archived: [],
  contributor: [...contributor, ownKeys],
  admin: [...contributor, ...admin, ownKeys],
  "nobody signed in": [...contributor, ...admin],
};

describe.each(Object.keys(allowed) as Who[])("as %s", (who) => {
  const seen = new Set<string>();

  it.each(pages)("%s offers what may be done", async (_name, path, pattern, page) => {
    const server = open(who, `/projects/p/${path}`,
      <Route path="/projects/:slug" element={<ProjectLayout />}>
        {pattern ? <Route path={pattern} element={page} /> : <Route index element={page} />}
      </Route>);
    const offered = await buttons(server);
    offered.forEach((b) => seen.add(b));
    expect(offered.filter((b) => !allowed[who].includes(b))).toEqual([]);
    // Cards of the board move only for whoever may move them.
    if (path === "board") {
      expect(document.querySelectorAll('[draggable="true"]').length > 0).toBe(allowed[who].includes("Edit"));
    }
    // Who is signed in and the project are asked for once, whatever goes by them.
    for (const once of ["/me", "/projects/p"]) {
      expect(server.calls.filter((c) => c.path === once)).toHaveLength(1);
    }
  });

  it("suggestions offer what may be done", async () => {
    const server = open(who, "/suggestions", <Route path="/suggestions" element={<SuggestionsPage />} />);
    // An archived project's are not in the server's list.
    const offered = who === "archived" ? [] : await buttons(server);
    offered.forEach((b) => seen.add(b));
    expect(offered.filter((b) => !allowed[who].includes(b))).toEqual([]);
  });

  it("nothing that may be done is missing", () => {
    expect(["Accept HDN-N1", "Edit HDN-N2", "Restore HDN-N3", "Erase... HDN-N1", "New Ticket", "Edit", "Add dependency", "Accept: An idea", "Record answer", "approved", "Delete", "Reopen...", "Approve...", "Project settings", ownKeys]
      .filter((b) => allowed[who].includes(b) && !seen.has(b))).toEqual([]);
  });
});
