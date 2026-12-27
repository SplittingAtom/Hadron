// @vitest-environment jsdom
import type { ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { paginate, strictServer, type Answer } from "@/test/strict-server";
import { listTickets, ticket } from "@/test/fixtures";
import { CostDisplay } from "@/components/shared/cost-display";
import { CostSplitText } from "@/components/shared/cost-split";
import {
  agentLabel,
  barScale,
  compactTokens,
  formatCost,
  formatCostSplit,
  formatTokens,
  hasCost,
  rowTokenSplit,
  tokensOf,
} from "@/lib/cost";
import type { AgentCost, AnalyticsSummary } from "@/lib/types";
import { ActivityPage } from "./activity";
import { AgentActivityPage } from "./agent-activity";
import { AnalyticsPage } from "./analytics";
import { BoardPage } from "./board";
import { DashboardPage } from "./dashboard";
import { SpecDetailPage } from "./spec-detail";
import { TicketDetailPage } from "./ticket-detail";

// HDN-94 ac-1: a cost reported as tokens only (dollars 0) shows its tokens
// wherever a cost is shown, and never reads as $0.00.

// 302,000 estimated tokens and no dollars: what an agent that reports tokens
// only leaves on a ticket.
const tokensOnly: AgentCost = {
  tokens_in: 302000,
  tokens_out: 0,
  dollars: 0,
  measured: { tokens_in: 0, tokens_out: 0, dollars: 0 },
  estimated: { tokens_in: 302000, tokens_out: 0, dollars: 0 },
};
// Closed just now, so that the board's Done column, which goes back 14 days, shows it.
const costly = ticket({
  id: "t1",
  display_id: "HDN-1",
  title: "Costly",
  status: "done",
  closed_at: new Date().toISOString(),
  cost: tokensOnly,
});

const day = (date: string, dollars: number, tokens: number) => ({ date, dollars, tokens });

function summary(): AnalyticsSummary {
  return {
    overview: {
      tickets_open: 1,
      tickets_done: 2,
      tickets_cancelled: 0,
      tickets_total: 3,
      tickets_by_status: [],
      specs_active: 0,
      specs_draft: 0,
      specs_total: 0,
      active_agents: 1,
      total_cost: 0,
      total_cost_split: { measured: 0, estimated: 0 },
      total_tokens: 3270000,
      total_tokens_split: { measured: 20000, estimated: 3250000 },
      total_cost_by_type: [
        { label: "feature", dollars: 0, measured_dollars: 0, estimated_dollars: 0, count: 2, tokens: 2400000, measured_tokens: 20000, estimated_tokens: 2380000 },
        { label: "bug", dollars: 0, measured_dollars: 0, estimated_dollars: 0, count: 2, tokens: 870000, measured_tokens: 0, estimated_tokens: 870000 },
      ],
      weekly_cost: 0,
      weekly_cost_split: { measured: 0, estimated: 0 },
      weekly_tokens: 950,
      weekly_tokens_split: { measured: 0, estimated: 950 },
      weekly_cost_by_type: [],
      weekly_cost_by_day: [day("2026-12-26", 0, 0), day("2026-12-27", 0, 475), day("2026-12-28", 0, 950)],
    },
    velocity: [],
    cost_by_type: [
      { label: "feature", dollars: 0, measured_dollars: 0, estimated_dollars: 0, count: 2, tokens: 2400000, measured_tokens: 20000, estimated_tokens: 2380000 },
      { label: "bug", dollars: 0, measured_dollars: 0, estimated_dollars: 0, count: 2, tokens: 870000, measured_tokens: 0, estimated_tokens: 870000 },
      { label: "enhancement", dollars: 0, measured_dollars: 0, estimated_dollars: 0, count: 1, tokens: 0, measured_tokens: 0, estimated_tokens: 0 },
    ],
    cost_by_agent: [
      { label: "agent-a", dollars: 0, measured_dollars: 0, estimated_dollars: 0, count: 3, tokens: 3000000, measured_tokens: 20000, estimated_tokens: 2980000 },
      { label: "", dollars: 0, measured_dollars: 0, estimated_dollars: 0, count: 1, tokens: 200000, measured_tokens: 0, estimated_tokens: 200000 },
      { label: "unassigned", dollars: 0, measured_dollars: 0, estimated_dollars: 0, count: 1, tokens: 70000, measured_tokens: 0, estimated_tokens: 70000 },
    ],
    agents: [
      {
        agent: "agent-a",
        total: 3,
        done: 2,
        success_rate: 66.7,
        total_cost: 0,
        total_cost_split: { measured: 0, estimated: 0 },
        avg_cost: 0,
        total_tokens: 3000000,
        total_tokens_split: { measured: 20000, estimated: 2980000 },
      },
      {
        agent: "",
        total: 1,
        done: 0,
        success_rate: 0,
        total_cost: 0,
        total_cost_split: { measured: 0, estimated: 0 },
        avg_cost: 0,
        total_tokens: 0,
        total_tokens_split: { measured: 0, estimated: 0 },
      },
    ],
    spec_progress: [],
    acceptance_rate: 100,
    total_done: 2,
    first_attempt_done: 2,
  };
}

const spec = {
  id: "s1",
  project_id: "p",
  title: "A spec",
  description: "What and why",
  goals: [],
  architecture: "",
  acceptance_criteria: [],
  status: "review",
  author: "chris",
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
};

function answers(data: AnalyticsSummary): Record<string, Answer> {
  return {
    "GET /projects/{slug}/sub-projects": ({ query }) => paginate([], query),
    "GET /projects/{slug}/specs": ({ query }) => paginate([], query),
    "GET /projects/{slug}/specs/{specID}": spec,
    "GET /projects/{slug}/specs/{specID}/tickets": [costly],
    "GET /projects/{slug}/analytics": data,
    "GET /projects/{slug}/tickets": listTickets([costly]),
    "GET /projects/{slug}/tickets/summary": { total: 1, by_status: { done: 1 }, by_label: {} },
    "GET /projects/{slug}/tickets/{ticketID}": costly,
    "GET /activity": {
      events: [],
      agents: [],
      tickets: [
        {
          id: "t1",
          display_id: "HDN-1",
          title: "Costly",
          status: "done",
          priority: "medium",
          ticket_type: "bug",
          updated_at: "2026-12-01T10:00:00Z",
          project_slug: "p",
          project_name: "Demo",
          cost: tokensOnly,
        },
      ],
    },
  };
}

function open(path: string, pattern: string, page: ReactElement, data = summary()) {
  const server = strictServer(answers(data));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path={pattern} element={page} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { server, ...view };
}

beforeEach(() => {
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the cost formatter", () => {
  it("writes tokens in compact form", () => {
    expect(compactTokens(0)).toBe("0");
    expect(compactTokens(950)).toBe("950");
    expect(compactTokens(1000)).toBe("1k");
    expect(compactTokens(1234)).toBe("1.2k");
    expect(compactTokens(9960)).toBe("10k");
    expect(compactTokens(302000)).toBe("302k");
    expect(compactTokens(999600)).toBe("1M");
    expect(compactTokens(3270000)).toBe("3.3M");
    expect(compactTokens(45_600_000)).toBe("46M");
    expect(compactTokens(2_500_000_000)).toBe("2.5B");
    expect(formatTokens(1)).toBe("1 token");
    expect(formatTokens(302000)).toBe("302k tokens");
  });

  it("leaves zero dollars out when there are tokens, and only then", () => {
    expect(formatCost(0, 302000)).toBe("302k tokens");
    expect(formatCost(4.1, 302000)).toBe("$4.10 · 302k tokens");
    expect(formatCost(4.1, 0)).toBe("$4.10");
    expect(formatCost(4.1)).toBe("$4.10");
    // Nothing at all reads as it did before.
    expect(formatCost(0, 0)).toBe("$0.00");
  });

  it("splits dollars and tokens into measured and estimated", () => {
    expect(formatCostSplit({ measured: 3, estimated: 1.5 })).toBe("$3.00 measured · $1.50 estimated");
    expect(formatCostSplit({ measured: 0, estimated: 0 }, { measured: 20000, estimated: 3250000 })).toBe(
      "20k tokens measured · 3.3M tokens estimated",
    );
    expect(formatCostSplit({ measured: 3, estimated: 0 }, { measured: 1200, estimated: 0 })).toBe(
      "$3.00, 1.2k tokens measured · $0.00 estimated",
    );
    expect(formatCostSplit(undefined, { measured: 5, estimated: 0 })).toBe("5 tokens measured · $0.00 estimated");
    expect(rowTokenSplit({})).toBeUndefined();
    expect(rowTokenSplit({ measured_tokens: 1, estimated_tokens: 2 })).toEqual({ measured: 1, estimated: 2 });
  });

  it("knows a cost of tokens only is a cost", () => {
    expect(tokensOf(tokensOnly)).toBe(302000);
    expect(tokensOf(null)).toBe(0);
    expect(hasCost(tokensOnly)).toBe(true);
    expect(hasCost({ tokens_in: 0, tokens_out: 0, dollars: 0.5 })).toBe(true);
    expect(hasCost({ tokens_in: 0, tokens_out: 0, dollars: 0 })).toBe(false);
    expect(hasCost(undefined)).toBe(false);
  });

  it("measures a breakdown's bars in tokens only when no row has dollars", () => {
    const rows = [
      { label: "a", dollars: 0, count: 1, tokens: 300, measured_tokens: 100, estimated_tokens: 200 },
      { label: "b", dollars: 0, count: 1, tokens: 100, measured_tokens: 0, estimated_tokens: 100 },
    ];
    const tokens = barScale(rows);
    expect(tokens.of).toBe(400);
    expect(tokens.amounts(rows[0])).toEqual({ dollars: 300, measured: 100, estimated: 200 });

    const mixed = [{ label: "c", dollars: 2, measured_dollars: 2, estimated_dollars: 0, count: 1, tokens: 9 }, ...rows];
    const dollars = barScale(mixed);
    expect(dollars.of).toBe(2);
    expect(dollars.amounts(mixed[0])).toEqual({ dollars: 2, measured: 2, estimated: 0 });
    // A server that sends no tokens: dollars, as before.
    expect(barScale([{ label: "d", dollars: 0, count: 1 }]).of).toBe(0);
  });

  it("names the agent of a ticket claimed without an agent id", () => {
    expect(agentLabel("")).toBe("no agent id");
    expect(agentLabel("unassigned")).toBe("unassigned");
    expect(agentLabel("agent-a")).toBe("agent-a");
  });
});

describe("CostDisplay", () => {
  it("shows tokens alone for a cost with no dollars", () => {
    render(<CostDisplay cost={tokensOnly} />);
    const el = screen.getByText("302k tokens");
    expect(el.getAttribute("title")).toBe("302000 in / 0 out; $0.00 measured, 302k tokens estimated");
    expect(screen.queryByText(/\$0\.00/)).toBeNull();
  });

  it("shows tokens beside dollars", () => {
    render(<CostDisplay cost={{ tokens_in: 1200, tokens_out: 300, dollars: 1.5 }} />);
    expect(screen.getByText("$1.50 · 1.5k tokens")).toBeTruthy();
  });

  it("keeps $0.00 for a cost of nothing", () => {
    render(<CostDisplay cost={{ tokens_in: 0, tokens_out: 0, dollars: 0 }} />);
    expect(screen.getByText("$0.00")).toBeTruthy();
  });

  it("shows a token split on its own", () => {
    render(<CostSplitText tokens={{ measured: 10, estimated: 2000 }} />);
    expect(screen.getByText("10 tokens measured · 2k tokens estimated")).toBeTruthy();
  });
});

describe("a ticket whose cost is tokens only", () => {
  it("shows its tokens on the ticket page", async () => {
    open("/projects/p/tickets/HDN-1", "/projects/:slug/tickets/:ticketId", <TicketDetailPage />);
    expect(await screen.findByText("302k tokens")).toBeTruthy();
    expect(screen.queryByText("$0.00")).toBeNull();
  });

  it("shows its tokens on the project activity page", async () => {
    open("/projects/p/activity", "/projects/:slug/activity", <ActivityPage />);
    const row = (await screen.findByText("Costly")).closest("a")!;
    expect(row.textContent).toContain("302k tokens");
    expect(row.textContent).not.toContain("$0.00");
  });

  it("shows its tokens on the cross-project activity page", async () => {
    open("/activity", "/activity", <AgentActivityPage />);
    expect(await screen.findByText("302k tokens")).toBeTruthy();
    expect(screen.queryByText("$0.00")).toBeNull();
  });

  it("shows its tokens on the board card and in a spec's ticket list", async () => {
    open("/projects/p/board", "/projects/:slug/board", <BoardPage />);
    expect(await screen.findByText("302k tokens")).toBeTruthy();
    cleanup();
    open("/projects/p/specs/s1", "/projects/:slug/specs/:specId", <SpecDetailPage />);
    expect(await screen.findByText("302k tokens")).toBeTruthy();
  });
});

describe("analytics for a project whose costs are tokens only", () => {
  it("shows token totals with the measured and estimated split, and no $0.00 spend", async () => {
    const { container, server } = open("/projects/p/analytics", "/projects/:slug/analytics", <AnalyticsPage />);

    // Total Spend and this week.
    expect(await screen.findByText("3.3M tokens", { selector: "p" })).toBeTruthy();
    expect(screen.getByText("20k tokens measured · 3.3M tokens estimated")).toBeTruthy();
    expect(screen.getByText("950 tokens this week")).toBeTruthy();
    expect(screen.getByText("$0.00 measured · 950 tokens estimated")).toBeTruthy();

    // Cost by Type: the row, its split and its bar, drawn in tokens.
    const feature = screen.getByText("feature (2)").closest("div")!.parentElement!;
    expect(feature.textContent).toContain("2.4M tokens");
    expect(feature.textContent).toContain("20k tokens measured · 2.4M tokens estimated");
    const bars = container.querySelectorAll<HTMLElement>('[data-part="estimated"]');
    expect(parseFloat(bars[0].style.width)).toBeCloseTo((2380000 / 3270000) * 100, 3);
    // A type with no cost at all reads as it did: $0.00 and no split.
    const none = screen.getByText("enhancement (1)").closest("div")!.parentElement!;
    expect(none.textContent).toBe("enhancement (1)$0.00");

    // Cost by Agent: the empty label has a name, and is not "unassigned".
    expect(screen.getByText("agent-a (3)").parentElement!.textContent).toContain("3M tokens");
    expect(screen.getByText("no agent id (1)").parentElement!.textContent).toContain("200k tokens");
    expect(screen.getByText("unassigned (1)").parentElement!.textContent).toContain("70k tokens");

    // Agent Performance: total, split, and the average over done tickets.
    const row = screen.getByRole("cell", { name: "agent-a" }).closest("tr")!;
    const cells = Array.from(row.querySelectorAll("td")).map((td) => td.textContent);
    expect(cells[4]).toBe("1.5M tokens");
    expect(cells[5]).toBe("3M tokens20k tokens measured · 3M tokens estimated");
    const unnamed = screen.getByRole("cell", { name: "no agent id" }).closest("tr")!;
    expect(Array.from(unnamed.querySelectorAll("td")).map((td) => td.textContent).slice(4)).toEqual(["$0.00", "$0.00"]);

    expect(server.refusals).toEqual([]);
  });

  it("shows dollars and tokens together when a project has both", async () => {
    const both = summary();
    both.overview.total_cost = 4.1;
    both.overview.total_cost_split = { measured: 0, estimated: 4.1 };
    both.cost_by_agent = [
      { label: "", dollars: 4.1, measured_dollars: 0, estimated_dollars: 4.1, count: 6, tokens: 0, measured_tokens: 0, estimated_tokens: 0 },
      { label: "agent-a", dollars: 0, measured_dollars: 0, estimated_dollars: 0, count: 3, tokens: 3270000, measured_tokens: 20000, estimated_tokens: 3250000 },
    ];
    open("/projects/p/analytics", "/projects/:slug/analytics", <AnalyticsPage />, both);

    expect(await screen.findByText("$4.10 · 3.3M tokens", { selector: "p" })).toBeTruthy();
    expect(screen.getByText("20k tokens measured · $4.10, 3.3M tokens estimated")).toBeTruthy();
    expect(screen.getByText("no agent id (6)").parentElement!.textContent).toContain("$4.10");
    expect(screen.getByText("agent-a (3)").parentElement!.textContent).toContain("3.3M tokens");
  });
});

describe("the dashboard for a project whose costs are tokens only", () => {
  it("shows tokens for the total, the week, each type and each day", async () => {
    const { container } = open("/projects/p", "/projects/:slug", <DashboardPage />);

    expect(await screen.findByText("3.3M tokens")).toBeTruthy();
    expect(screen.getByText("950 tokens")).toBeTruthy();
    expect(screen.getByText("2.4M tokens")).toBeTruthy();
    expect(screen.getByText("870k tokens")).toBeTruthy();

    // The week's heatmap is shaded by tokens when no day has dollars.
    const cells = Array.from(container.querySelectorAll<HTMLElement>("[data-level]"));
    expect(cells.map((c) => c.dataset.level)).toEqual(["0", "3", "5"]);
    expect(cells[0].title).toMatch(/: \$0\.00$/);
    expect(cells[2].title).toMatch(/: 950 tokens$/);
  });

  it("shades the week by dollars when there are any", async () => {
    const data = summary();
    data.overview.weekly_cost_by_day = [day("2026-12-27", 1, 900000), day("2026-12-28", 5, 10)];
    const { container } = open("/projects/p", "/projects/:slug", <DashboardPage />, data);
    await screen.findByText("3.3M tokens");
    const cells = Array.from(container.querySelectorAll<HTMLElement>("[data-level]"));
    expect(cells.map((c) => c.dataset.level)).toEqual(["1", "5"]);
    expect(cells[0].title).toMatch(/: \$1\.00 · 900k tokens$/);
  });
});
