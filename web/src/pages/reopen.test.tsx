// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { TicketDetailPage } from "./ticket-detail";
import type { Ticket } from "@/lib/types";

function show(ticket: Partial<Ticket>) {
  const data = {
    id: "t1",
    display_id: "HDN-1",
    project_id: "p",
    title: "A ticket",
    description: "What to do",
    acceptance_criteria: [],
    ticket_type: "feature",
    priority: "medium",
    status: "done",
    attempts: 1,
    created_at: "2026-12-01T10:00:00Z",
    updated_at: "2026-12-01T10:00:00Z",
    ...ticket,
  };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const body = url.includes("/log") ? { items: [], pagination: { total: 0, page: 1, per_page: 50, pages: 0 } } : data;
      return new Response(JSON.stringify({ data: body }), { status: 200 });
    }),
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/p/tickets/HDN-1"]}>
        <Routes>
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// Reopening takes an owner key: the page says so, names the command that
// does it, and offers a Reopen button that asks for the key before anything
// is sent (gate-approval.test.tsx follows the button through). It is not one
// of the ticket's moves.
describe("a closed ticket's page", () => {
  for (const status of ["done", "cancelled"] as const) {
    it(`says a ${status} ticket needs an owner key to reopen, and asks for the key`, async () => {
      show({ status, closed_at: "2026-12-20T10:00:00Z" });

      const note = await screen.findByRole("note");
      expect(note.querySelector("p")?.textContent).toBe(
        'This ticket is closed. Reopening it needs an owner API key: hadron reopen HDN-1 --reason="..."',
      );
      expect(screen.queryByRole("button", { name: "ready" })).toBeNull();

      fireEvent.click(screen.getByRole("button", { name: "Reopen..." }));
      expect(await screen.findByRole("dialog", { name: "Enter the owner key" })).toBeTruthy();
      const sent = vi.mocked(fetch).mock.calls.filter(([, init]) => init?.method && init.method !== "GET");
      expect(sent).toEqual([]);
    });
  }

  it("names a ticket without a display id by its id", async () => {
    show({ status: "done", display_id: undefined });
    expect((await screen.findByRole("note")).textContent).toContain("hadron reopen t1 ");
  });

  it("says nothing of reopening on an open ticket or a deleted one", async () => {
    show({ status: "in_review" });
    expect(await screen.findByRole("button", { name: "done" })).toBeTruthy();
    expect(screen.queryByRole("note")).toBeNull();
    cleanup();

    show({ status: "done", deleted_at: "2026-12-21T10:00:00Z" });
    expect(await screen.findByRole("status")).toBeTruthy();
    expect(screen.queryByRole("note")).toBeNull();
  });
});
