// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { SuggestionsPage } from "./suggestions";
import { paginate, strictServer } from "@/test/strict-server";
import type { Suggestion } from "@/lib/types";

const suggestion = (n: number, status: Suggestion["status"] = "open") =>
  ({
    id: `s${n}`, project_id: "p", project_slug: "p", project_name: "Demo", body: `Idea ${n}`, author: "x", status,
    created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z",
  }) as Suggestion;

let all: Suggestion[];
function show() {
  const server = strictServer({
    "GET /suggestions": ({ query }) => paginate(all.filter((s) => !query.get("status") || s.status === query.get("status")), query),
    "PATCH /suggestions": ({ query, body }) => {
      const found = all.find((s) => s.id === query.get("id"))!;
      all = all.map((s) => (s === found ? { ...s, ...(body as object) } : s));
      return { status: "ok" };
    },
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <SuggestionsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
async function choose(option: string) {
  fireEvent.keyDown(screen.getByRole("combobox", { name: "Status" }), { key: "Enter" });
  fireEvent.click(await screen.findByRole("option", { name: option }));
}

beforeEach(() => {
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the suggestions", () => {
  it("are all reached, a page at a time", async () => {
    all = Array.from({ length: 61 }, (_, i) => suggestion(i + 1));
    const server = show();
    await screen.findByText("Idea 1");
    expect(screen.getByText("61 suggestions")).toBeTruthy();
    expect(screen.queryByText("Idea 61")).toBeNull();
    press("Older");
    await screen.findByText("Idea 61");
    expect(screen.getByText("Page 2 of 2")).toBeTruthy();
    press("Newer");
    await screen.findByText("Idea 1");
    press("Older");
    await screen.findByText("Idea 61");
    await choose("All");
    await screen.findByText("Page 1 of 2");
    expect(server.refusals).toEqual([]);
  });

  it("go back a page when the last one is answered", async () => {
    all = Array.from({ length: 51 }, (_, i) => suggestion(i + 1));
    show();
    await screen.findByText("Idea 1");
    press("Older");
    await screen.findByText("Idea 51");
    press("Accept: Idea 51");
    await screen.findByText("Idea 1");
    expect(screen.getByText("50 suggestions")).toBeTruthy();
    expect(screen.queryByRole("navigation", { name: "Suggestion pages" })).toBeNull();
  });

  it("say which filter is empty, and show the others", async () => {
    all = [suggestion(1, "accepted")];
    show();
    await screen.findByText("No open suggestions");
    await choose("Dismissed");
    await screen.findByText("No dismissed suggestions");
    press("Show all suggestions");
    await screen.findByText("1 suggestion");
    expect(screen.getByText("Idea 1")).toBeTruthy();
  });

  it("say so when there are none at all", async () => {
    all = [];
    show();
    await screen.findByText("No open suggestions");
    press("Show all suggestions");
    await waitFor(() => expect(screen.getByText("No suggestions yet")).toBeTruthy());
  });
});
