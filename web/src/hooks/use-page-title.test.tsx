// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, render, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { App } from "@/app";
import { laneDetail } from "@/test/lane-fixtures";
import { ticket } from "@/test/fixtures";
import { refuse, strictServer } from "@/test/strict-server";

// The name of the browser's tab on every page of the app.

const gone = () => refuse(404, "NOT_FOUND", "not found");
const spec = {
  id: "s1", display_id: "HDN-S1", title: "A spec", description: "", goals: [], architecture: "", acceptance_criteria: [],
  status: "draft", author: "ada", created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z",
};

function open(path: string) {
  document.title = "Hadron";
  strictServer({
    "GET /projects/{slug}": ({ params }) => (params.slug === "p" ? { id: "p", name: "Demo", slug: "p" } : gone()),
    "GET /projects/{slug}/tickets/{ticketID}": ({ params }) =>
      params.ticketID === "HDN-9" ? gone() : ticket({ display_id: params.ticketID }),
    "GET /projects/{slug}/specs/{specID}": ({ params }) => (params.specID === "s1" ? spec : gone()),
    "GET /projects/{slug}/specs/{specID}/tickets": [],
    "GET /projects/{slug}/lanes/{laneID}": ({ params }) => (params.laneID === "HDN-L1" ? laneDetail({ display_id: "HDN-L1", name: "A lane" }) : gone()),
  });
  const router = createMemoryRouter([{ path: "*", element: <App /> }], { initialEntries: [path] });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the title of a page", () => {
  it.each([
    ["/projects", "Projects · Hadron"],
    ["/activity", "Live · Hadron"],
    ["/suggestions", "Suggestions · Hadron"],
    ["/onboarding", "Onboarding guide · Hadron"],
    ["/docs", "Documentation · Hadron"],
    ["/docs/lanes", "Lanes · Documentation · Hadron"],
    ["/signed-in", "You are signed in · Hadron"],
    ["/nowhere", "Page not found · Hadron"],
    ["/projects/p", "Dashboard · Demo · Hadron"],
    ["/projects/p/specs", "Specs · Demo · Hadron"],
    ["/projects/p/board", "Board · Demo · Hadron"],
    ["/projects/p/lanes", "Lanes · Demo · Hadron"],
    ["/projects/p/sub-projects", "Sub-Projects · Demo · Hadron"],
    ["/projects/p/decisions", "Decisions · Demo · Hadron"],
    ["/projects/p/notes", "Notes · Demo · Hadron"],
    ["/projects/p/activity", "Activity · Demo · Hadron"],
    ["/projects/p/analytics", "Analytics · Demo · Hadron"],
    ["/projects/p/nowhere", "Page not found · Demo · Hadron"],
    ["/projects/p/tickets/HDN-1", "HDN-1 A ticket · Demo · Hadron"],
    ["/projects/p/tickets/HDN-9", "Ticket not found · Demo · Hadron"],
    ["/projects/p/specs/s1", "HDN-S1 A spec · Demo · Hadron"],
    ["/projects/p/specs/HDN-S9", "Spec not found · Demo · Hadron"],
    ["/projects/p/lanes/HDN-L1", "HDN-L1 A lane · Demo · Hadron"],
    ["/projects/p/lanes/HDN-L9", "Lane not found · Demo · Hadron"],
    ["/projects/other/board", "Project not found · Hadron"],
  ])("at %s is %s", async (path, title) => {
    open(path);
    await waitFor(() => expect(document.title).toBe(title), { timeout: 4000 });
  });

  it("says what is loading, and follows the page", async () => {
    const router = open("/projects/p/tickets/HDN-1");
    await waitFor(() => expect(document.title).toMatch(/^Ticket HDN-1 · /), { interval: 1, timeout: 4000 });
    await waitFor(() => expect(document.title).toBe("HDN-1 A ticket · Demo · Hadron"));
    await act(() => router.navigate("/projects/p/board"));
    await waitFor(() => expect(document.title).toBe("Board · Demo · Hadron"));
  });
});
