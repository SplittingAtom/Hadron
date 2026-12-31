// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { AuditLogDialog } from "@/components/shared/audit-log";
import { ProjectListPage } from "@/pages/project-list";
import { AUDIT_ACTIONS } from "@/lib/audit";
import { session } from "@/lib/session";
import { paginate, refuse, routes, strictServer, type Answer, type Call } from "@/test/strict-server";
import type { AuditEntry, SiteRole } from "@/lib/types";

// The audit log on the home page and in Project Settings (internal/api/handlers/audit.go).

const entry = (over: Partial<AuditEntry>): AuditEntry => ({
  id: 1, at: "2030-01-02T12:00:00Z", action: "key_created", actor: "Ada", user_id: "ada-id", detail: {}, ...over,
});

beforeEach(() => {
  window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as unknown as typeof window.matchMedia;
});
afterEach(() => {
  cleanup();
  session.reset();
  vi.unstubAllGlobals();
});

const show = (what: React.ReactNode) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>{what}</MemoryRouter>
    </QueryClientProvider>,
  );

function home(role: SiteRole, entries: Answer) {
  const server = strictServer({
    "GET /me": { sign_in: "required", user: { id: "ada", email: "ada@example.com", display_name: "Ada", site_role: role } },
    "GET /projects": ({ query }: Call) => paginate([], query),
    "GET /audit": entries,
  });
  show(<ProjectListPage />);
  return server;
}

async function openAll(entries: AuditEntry[]) {
  const server = home("admin", ({ query }: Call) => paginate(entries, query));
  fireEvent.click(await screen.findByRole("button", { name: "Audit Log" }));
  return { server, dialog: within(await screen.findByRole("dialog")) };
}

const asked = (server: { calls: Call[] }) => Object.fromEntries(server.calls.filter((c) => c.path.endsWith("/audit")).at(-1)!.query);

describe("the audit log", () => {
  it("knows the server's actions", () => {
    expect(Object.keys(AUDIT_ACTIONS)).toEqual(routes["GET /audit"].query!.action);
  });

  it("is not offered to a Hadron User", async () => {
    const server = home("user", {});
    await screen.findByText(/Ask a Project Admin to add you/);
    expect(screen.queryByRole("button", { name: "Audit Log" })).toBeNull();
    expect(server.calls.some((c) => c.path.includes("audit"))).toBe(false);
  });

  it("says who did what, where and when", async () => {
    const { dialog } = await openAll([
      entry({ id: 3, project_slug: "gone", detail: { name: "ci", key_id: "k-1", fields: ["name", "code"], more: { a: 1 } } }),
      entry({ id: 2, action: "sign_in_refused", actor: "", user_id: undefined, detail: { reason: "state" } }),
      entry({ id: 1, action: "added_later" as AuditEntry["action"], actor: "server operator", user_id: undefined }),
    ]);
    const [made, refused, unknown] = within(await dialog.findByRole("list", { name: "Audit entries" })).getAllByRole("listitem");
    expect(made.textContent).toContain("Key created");
    expect(made.textContent).toContain("Ada in gone");
    expect(made.textContent).toContain("name:ci");
    expect(made.textContent).toContain("key id:k-1");
    expect(made.textContent).toContain("fields:name, code");
    expect(made.textContent).toContain('more:{"a":1}');
    expect(made.querySelector("time")!.dateTime).toBe("2030-01-02T12:00:00Z");
    expect(refused.textContent).toContain("Nobody known");
    expect(unknown.textContent).toContain("added_later");
    expect(dialog.getByText("3 entries")).toBeTruthy();
  });

  it("is filtered, and exported as it is filtered", async () => {
    const { server, dialog } = await openAll([entry({})]);
    await dialog.findByText("1 entry");
    expect(asked(server)).toEqual({ page: "1" });
    fireEvent.change(dialog.getByLabelText("Person"), { target: { value: " ad " } });
    fireEvent.change(dialog.getByLabelText("Project"), { target: { value: "gone" } });
    fireEvent.change(dialog.getByLabelText("Action"), { target: { value: "key_created" } });
    fireEvent.change(dialog.getByLabelText("From"), { target: { value: "2030-01-02" } });
    fireEvent.change(dialog.getByLabelText("To"), { target: { value: "2030-01-31" } });
    const filter = {
      person: "ad", project: "gone", action: "key_created",
      // The reader's days, the last one to its end.
      after: new Date(2030, 0, 2).toISOString(), before: new Date(2030, 1, 1).toISOString(),
    };
    await waitFor(() => expect(asked(server)).toEqual({ ...filter, page: "1" }));
    const link = new URL(dialog.getByRole<HTMLAnchorElement>("link", { name: "Export CSV" }).href);
    expect(link.pathname).toBe("/api/v1/audit/export");
    expect(Object.fromEntries(link.searchParams)).toEqual(filter);
    expect(server.refusals).toEqual([]);
  });

  it("shows one person's entries, by who they are and not by their name", async () => {
    const { server, dialog } = await openAll([entry({})]);
    fireEvent.click(await dialog.findByRole("button", { name: "Ada" }));
    await waitFor(() => expect(asked(server).person).toBe("ada-id"));
    fireEvent.click(dialog.getByRole("button", { name: /show everybody/ }));
    await waitFor(() => expect(asked(server).person).toBeUndefined());
    expect(dialog.getByLabelText<HTMLInputElement>("Person").value).toBe("");
  });

  it("goes back in time a page at a time, and to the first when the filter changes", async () => {
    const { server, dialog } = await openAll(Array.from({ length: 120 }, (_, i) => entry({ id: 120 - i })));
    fireEvent.click(await dialog.findByRole("button", { name: "Older" }));
    expect(await dialog.findByText("Page 2 of 3")).toBeTruthy();
    await waitFor(() => expect(asked(server).page).toBe("2"));
    fireEvent.click(dialog.getByRole("button", { name: "Newer" }));
    await waitFor(() => expect(dialog.getByRole<HTMLButtonElement>("button", { name: "Newer" }).disabled).toBe(true));
    fireEvent.click(dialog.getByRole("button", { name: "Older" }));
    fireEvent.change(dialog.getByLabelText("Action"), { target: { value: "sign_in" } });
    await waitFor(() => expect(asked(server)).toEqual({ action: "sign_in", page: "1" }));
  });

  it("says when there is nothing", async () => {
    const { dialog } = await openAll([]);
    expect(await dialog.findByText("Nothing is recorded yet.")).toBeTruthy();
    fireEvent.change(dialog.getByLabelText("Action"), { target: { value: "sign_in" } });
    expect(await dialog.findByText("No entry matches.")).toBeTruthy();
  });

  it("of a project asks for that project's alone", async () => {
    const server = strictServer({ "GET /projects/{slug}/audit": ({ query }: Call) => paginate([entry({ project_slug: "demo" })], query) });
    show(<AuditLogDialog slug="demo" />);
    fireEvent.click(screen.getByRole("button", { name: "Open the audit log" }));
    const dialog = within(await screen.findByRole("dialog"));
    await dialog.findByText("1 entry");
    expect(dialog.queryByLabelText("Project")).toBeNull();
    expect(dialog.getByRole<HTMLAnchorElement>("link", { name: "Export CSV" }).href).toContain("/api/v1/projects/demo/audit/export");
    expect(server.calls.every((c) => c.path === "/projects/demo/audit")).toBe(true);
    expect(server.refusals).toEqual([]);
  });

  it("says what went wrong", async () => {
    strictServer({ "GET /projects/{slug}/audit": () => refuse(403, "ROLE_REQUIRED", "this takes the role Project Admin") });
    show(<AuditLogDialog slug="demo" />);
    fireEvent.click(screen.getByRole("button", { name: "Open the audit log" }));
    expect((await screen.findByRole("alert")).textContent).toBe("this takes the role Project Admin");
  });
});
