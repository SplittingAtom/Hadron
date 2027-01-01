// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { projects } from "@/lib/api";
import { session } from "@/lib/session";
import { paginate, refuse, strictServer, type Answer } from "@/test/strict-server";
import { ticket } from "@/test/fixtures";
import type { AnalyticsSummary } from "@/lib/types";
import { ActivityPage } from "./activity";
import { AnalyticsPage } from "./analytics";
import { BoardPage } from "./board";
import { DashboardPage } from "./dashboard";
import { NotFoundPage } from "./not-found";
import { ProjectListPage } from "./project-list";
import { SpecDetailPage } from "./spec-detail";
import { SpecListPage } from "./spec-list";
import { SuggestionsPage } from "./suggestions";
import { TicketDetailPage } from "./ticket-detail";

// A read or a change that fails says so: it is never shown as "nothing here",
// and what somebody typed stays.

const down = () => refuse(503, "UNAVAILABLE", "the database cannot be reached");

const spec = {
  id: "s1", display_id: "HDN-S1", project_id: "p", title: "A spec", description: "Why", status: "draft", author: "sam",
  goals: [], acceptance_criteria: [], created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z",
};
const summary = {
  overview: {
    tickets_total: 1, tickets_by_status: [], specs_total: 1, specs_active: 1, specs_draft: 0, active_agents: 0,
    total_cost: 0, total_cost_by_type: [], weekly_cost: 0, weekly_cost_by_day: [],
  },
  velocity: [], cost_by_type: [], cost_by_agent: [], agents: [], spec_progress: [], acceptance_rate: 0, total_done: 0,
  first_attempt_done: 0,
} as unknown as AnalyticsSummary;

function open(path: string, answers: Record<string, Answer>) {
  const server = strictServer(answers);
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects" element={<ProjectListPage />} />
          <Route path="/suggestions" element={<SuggestionsPage />} />
          <Route path="/projects/:slug" element={<DashboardPage />} />
          <Route path="/projects/:slug/activity" element={<ActivityPage />} />
          <Route path="/projects/:slug/analytics" element={<AnalyticsPage />} />
          <Route path="/projects/:slug/board" element={<BoardPage />} />
          <Route path="/projects/:slug/specs" element={<SpecListPage />} />
          <Route path="/projects/:slug/specs/:specId" element={<SpecDetailPage />} />
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
          <Route path="/projects/:slug/*" element={<NotFoundPage />} />
          <Route path="*" element={<NotFoundPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

const click = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));
const alertText = async () => (await screen.findByRole("alert")).textContent;

beforeEach(() => {
  window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as unknown as typeof window.matchMedia;
});
afterEach(() => {
  cleanup();
  session.reset();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("a read that fails", () => {
  it.each([
    ["/projects", "GET /projects", /No projects yet/],
    ["/projects/p/activity", "GET /projects/{slug}/tickets", /No activity yet/],
    ["/projects/p/tickets/HDN-1", "GET /projects/{slug}/tickets/{ticketID}", /not found/],
    ["/projects/p/specs/s1", "GET /projects/{slug}/specs/{specID}", /not found/],
  ])("is shown on %s, and can be tried again", async (path, route, empty) => {
    const server = open(path, { [route]: down });
    await screen.findByText("the database cannot be reached");
    expect(screen.queryByText(empty)).toBeNull();

    const before = server.calls.filter((c) => c.route === route).length;
    await click("Retry");
    await waitFor(() => expect(server.calls.filter((c) => c.route === route).length).toBe(before + 1));
  });

  it("says a ticket or a spec is not found only when the server does", async () => {
    open("/projects/p/tickets/HDN-9", { "GET /projects/{slug}/tickets/{ticketID}": () => refuse(404, "NOT_FOUND", "x") });
    expect(await screen.findByText("Ticket not found.")).toBeTruthy();
    cleanup();
    open("/projects/p/specs/s9", { "GET /projects/{slug}/specs/{specID}": () => refuse(404, "NOT_FOUND", "x") });
    expect(await screen.findByText("Spec not found.")).toBeTruthy();
  });

  it("is shown for the tickets of a spec and of the list of specs", async () => {
    open("/projects/p/specs/s1", {
      "GET /projects/{slug}/specs/{specID}": spec,
      "GET /projects/{slug}/specs/{specID}/tickets": down,
    });
    expect(await alertText()).toBe("The tickets could not be read: the database cannot be reached");
    expect(screen.queryByText("No tickets linked to this spec.")).toBeNull();
    cleanup();
    open("/projects/p/specs", {
      "GET /projects/{slug}/specs": ({ query }) => paginate([spec], query),
      "GET /projects/{slug}/tickets": down,
    });
    expect(await alertText()).toBe("The tickets of the specs could not be read: the database cannot be reached");
  });

  it("is shown for the archived projects", async () => {
    open("/projects", {
      "GET /me": { sign_in: "optional", user: { id: "u1", email: "a@example.com", display_name: "A", site_role: "admin" } },
      "GET /projects": ({ query }) => (query.get("archived") ? down() : paginate([], query)),
    });
    expect(await alertText()).toBe("The archived projects could not be read: the database cannot be reached");
  });

  it("is shown in the dashboard's Specs panel", async () => {
    open("/projects/p", { "GET /projects/{slug}/analytics": summary, "GET /projects/{slug}/specs": down });
    fireEvent.click(await screen.findByText("Specs"));
    expect(await screen.findByText("the database cannot be reached")).toBeTruthy();
    expect(screen.queryByText("Loading specs...")).toBeNull();
  });

  it("does not make the board claim that a project has no tickets", async () => {
    open("/projects/p/board", {
      "GET /projects/{slug}/tickets/count": down,
      "GET /projects/{slug}/tickets/summary": down,
    });
    await screen.findByRole("group", { name: "Board columns" });
    expect(screen.queryByText(/No tickets yet/)).toBeNull();
  });
});

describe("a new ticket", () => {
  const post = "POST /projects/{slug}/tickets";

  async function fill(title: string, description: string) {
    fireEvent.change(await screen.findByLabelText("Title (required)"), { target: { value: title } });
    fireEvent.change(screen.getByLabelText("Description (required)"), { target: { value: description } });
  }

  it.each([
    ["/projects/p/board", {} as Record<string, Answer>],
    ["/projects/p", { "GET /projects/{slug}/analytics": summary } as Record<string, Answer>],
  ])("that is refused on %s says why and keeps what was typed, also when closed", async (path, answers) => {
    const server = open(path, { ...answers, [post]: () => refuse(400, "BAD_REQUEST", "a field is too long") });
    await click(/New Ticket/);
    await fill("  A title  ", "Why");
    await click("Create Ticket");
    expect(await alertText()).toBe("a field is too long");
    expect(screen.getByDisplayValue("Why")).toBeTruthy();
    expect(server.calls.find((c) => c.method === "POST")?.body).toMatchObject({ title: "A title", description: "Why" });

    await click("Close");
    await click(/New Ticket/);
    expect(await screen.findByDisplayValue("Why")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("is not sent without a title and a description", async () => {
    const server = open("/projects/p/board", {});
    await click(/New Ticket/);
    for (const [title, description] of [["   ", "Why"], ["A title", "  "]]) {
      await fill(title, description);
      const create = screen.getByRole("button", { name: "Create Ticket" });
      expect(create).toHaveProperty("disabled", true);
      fireEvent.submit(create.closest("form")!);
    }
    expect(server.calls.some((c) => c.method === "POST")).toBe(false);
  });

  it("half typed on the dashboard is still there after a look at the specs", async () => {
    open("/projects/p", { "GET /projects/{slug}/analytics": summary });
    await click(/New Ticket/);
    await fill("Half", "typed");
    await click("Close");
    fireEvent.click(screen.getByText("Specs"));
    expect(screen.queryByRole("button", { name: /New Ticket/ })).toBeNull();
    fireEvent.click(screen.getByText("Tickets"));
    await click(/New Ticket/);
    expect(await screen.findByDisplayValue("Half")).toBeTruthy();
  });
});

describe("a change that is refused", () => {
  it("says why a ticket was not deleted", async () => {
    open("/projects/p/tickets/HDN-1", {
      "GET /projects/{slug}/tickets/{ticketID}": ticket({}),
      "DELETE /projects/{slug}/tickets/{ticketID}": () => refuse(409, "CONFLICT", "an agent is working on it"),
    });
    await click("Delete");
    fireEvent.click((await screen.findAllByRole("button", { name: "Delete" })).pop()!);
    expect(await alertText()).toBe("an agent is working on it");
  });

  it("says why a spec was not saved, keeps the text, and Cancel leaves the form", async () => {
    open("/projects/p/specs/s1", {
      "GET /projects/{slug}/specs/{specID}": spec,
      "GET /projects/{slug}/specs/{specID}/tickets": [],
      "PATCH /projects/{slug}/specs/{specID}": down,
    });
    await click("Edit");
    fireEvent.change(screen.getByDisplayValue("Why"), { target: { value: "Because" } });
    await click("Save");
    expect(await alertText()).toBe("the database cannot be reached");
    expect(screen.getByDisplayValue("Because")).toBeTruthy();
    await click("Cancel");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole("heading", { name: "A spec" })).toBeTruthy();
  });

  it("says why a suggestion was not answered", async () => {
    const suggestion = { id: "g1", project_slug: "p", project_name: "P", body: "Do it", author: "a", status: "open", created_at: "2026-12-01T10:00:00Z" };
    open("/suggestions", {
      "GET /suggestions": ({ query }) => paginate([suggestion], query),
      "PATCH /suggestions": down,
    });
    fireEvent.click(await screen.findByTitle("Accept"));
    expect(await alertText()).toBe("The suggestion was not accepted: the database cannot be reached");
    fireEvent.click(screen.getByTitle("Dismiss"));
    await screen.findByText(/was not dismissed/);
  });
});

describe("the CSV export", () => {
  it.each([
    ["a refusal", () => Promise.resolve(new Response('{"error":{"code":"X","message":"not allowed"}}', { status: 403 })), "not allowed"],
    ["no connection", () => Promise.reject(new TypeError("Failed to fetch")), "The server cannot be reached. Check your connection and try again."],
  ])("saves no file on %s and says why", async (_name, answer, said) => {
    const saved = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    open("/projects/p/analytics", { "GET /projects/{slug}/analytics": summary });
    await screen.findByText("Acceptance Rate");
    vi.stubGlobal("fetch", vi.fn(answer));
    await click(/Export CSV/);
    expect(await alertText()).toBe(`The export failed: ${said}`);
    expect(saved).not.toHaveBeenCalled();
  });

  it("saves what the server sent", async () => {
    const names: string[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      names.push(this.download);
    });
    URL.createObjectURL = vi.fn(() => "blob:x");
    URL.revokeObjectURL = vi.fn();
    open("/projects/p/analytics", { "GET /projects/{slug}/analytics": summary });
    await click(/Export CSV/);
    await waitFor(() => expect(names).toEqual(["p-tickets.csv"]));
  });
});

describe("an answer that is not Hadron's", () => {
  const html = "<html><body><h1>502 Bad Gateway</h1></body></html>";
  it.each([
    [502, html, "The server did not answer properly (502)."],
    [500, '{"oops":true}', "The server did not answer properly (500)."],
    [200, html, "The server did not answer properly (200)."],
  ])("with status %i is not shown as it is", async (status, body, said) => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(body, { status })));
    await expect(projects.get("p")).rejects.toThrow(said);
  });

  it("nor is the browser's word for no answer", async () => {
    vi.stubGlobal("fetch", vi.fn(() => Promise.reject(new TypeError("Failed to fetch"))));
    await expect(projects.get("p")).rejects.toThrow("The server cannot be reached.");
  });
});

describe("an address without a page", () => {
  it.each(["/whatever", "/projects/p/whatever"])("%s says so, with a way to the projects", async (path) => {
    open(path, {});
    expect(screen.getByText("There is no page at this address")).toBeTruthy();
    expect(screen.getByRole("link", { name: "All projects" }).getAttribute("href")).toBe("/projects");
  });
});
