// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { TicketDetailPage } from "./ticket-detail";
import { BoardPage } from "./board";
import type { Ticket } from "@/lib/types";

// The pages run against a stand-in for the API: fetch answers from a table of
// paths, and every request is recorded.

type Call = { method: string; path: string; body?: unknown };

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
    status: "in_progress",
    attempts: 0,
    review_status: "pending",
    created_at: "2026-12-01T10:00:00Z",
    updated_at: "2026-12-01T10:00:00Z",
    ...over,
  } as Ticket;
}

function serve(routes: Record<string, unknown>): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const path = url.replace(/^.*\/api\/v1/, "").replace(/\?.*$/, "");
      const method = init?.method ?? "GET";
      calls.push({ method, path, body: init?.body ? JSON.parse(init.body as string) : undefined });
      const data = routes[`${method} ${path}`] ?? { items: [] };
      return new Response(JSON.stringify({ data }), { status: 200 });
    }),
  );
  return calls;
}

function show(path: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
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

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("ticket detail", () => {
  it("cancels an open ticket only with a reason", async () => {
    const calls = serve({
      "GET /projects/p/tickets/HDN-1": ticket({}),
      "POST /projects/p/tickets/HDN-1/transition": ticket({ status: "cancelled" }),
    });
    show("/projects/p/tickets/HDN-1");

    fireEvent.click(await screen.findByRole("button", { name: "cancel" }));
    // Nothing is sent until there is a reason.
    expect(calls.filter((c) => c.method === "POST")).toEqual([]);

    fireEvent.change(await screen.findByLabelText("Reason"), { target: { value: "not needed" } });
    fireEvent.click(screen.getByRole("button", { name: "Cancel ticket" }));

    await waitFor(() =>
      expect(calls.filter((c) => c.method === "POST")).toEqual([
        {
          method: "POST",
          path: "/projects/p/tickets/HDN-1/transition",
          body: { status: "cancelled", reason: "not needed" },
        },
      ]),
    );
    await waitFor(() => expect(screen.queryByLabelText("Reason")).toBeNull());
  });

  it("sends an ordinary move straight away, without a reason", async () => {
    const calls = serve({ "GET /projects/p/tickets/HDN-1": ticket({}) });
    show("/projects/p/tickets/HDN-1");

    fireEvent.click(await screen.findByRole("button", { name: "blocked" }));
    await waitFor(() =>
      expect(calls.find((c) => c.method === "POST")?.body).toEqual({ status: "blocked" }),
    );
  });

  it("shows when and by whom a ticket was closed, and offers no further move", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({
        status: "cancelled",
        closed_at: "2026-12-20T10:00:00Z",
        closed_by: "claude-x",
      }),
    });
    show("/projects/p/tickets/HDN-1");

    expect(await screen.findByText(/Cancelled .* by claude-x/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "cancel" })).toBeNull();
    expect(screen.queryByRole("button", { name: "ready" })).toBeNull();
  });

  it("says a done ticket was closed", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({ status: "done", closed_at: "2026-12-20T10:00:00Z" }),
    });
    show("/projects/p/tickets/HDN-1");
    expect(await screen.findByText(/^Closed /)).toBeTruthy();
  });
});

describe("ticket spec", () => {
  const specs = {
    items: [
      { id: "s-old", title: "Lanes spec" },
      { id: "s-new", title: "v0.2 spec" },
    ],
  };

  // Radix Select needs these of the browser, and jsdom has neither.
  function stubSelectSupport() {
    Element.prototype.hasPointerCapture = () => false;
    Element.prototype.scrollIntoView = () => {};
  }

  async function choose(option: string) {
    stubSelectSupport();
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    const trigger = await screen.findByRole("combobox", { name: "Spec" });
    fireEvent.keyDown(trigger, { key: "Enter" });
    fireEvent.click(await screen.findByRole("option", { name: option }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
  }

  it("moves a ticket to another spec from the edit form", async () => {
    const calls = serve({
      "GET /projects/p/tickets/HDN-1": ticket({ spec_id: "s-old" }),
      "GET /projects/p/specs": specs,
    });
    show("/projects/p/tickets/HDN-1");

    await choose("v0.2 spec");
    await waitFor(() =>
      expect(calls.find((c) => c.method === "PATCH")?.body).toMatchObject({ spec_id: "s-new" }),
    );
  });

  it("takes a ticket out of its spec", async () => {
    const calls = serve({
      "GET /projects/p/tickets/HDN-1": ticket({ spec_id: "s-old" }),
      "GET /projects/p/specs": specs,
    });
    show("/projects/p/tickets/HDN-1");

    await choose("No spec");
    await waitFor(() =>
      expect(calls.find((c) => c.method === "PATCH")?.body).toMatchObject({ spec_id: null }),
    );
  });

  it("leaves the spec out of a save that did not change it", async () => {
    const calls = serve({
      // The ticket's spec is not in the list, as a deleted one is not.
      "GET /projects/p/tickets/HDN-1": ticket({ spec_id: "s-gone" }),
      "GET /projects/p/specs": specs,
    });
    show("/projects/p/tickets/HDN-1");

    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    expect((await screen.findByRole("combobox", { name: "Spec" })).textContent).toContain(
      "Current spec",
    );
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(calls.some((c) => c.method === "PATCH")).toBe(true));
    expect(calls.find((c) => c.method === "PATCH")?.body).not.toHaveProperty("spec_id");
  });

  it("offers no spec to choose in a project without specs", async () => {
    serve({ "GET /projects/p/tickets/HDN-1": ticket({}) });
    show("/projects/p/tickets/HDN-1");

    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    await screen.findByRole("button", { name: "Save" });
    expect(screen.queryByRole("combobox", { name: "Spec" })).toBeNull();
  });
});

describe("deleted ticket", () => {
  it("is shown by its link, says it is deleted and offers no change", async () => {
    const calls = serve({
      "GET /projects/p/tickets/HDN-1": ticket({
        status: "ready",
        deleted_at: "2026-12-20T10:00:00Z",
        deleted_by: "claude-x",
        links: [
          { type: "related", direction: "out", ticket_id: "t2", display_id: "HDN-2", title: "Other", status: "ready" },
        ],
      }),
    });
    show("/projects/p/tickets/HDN-1");

    const notice = await screen.findByRole("status");
    expect(notice.textContent).toMatch(/This ticket was deleted on .* by claude-x\. It is kept/);
    expect(screen.getByText("A ticket")).toBeTruthy();
    for (const name of ["assigned", "cancel", "Edit", "Delete"]) {
      expect(screen.queryByRole("button", { name })).toBeNull();
    }
    expect(calls.filter((c) => c.method !== "GET")).toEqual([]);
  });

  it("marks a link to a deleted ticket", async () => {
    serve({
      "GET /projects/p/tickets/HDN-1": ticket({
        links: [
          { type: "related", direction: "out", ticket_id: "t2", display_id: "HDN-2", title: "Gone", status: "ready", deleted: true },
        ],
      }),
    });
    show("/projects/p/tickets/HDN-1");

    expect(await screen.findByText("Gone")).toBeTruthy();
    expect(screen.getByText("deleted")).toBeTruthy();
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("is deleted from its page as before, and the board follows", async () => {
    const calls = serve({ "GET /projects/p/tickets/HDN-1": ticket({}) });
    show("/projects/p/tickets/HDN-1");

    fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
    expect(await screen.findByText(/HDN-1 is not used again/)).toBeTruthy();
    const buttons = screen.getAllByRole("button", { name: "Delete" });
    fireEvent.click(buttons[buttons.length - 1]);

    await waitFor(() =>
      expect(calls.filter((c) => c.method === "DELETE")).toEqual([
        { method: "DELETE", path: "/projects/p/tickets/HDN-1", body: undefined },
      ]),
    );
  });
});

describe("board", () => {
  it("leaves cancelled tickets off the columns and says how many there are", async () => {
    serve({
      "GET /projects/p/tickets": {
        items: [
          ticket({ id: "a", display_id: "HDN-1", title: "Kept", status: "ready" }),
          ticket({ id: "b", display_id: "HDN-2", title: "Dropped", status: "cancelled" }),
        ],
      },
    });
    show("/projects/p/board");

    expect(await screen.findByText("Kept")).toBeTruthy();
    expect(screen.queryByText("Dropped")).toBeNull();
    expect(screen.getByText("1 cancelled ticket is not shown.")).toBeTruthy();
  });

  it("says nothing about cancelled tickets when there are none", async () => {
    serve({
      "GET /projects/p/tickets": { items: [ticket({ title: "Kept", status: "ready" })] },
    });
    show("/projects/p/board");
    expect(await screen.findByText("Kept")).toBeTruthy();
    expect(screen.queryByText(/not shown/)).toBeNull();
  });
});
