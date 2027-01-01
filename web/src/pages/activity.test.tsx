// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { ActivityPage } from "./activity";
import { strictServer } from "@/test/strict-server";
import { listTickets, ticketsIn } from "@/test/fixtures";

function show() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/p/activity"]}>
        <Routes>
          <Route path="/projects/:slug/activity" element={<ActivityPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("project activity", () => {
  it("shows the 50 tickets changed most recently in a project with more than 50", async () => {
    // Ticket 120 was changed last. The list's own order puts it on page 3.
    const server = strictServer({
      "GET /projects/{slug}/tickets": listTickets(ticketsIn("in_progress", 120, 1)),
    });
    show();

    await screen.findByText("Ticket 120");
    const rows = screen.getAllByRole("link").map((row) => row.textContent);
    expect(rows).toHaveLength(50);
    expect(rows[0]).toContain("Ticket 120");
    expect(rows[49]).toContain("Ticket 71");
    expect(screen.queryByText("Ticket 70")).toBeNull();

    // One request: the server sorts and cuts the list.
    expect(server.calls.filter((c) => c.path.endsWith("/tickets")).map((c) => c.query.toString())).toEqual([
      "sort=updated_at&order=desc&per_page=50",
    ]);
    expect(server.refusals).toEqual([]);
  });

  it("says so when nothing has happened yet", async () => {
    strictServer();
    show();
    expect(await screen.findByText("No activity yet.")).toBeTruthy();
  });
});
