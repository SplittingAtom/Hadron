// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { BoardPage } from "./board";
import { refuse, strictServer } from "@/test/strict-server";
import { listTickets, summarise, ticket, ticketsIn } from "@/test/fixtures";
import type { Ticket } from "@/lib/types";

// The board runs with its real hooks and API client against a stand-in for
// the server that pages a list as the server does (50 unless asked, 200 at
// most) and refuses what the server refuses.

function serveBoard(all: Ticket[]) {
  return strictServer({
    "GET /projects/{slug}/tickets": listTickets(all),
    "GET /projects/{slug}/tickets/summary": () => summarise(all),
    "POST /projects/{slug}/tickets": ({ body }) => ticket({ ...(body as Partial<Ticket>), id: "new" }),
  });
}

function show() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/p/board"]}>
        <Routes>
          <Route path="/projects/:slug/board" element={<BoardPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function column(name: string) {
  const heading = screen.getByRole("heading", { name: new RegExp(`^${name} \\(`) });
  return heading.parentElement!;
}

describe("board", () => {
  it("shows every ticket that has a column in a project with more than 50", async () => {
    // 120 open tickets: more than the 50 a list answers with by default.
    const all = [
      ...ticketsIn("backlog", 70, 1),
      ...ticketsIn("ready", 20, 71),
      ...ticketsIn("assigned", 10, 91),
      ...ticketsIn("in_progress", 10, 101),
      ...ticketsIn("in_review", 10, 111),
      ...ticketsIn("done", 15, 121),
    ];
    const server = serveBoard(all);
    show();

    await screen.findByText("Ticket 1");
    expect(screen.getAllByRole("link")).toHaveLength(135);
    for (const [name, count] of [
      ["Backlog", 70],
      ["Ready", 20],
      ["Assigned", 10],
      ["In Progress", 10],
      ["Review", 10],
      ["Done", 15],
    ] as const) {
      expect(within(column(name)).getAllByRole("link")).toHaveLength(count);
    }
    // The last ticket of each column is there, not only the first 50.
    expect(within(column("Backlog")).getByText("Ticket 70")).toBeTruthy();
    expect(within(column("Review")).getByText("Ticket 120")).toBeTruthy();
    expect(within(column("Done")).getByText("Ticket 135")).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });

  it("shows each card's stage, and none on a ticket that has no stage", async () => {
    const [waiting, queued, idle] = ticketsIn("in_progress", 3, 1);
    const server = serveBoard([
      { ...waiting, stage: "waiting_on_owner" },
      { ...queued, stage: "in_merge_queue" },
      idle,
    ]);
    show();

    const card = (title: string) => screen.getByText(title).closest("a")!;
    await screen.findByText("Ticket 1");
    expect(within(card("Ticket 1")).getByLabelText("Stage: waiting on owner")).toBeTruthy();
    expect(within(card("Ticket 2")).getByLabelText("Stage: in merge queue")).toBeTruthy();
    expect(within(card("Ticket 3")).queryByLabelText(/^Stage:/)).toBeNull();
    expect(server.refusals).toEqual([]);
  });

  it("reads a project of several pages a page at a time, 200 at most", async () => {
    const all = [...ticketsIn("ready", 430, 1), ...ticketsIn("done", 20, 431)];
    const server = serveBoard(all);
    show();

    await screen.findByText("Ticket 450");
    expect(screen.getAllByRole("link")).toHaveLength(450);
    const pages = server.calls
      .filter((c) => c.route === "GET /projects/{slug}/tickets")
      .map((c) => `${c.query.get("per_page")}/${c.query.get("page")}`);
    expect(pages).toEqual(["200/1", "200/2", "200/3"]);
    expect(server.refusals).toEqual([]);
  });

  it("asks only for the statuses it has a column for, and counts the others", async () => {
    const all = [
      ...ticketsIn("ready", 2, 1),
      ...ticketsIn("blocked", 3, 3),
      ...ticketsIn("changes_requested", 1, 6),
      ...ticketsIn("cancelled", 60, 7),
    ];
    const server = serveBoard(all);
    show();

    await screen.findByText("Ticket 1");
    expect(screen.getAllByRole("link")).toHaveLength(2);
    expect((await screen.findByRole("note")).textContent).toBe(
      "Not shown, because the board has no column for them: 3 blocked, 1 changes requested, 60 cancelled.",
    );

    const lists = server.calls.filter((c) => c.route === "GET /projects/{slug}/tickets");
    expect(lists.map((c) => c.query.get("status"))).toEqual([
      "backlog,ready,assigned,in_progress,in_review,done",
    ]);
    expect(server.refusals).toEqual([]);
  });

  it("says nothing about tickets without a column when there are none", async () => {
    const server = serveBoard(ticketsIn("ready", 1, 1));
    show();
    await screen.findByText("Ticket 1");
    await waitFor(() =>
      expect(server.calls.some((c) => c.route.endsWith("/tickets/summary"))).toBe(true),
    );
    expect(screen.queryByRole("note")).toBeNull();
  });

  it("says a project has no tickets only when it has none at all", async () => {
    serveBoard([]);
    show();
    expect(await screen.findByText(/No tickets yet/)).toBeTruthy();
    cleanup();
    vi.unstubAllGlobals();

    // Tickets that have no column are still tickets: the columns are shown.
    serveBoard(ticketsIn("cancelled", 2, 1));
    show();
    expect((await screen.findByRole("note")).textContent).toContain("2 cancelled");
    expect(screen.queryByText(/No tickets yet/)).toBeNull();
    expect(column("Backlog")).toBeTruthy();
  });

  it("creates a ticket with a body the server accepts", async () => {
    const server = serveBoard(ticketsIn("ready", 1, 1));
    show();

    fireEvent.click(await screen.findByRole("button", { name: /New Ticket/ }));
    fireEvent.change(await screen.findByPlaceholderText("Ticket title"), {
      target: { value: "From the board" },
    });
    fireEvent.change(screen.getByPlaceholderText("Description"), { target: { value: "Why" } });
    fireEvent.click(screen.getByRole("button", { name: "Create Ticket" }));

    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "POST")?.body).toEqual({
        title: "From the board",
        description: "Why",
        ticket_type: "feature",
        priority: "medium",
      }),
    );
    expect(server.refusals).toEqual([]);
  });

  it("moves a dropped ticket, and shows the server's refusal of a move", async () => {
    let blocked = false;
    const server = strictServer({
      "GET /projects/{slug}/tickets": listTickets(ticketsIn("ready", 1, 1)),
      "GET /projects/{slug}/tickets/summary": () => summarise([]),
      "POST /projects/{slug}/tickets/{ticketID}/transition": () =>
        blocked ? refuse(400, "BLOCKED", "HDN-1 is blocked by HDN-2") : ticket({ status: "assigned" }),
    });
    show();
    await screen.findByText("Ticket 1");

    fireEvent.drop(column("Assigned"), { dataTransfer: { getData: () => "HDN-1" } });
    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "POST")).toMatchObject({
        path: "/projects/p/tickets/HDN-1/transition",
        body: { status: "assigned" },
      }),
    );
    expect(screen.queryByRole("alert")).toBeNull();

    blocked = true;
    fireEvent.drop(column("In Progress"), { dataTransfer: { getData: () => "HDN-1" } });
    expect((await screen.findByRole("alert")).textContent).toBe("HDN-1 is blocked by HDN-2");
    expect(server.refusals).toEqual([]);
  });
});
