// @vitest-environment jsdom
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { paginate, refuse, strictServer, type Answer } from "@/test/strict-server";
import { ticket, ticketsIn } from "@/test/fixtures";
import { BoardPage } from "./board";
import { DashboardPage } from "./dashboard";
import { DecisionsPage } from "./decisions";
import { SpecListPage } from "./spec-list";
import { TicketDetailPage } from "./ticket-detail";

// What the pages leave unread and unrendered until it is needed.

const drawn = vi.hoisted(() => ({ rows: 0, strips: 0, text: vi.fn() }));
vi.mock("@/components/shared/type-badge", () => ({
  TypeBadge: () => {
    drawn.rows++;
    return null;
  },
}));
vi.mock("@/components/ui/tooltip", () => ({
  TooltipProvider: () => {
    drawn.strips++;
    return <i>strip</i>;
  },
  Tooltip: ({ children }: { children: ReactNode }) => children,
  TooltipTrigger: ({ children }: { children: ReactNode }) => children,
  TooltipContent: () => null,
}));

vi.mock("@/lib/markdown-part", () => {
  const Text = ({ children }: { children: string }) => {
    drawn.text();
    return <p>{children}</p>;
  };
  return { loadMarkdown: async () => Text, markdownRenderer: () => Text };
});

const specs = [1, 2].map((n) => ({
  id: `s${n}`, display_id: `HDN-S${n}`, project_id: "p", title: `Spec ${n}`, status: "draft", author: "sam", updated_at: "2026-12-01T10:00:00Z",
}));
const summary = {
  overview: {
    tickets_total: 1, tickets_by_status: [], specs_total: 2, specs_active: 1, specs_draft: 0, active_agents: 0,
    total_cost: 0, total_cost_by_type: [], weekly_cost: 0, weekly_cost_by_day: [],
  },
};

function open(path: string, answers: Record<string, Answer> = {}) {
  const server = strictServer({
    "GET /projects/{slug}/analytics": summary,
    "GET /projects/{slug}/specs": ({ query }) => paginate(specs, query),
    "GET /projects/{slug}/specs/{specID}": ({ params }) => specs.find((s) => s.id === params.specID) ?? { ...specs[0], title: "Deleted spec" },
    ...answers,
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects/:slug" element={<DashboardPage />} />
          <Route path="/projects/:slug/board" element={<BoardPage />} />
          <Route path="/projects/:slug/decisions" element={<DecisionsPage />} />
          <Route path="/projects/:slug/specs" element={<SpecListPage />} />
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { server, lists: () => server.calls.filter((c) => c.route === "GET /projects/{slug}/specs").length };
}

const click = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));

beforeEach(() => {
  drawn.rows = drawn.strips = 0;
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the list of specs", () => {
  it.each(["/projects/p", "/projects/p/board"])("is read on %s once a ticket is being written", async (path) => {
    const { lists } = open(path);
    await screen.findByRole("button", { name: /New Ticket/ });
    expect(lists()).toBe(0);
    await click(/New Ticket/);
    expect(await screen.findByRole("combobox", { name: "Spec" })).toBeTruthy();
    await waitFor(() => expect(lists()).toBe(1));
  });

  it("is read on the dashboard for its Specs panel", async () => {
    const { lists } = open("/projects/p");
    fireEvent.click(await screen.findByText("Specs"));
    expect(await screen.findByText("Spec 2")).toBeTruthy();
    expect(lists()).toBe(1);
  });

  it("is read on the decisions page for a decision about a spec", async () => {
    const decision = { id: "d1", key: "K-1", question: "Q?", status: "open", asked_by: "a", created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z" };
    const about = (what: object): Record<string, Answer> => ({
      "GET /projects/{slug}/decisions": ({ query }) => paginate(query.get("status") === "open" ? [{ ...decision, ...what }] : [], query),
    });
    const other = open("/projects/p/decisions", about({ ticket_id: "t1", ticket_display_id: "HDN-1" }));
    await screen.findByText("Q?");
    expect(other.lists()).toBe(0);
    cleanup();
    const { lists } = open("/projects/p/decisions", about({ spec_id: "s2" }));
    expect(await screen.findByText("Spec: Spec 2")).toBeTruthy();
    expect(lists()).toBe(1);
  });
});

describe("the spec menu of a ticket", () => {
  const one = { "GET /projects/{slug}/tickets/{ticketID}": ticket({ spec_id: "s2" }) };
  const menu = () => screen.findByRole("combobox", { name: "Spec" });

  it("names the ticket's spec while the list is on its way", async () => {
    let arrive = () => {};
    const arrived = new Promise<void>((resolve) => (arrive = resolve));
    const { lists } = open("/projects/p/tickets/HDN-1", one);
    await screen.findByRole("button", { name: "Edit" });
    expect(lists()).toBe(0);

    const answer = fetch;
    vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
      if (url.includes("/specs?")) await arrived;
      return answer(url, init);
    }));
    await click("Edit");
    await waitFor(async () => expect((await menu()).textContent).toBe("Spec 2"));
    fireEvent.keyDown(await menu(), { key: "Enter" });
    expect((await screen.findByRole("option", { name: "Loading specs..." })).getAttribute("aria-disabled")).toBe("true");
    arrive();
    expect(await screen.findByRole("option", { name: "Spec 1" })).toBeTruthy();
    expect(screen.queryByRole("option", { name: "Loading specs..." })).toBeNull();
    expect(screen.getAllByRole("option", { name: "Spec 2" })).toHaveLength(1);
  });

  it("says when the list could not be read, still names the spec, and reads it again", async () => {
    let down = true;
    open("/projects/p/tickets/HDN-1", {
      ...one,
      "GET /projects/{slug}/specs": ({ query }) => (down ? refuse(503, "UNAVAILABLE", "the database cannot be reached") : paginate(specs, query)),
    });
    await click("Edit");
    expect((await screen.findByRole("alert")).textContent).toContain("The specs could not be read: the database cannot be reached");
    await waitFor(async () => expect((await menu()).textContent).toBe("Spec 2"));
    down = false;
    await click("Retry");
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });

  it("names a deleted spec, which is not in the list", async () => {
    open("/projects/p/tickets/HDN-1", { "GET /projects/{slug}/tickets/{ticketID}": ticket({ spec_id: "s-gone" }) });
    await click("Edit");
    await waitFor(async () => expect((await menu()).textContent).toBe("Deleted spec"));
  });
});

describe("typing", () => {
  it("in a ticket's form does not draw its texts again", async () => {
    open("/projects/p/tickets/HDN-1", { "GET /projects/{slug}/tickets/{ticketID}": ticket({ agent_notes: "A long note" }) });
    await click("Edit");
    await screen.findByText("A long note");
    drawn.text.mockClear();
    fireEvent.change(screen.getByDisplayValue("A ticket"), { target: { value: "x" } });
    expect(drawn.text).not.toHaveBeenCalled();
  });

  it("in the search does not draw the grouped table again", async () => {
    open("/projects/p?group=priority", { "GET /projects/{slug}/tickets": ({ query }) => paginate(ticketsIn("ready", 30, 1), query) });
    await screen.findByText("Ticket 30");
    drawn.rows = 0;
    fireEvent.change(screen.getByPlaceholderText("Search tickets..."), { target: { value: "x" } });
    expect(drawn.rows).toBe(0);
  });

  it("in the new spec's form does not draw the specs' tickets again", async () => {
    open("/projects/p/specs", {
      "GET /projects/{slug}/tickets": ({ query }) => paginate(ticketsIn("ready", 3, 1).map((t) => ({ ...t, spec_id: "s1" })), query),
    });
    await screen.findByText("strip");
    await click(/New Spec/);
    drawn.strips = 0;
    fireEvent.change(await screen.findByLabelText("Title"), { target: { value: "x" } });
    expect(drawn.strips).toBe(0);
  });
});
