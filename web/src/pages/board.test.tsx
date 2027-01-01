// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { BoardPage } from "./board";
import { refuse, strictServer } from "@/test/strict-server";
import { countTickets, doneTicket, listTickets, summarise, ticket, ticketsIn } from "@/test/fixtures";
import type { Ticket, TicketStatus } from "@/lib/types";

// The board runs with its real hooks and API client against a stand-in for
// the server that pages a list as the server does (50 unless asked, 200 at
// most) and refuses what the server refuses.

// ValidTicketTransitions, copied from internal/models/ticket.go: where the
// server lets a ticket go from each status.
const serverAllows: Record<TicketStatus, TicketStatus[]> = {
  backlog: ["ready", "cancelled"],
  ready: ["assigned", "cancelled"],
  assigned: ["in_progress", "ready", "cancelled"],
  in_progress: ["in_review", "blocked", "cancelled"],
  in_review: ["done", "changes_requested", "cancelled"],
  blocked: ["in_progress", "ready", "cancelled"],
  changes_requested: ["in_progress", "ready", "cancelled"],
  done: [],
  cancelled: [],
};

// `count` done tickets numbered from `from`, each closed `daysAgo` days ago.
function doneTickets(count: number, from: number, daysAgo: number): Ticket[] {
  return Array.from({ length: count }, (_, i) => doneTicket(from + i, daysAgo));
}

function serveBoard(all: Ticket[]) {
  return strictServer({
    "GET /projects/{slug}/tickets": listTickets(all),
    "GET /projects/{slug}/tickets/count": countTickets(all),
    "GET /projects/{slug}/tickets/summary": () => summarise(all),
    "POST /projects/{slug}/tickets/{ticketID}/transition": ({ params, body }) => {
      const moved = all.find((t) => t.display_id === params.ticketID)!;
      const to = (body as { status: TicketStatus }).status;
      return serverAllows[moved.status].includes(to)
        ? { ...moved, status: to }
        : refuse(
            400,
            "BAD_REQUEST",
            `invalid transition from ${moved.status} to ${to}; from ${moved.status} a ticket can move to ${serverAllows[moved.status].join(", ")}`,
          );
    },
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

// Waits until the board has asked for its counts.
async function settled(server: ReturnType<typeof strictServer>) {
  await waitFor(() => {
    expect(server.calls.some((c) => c.route.endsWith("/tickets/summary"))).toBe(true);
    expect(server.calls.some((c) => c.route.endsWith("/tickets/count"))).toBe(true);
  });
  // The answers are rendered a tick after they arrive.
  await new Promise((r) => setTimeout(r, 0));
}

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
      ...doneTickets(15, 121, 2),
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
    const all = [...ticketsIn("ready", 430, 1), ...doneTickets(20, 431, 1)];
    const server = serveBoard(all);
    show();

    await screen.findByText("Ticket 450");
    expect(screen.getAllByRole("link")).toHaveLength(450);
    const pages = server.calls
      .filter((c) => c.route === "GET /projects/{slug}/tickets" && c.query.get("status") !== "done")
      .map((c) => `${c.query.get("per_page")}/${c.query.get("page")}`);
    expect(pages).toEqual(["200/1", "200/2", "200/3"]);
    expect(server.refusals).toEqual([]);
  });

  it("shows blocked and changes-requested tickets in columns of their own", async () => {
    const all = [
      ...ticketsIn("in_progress", 2, 1),
      ...ticketsIn("blocked", 3, 3),
      ...ticketsIn("in_review", 1, 6),
      ...ticketsIn("changes_requested", 2, 7),
    ];
    const server = serveBoard(all);
    show();

    await screen.findByText("Ticket 1");
    expect(within(column("Blocked")).getAllByRole("link")).toHaveLength(3);
    expect(within(column("Blocked")).getByText("Ticket 5")).toBeTruthy();
    expect(within(column("Changes requested")).getAllByRole("link")).toHaveLength(2);
    expect(within(column("Changes requested")).getByText("Ticket 8")).toBeTruthy();
    // Nothing is left to count above the board.
    await settled(server);
    expect(screen.queryByRole("note")).toBeNull();
    expect(server.refusals).toEqual([]);
  });

  it("has eight named columns in the order of the status flow, in a row that scrolls", async () => {
    serveBoard([...ticketsIn("blocked", 1, 1), ...ticketsIn("ready", 2, 2)]);
    show();
    await screen.findByText("Ticket 1");

    const board = screen.getByRole("group", { name: "Board columns" });
    expect(within(board).getAllByRole("region").map((c) => c.getAttribute("aria-label"))).toEqual([
      "Backlog, 0 tickets",
      "Ready, 2 tickets",
      "Assigned, 0 tickets",
      "In Progress, 0 tickets",
      "Blocked, 1 ticket",
      "Review, 0 tickets",
      "Changes requested, 0 tickets",
      "Done, 0 tickets",
    ]);
    // jsdom lays nothing out, so the width is checked where it is set: each
    // column is at least 13rem (208px) wide, the row is one line of columns,
    // and what does not fit is scrolled to. Eight columns and seven gaps need
    // 1748px, more than the 1232px the page gives the board at most.
    const classes = board.className.split(" ");
    expect(classes).toContain("grid-flow-col");
    expect(classes).toContain("auto-cols-[minmax(13rem,1fr)]");
    expect(classes).toContain("overflow-x-auto");
    expect(classes.some((c) => c.startsWith("grid-cols-"))).toBe(false);
  });

  it("keeps the stage badge and the cost on a card in the new columns", async () => {
    const [stuck] = ticketsIn("blocked", 1, 1);
    const [back] = ticketsIn("changes_requested", 1, 2);
    serveBoard([
      { ...stuck, stage: "waiting_on_owner", cost: { tokens_in: 1200, tokens_out: 300, dollars: 0.42 } },
      { ...back, stage: "building", cost: { tokens_in: 10, tokens_out: 5, dollars: 1.5 } },
    ]);
    show();

    const blocked = within(await screen.findByRole("region", { name: /^Blocked/ }));
    expect(blocked.getByLabelText("Stage: waiting on owner")).toBeTruthy();
    expect(blocked.getByText(/\$0\.42/)).toBeTruthy();
    const changes = within(screen.getByRole("region", { name: /^Changes requested/ }));
    expect(changes.getByLabelText("Stage: building")).toBeTruthy();
    expect(changes.getByText(/\$1\.50/)).toBeTruthy();
  });

  it("asks for every open status in one list, and counts only the cancelled", async () => {
    const all = [
      ...ticketsIn("ready", 2, 1),
      ...ticketsIn("blocked", 3, 3),
      ...ticketsIn("changes_requested", 1, 6),
      ...ticketsIn("cancelled", 60, 7),
    ];
    const server = serveBoard(all);
    show();

    await screen.findByText("Ticket 1");
    expect(screen.getAllByRole("link")).toHaveLength(6);
    expect((await screen.findByRole("note")).textContent).toBe(
      "Not shown, because the board has no column for them: 60 cancelled.",
    );

    const lists = server.calls.filter((c) => c.route === "GET /projects/{slug}/tickets");
    expect(lists.map((c) => c.query.get("status")).sort()).toEqual([
      "backlog,ready,assigned,in_progress,blocked,in_review,changes_requested",
      "done",
    ]);
    expect(server.refusals).toEqual([]);
  });

  it("loads only the tickets closed in the last 14 days into Done, newest first", async () => {
    const all = [
      ...ticketsIn("ready", 1, 1),
      doneTicket(2, 13),
      doneTicket(3, 1),
      doneTicket(4, 5),
      ...doneTickets(230, 100, 20),
      ...doneTickets(20, 400, 90),
    ];
    const server = serveBoard(all);
    show();

    await screen.findByText("Ticket 3");
    await screen.findByRole("link", { name: "250 older done tickets" });
    const done = within(column("Done"));
    expect(done.getAllByRole("link").map((a) => a.textContent)).toEqual([
      "250 older done tickets",
      expect.stringContaining("Ticket 3"),
      expect.stringContaining("Ticket 4"),
      expect.stringContaining("Ticket 2"),
    ]);
    expect(screen.getByRole("heading", { name: "Done (3)" })).toBeTruthy();
    expect(column("Done").textContent).toContain(
      "Closed in the last 14 days. 250 older done tickets are on the dashboard.",
    );
    // The older ones are where the link says: the dashboard's table, on done.
    expect(done.getByRole("link", { name: "250 older done tickets" }).getAttribute("href")).toBe(
      "/projects/p?status=done",
    );

    // One list of done tickets, bounded by the day 14 days ago; the 250 older
    // ones are counted by one call and never read.
    const since = new Date(Date.now() - 14 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
    const asked = server.calls
      .filter((c) => c.query.get("status") === "done")
      .map((c) => `${c.route}?${c.query}`);
    expect(asked.sort()).toEqual([
      `GET /projects/{slug}/tickets/count?status=done&closed_before=${since}`,
      `GET /projects/{slug}/tickets?status=done&closed_after=${since}&sort=closed_at&order=desc&per_page=200&page=1`,
    ]);
    expect(server.refusals).toEqual([]);
  });

  it("says nothing of older done tickets when there are none, and counts one as one", async () => {
    const server = serveBoard([doneTicket(1, 3)]);
    show();
    await screen.findByText("Ticket 1");
    await settled(server);
    expect(column("Done").textContent).toContain("Closed in the last 14 days.");
    expect(column("Done").textContent).not.toContain("older");
    cleanup();
    vi.unstubAllGlobals();

    // Only old done tickets: the board is shown, not "No tickets yet".
    serveBoard([doneTicket(1, 40)]);
    show();
    expect(await screen.findByRole("link", { name: "1 older done ticket" })).toBeTruthy();
    expect(column("Done").textContent).toContain("1 older done ticket is on the dashboard.");
    expect(screen.queryByText(/No tickets yet/)).toBeNull();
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

  it("shows a failed read of either list, and reads both again on retry", async () => {
    let down = true;
    const all = [...ticketsIn("blocked", 1, 1), doneTicket(2, 1)];
    const server = strictServer({
      "GET /projects/{slug}/tickets": (call) =>
        down && call.query.get("status") === "done"
          ? refuse(500, "INTERNAL_ERROR", "failed to list tickets")
          : listTickets(all)(call),
      "GET /projects/{slug}/tickets/count": countTickets(all),
      "GET /projects/{slug}/tickets/summary": () => summarise(all),
    });
    show();

    expect(await screen.findByText("failed to list tickets")).toBeTruthy();
    expect(screen.queryByText("Ticket 1")).toBeNull();
    down = false;
    fireEvent.click(screen.getByRole("button", { name: /retry/i }));
    expect(await screen.findByText("Ticket 2")).toBeTruthy();
    expect(within(column("Blocked")).getByText("Ticket 1")).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });

  it("creates a ticket with a body the server accepts", async () => {
    const server = serveBoard(ticketsIn("ready", 1, 1));
    show();

    fireEvent.click(await screen.findByRole("button", { name: /New Ticket/ }));
    fireEvent.change(await screen.findByPlaceholderText("Ticket title"), {
      target: { value: "From the board" },
    });
    fireEvent.change(screen.getByPlaceholderText("Describe the work..."), { target: { value: "Why" } });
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

  it("moves a dropped ticket, and shows the server's refusal of a start with an unfinished blocker", async () => {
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
    expect((await screen.findByRole("alert")).textContent).toBe(
      "HDN-1 was not moved: HDN-1 is blocked by HDN-2",
    );
    expect(server.refusals).toEqual([]);
  });

  it("shows the server's refusal of a drop the status flow does not allow", async () => {
    const all = [
      ...ticketsIn("blocked", 1, 1),
      ...ticketsIn("ready", 1, 2),
      ...ticketsIn("changes_requested", 1, 3),
    ];
    const server = serveBoard(all);
    show();
    await screen.findByText("Ticket 1");
    const drop = (id: string, on: string) =>
      fireEvent.drop(column(on), { dataTransfer: { getData: () => id } });
    const moves = () =>
      server.calls.filter((c) => c.method === "POST").map((c) => (c.body as { status: string }).status);

    // Out of Blocked to Review: refused, and the answer names what is allowed.
    drop("HDN-1", "Review");
    expect((await screen.findByRole("alert")).textContent).toBe(
      "HDN-1 was not moved: invalid transition from blocked to in_review; from blocked a ticket can move to in_progress, ready, cancelled",
    );
    // Into Blocked from Ready: only a ticket in progress can be blocked.
    drop("HDN-2", "Blocked");
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toBe(
        "HDN-2 was not moved: invalid transition from ready to blocked; from ready a ticket can move to assigned, cancelled",
      ),
    );
    // Into Changes requested from Blocked: only a ticket in review can be sent back.
    drop("HDN-1", "Changes requested");
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("from blocked to changes_requested"));

    // Out of Changes requested to In Progress: allowed, and the refusal goes.
    drop("HDN-3", "In Progress");
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
    expect(moves()).toEqual(["in_review", "blocked", "changes_requested", "in_progress"]);

    // A card dropped on the column it is in is not a move: nothing is sent.
    drop("HDN-1", "Blocked");
    await new Promise((r) => setTimeout(r, 0));
    expect(moves()).toHaveLength(4);
    expect(server.refusals).toEqual([]);
  });
});
