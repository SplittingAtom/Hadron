// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { SpecDetailPage } from "./spec-detail";
import type { Spec } from "@/lib/types";

// The page is rendered with its real hooks and API client; only fetch is
// replaced, by a small stand-in for the server that applies the same rule:
// approval without approved_by is refused.
let spec: Spec;
let transitions: Record<string, unknown>[];
let saves: Record<string, unknown>[];

function reply(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }));
}

function fakeServer(input: RequestInfo | URL, init?: RequestInit) {
  const url = String(input);
  if (url.endsWith("/tickets")) return reply(200, { data: [] });
  if (url.includes("/decisions")) return reply(200, { data: { items: [] } });
  if (url.endsWith("/transition")) {
    const body = JSON.parse(String(init?.body));
    transitions.push(body);
    if (body.status === "approved" && !body.approved_by) {
      return reply(400, { error: { code: "BAD_REQUEST", message: "approved_by is required for approval" } });
    }
    spec = { ...spec, status: body.status, approved_by: body.approved_by };
    return reply(200, { data: spec });
  }
  if (init?.method === "PATCH") {
    saves.push(JSON.parse(String(init.body)));
    spec = { ...spec, ...saves[saves.length - 1] };
  }
  return reply(200, { data: spec });
}

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/demo/specs/s1"]}>
        <Routes>
          <Route path="/projects/:slug/specs/:specId" element={<SpecDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  transitions = [];
  saves = [];
  spec = {
    id: "s1",
    project_id: "p1",
    title: "Lanes",
    description: "",
    goals: [],
    architecture: "",
    acceptance_criteria: [],
    status: "review",
    display_id: "HDN-S3",
    author: "sam",
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
  };
  vi.stubGlobal("fetch", vi.fn(fakeServer));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("SpecDetailPage deleted spec", () => {
  it("says it is deleted and offers no change", async () => {
    spec = { ...spec, deleted_at: "2026-12-20T10:00:00Z", deleted_by: "robin" };
    renderPage();

    const notice = await screen.findByRole("status");
    expect(notice.textContent).toMatch(/This spec was deleted on .* by robin\. It is kept/);
    expect(screen.getByText("Lanes")).toBeTruthy();
    for (const name of ["approved", "draft", "Edit"]) {
      expect(screen.queryByRole("button", { name })).toBeNull();
    }
  });

  it("shows no notice on a live spec", async () => {
    renderPage();
    expect(await screen.findByRole("button", { name: "Edit" })).toBeTruthy();
    expect(screen.queryByRole("status")).toBeNull();
  });
});

describe("SpecDetailPage approval", () => {
  it("asks who approves and sends approved_by with the transition", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "approved" }));

    // Nothing is sent until a name is given.
    const approve = screen.getByRole("button", { name: "Approve" });
    expect(approve).toHaveProperty("disabled", true);
    fireEvent.change(screen.getByLabelText("Approved by"), { target: { value: "   " } });
    fireEvent.submit(approve.closest("form")!);
    expect(transitions).toEqual([]);

    fireEvent.change(screen.getByLabelText("Approved by"), { target: { value: " Robin " } });
    fireEvent.click(approve);

    await screen.findByText(/Approved by Robin/);
    expect(transitions).toEqual([{ status: "approved", approved_by: "Robin" }]);
    expect(screen.queryByLabelText("Approved by")).toBeNull();
    expect(screen.getByRole("button", { name: "in progress" })).toBeTruthy();
  });

  it("can be cancelled, and other transitions send only the status", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "approved" }));
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByLabelText("Approved by")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "approved" }));
    fireEvent.click(screen.getByRole("button", { name: "draft" }));
    await waitFor(() => expect(transitions).toEqual([{ status: "draft" }]));
    expect(screen.queryByLabelText("Approved by")).toBeNull();
  });

  it("shows the server's message when a transition is refused", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
        String(input).endsWith("/transition")
          ? reply(409, { error: { code: "CONFLICT", message: "invalid transition" } })
          : fakeServer(input, init),
      ),
    );
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "approved" }));
    fireEvent.change(screen.getByLabelText("Approved by"), { target: { value: "Robin" } });
    fireEvent.click(screen.getByRole("button", { name: "Approve" }));

    expect((await screen.findByRole("alert")).textContent).toBe("invalid transition");
    expect(screen.getByLabelText("Approved by")).toBeTruthy();
  });
});

describe("SpecDetailPage form", () => {
  it("sends only what was changed, a cleared text included, and nothing when nothing was", async () => {
    spec = { ...spec, description: "Why", architecture: "How" };
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    expect(saves).toEqual([]);

    fireEvent.change(screen.getByDisplayValue("How"), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await screen.findByText("No architecture notes yet.");
    expect(saves).toEqual([{ architecture: "" }]);
  });

  it("does not save a blank title", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    const title = screen.getByLabelText("Title");
    const save = screen.getByRole("button", { name: "Save" }) as HTMLButtonElement;
    for (const blank of ["", "   "]) {
      fireEvent.change(title, { target: { value: blank } });
      expect(save.disabled).toBe(true);
      expect(screen.getByText("A spec needs a title.")).toBeTruthy();
      fireEvent.click(save);
    }
    expect(saves).toEqual([]);

    fireEvent.change(title, { target: { value: " Waves " } });
    fireEvent.click(save);
    expect(await screen.findByRole("heading", { name: "Waves" })).toBeTruthy();
    expect(saves).toEqual([{ title: "Waves" }]);
  });
});
