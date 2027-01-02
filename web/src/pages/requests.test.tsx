// @vitest-environment jsdom
import type { ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { BUILD_FILE_REQUEST, paginate, strictServer, type Answer } from "@/test/strict-server";
import { listTickets, ticket, ticketsIn } from "@/test/fixtures";
import { ActivityPage } from "./activity";
import { AgentActivityPage } from "./agent-activity";
import { AnalyticsPage } from "./analytics";
import { BoardPage } from "./board";
import { DashboardPage } from "./dashboard";
import { DecisionsPage } from "./decisions";
import { OnboardingPage } from "./onboarding";
import { ProjectLayout } from "./project-layout";
import { ProjectListPage } from "./project-list";
import { SpecDetailPage } from "./spec-detail";
import { SpecListPage } from "./spec-list";
import { SubProjectsPage } from "./sub-projects";
import { SuggestionsPage } from "./suggestions";
import { TicketDetailPage } from "./ticket-detail";
import { UpdateNotice } from "@/components/shared/update-notice";
import { WhatsNew } from "@/components/shared/whats-new";

// Every page is opened against a stand-in for the server that refuses what
// the server refuses: an unknown route, query parameter or body field, and a
// per_page or limit out of range. A page passes when the server took every
// request it sent. The requests are listed, so that what each page asks the
// server for is written down in one place.

const project = { id: "p", name: "Demo", slug: "p", code: "HDN", default_branch: "main" };
const spec = {
  id: "s1",
  project_id: "p",
  title: "A spec",
  description: "What and why",
  goals: [],
  architecture: "",
  acceptance_criteria: [],
  status: "review",
  author: "chris",
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
};
const subProject = { id: "sp1", project_id: "p", name: "Web", slug: "web" };
const suggestion = {
  id: "g1",
  project_id: "p",
  project_name: "Demo",
  project_slug: "p",
  body: "An idea",
  status: "open",
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
};
const analytics = {
  overview: {
    tickets_open: 1,
    tickets_done: 0,
    tickets_cancelled: 0,
    tickets_total: 1,
    tickets_by_status: [],
    specs_active: 1,
    specs_draft: 0,
    specs_total: 1,
    active_agents: 0,
    total_cost: 0,
    total_cost_by_type: [],
    weekly_cost: 0,
    weekly_cost_by_type: [],
    weekly_cost_by_day: [],
  },
  velocity: [],
  cost_by_type: [],
  cost_by_agent: [],
  agents: [],
  spec_progress: [],
  acceptance_rate: 0,
  total_done: 0,
  first_attempt_done: 0,
};

const tickets = ticketsIn("ready", 3, 1);

const answers: Record<string, Answer> = {
  "GET /projects": ({ query }) => paginate([project], query),
  "POST /projects": ({ body }) => ({ project: { ...project, ...(body as object) }, api_key: "hdn_example" }),
  "GET /projects/{slug}": project,
  "GET /projects/{slug}/keys": [],
  "GET /projects/{slug}/sub-projects": ({ query }) => paginate([subProject], query),
  "POST /projects/{slug}/sub-projects": ({ body }) => ({ ...subProject, ...(body as object) }),
  "PATCH /projects/{slug}/sub-projects/{subSlug}": ({ body }) => ({ ...subProject, ...(body as object) }),
  "GET /projects/{slug}/specs": ({ query }) => paginate([spec], query),
  "GET /projects/{slug}/specs/{specID}": spec,
  "PATCH /projects/{slug}/specs/{specID}": ({ body }) => ({ ...spec, ...(body as object) }),
  "POST /projects/{slug}/specs/{specID}/transition": ({ body }) => ({ ...spec, ...(body as object) }),
  "GET /projects/{slug}/specs/{specID}/tickets": tickets,
  "GET /projects/{slug}/analytics": analytics,
  "GET /projects/{slug}/tickets": listTickets(tickets),
  "GET /projects/{slug}/tickets/count": { count: 0 },
  "GET /projects/{slug}/tickets/summary": { total: 3, by_status: { ready: 3 }, by_label: {} },
  "POST /projects/{slug}/tickets": ({ body }) => ticket({ ...(body as object), id: "new", display_id: "HDN-9" }),
  "GET /projects/{slug}/tickets/{ticketID}": ticket({ status: "ready" }),
  "POST /projects/{slug}/tickets/{ticketID}/transition": ({ body }) => ticket(body as object),
  "GET /activity": { events: [], tickets: [], agents: [] },
  "GET /onboarding": { content: "# Onboarding", format: "markdown" },
  "GET /suggestions": ({ query }) => paginate([suggestion], query),
  "PATCH /suggestions": { status: "accepted" },
};

let client: QueryClient;

function open(path: string, pattern: string, page: ReactElement) {
  const server = strictServer(answers);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path={pattern} element={page} />
          <Route path="*" element={<p>elsewhere</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

// The requests a page has made once it has nothing left to fetch.
async function requests(server: ReturnType<typeof strictServer>) {
  await waitFor(() => {
    expect(server.calls.length + server.refusals.length).toBeGreaterThan(0);
    expect(client.isFetching()).toBe(0);
    expect(client.isMutating()).toBe(0);
  });
  return server.calls.map((c) => `${c.method} ${c.path}${c.query.size ? `?${c.query}` : ""}`).sort();
}

beforeEach(() => {
  // Radix Select needs these of the browser, and jsdom has neither.
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const everyPage = "per_page=200&page=1";
// The day the board's Done column starts at.
const doneSince = new Date(Date.now() - 14 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);

// What a page offers goes by who is signed in and their role in the project.
// The layout around the page asks for both too, and they are asked for once.
const role = ["GET /me", "GET /projects/p"];

describe("what each page asks the server for", () => {
  const pages: Array<[name: string, path: string, pattern: string, page: ReactElement, asks: string[]]> = [
    ["project list", "/projects", "/projects", <ProjectListPage />, ["GET /me", `GET /projects?${everyPage}`]],
    ["project layout", "/projects/p", "/projects/:slug", <ProjectLayout />, [
      // Who is signed in, for the header.
      "GET /me",
      "GET /projects/p",
      // The number on the Benchmarks tab, which the page and the dashboard read too.
      "GET /projects/p/benchmark-summary",
      // The count of open questions on the Decisions tab.
      `GET /projects/p/decisions?status=open&${everyPage}`,
      // The count of gates awaiting the owner on the Lanes tab.
      `GET /projects/p/lanes?status=at_gate&${everyPage}`,
    ]],
    [
      "dashboard",
      "/projects/p",
      "/projects/:slug",
      <DashboardPage />,
      [
        ...role,
        "GET /projects/p/analytics",
        "GET /projects/p/benchmark-summary",
        `GET /projects/p/sub-projects?${everyPage}`,
        // One page of open tickets; the page's controls change the filters.
        "GET /projects/p/tickets?page=1&per_page=25&sort=updated_at&order=desc&status=backlog%2Cready%2Cassigned%2Cin_progress%2Cin_review%2Cblocked%2Cchanges_requested",
      ],
    ],
    [
      "board",
      "/projects/p/board",
      "/projects/:slug/board",
      <BoardPage />,
      [
        ...role,
        `GET /projects/p/sub-projects?${everyPage}`,
        // Every open ticket that has a column.
        `GET /projects/p/tickets?status=backlog%2Cready%2Cassigned%2Cin_progress%2Cblocked%2Cin_review%2Cchanges_requested&${everyPage}`,
        // Done tickets closed in the last 14 days, and a count of the older ones.
        `GET /projects/p/tickets?status=done&closed_after=${doneSince}&sort=closed_at&order=desc&${everyPage}`,
        `GET /projects/p/tickets/count?status=done&closed_before=${doneSince}`,
        "GET /projects/p/tickets/summary",
      ],
    ],
    [
      "project activity",
      "/projects/p/activity",
      "/projects/:slug/activity",
      <ActivityPage />,
      ["GET /projects/p", "GET /projects/p/tickets?sort=updated_at&order=desc&per_page=50"],
    ],
    [
      "spec list",
      "/projects/p/specs",
      "/projects/:slug/specs",
      <SpecListPage />,
      [...role, `GET /projects/p/specs?${everyPage}`, `GET /projects/p/tickets?${everyPage}`],
    ],
    [
      "spec detail",
      "/projects/p/specs/s1",
      "/projects/:slug/specs/:specId",
      <SpecDetailPage />,
      [
        ...role,
        `GET /projects/p/decisions?spec_id=s1&${everyPage}`,
        "GET /projects/p/specs/s1",
        "GET /projects/p/specs/s1/tickets",
      ],
    ],
    [
      "decisions",
      "/projects/p/decisions",
      "/projects/:slug/decisions",
      <DecisionsPage />,
      [
        "GET /projects/p",
        `GET /projects/p/decisions?status=decided&${everyPage}`,
        `GET /projects/p/decisions?status=open&${everyPage}`,
        // The titles of the specs that decisions are about.
      ],
    ],
    [
      "ticket detail",
      "/projects/p/tickets/HDN-1",
      "/projects/:slug/tickets/:ticketId",
      <TicketDetailPage />,
      [
        ...role,
        `GET /projects/p/decisions?ticket_id=HDN-1&${everyPage}`,
        `GET /projects/p/sub-projects?${everyPage}`,
        "GET /projects/p/tickets/HDN-1",
        "GET /projects/p/tickets/HDN-1/log?page=1&per_page=50",
      ],
    ],
    [
      "sub-projects",
      "/projects/p/sub-projects",
      "/projects/:slug/sub-projects",
      <SubProjectsPage />,
      [...role, `GET /projects/p/sub-projects?${everyPage}`],
    ],
    [
      "analytics",
      "/projects/p/analytics",
      "/projects/:slug/analytics",
      <AnalyticsPage />,
      ["GET /projects/p", "GET /projects/p/analytics?days=30"],
    ],
    [
      "agent activity",
      "/activity",
      "/activity",
      <AgentActivityPage />,
      ["GET /activity?limit=50", "GET /me", `GET /projects?${everyPage}`],
    ],
    ["suggestions", "/suggestions", "/suggestions", <SuggestionsPage />, ["GET /me", "GET /suggestions?status=open&page=1"]],
    ["onboarding", "/onboarding", "/onboarding", <OnboardingPage />, ["GET /onboarding?format=json"]],
  ];

  it.each(pages)("%s", async (_name, path, pattern, page, asks) => {
    const server = open(path, pattern, page);
    expect(await requests(server)).toEqual([...asks].sort());
    expect(server.refusals).toEqual([]);
  });
});

describe("what the shell around every page asks the server for", () => {
  // app.tsx puts these two beside the routes. What's new is compiled into the
  // build and asks for nothing; the update notice asks for the one file that
  // is not part of the API, and only once the page has been open a while.
  it("the update notice asks for build.json when the window gains focus; What's new asks for nothing", async () => {
    document.head.innerHTML = '<meta name="hadron-build" content="build-under-test">';
    const server = open("/projects", "/projects", <><WhatsNew /><UpdateNotice /></>);
    await screen.findByRole("dialog", { name: "What's new in Hadron" });
    expect(server.calls).toEqual([]);

    fireEvent.focus(window);
    await waitFor(() => expect(server.calls.map((c) => c.route)).toEqual([BUILD_FILE_REQUEST]));
    expect(server.refusals).toEqual([]);
    document.head.innerHTML = "";
    window.localStorage.clear();
  });
});

describe("what the forms send is accepted", () => {
  it("dashboard: a search and a new ticket", async () => {
    const server = open("/projects/p", "/projects/:slug", <DashboardPage />);
    await requests(server);

    fireEvent.change(screen.getByPlaceholderText("Search tickets..."), { target: { value: "login" } });
    fireEvent.submit(screen.getByPlaceholderText("Search tickets...").closest("form")!);
    await waitFor(() =>
      expect(server.calls.some((c) => c.query.get("search") === "login")).toBe(true),
    );

    fireEvent.click(screen.getByRole("button", { name: /New Ticket/ }));
    fireEvent.change(await screen.findByPlaceholderText("Ticket title"), { target: { value: "T" } });
    fireEvent.change(screen.getByPlaceholderText("Describe the work..."), { target: { value: "D" } });
    fireEvent.click(screen.getByRole("button", { name: /^Create/ }));
    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "POST")?.body).toEqual({
        title: "T",
        description: "D",
        ticket_type: "feature",
        priority: "medium",
      }),
    );
    await requests(server);
    expect(server.refusals).toEqual([]);
  });

  it("dashboard: opened on one status by a link, as the board's Done column links to it", async () => {
    const server = open("/projects/p?status=done", "/projects/:slug", <DashboardPage />);
    expect(await requests(server)).toContain(
      "GET /projects/p/tickets?page=1&per_page=25&sort=updated_at&order=desc&status=done",
    );
    cleanup();
    vi.unstubAllGlobals();

    // A status the server does not have is not sent: the table opens as usual.
    const other = open("/projects/p?status=nonsense", "/projects/:slug", <DashboardPage />);
    expect((await requests(other)).some((r) => r.includes("status=backlog%2Cready"))).toBe(true);
    expect(other.refusals).toEqual([]);
  });

  it("sub-projects: a new one and a change", async () => {
    const server = open("/projects/p/sub-projects", "/projects/:slug/sub-projects", <SubProjectsPage />);
    await requests(server);

    fireEvent.click(screen.getByRole("button", { name: /New Sub-Project/i }));
    fireEvent.change(await screen.findByPlaceholderText("Backend API"), { target: { value: "API" } });
    fireEvent.click(screen.getByRole("button", { name: /^Create/ }));
    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "POST")?.body).toEqual({
        name: "API",
        slug: "api",
        description: "",
        path: "",
      }),
    );
    await requests(server);

    // The edit button is an icon without a name.
    fireEvent.click(document.querySelector("svg.lucide-pencil")!.closest("button")!);
    fireEvent.change(await screen.findByPlaceholderText("Go API server"), { target: { value: "The UI" } });
    fireEvent.click(screen.getByRole("button", { name: /^Save/ }));
    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "PATCH")).toMatchObject({
        path: "/projects/p/sub-projects/web",
        body: { name: "Web", description: "The UI", path: "" },
      }),
    );
    expect(server.refusals).toEqual([]);
  });

  it("spec detail: an edit and an approval", async () => {
    const server = open("/projects/p/specs/s1", "/projects/:slug/specs/:specId", <SpecDetailPage />);
    await requests(server);

    fireEvent.click(screen.getByRole("button", { name: /Edit/ }));
    fireEvent.change(screen.getByDisplayValue("A spec"), { target: { value: "Another title" } });
    fireEvent.change(screen.getByDisplayValue("What and why"), { target: { value: "Because" } });
    fireEvent.change(screen.getByPlaceholderText(/^Architecture/), { target: { value: "Like so" } });
    fireEvent.click(await screen.findByRole("button", { name: /Save/ }));
    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "PATCH")?.body).toEqual({
        title: "Another title",
        description: "Because",
        architecture: "Like so",
      }),
    );
    await requests(server);

    fireEvent.click(screen.getByRole("button", { name: /approved/i }));
    fireEvent.change(await screen.findByLabelText("Approved by"), { target: { value: "chris" } });
    fireEvent.submit(screen.getByLabelText("Approved by").closest("form")!);
    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "POST")?.body).toEqual({
        status: "approved",
        approved_by: "chris",
      }),
    );
    expect(server.refusals).toEqual([]);
  });

  it("decisions: an answer, a search, and a question from a ticket's page", async () => {
    const question = {
      id: "d1",
      project_id: "p",
      key: "CR-4",
      question: "Keep the v1 export format?",
      options: ["keep", "drop"],
      status: "open",
      asked_by: "claude-a",
      ticket_id: "t1",
      ticket_display_id: "HDN-1",
      created_at: "2026-12-02T10:00:00Z",
      updated_at: "2026-12-02T10:00:00Z",
    };
    answers["GET /projects/{slug}/decisions"] = ({ query }) =>
      paginate(query.get("status") === "decided" ? [] : [question], query);
    try {
      let server = open("/projects/p/decisions", "/projects/:slug/decisions", <DecisionsPage />);
      await requests(server);

      fireEvent.click(screen.getByRole("radio", { name: "keep" }));
      fireEvent.change(screen.getByLabelText("Note"), { target: { value: "Two customers read it" } });
      fireEvent.change(screen.getByLabelText("Decided by"), { target: { value: "chris" } });
      fireEvent.click(screen.getByRole("button", { name: "Record answer" }));
      await waitFor(() =>
        expect(server.calls.find((c) => c.method === "POST")).toMatchObject({
          path: "/projects/p/decisions/d1/answer",
          body: { chosen: "keep", decided_by: "chris", note: "Two customers read it" },
        }),
      );
      fireEvent.change(screen.getByLabelText("Search decisions"), { target: { value: "export" } });
      fireEvent.click(screen.getByRole("button", { name: "Search" }));
      await waitFor(() => expect(server.calls.some((c) => c.query.get("q") === "export")).toBe(true));
      await requests(server);
      expect(server.refusals).toEqual([]);

      cleanup();
      vi.unstubAllGlobals();
      server = open("/projects/p/tickets/HDN-1", "/projects/:slug/tickets/:ticketId", <TicketDetailPage />);
      await requests(server);
      fireEvent.click(screen.getByRole("button", { name: "Ask a question" }));
      fireEvent.change(screen.getByLabelText("Key"), { target: { value: "CR-5" } });
      fireEvent.change(screen.getByLabelText("Question"), { target: { value: "Ship on Friday?" } });
      fireEvent.change(screen.getByLabelText("Options"), { target: { value: "yes\nno" } });
      fireEvent.click(screen.getByRole("button", { name: "Ask" }));
      await waitFor(() =>
        expect(server.calls.find((c) => c.method === "POST")?.body).toEqual({
          key: "CR-5",
          question: "Ship on Friday?",
          options: ["yes", "no"],
          ticket_id: "HDN-1",
        }),
      );
      await requests(server);
      expect(server.refusals).toEqual([]);
    } finally {
      delete answers["GET /projects/{slug}/decisions"];
    }
  });

  it("suggestions: accepting one", async () => {
    const server = open("/suggestions", "/suggestions", <SuggestionsPage />);
    await requests(server);

    fireEvent.click(screen.getByRole("button", { name: /Accept/ }));
    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "PATCH")).toMatchObject({
        path: "/suggestions",
        body: { status: "accepted" },
      }),
    );
    expect(server.calls.find((c) => c.method === "PATCH")?.query.toString()).toBe("id=g1");
    expect(server.refusals).toEqual([]);
  });

  it("project list: a new project", async () => {
    const server = open("/projects", "/projects", <ProjectListPage />);
    await requests(server);

    fireEvent.click(screen.getByRole("button", { name: /New Project/ }));
    fireEvent.change(await screen.findByPlaceholderText("Project name"), { target: { value: "Shop" } });
    fireEvent.change(screen.getByLabelText("Code"), { target: { value: "SHOP" } });
    fireEvent.click(screen.getByRole("button", { name: /^Create/ }));
    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "POST")?.body).toEqual({
        name: "Shop",
        slug: "shop",
        code: "SHOP",
      }),
    );
    expect(server.refusals).toEqual([]);
  });
});
