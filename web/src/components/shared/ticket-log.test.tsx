// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { TicketDetailPage } from "@/pages/ticket-detail";
import { TICKET_REFRESH_MS } from "@/hooks/use-tickets";
import { paginate, refuse, strictServer } from "@/test/strict-server";
import { ticket } from "@/test/fixtures";
import type { ExecutionLogEntry, Ticket } from "@/lib/types";

// The ticket page's log: a page at a time, and read again while work goes on.

const entry = (n: number): ExecutionLogEntry => ({
  id: `e${n}`, ticket_id: "t1", attempt: 1, timestamp: "2026-12-01T10:00:00Z", event_type: "progress", kind: "info", message: `Entry ${n}.`,
});

let now: Ticket;
let log: ExecutionLogEntry[];
let unreadable: boolean;
let answerLog: () => ExecutionLogEntry[];

function show() {
  const server = strictServer({
    "GET /projects/{slug}/tickets/{ticketID}": () => now,
    "GET /projects/{slug}/tickets/{ticketID}/log": ({ query }) =>
      unreadable ? refuse(503, "UNAVAILABLE", "the database cannot be reached") : paginate(answerLog(), query),
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={["/projects/p/tickets/HDN-1"]}>
        <Routes>
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  const reads = () => ({
    ticket: server.calls.filter((c) => c.path === "/projects/p/tickets/HDN-1").length,
    log: server.calls.filter((c) => c.path.endsWith("/log")).length,
  });
  return { server, reads };
}

const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => {
  vi.useFakeTimers();
  unreadable = false;
  answerLog = () => log;
  now = ticket({ status: "in_progress" });
  log = Array.from({ length: 120 }, (_, i) => entry(120 - i));
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("the log on the ticket page", () => {
  it("shows the real total and goes to the older entries and back", async () => {
    const { server } = show();
    await pass(100);
    expect(screen.getByText("Execution Log (120)")).toBeTruthy();
    expect(screen.getByText("Entry 120.")).toBeTruthy();
    expect(screen.queryByText("Entry 70.")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Older" }));
    await pass(100);
    expect(screen.getByText("Page 2 of 3")).toBeTruthy();
    expect(screen.getByText("Entry 70.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Newer" }));
    await pass(100);
    expect(screen.getByText("Entry 120.")).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });

  it("follows the ticket until it closes, shows the closing entry, and then stops asking", async () => {
    const { reads } = show();
    await pass(100);
    // The ticket closes between the two reads of one round: the log's comes too early.
    const early = log;
    now = ticket({ status: "done" });
    const closed = [{ ...entry(121), message: "Closed by an agent." }, ...log];
    const logReads = reads().log;
    answerLog = () => (reads().log - logReads <= 1 ? early : closed);
    await pass(TICKET_REFRESH_MS + 100);
    expect(screen.getByText("Closed by an agent.")).toBeTruthy();
    expect(screen.getByText("done")).toBeTruthy();

    const before = reads();
    await pass(TICKET_REFRESH_MS * 5);
    expect(reads()).toEqual(before);
  });

  it.each([["done"], ["cancelled"]] as const)("is read once for a ticket that is %s", async (status) => {
    now = ticket({ status });
    const { reads } = show();
    await pass(TICKET_REFRESH_MS * 5);
    expect(reads()).toEqual({ ticket: 1, log: 1 });
  });

  it("gives the day of an entry as well as the time", async () => {
    log = [{ ...entry(1), timestamp: "2026-11-03T12:34:56Z" }];
    show();
    await pass(100);
    const at = document.querySelector(`time[datetime="${log[0].timestamp}"]`)!;
    expect(at.textContent).toBe(
      new Date(log[0].timestamp).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" }),
    );
    expect(at.textContent).toContain("2026");
  });

  it("says so when it cannot be read", async () => {
    unreadable = true;
    show();
    await pass(100);
    expect(screen.getByRole("alert").textContent).toBe("The log could not be read: the database cannot be reached");
    expect(screen.queryByText("No log entries yet.")).toBeNull();
  });
});
