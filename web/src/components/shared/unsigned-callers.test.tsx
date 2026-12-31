// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { ProjectListPage } from "@/pages/project-list";
import { session } from "@/lib/session";
import { paginate, refuse, strictServer, type Answer, type Call } from "@/test/strict-server";
import type { SiteRole, UnsignedCaller, UnsignedCallersReport } from "@/lib/types";

// The report of unsigned callers on the home page (internal/api/handlers/unsigned.go).

const caller = (over: Partial<UnsignedCaller>): UnsignedCaller => ({
  method: "GET", route: "/api/v1/projects/{slug}/tickets", client: "curl", requests: 1,
  first_seen: "2030-01-02T12:00:00Z", last_seen: "2030-01-05T12:00:00Z", ...over,
});

beforeEach(() => {
  window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as unknown as typeof window.matchMedia;
});
afterEach(() => {
  cleanup();
  session.reset();
  vi.unstubAllGlobals();
});

function home(role: SiteRole, answer: Answer = {}) {
  const server = strictServer({
    "GET /me": { sign_in: "optional", user: { id: "ada", email: "ada@example.com", display_name: "Ada", site_role: role } },
    "GET /projects": ({ query }: Call) => paginate([], query),
    "GET /unsigned-callers": answer,
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <ProjectListPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

async function open(report: Partial<UnsignedCallersReport> | ReturnType<typeof refuse>) {
  home("admin", "callers" in report ? { sign_in: "optional", days: 30, total: report.callers?.length, ...report } : (report as Answer));
  fireEvent.click(await screen.findByRole("button", { name: "Unsigned Callers" }));
  return screen.findByRole("dialog");
}

describe("unsigned callers", () => {
  it("are not shown to a Hadron User", async () => {
    const server = home("user");
    await screen.findByText(/Ask a Project Admin to add you/);
    expect(screen.queryByRole("button", { name: "Unsigned Callers" })).toBeNull();
    expect(server.calls.some((c) => c.path.includes("unsigned"))).toBe(false);
  });

  it("are listed by program, with what each asked for", async () => {
    const dialog = await open({
      callers: [
        caller({ requests: 1200 }),
        caller({ client: "browser", route: "/api/v1/projects" }),
        caller({ method: "PATCH", route: "/api/v1/projects/{slug}", requests: 3 }),
        caller({ client: "constructor" }),
      ],
      total: 9,
    });
    const curl = (await within(dialog).findByRole("heading", { name: "curl" })).closest("li")!;
    expect(curl.textContent).toContain(`${(1203).toLocaleString()} requests`);
    expect(within(curl).getByText("GET /projects/{slug}/tickets")).toBeTruthy();
    expect(within(curl).getByText("PATCH /projects/{slug}")).toBeTruthy();
    expect(within(dialog).getByRole("heading", { name: "Web browser" }).closest("li")!.textContent).toContain("1 request");
    // A program may be called anything.
    expect(within(dialog).getByRole("heading", { name: "constructor" })).toBeTruthy();
    expect(within(dialog).getByText("The latest 4 of 9 are shown.")).toBeTruthy();
    expect(within(dialog).getByText(/would be refused if it were required/)).toBeTruthy();
  });

  it("says when there are none", async () => {
    const dialog = await open({ callers: [] });
    expect(await within(dialog).findByText("None in the last 30 days.")).toBeTruthy();
  });

  it("says that they are refused once sign-in is required", async () => {
    const dialog = await open({ sign_in: "required", callers: [caller({})] });
    expect(await within(dialog).findByText(/refused and no longer counted/)).toBeTruthy();
  });

  it("says what went wrong", async () => {
    const dialog = await open(refuse(500, "INTERNAL_ERROR", "failed to list unsigned callers"));
    expect((await within(dialog).findByRole("alert")).textContent).toBe("failed to list unsigned callers");
  });
});
