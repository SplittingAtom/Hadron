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
    address: screen.getByLabelText("Address") as HTMLInputElement,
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

  it.each([
    ["A/B testing", "a-b-testing"],
    ["What's next? 100% #1", "what-s-next-100-1"],
    ["../etc", "etc"],
    ["Café", "cafe"],
  ])("makes an address that opens from %s, and shows it first", async (name, slug) => {
    const form = openForm();
    fireEvent.change(form.name, { target: { value: name } });
    fireEvent.change(form.code, { target: { value: "APP" } });
    expect(form.address.value).toBe(slug);
    expect(screen.getByText(`/projects/${slug}`)).toBeTruthy();
    fireEvent.click(form.create);

    await screen.findByText("the-new-key");
    expect(posted).toEqual([{ name, slug, code: "APP" }]);
  });

  it("asks for an address when the name gives none", async () => {
    const form = openForm();
    expect(form.address.getAttribute("aria-invalid")).toBe("false");
    fireEvent.change(form.name, { target: { value: "東京" } });
    fireEvent.change(form.code, { target: { value: "APP" } });
    expect(form.address.getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByText(/so type one/)).toBeTruthy();
    expect(form.create.disabled).toBe(true);

    fireEvent.change(form.address, { target: { value: "to/kyo" } });
    expect(form.address.getAttribute("aria-invalid")).toBe("true");
    expect(form.create.disabled).toBe(true);

    fireEvent.change(form.address, { target: { value: "tokyo" } });
    expect(form.create.disabled).toBe(false);
    fireEvent.click(form.create);
    await screen.findByText("the-new-key");
    expect(posted).toEqual([{ name: "東京", slug: "tokyo", code: "APP" }]);
  });

  it("keeps an address that was typed when the name changes", () => {
    const form = openForm();
    fireEvent.change(form.address, { target: { value: "mine" } });
    fireEvent.change(form.name, { target: { value: "My App" } });
    expect(form.address.value).toBe("mine");
  });

  it.each(["Escape", "Done"])("does not show the key again once closed with %s", async (how) => {
    const form = openForm();
    fireEvent.change(form.name, { target: { value: "My App" } });
    fireEvent.change(form.code, { target: { value: "APP" } });
    fireEvent.click(form.create);
    const key = await screen.findByText("the-new-key");
    if (how === "Escape") fireEvent.keyDown(key, { key: "Escape" });
    else fireEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(screen.queryByRole("dialog")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "New Project" }));
    expect(screen.queryByText("the-new-key")).toBeNull();
    expect((screen.getByLabelText("Address") as HTMLInputElement).value).toBe("");
  });

  it("still shows the key of a project that was made while the dialog was closed", async () => {
    let answer!: (reply: Response) => void;
    createReply = () => new Promise((resolve) => (answer = resolve));
    const form = openForm();
    fireEvent.change(form.name, { target: { value: "My App" } });
    fireEvent.change(form.code, { target: { value: "APP" } });
    fireEvent.click(form.create);
    await vi.waitFor(() => expect(posted).toHaveLength(1));
    fireEvent.keyDown(form.name, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    answer(await reply(201, { data: { id: "p1", api_key: "the-new-key" } }));
    fireEvent.click(screen.getByRole("button", { name: "New Project" }));
    expect(await screen.findByText("the-new-key")).toBeTruthy();
  });
});
