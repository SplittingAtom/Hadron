// @vitest-environment jsdom
import type { ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { BoardPage } from "./board";
import { DashboardPage } from "./dashboard";
import { TicketDetailPage } from "./ticket-detail";
import { listTickets, summarise, ticket } from "@/test/fixtures";
import { paginate, strictServer, type Answer } from "@/test/strict-server";
import type { Ticket } from "@/lib/types";

// Grouping the dashboard's ticket table, and putting tags on tickets, against
// a stand-in for the server that refuses what the server refuses.

const analytics = {
  overview: {
    tickets_total: 1, tickets_by_status: [], specs_active: 0, specs_draft: 0, specs_total: 0,
    active_agents: 0, total_cost: 0, weekly_cost: 0,
  },
};

function serve(all: Ticket[], answers: Record<string, Answer> = {}) {
  return strictServer({
    "GET /projects/{slug}": { id: "p", name: "Demo", slug: "p" },
    "GET /projects/{slug}/analytics": analytics,
    "GET /projects/{slug}/specs": ({ query }) => paginate([], query),
    "GET /projects/{slug}/sub-projects": ({ query }) => paginate([], query),
    "GET /projects/{slug}/tickets": listTickets(all),
    "GET /projects/{slug}/tickets/count": { count: 0 },
    "GET /projects/{slug}/tickets/summary": { ...summarise(all), by_label: { web: 2, api: 1 } },
    "POST /projects/{slug}/tickets": ({ body }) => ticket(body as object),
    ...answers,
  });
}

function Address() {
  return <p data-testid="address">{useLocation().search}</p>;
}

function show(path: string, pattern: string, page: ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Address />
        <Routes>
          <Route path={pattern} element={page} />
          <Route path="*" element={<p>elsewhere</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const showDashboard = (query = "") =>
  show(`/projects/p${query}`, "/projects/:slug", <DashboardPage />);

async function choose(option: string) {
  fireEvent.keyDown(await screen.findByRole("combobox", { name: "Group by" }), { key: "Enter" });
  fireEvent.click(await screen.findByRole("option", { name: option }));
}

const headings = () => screen.getAllByRole("button", { expanded: true }).map((b) => b.textContent);

function type(text: string, key?: string) {
  const field = screen.getByRole("combobox", { name: "Add a tag" });
  fireEvent.focus(field);
  fireEvent.change(field, { target: { value: text } });
  if (key) fireEvent.keyDown(field, { key });
  else fireEvent.blur(field);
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

describe("the dashboard's ticket table in groups", () => {
  it("groups every ticket by priority, not only a page of them", async () => {
    const many = Array.from({ length: 30 }, (_, i) =>
      ticket({ id: `l${i}`, display_id: `HDN-${i + 10}`, title: `Low ${i}`, priority: "low" }),
    );
    const server = serve([...many, ticket({ title: "Urgent", priority: "critical" })]);
    showDashboard();
    await choose("Group by priority");

    await screen.findByText("Urgent");
    await waitFor(() => expect(headings()).toEqual(["critical(1)", "low(30)"]));
    expect(screen.getByTestId("address").textContent).toBe("?group=priority");
    expect(screen.queryByText(/^Page 1 of/)).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: /low/ }));
    expect(screen.queryByText("Low 1")).toBeNull();
    expect(screen.getByText("Urgent")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /low/ }));
    expect(screen.getByText("Low 1")).toBeTruthy();

    await choose("No grouping");
    expect(await screen.findByText(/^Page 1 of 2/)).toBeTruthy();
    expect(screen.getByTestId("address").textContent).toBe("");
    expect(server.refusals).toEqual([]);
  });

  it("opens grouped by tag from a link, with a ticket under each of its tags", async () => {
    const server = serve([
      ticket({ id: "a", title: "Both", labels: ["web", "api"] }),
      ticket({ id: "b", title: "Neither" }),
    ]);
    showDashboard("?group=tag");

    expect(await screen.findAllByText("Both")).toHaveLength(2);
    expect(headings()).toEqual(["api(1)", "web(1)", "No tags(1)"]);
    expect(screen.getByText("Tickets (2)")).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });
});

describe("tags on a new ticket", () => {
  it.each([
    ["dashboard", "/projects/p", "/projects/:slug", <DashboardPage />],
    ["board", "/projects/p/board", "/projects/:slug/board", <BoardPage />],
  ])("are sent from the %s", async (_name, path, pattern, page) => {
    const server = serve([]);
    show(path, pattern, page);
    fireEvent.click(await screen.findByRole("button", { name: /New Ticket/ }));
    fireEvent.change(await screen.findByPlaceholderText("Ticket title"), { target: { value: "T" } });
    fireEvent.change(screen.getByPlaceholderText("Describe the work..."), { target: { value: "D" } });
    type("web,");
    type("mistake", "Enter");
    type("customer x");
    fireEvent.click(screen.getByRole("button", { name: "Remove tag mistake" }));
    fireEvent.click(screen.getByRole("button", { name: /^Create/ }));

    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "POST")?.body).toMatchObject({
        labels: ["web", "customer x"],
      }),
    );
    expect(server.refusals).toEqual([]);
  });
});

describe("tags on the ticket page", () => {
  function serveOne(over: Partial<Ticket>, refuseWith?: string) {
    let labels = over.labels ?? [];
    return serve([], {
      "GET /projects/{slug}/tickets/{ticketID}": () => ticket({ ...over, labels }),
      "GET /projects/{slug}/tickets/{ticketID}/log": ({ query }) => paginate([], query),
      "POST /projects/{slug}/tickets/bulk/label": ({ body }) => {
        if (refuseWith) {
          return { results: [{ ref: "HDN-1", ok: false, error: { code: "X", message: refuseWith } }] };
        }
        const { add = [], remove = [] } = body as { add?: string[]; remove?: string[] };
        labels = [...labels.filter((l) => !remove.includes(l)), ...add];
        return { results: [{ ref: "HDN-1", ok: true, labels }] };
      },
    });
  }
  const showTicket = () =>
    show("/projects/p/tickets/HDN-1", "/projects/:slug/tickets/:ticketId", <TicketDetailPage />);
  const changes = (server: ReturnType<typeof serve>) =>
    server.calls.filter((c) => c.path.endsWith("/bulk/label")).map((c) => c.body);

  it("are added and removed at once, each sent as a change", async () => {
    const server = serveOne({ labels: ["api"] });
    showTicket();
    await screen.findByRole("button", { name: "Remove tag api" });

    type("customer x", "Enter");
    await screen.findByRole("button", { name: "Remove tag customer x" });
    fireEvent.click(screen.getByRole("button", { name: "Remove tag api" }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Remove tag api" })).toBeNull());

    expect(changes(server)).toEqual([
      { tickets: ["HDN-1"], add: ["customer x"] },
      { tickets: ["HDN-1"], remove: ["api"] },
    ]);
    expect(server.refusals).toEqual([]);
  });

  it("offers the project's other tags, and does not send one the ticket has", async () => {
    const server = serveOne({ labels: ["api"] });
    showTicket();
    await screen.findByRole("button", { name: "Remove tag api" });
    type("API", "Enter");
    await waitFor(() =>
      expect([...document.querySelectorAll("datalist option")].map((o) => o.getAttribute("value"))).toEqual(["web"]),
    );
    expect(changes(server)).toEqual([]);
  });

  it("shows why the server refused a change", async () => {
    serveOne({}, "the ticket was deleted");
    showTicket();
    await screen.findByRole("combobox", { name: "Add a tag" });
    type("web", "Enter");
    expect(within(await screen.findByRole("alert")).getByText("the ticket was deleted")).toBeTruthy();
  });

  it("are only shown on a deleted ticket", async () => {
    serveOne({ labels: ["api"], deleted_at: "2026-12-02T10:00:00Z" });
    showTicket();
    expect(await screen.findByText("api")).toBeTruthy();
    expect(screen.queryByRole("combobox", { name: "Add a tag" })).toBeNull();
  });
});
