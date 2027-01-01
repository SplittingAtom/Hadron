// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes, useParams } from "react-router-dom";
import { SpecListPage } from "./spec-list";

// The page is rendered with its real hooks and API client; only fetch is
// replaced, by a small stand-in for the server that applies the same rules as
// SpecService.Create: title, description and author are required.
let created: Record<string, unknown>[];
let ticketQueries: string[];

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
  if (url.includes("/tickets?")) {
    // Two pages of tickets, and the server's rule that a page holds at most 200.
    const query = new URL(url, "http://hadron.example.com").searchParams;
    ticketQueries.push(query.toString());
    if (Number(query.get("per_page")) > 200) return refuse("per_page: expected an integer from 1 to 200");
    const page = Number(query.get("page"));
    const ticket = { id: `t${page}`, display_id: `HDN-${page}`, spec_id: "s0", status: page === 1 ? "done" : "ready", title: `Ticket ${page}` };
    return reply(200, { data: { items: [ticket], pagination: { total: 2, page, per_page: 200, pages: 2 } } });
  }
  if (url.includes("/specs")) {
    return reply(200, { data: { items: [{ id: "s0", project_id: "p1", title: "Existing spec", description: "d", status: "draft" }] } });
  }
  return reply(200, { data: { items: [] } });
}

function TicketAddress() {
  return <p>ticket page {useParams().ticketId}</p>;
}

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/demo/specs"]}>
        <Routes>
          <Route path="/projects/:slug/specs" element={<SpecListPage />} />
          <Route path="/projects/:slug/specs/:specId" element={<p>spec page s1</p>} />
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketAddress />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  created = [];
  ticketQueries = [];
  vi.stubGlobal("fetch", vi.fn(fakeServer));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function fill(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe("SpecListPage ticket strips", () => {
  it("reads every page of tickets, never asking for more than the server allows", async () => {
    renderPage();
    // One ticket from each of the two pages, both under the spec.
    await screen.findByRole("img", { name: "Tickets: 1 done, 1 ready" });
    expect(ticketQueries).toEqual(["per_page=200&page=1", "per_page=200&page=2"]);
  });

  it("opens the ticket of a square that is clicked, not the spec", async () => {
    renderPage();
    const strip = await screen.findByRole("img", { name: "Tickets: 1 done, 1 ready" });
    expect(strip.closest("a")!.getAttribute("href")).toBe("/projects/demo/specs/s0");
    fireEvent.click(strip.children[1]);
    await screen.findByText("ticket page HDN-2");
    expect(screen.queryByText("spec page s1")).toBeNull();
  });

  it("has no tab stop in a strip: the card's link is the only one", async () => {
    renderPage();
    const strip = await screen.findByRole("img", { name: "Tickets: 1 done, 1 ready" });
    const stops = "a, button, input, [tabindex], [role=link], [role=button]";
    expect(strip.matches(stops)).toBe(false);
    expect(strip.querySelector(stops)).toBeNull();
  });
});

describe("SpecListPage new spec form", () => {
  it("creates a spec with a description and opens it", async () => {
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: /New Spec/ }));

    // A title alone is not enough: the server requires a description.
    const create = screen.getByRole("button", { name: "Create" });
    fill("Title", "   ");
    fill("Description", "Why");
    expect(create).toHaveProperty("disabled", true);
    fill("Description", "");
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
