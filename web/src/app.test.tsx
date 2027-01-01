// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { App } from "@/app";
import { otherParts } from "@/pages";
import { paginate, strictServer } from "@/test/strict-server";

// The whole app, with a page that fails while it renders.
vi.mock("@/pages/analytics", () => ({
  AnalyticsPage: () => {
    throw new Error("x is undefined");
  },
}));
vi.mock("@/components/shared/whats-new", () => ({ WhatsNew: () => null, WhatsNewButton: () => null }));

// Compiling a page on a busy machine can take longer than a test waits for it.
beforeAll(async () => {
  for (const load of otherParts) expect(await load()).toBeTruthy();
}, 60_000);
beforeEach(() => {
  vi.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.head.innerHTML = "";
});

const project = { id: "p", name: "Hadron", slug: "p", code: "HDN" };

function open(path: string, build = "build-under-test") {
  document.head.innerHTML = '<meta name="hadron-build" content="build-under-test">';
  strictServer({
    "GET /projects": ({ query }) => paginate([project], query),
    "GET /projects/{slug}": project,
    "GET /build.json": { id: build },
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <App />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("the app, page by page", () => {
  it("keeps the project's header and the update notice when a page fails, and goes on from there", async () => {
    open("/projects/p/analytics", "a-newer-build");
    expect((await screen.findByRole("alert")).textContent).toContain("This page could not be loaded");
    fireEvent.focus(window);
    expect(await screen.findByText("Hadron was updated. Reload to get the latest version.")).toBeTruthy();

    fireEvent.click(screen.getByRole("link", { name: "Specs" }));
    expect(await screen.findByRole("heading", { name: "Specifications" })).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("shows a docs page with its text rendered from the start", async () => {
    open("/docs/lanes");
    expect(await screen.findByRole("heading", { level: 1, name: "Lanes" })).toBeTruthy();
    expect(screen.queryByText(/^# Lanes/)).toBeNull();
  });
});
