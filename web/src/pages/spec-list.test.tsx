// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { SpecListPage } from "./spec-list";

// The page is rendered with its real hooks and API client; only fetch is
// replaced, by a small stand-in for the server that applies the same rules as
// SpecService.Create: title, description and author are required.
let created: Record<string, unknown>[];

function reply(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }));
}

function refuse(message: string) {
  return reply(400, { error: { code: "BAD_REQUEST", message } });
}

function fakeServer(input: RequestInfo | URL, init?: RequestInit) {
  const url = String(input);
  if (init?.method === "POST" && url.endsWith("/specs")) {
    const body = JSON.parse(String(init.body));
    created.push(body);
    if (!body.title) return refuse("title is required");
    if (!body.description) return refuse("description is required");
    if (!body.author) return refuse("author is required");
    return reply(201, { data: { ...body, id: "s1", project_id: "p1", status: "draft" } });
  }
  return reply(200, { data: { items: [] } });
}

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/demo/specs"]}>
        <Routes>
          <Route path="/projects/:slug/specs" element={<SpecListPage />} />
          <Route path="/projects/:slug/specs/:specId" element={<p>spec page s1</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  created = [];
  vi.stubGlobal("fetch", vi.fn(fakeServer));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function fill(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe("SpecListPage new spec form", () => {
  it("creates a spec with a description and opens it", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: /New Spec/ }));

    // A title alone is not enough: the server requires a description.
    const create = screen.getByRole("button", { name: "Create" });
    fill("Title", " Lanes ");
    expect(create).toHaveProperty("disabled", true);
    fill("Description", "   ");
    fireEvent.submit(create.closest("form")!);
    expect(created).toEqual([]);

    fill("Description", " Work moves through lanes. ");
    fill("Author", " Sam ");
    fireEvent.click(create);

    await screen.findByText("spec page s1");
    expect(created).toEqual([
      {
        title: "Lanes",
        description: "Work moves through lanes.",
        goals: [],
        architecture: "",
        acceptance_criteria: [],
        status: "draft",
        author: "Sam",
      },
    ]);
  });

  it("sends a stand-in author when none is given", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: /New Spec/ }));
    fill("Title", "Lanes");
    fill("Description", "Work moves through lanes.");
    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    await screen.findByText("spec page s1");
    expect(created[0].author).toBe("unknown");
  });

  it("shows the server's message when the spec is refused, and clears it on reopening", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
        init?.method === "POST"
          ? reply(409, { error: { code: "CONFLICT", message: "a spec with that title exists" } })
          : fakeServer(input, init),
      ),
    );
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: /New Spec/ }));
    fill("Title", "Lanes");
    fill("Description", "Work moves through lanes.");
    fireEvent.click(screen.getByRole("button", { name: "Create" }));

    expect((await screen.findByRole("alert")).textContent).toBe("a spec with that title exists");
    // The form stays open with what was typed.
    expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe("Lanes");

    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    fireEvent.click(screen.getByRole("button", { name: /New Spec/ }));
    await screen.findByRole("dialog");
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
