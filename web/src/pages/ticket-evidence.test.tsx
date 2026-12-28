// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { TicketDetailPage } from "./ticket-detail";
import type { Ticket } from "@/lib/types";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function show(evidence?: string[]) {
  const ticket: Partial<Ticket> = {
    id: "t1",
    display_id: "HDN-1",
    project_id: "p",
    title: "A finished ticket",
    description: "",
    acceptance_criteria: [],
    ticket_type: "feature",
    priority: "medium",
    status: "in_review",
    attempts: 1,
    evidence,
    created_at: "2026-12-01T10:00:00Z",
    updated_at: "2026-12-01T10:00:00Z",
  };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const data = /\/tickets\/HDN-1$/.test(url.replace(/\?.*$/, "")) ? ticket : { items: [] };
      return new Response(JSON.stringify({ data }), { status: 200 });
    }),
  );
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={["/projects/p/tickets/HDN-1"]}>
        <Routes>
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("completion evidence", () => {
  it("shows each item: a link, a table and a statement", async () => {
    show(["https://example.com/run/1", "| Figure | Value |\n|---|---|\n| tokens | 12 |", "Checked by hand"]);
    const list = await screen.findByRole("list", { name: "Evidence" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(3);
    expect(within(list).getByRole("link").getAttribute("href")).toBe("https://example.com/run/1");
    expect(within(list).getByRole("table").textContent).toContain("tokens");
    expect(within(list).getByText("Checked by hand")).toBeTruthy();
  });

  it("shows no evidence card for a ticket without any", async () => {
    show();
    await screen.findAllByText("A finished ticket");
    expect(screen.queryByText("Completion Evidence")).toBeNull();
  });
});
