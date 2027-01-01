// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Link, MemoryRouter, Route, Routes, useNavigate } from "react-router-dom";
import { paginate, strictServer } from "@/test/strict-server";
import { ticket } from "@/test/fixtures";
import { laneDetail, logEntry } from "@/test/lane-fixtures";
import { LaneDetailPage } from "./lane-detail";
import { SpecDetailPage } from "./spec-detail";
import { TicketDetailPage } from "./ticket-detail";

// Going from one record straight to the next keeps the route, and must not
// keep what was typed or opened about the first.

function spec(n: number) {
  return { id: `s${n}`, display_id: `HDN-S${n}`, project_id: "p", title: `Spec ${n}`, description: `Text ${n}`, status: "draft", author: "sam", goals: [], acceptance_criteria: [], created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z" };
}

function serve() {
  return strictServer({
    "GET /projects/p/tickets/HDN-1": ticket({ id: "t1", display_id: "HDN-1", title: "First" }),
    "GET /projects/p/tickets/HDN-2": ticket({ id: "t2", display_id: "HDN-2", title: "Second" }),
    "GET /projects/p/specs/s1": spec(1),
    "GET /projects/p/specs/s2": spec(2),
    "GET /projects/{slug}/specs/{specID}/tickets": [],
    "GET /projects/{slug}/lanes/{laneID}": ({ params }) =>
      laneDetail({ id: params.laneID, display_id: params.laneID, name: `Lane ${params.laneID}` }),
    "GET /projects/{slug}/lanes/{laneID}/log": ({ query }) =>
      paginate(Array.from({ length: 120 }, (_, i) => logEntry(i, { id: `e${i}` })), query),
  });
}

function Back() {
  const navigate = useNavigate();
  return <button onClick={() => navigate(-1)}>back</button>;
}

function show(from: string, next: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/projects/p/${from}`]}>
        <Link to={`/projects/p/${next}`}>next</Link>
        <Back />
        <Routes>
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
          <Route path="/projects/:slug/specs/:specId" element={<SpecDetailPage />} />
          <Route path="/projects/:slug/lanes/:laneId" element={<LaneDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const back = () => fireEvent.click(screen.getByRole("button", { name: "back" }));
const next = () => fireEvent.click(screen.getByRole("link", { name: "next" }));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("going to the next record", () => {
  it("closes a ticket's form, and the next ticket's form holds its own text", async () => {
    const server = serve();
    show("tickets/HDN-1", "tickets/HDN-2");
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByDisplayValue("First"), { target: { value: "First, changed" } });
    next();

    expect(await screen.findByRole("heading", { name: "Second" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByDisplayValue("Second"), { target: { value: "Second, changed" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(server.calls.filter((c) => c.method === "PATCH").map((c) => [c.path, c.body])).toEqual([
        ["/projects/p/tickets/HDN-2", { title: "Second, changed" }],
      ]),
    );
  });

  it("closes a spec's form", async () => {
    const server = serve();
    show("specs/s1", "specs/s2");
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByDisplayValue("Text 1"), { target: { value: "Changed" } });
    next();

    expect(await screen.findByRole("heading", { name: "Spec 2" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    expect(server.calls.some((c) => c.method === "PATCH")).toBe(false);
  });

  it("closes a ticket's form when going back to a ticket already read", async () => {
    const server = serve();
    show("tickets/HDN-1", "tickets/HDN-2");
    await screen.findByRole("heading", { name: "First" });
    next();
    await screen.findByRole("heading", { name: "Second" });
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByDisplayValue("Second"), { target: { value: "Second, changed" } });
    back();

    expect(await screen.findByRole("heading", { name: "First" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    expect(server.calls.some((c) => c.method === "PATCH")).toBe(false);
  });

  it("opens the log of a lane already read at its first page", async () => {
    serve();
    show("lanes/HDN-L1?tab=log", "lanes/HDN-L2?tab=log");
    await screen.findByText("Page 1 of 3");
    next();
    await screen.findByRole("heading", { name: /Lane HDN-L2/ });
    fireEvent.click(await screen.findByRole("button", { name: "Older" }));
    expect(await screen.findByText("Page 2 of 3")).toBeTruthy();
    back();

    await screen.findByRole("heading", { name: /Lane HDN-L1/ });
    expect(await screen.findByText("Page 1 of 3")).toBeTruthy();
  });
});
