// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { paginate, refuse, strictServer, type Answer } from "@/test/strict-server";
import { isValidSubProjectSlug, slugFromName } from "@/lib/sub-project-slug";
import type { SubProject } from "@/lib/types";
import { SubProjectsPage } from "./sub-projects";

// The page runs with its real hooks and API client against the strict
// stand-in for the server, which refuses a body field the server does not
// take.

const backend: SubProject = {
  id: "s1",
  project_id: "p",
  name: "Backend API",
  slug: "backend-api",
  description: "Go API server",
  path: "internal/",
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
};

function show(answers: Record<string, Answer> = {}, existing: SubProject[] = [backend]) {
  const server = strictServer({
    "GET /projects/{slug}/sub-projects": (call) => paginate(existing, call.query),
    ...answers,
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/p/sub-projects"]}>
        <Routes>
          <Route path="/projects/:slug/sub-projects" element={<SubProjectsPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

function openCreate() {
  fireEvent.click(screen.getByRole("button", { name: "New Sub-Project" }));
  return {
    name: screen.getByLabelText("Name") as HTMLInputElement,
    slug: screen.getByLabelText("Slug") as HTMLInputElement,
    create: screen.getByRole("button", { name: "Create" }) as HTMLButtonElement,
  };
}

const writes = (server: ReturnType<typeof strictServer>) => server.calls.filter((c) => c.method !== "GET");

beforeEach(() => {
  window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as unknown as typeof window.matchMedia;
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("sub-project slug", () => {
  it("applies the server's rule", () => {
    for (const slug of ["a", "api", "backend-api", "v2", "a-1-b", "s".repeat(100)]) {
      expect(isValidSubProjectSlug(slug)).toBe(true);
    }
    for (const slug of ["", "API", "back end", "a_b", "a/b", "-api", "api-", "a--b", "s".repeat(101)]) {
      expect(isValidSubProjectSlug(slug)).toBe(false);
    }
  });

  it("is proposed from the name, and the proposal is valid", () => {
    expect(slugFromName("Backend API")).toBe("backend-api");
    expect(slugFromName("  BI/Insights!  ")).toBe("bi-insights");
    expect(slugFromName("Café Zürich")).toBe("cafe-zurich");
    expect(slugFromName("???")).toBe("");
    expect(isValidSubProjectSlug(slugFromName(`${"x".repeat(99)} y`))).toBe(true);
  });
});

describe("SubProjectsPage create form", () => {
  it("is not sent without a name or with a slug the server would refuse", async () => {
    const server = show();
    await screen.findByText("Backend API");
    const form = openCreate();
    expect(form.name.required).toBe(true);
    expect(form.slug.required).toBe(true);
    expect(form.create.disabled).toBe(true);

    // A name of spaces is no name, whatever the slug.
    fireEvent.change(form.name, { target: { value: "   " } });
    fireEvent.change(form.slug, { target: { value: "frontend" } });
    expect(form.create.disabled).toBe(true);

    fireEvent.change(form.name, { target: { value: "Frontend" } });
    expect(form.slug.value).toBe("frontend");
    expect(form.create.disabled).toBe(false);

    fireEvent.change(form.slug, { target: { value: "Front End" } });
    expect(form.slug.getAttribute("aria-invalid")).toBe("true");
    expect(form.create.disabled).toBe(true);
    fireEvent.change(form.slug, { target: { value: "" } });
    expect(form.slug.getAttribute("aria-invalid")).toBe("false");
    expect(form.create.disabled).toBe(true);
    fireEvent.click(form.create);

    expect(writes(server)).toEqual([]);
    expect(server.refusals).toEqual([]);
  });

  it("sends the name, trimmed, and the slug", async () => {
    const server = show();
    await screen.findByText("Backend API");
    const form = openCreate();
    fireEvent.change(form.name, { target: { value: " Web UI " } });
    expect(form.slug.value).toBe("web-ui");
    fireEvent.change(screen.getByLabelText("Path (optional)"), { target: { value: "web/" } });
    fireEvent.change(screen.getByLabelText("Description (optional)"), { target: { value: "The React app" } });
    fireEvent.click(form.create);

    await waitFor(() => expect(writes(server)).toHaveLength(1));
    expect(writes(server)[0]).toMatchObject({
      method: "POST",
      path: "/projects/p/sub-projects",
      body: { name: "Web UI", slug: "web-ui", description: "The React app", path: "web/" },
    });
    await waitFor(() => expect(screen.queryByRole("button", { name: "Create" })).toBeNull());
    expect(server.refusals).toEqual([]);
  });

  it("shows the server's refusal and keeps the form open", async () => {
    const message = 'slug "backend-api" is already used by another sub-project of this project';
    show({ "POST /projects/{slug}/sub-projects": () => refuse(409, "DUPLICATE_SUB_PROJECT_SLUG", message) });
    await screen.findByText("Backend API");
    const form = openCreate();
    fireEvent.change(form.name, { target: { value: "Backend API" } });
    fireEvent.click(form.create);

    expect((await screen.findByRole("alert")).textContent).toBe(message);
    expect(form.name.value).toBe("Backend API");
    expect(form.create.disabled).toBe(false);

    // Closing the form forgets the refusal.
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
    openCreate();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe("SubProjectsPage list", () => {
  it("names its edit and delete buttons after the sub-project", async () => {
    show({}, [backend, { ...backend, id: "s2", name: "Web UI", slug: "web-ui" }]);
    await screen.findByText("Web UI");
    for (const name of ["Edit Backend API", "Delete Backend API", "Edit Web UI", "Delete Web UI"]) {
      expect(screen.getByRole("button", { name })).toBeTruthy();
    }
  });

  it("does not save an edit that blanks the name, and shows a refused one", async () => {
    const server = show({
      "PATCH /projects/{slug}/sub-projects/{subSlug}": (call) =>
        (call.body as { name: string }).name === "Refused"
          ? refuse(400, "BAD_REQUEST", "name is too long: 300 characters, the limit is 255")
          : { ...backend, ...(call.body as object) },
    });
    await screen.findByText("Backend API");
    fireEvent.click(screen.getByRole("button", { name: "Edit Backend API" }));
    const name = screen.getByLabelText("Name") as HTMLInputElement;
    const slug = screen.getByLabelText("Slug") as HTMLInputElement;
    const save = screen.getByRole("button", { name: "Save" }) as HTMLButtonElement;
    expect(name.value).toBe("Backend API");
    expect(slug.value).toBe("backend-api");
    expect(slug.disabled).toBe(true);

    fireEvent.change(name, { target: { value: "  " } });
    expect(save.disabled).toBe(true);
    fireEvent.click(save);
    expect(writes(server)).toEqual([]);

    fireEvent.change(name, { target: { value: "Refused" } });
    // Renaming in the edit form leaves the slug alone.
    expect(slug.value).toBe("backend-api");
    fireEvent.click(save);
    expect((await screen.findByRole("alert")).textContent).toContain("name is too long");

    fireEvent.change(name, { target: { value: " API " } });
    fireEvent.click(save);
    await waitFor(() => expect(screen.queryByRole("button", { name: "Save" })).toBeNull());
    expect(writes(server).at(-1)).toMatchObject({
      method: "PATCH",
      path: "/projects/p/sub-projects/backend-api",
      body: { name: "API", description: "Go API server", path: "internal/" },
    });
    expect(server.refusals).toEqual([]);
  });

  it("deletes after confirmation, and shows a refused delete", async () => {
    let fail = true;
    const server = show({
      "DELETE /projects/{slug}/sub-projects/{subSlug}": () =>
        fail ? refuse(404, "NOT_FOUND", "sub-project not found") : {},
    });
    await screen.findByText("Backend API");
    fireEvent.click(screen.getByRole("button", { name: "Delete Backend API" }));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(writes(server)).toEqual([]);

    fireEvent.click(screen.getByRole("button", { name: "Delete Backend API" }));
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect((await screen.findByRole("alert")).textContent).toBe("sub-project not found");

    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull());
    expect(writes(server).map((c) => `${c.method} ${c.path}`)).toEqual([
      "DELETE /projects/p/sub-projects/backend-api",
      "DELETE /projects/p/sub-projects/backend-api",
    ]);
  });

  it("says so when there are none", async () => {
    show({}, []);
    expect(await screen.findByText("No sub-projects yet")).toBeTruthy();
  });
});
