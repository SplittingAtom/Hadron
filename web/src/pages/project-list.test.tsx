// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { ProjectListPage } from "./project-list";
import { isValidProjectCode } from "@/lib/project-code";

// The page runs with its real hooks and API client; fetch is replaced by a
// stand-in that records what the create form posts.
let posted: Record<string, unknown>[];
let createReply: () => Promise<Response>;

function reply(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }));
}

function openForm() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ProjectListPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  fireEvent.click(screen.getByRole("button", { name: "New Project" }));
  return {
    name: screen.getByPlaceholderText("Project name"),
    code: screen.getByLabelText("Code") as HTMLInputElement,
    create: screen.getByRole("button", { name: "Create" }) as HTMLButtonElement,
  };
}

beforeEach(() => {
  posted = [];
  createReply = () => reply(201, { data: { project: { id: "p1" }, api_key: "the-new-key" } });
  window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as unknown as typeof window.matchMedia;
  vi.stubGlobal(
    "fetch",
    vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "POST") {
        posted.push(JSON.parse(String(init.body)));
        return createReply();
      }
      return reply(200, { data: { items: [], pagination: { total: 0, page: 1, per_page: 50, pages: 0 } } });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("isValidProjectCode", () => {
  it("applies the server's rule", () => {
    for (const code of ["AB", "HDN", "A1", "ABCDEFGHIJ"]) expect(isValidProjectCode(code)).toBe(true);
    for (const code of ["", "A", "abc", "1AB", "AB-C", " AB", "ABCDEFGHIJK"]) expect(isValidProjectCode(code)).toBe(false);
  });
});

describe("ProjectListPage create form", () => {
  it("cannot be submitted without a valid code", () => {
    const form = openForm();
    fireEvent.change(form.name, { target: { value: "My App" } });
    expect(form.code.required).toBe(true);
    expect(form.create.disabled).toBe(true);

    fireEvent.change(form.code, { target: { value: "1x" } });
    expect(form.code.value).toBe("1X");
    expect(form.code.getAttribute("aria-invalid")).toBe("true");
    expect(form.create.disabled).toBe(true);
    fireEvent.click(form.create);
    expect(posted).toEqual([]);
  });

  it("sends the code, in capitals, and shows the new key", async () => {
    const form = openForm();
    fireEvent.change(form.name, { target: { value: "My App" } });
    fireEvent.change(form.code, { target: { value: "app" } });
    expect(form.code.getAttribute("aria-invalid")).toBe("false");
    expect(screen.getByText(/APP-1/)).toBeTruthy();
    fireEvent.click(form.create);

    expect(await screen.findByText("the-new-key")).toBeTruthy();
    expect(posted).toEqual([{ name: "My App", slug: "my-app", code: "APP" }]);
  });

  it("shows the server's message when the project is refused", async () => {
    createReply = () => reply(400, { error: { code: "BAD_REQUEST", message: "code APP is taken" } });
    const form = openForm();
    fireEvent.change(form.name, { target: { value: "My App" } });
    fireEvent.change(form.code, { target: { value: "APP" } });
    fireEvent.click(form.create);

    expect((await screen.findByRole("alert")).textContent).toBe("code APP is taken");
  });
});
