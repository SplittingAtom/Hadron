// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { TicketDetailPage } from "./ticket-detail";
import { BoardPage } from "./board";
import type { Ticket, TicketDependency } from "@/lib/types";

// The pages run against a stand-in for the API. A route answers with data, or
// with a refusal when it is given as { refuse: [status, code, message] }.

type Call = { method: string; url: string; body?: unknown };
type Refusal = { refuse: [number, string, string] };

function ticket(over: Partial<Ticket>): Ticket {
  return {
    id: "t1",
    display_id: "HDN-1",
    project_id: "p",
    title: "A ticket",
    description: "What to do",
    acceptance_criteria: [],
    ticket_type: "feature",
    priority: "medium",
    status: "assigned",
    attempts: 0,
    review_status: "pending",
    created_at: "2026-12-01T10:00:00Z",
    updated_at: "2026-12-01T10:00:00Z",
    ...over,
  } as Ticket;
}

function dep(over: Partial<TicketDependency>): TicketDependency {
  return {
    direction: "blocked_by",
    ticket_id: "uuid-2",
    display_id: "HDN-2",
    title: "Must be first",
    status: "in_progress",
    blocking: true,
    ...over,
  };
}

function serve(routes: Record<string, unknown>): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (full: string, init?: RequestInit) => {
      const url = full.replace(/^.*\/api\/v1/, "");
      const method = init?.method ?? "GET";
      calls.push({ method, url, body: init?.body ? JSON.parse(init.body as string) : undefined });
      // An answer may be a function of the request's URL, query included.
      const routed = routes[`${method} ${url.replace(/\?.*$/, "")}`] ?? { items: [], pagination: { total: 0, page: 1, per_page: 50, pages: 0 } };
      const answer = typeof routed === "function" ? routed(url) : routed;
      const refusal = (answer as Refusal).refuse;
      if (refusal) {
        return new Response(JSON.stringify({ error: { code: refusal[1], message: refusal[2] } }), {
          status: refusal[0],
        });
      }
      return new Response(JSON.stringify({ data: answer }), { status: 200 });
    }),
  );
  return calls;
}

function show(path: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
          <Route path="/projects/:slug/board" element={<BoardPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const writes = (calls: Call[]) => calls.filter((c) => c.method !== "GET");

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("dependencies on the ticket page", () => {
  it("shows what the ticket waits on and what waits on it", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({
        dependencies: [
          dep({}),
          dep({ ticket_id: "uuid-3", display_id: "HDN-3", title: "Finished", status: "done", blocking: false }),
          dep({ ticket_id: "uuid-4", display_id: undefined, title: "Gone", deleted: true, blocking: false }),
          dep({ direction: "blocks", ticket_id: "uuid-5", display_id: "HDN-5", title: "Waits on this", status: "ready" }),
        ],
      }),
    });
    show("/projects/p/tickets/HDN-1");

    const blocker = await screen.findByRole("link", { name: "HDN-2" });
    expect(blocker.getAttribute("href")).toBe("/projects/p/tickets/HDN-2");
    expect(screen.getByText("Must be first")).toBeTruthy();
    expect(screen.getAllByText("Blocked by")).toHaveLength(3);
    expect(screen.getAllByText("Blocks")).toHaveLength(1);
    expect(screen.getByText("Waits on this")).toBeTruthy();
    // A blocker that is done or deleted is still listed, and said not to block.
    expect(screen.getAllByText("no longer blocking")).toHaveLength(2);
    expect(screen.getByText("deleted")).toBeTruthy();
    // One without a display id is named by the start of its id.
    expect(screen.getByRole("link", { name: "uuid-4" }).getAttribute("href")).toBe(
      "/projects/p/tickets/uuid-4",
    );
  });

  it("says so when there are none, and adds one in either direction", async () => {
    const calls = serve({
      "GET /projects/p/tickets/HDN-1": ticket({}),
      "POST /projects/p/tickets/HDN-1/dependencies": ticket({ dependencies: [dep({})] }),
    });
    show("/projects/p/tickets/HDN-1");

    expect(await screen.findByText(/waits on nothing/)).toBeTruthy();
    const add = screen.getByRole("button", { name: "Add dependency" }) as HTMLButtonElement;
    const other = screen.getByLabelText("Other ticket") as HTMLInputElement;
    // Nothing to send until a ticket is named.
    expect(add.disabled).toBe(true);
    fireEvent.submit(add.closest("form")!);
    expect(writes(calls)).toEqual([]);

    fireEvent.change(other, { target: { value: " HDN-2 " } });
    fireEvent.click(add);
    await waitFor(() =>
      expect(writes(calls)).toEqual([
        { method: "POST", url: "/projects/p/tickets/HDN-1/dependencies", body: { blocked_by: ["HDN-2"] } },
      ]),
    );
    await waitFor(() => expect(other.value).toBe(""));

    fireEvent.change(screen.getByLabelText("Dependency direction"), { target: { value: "blocks" } });
    fireEvent.change(other, { target: { value: "HDN-9" } });
    fireEvent.click(add);
    await waitFor(() => expect(writes(calls)[1]?.body).toEqual({ blocks: ["HDN-9"] }));
  });

  it("removes one by the other ticket's id", async () => {
    const calls = serve({
      "GET /projects/p/tickets/HDN-1": ticket({
        dependencies: [dep({}), dep({ direction: "blocks", ticket_id: "uuid-5", display_id: "HDN-5" })],
      }),
      "DELETE /projects/p/tickets/HDN-1/dependencies": ticket({}),
    });
    show("/projects/p/tickets/HDN-1");

    fireEvent.click(await screen.findByRole("button", { name: "Remove blocked by HDN-2" }));
    await waitFor(() =>
      expect(writes(calls)).toEqual([
        { method: "DELETE", url: "/projects/p/tickets/HDN-1/dependencies?blocked_by=uuid-2", body: undefined },
      ]),
    );
    fireEvent.click(screen.getByRole("button", { name: "Remove blocks HDN-5" }));
    await waitFor(() =>
      expect(writes(calls)[1]?.url).toBe("/projects/p/tickets/HDN-1/dependencies?blocks=uuid-5"),
    );
  });

  it("shows the server's refusal and keeps what was typed", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({}),
      "POST /projects/p/tickets/HDN-1/dependencies": {
        refuse: [400, "BAD_REQUEST", "HDN-1 cannot depend on itself"],
      },
    });
    show("/projects/p/tickets/HDN-1");

    const other = (await screen.findByLabelText("Other ticket")) as HTMLInputElement;
    fireEvent.change(other, { target: { value: "HDN-1" } });
    fireEvent.click(screen.getByRole("button", { name: "Add dependency" }));

    expect((await screen.findByRole("alert")).textContent).toBe("HDN-1 cannot depend on itself");
    expect(other.value).toBe("HDN-1");
  });

  it("does not offer to start a ticket with an unfinished blocker, and says why", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({
        dependencies: [
          dep({}),
          dep({ ticket_id: "abcdefgh-9", display_id: undefined, title: "No display id" }),
          dep({ ticket_id: "uuid-3", display_id: "HDN-3", status: "done", blocking: false }),
        ],
      }),
    });
    show("/projects/p/tickets/HDN-1");

    const note = await screen.findByRole("note");
    expect(note.textContent).toMatch(/^Blocked by HDN-2, abcdefgh: .* until they are done or cancelled\.$/);
    expect((screen.getByRole("button", { name: "in progress" }) as HTMLButtonElement).disabled).toBe(true);
    // Moves that do not start the work stay open.
    expect((screen.getByRole("button", { name: "ready" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("offers the start once the only blocker is closed", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({
        dependencies: [dep({ status: "cancelled", blocking: false })],
      }),
    });
    show("/projects/p/tickets/HDN-1");

    const start = (await screen.findByRole("button", { name: "in progress" })) as HTMLButtonElement;
    expect(start.disabled).toBe(false);
    expect(screen.queryByRole("note")).toBeNull();
  });

  it("names a single blocker in the singular", async () => {
    serve({ "GET /projects/p/tickets/HDN-1": ticket({ dependencies: [dep({})] }) });
    show("/projects/p/tickets/HDN-1");
    expect((await screen.findByRole("note")).textContent).toMatch(/until it is done or cancelled/);
  });

  it("shows a refused move", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({}),
      "POST /projects/p/tickets/HDN-1/transition": {
        refuse: [400, "BLOCKED", "ticket is blocked by unfinished work: HDN-2 (ready)"],
      },
    });
    show("/projects/p/tickets/HDN-1");

    fireEvent.click(await screen.findByRole("button", { name: "in progress" }));
    expect((await screen.findByRole("alert")).textContent).toContain("blocked by unfinished work: HDN-2");
  });

  it("lists a deleted ticket's dependencies and offers no change to them", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({
        deleted_at: "2026-12-20T10:00:00Z",
        dependencies: [dep({})],
      }),
    });
    show("/projects/p/tickets/HDN-1");

    expect(await screen.findByText("Must be first")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Remove/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Add dependency" })).toBeNull();
    expect(screen.queryByRole("note")).toBeNull();
  });

  it("leaves the section off a deleted ticket that has none", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({ deleted_at: "2026-12-20T10:00:00Z" }),
    });
    show("/projects/p/tickets/HDN-1");

    expect(await screen.findByRole("status")).toBeTruthy();
    expect(screen.queryByText("Dependencies")).toBeNull();
  });

  it("suggests no display id when the ticket has none", async () => {
    serve({ "GET /projects/p/tickets/t1": ticket({ display_id: undefined }) });
    show("/projects/p/tickets/t1");
    expect(((await screen.findByLabelText("Other ticket")) as HTMLInputElement).placeholder).toBe("Ticket id");
  });
});

describe("dependencies on the board", () => {
  it("says why a blocked ticket dropped on In Progress did not move", async () => {
    const calls = serve({
      // The board lists open tickets and done tickets apart; this one is open.
      "GET /projects/p/tickets": (url: string) => ({
        items: url.includes("status=done") ? [] : [ticket({ title: "Waits" })],
      }),
      "POST /projects/p/tickets/HDN-1/transition": {
        refuse: [400, "BLOCKED", "ticket is blocked by unfinished work: HDN-2 (ready)"],
      },
    });
    show("/projects/p/board");

    await screen.findByText("Waits");
    const column = screen.getByText(/^In Progress \(/).parentElement!;
    fireEvent.drop(column, { dataTransfer: { getData: () => "HDN-1" } });

    expect((await screen.findByRole("alert")).textContent).toContain("blocked by unfinished work: HDN-2");
    expect(writes(calls)).toEqual([
      { method: "POST", url: "/projects/p/tickets/HDN-1/transition", body: { status: "in_progress" } },
    ]);
  });
});
