// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { paginate, refuse, strictServer, type Call } from "@/test/strict-server";
import { minutesAgo } from "@/test/lane-fixtures";
import { session } from "@/lib/session";
import type { Project, SiteRole } from "@/lib/types";
import { ProjectLayout } from "./project-layout";
import { ProjectListPage } from "./project-list";

let server: ReturnType<typeof strictServer>;
let project: Project;
let gone: boolean;

afterEach(() => {
  cleanup();
  session.reset();
  vi.unstubAllGlobals();
});

function open(role: SiteRole | undefined, path: string, over: Partial<Project> = {}) {
  gone = false;
  project = {
    id: "p", name: "Old Demo", slug: "p", code: "HDN", default_branch: "main",
    created_at: minutesAgo(9), updated_at: minutesAgo(9), ...(role && { your_role: "admin" }), ...over,
  };
  server = strictServer({
    "GET /me": role
      ? { sign_in: "optional", user: { id: "u", email: "ada@example.com", display_name: "Ada", site_role: role } }
      : { sign_in: "off" },
    "GET /projects": ({ query }: Call) =>
      paginate(!gone && Boolean(project.archived_at) === (query.get("archived") === "true") ? [project] : [], query),
    "GET /projects/{slug}": () => project,
    "GET /projects/{slug}/keys": [],
    "GET /projects/{slug}/lanes": ({ query }: Call) => paginate([], query),
    "GET /projects/{slug}/decisions": ({ query }: Call) => paginate([], query),
    "POST /projects/{slug}/archive": () => (project = { ...project, archived_at: minutesAgo(0) }),
    "POST /projects/{slug}/restore": () => (project = { ...project, archived_at: undefined }),
    "DELETE /projects/{slug}": ({ query }: Call) => {
      if (query.get("confirm") !== project.name) return refuse(400, "BAD_REQUEST", "confirm: expected the project's name");
      gone = true;
      return {};
    },
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects" element={<ProjectListPage />} />
          <Route path="/projects/:slug" element={<ProjectLayout />}>
            <Route index element={<p>the dashboard</p>} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const button = (name: string) => screen.getByRole("button", { name });

it("lets a Hadron Admin archive a project and restore it", async () => {
  open("admin", "/projects/p");
  await screen.findByText("Old Demo");
  fireEvent.click(await screen.findByRole("button", { name: "Project settings" }));
  fireEvent.click(await screen.findByRole("button", { name: "Archive..." }));
  expect(server.calls.some((c) => c.method === "POST")).toBe(false);
  fireEvent.click(button("Archive now"));
  expect(await screen.findByText("This project is archived and read-only.")).toBeTruthy();
  fireEvent.click(screen.getByText("Restore"));
  await waitFor(() => expect(screen.queryByText("This project is archived and read-only.")).toBeNull());
  expect(server.refusals).toEqual([]);
});

it("deletes an archived project once its name is typed", async () => {
  open("admin", "/projects", { archived_at: minutesAgo(5) });
  const archived = await screen.findByRole("region", { name: "Archived" });
  fireEvent.click(within(archived).getByRole("link", { name: "Old Demo" }));
  fireEvent.click(await screen.findByRole("button", { name: "Delete for good..." }));
  const dialog = await screen.findByRole("dialog", { name: "Delete Old Demo?" });
  const confirm = within(dialog).getByRole("button", { name: "Delete project" }) as HTMLButtonElement;
  const field = within(dialog).getByLabelText(/Type the project's name/);
  fireEvent.change(field, { target: { value: "old demo" } });
  expect(confirm.disabled).toBe(true);
  fireEvent.change(field, { target: { value: "Old Demo" } });
  fireEvent.click(confirm);
  expect(await screen.findByText("No projects yet")).toBeTruthy();
  expect(server.calls.filter((c) => c.method === "DELETE").map((c) => c.query.get("confirm"))).toEqual(["Old Demo"]);
  expect(server.refusals).toEqual([]);
});

it("tells everybody else that it is read-only and who can restore it", async () => {
  open("user", "/projects/p", { archived_at: minutesAgo(5) });
  expect(await screen.findByText("A Hadron Admin can restore it.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Restore" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Delete for good..." })).toBeNull();
});

it("offers a new project to Hadron Admins alone, and to all without sign-in", async () => {
  open("user", "/projects", { archived_at: minutesAgo(5) });
  expect(await screen.findByText(/Ask a Project Admin to add you/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "New Project" })).toBeNull();
  expect(screen.queryByText("Archived")).toBeNull();
  cleanup();
  session.reset();
  open(undefined, "/projects");
  expect(await screen.findByRole("button", { name: "New Project" })).toBeTruthy();
  expect(server.calls.some((c) => c.query.has("archived"))).toBe(false);
});
