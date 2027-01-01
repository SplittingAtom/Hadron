// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { TicketDetailPage } from "./ticket-detail";
import type { ExecutionLogEntry, Ticket, TicketReference } from "@/lib/types";

// A7 on the ticket page: the references the API resolved are links wherever
// the page shows the ticket's text.

function reference(n: number, over: Partial<TicketReference> = {}): TicketReference {
  return { display_id: `HDN-${n}`, ticket_id: `t${n}`, title: `Ticket ${n}`, status: "done", ...over };
}

const ticket: Partial<Ticket> = {
  id: "t1",
  display_id: "HDN-1",
  project_id: "p",
  title: "A ticket",
  description: "Follows HDN-2, not HDN-99.",
  agent_notes: "Blocked on HDN-3.",
  completion_summary: "Done as in HDN-4.",
  verification: "Same check as HDN-5 and HDN-98.",
  acceptance_criteria: [],
  ticket_type: "feature",
  priority: "medium",
  status: "in_review",
  attempts: 1,
  references: [reference(2), reference(3), reference(4), reference(5, { deleted: true })],
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
};

const log: ExecutionLogEntry[] = [
  {
    id: "l1",
    ticket_id: "t1",
    attempt: 1,
    timestamp: "2026-12-01T10:00:00Z",
    event_type: "progress",
    kind: "info",
    message: "Same cause as HDN-6, unlike HDN-97",
    references: [reference(6)],
  },
  {
    id: "l2",
    ticket_id: "t1",
    attempt: 1,
    timestamp: "2026-12-01T10:01:00Z",
    event_type: "progress",
    kind: "info",
    message: "HDN-2 named in a message that resolved nothing",
  },
];

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("ticket page references", () => {
  it("links each resolved reference to its ticket and leaves the rest as text", async () => {
    const routes: Record<string, unknown> = {
      "/projects/p/tickets/HDN-1": ticket,
      "/projects/p/tickets/HDN-1/log": { items: log, pagination: { total: 2, page: 1, per_page: 50, pages: 1 } },
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        const path = url.replace(/^.*\/api\/v1/, "").replace(/\?.*$/, "");
        return new Response(JSON.stringify({ data: routes[path] ?? { items: [] } }), { status: 200 });
      }),
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { container } = render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={["/projects/p/tickets/HDN-1"]}>
          <Routes>
            <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    // Description, notes, completion summary, verification and a log message.
    for (const n of [2, 3, 4, 5, 6]) {
      const link = await screen.findByRole("link", { name: `HDN-${n}` });
      expect(link.getAttribute("href")).toBe(`/projects/p/tickets/HDN-${n}`);
    }
    expect(screen.getByRole("link", { name: "HDN-5" }).getAttribute("title")).toBe("Ticket 5 (deleted)");
    expect(screen.getAllByRole("link", { name: "HDN-2" })).toHaveLength(1);

    for (const missing of ["HDN-99", "HDN-98", "HDN-97"]) {
      expect(screen.queryByRole("link", { name: missing })).toBeNull();
      expect(container.textContent).toContain(missing);
    }
  });
});
