// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AnalyticsPage } from "./analytics";
import { CostDisplay } from "@/components/shared/cost-display";
import { CostSplitBar, CostSplitText } from "@/components/shared/cost-split";
import { rowSplit } from "@/lib/cost";
import type { AnalyticsSummary } from "@/lib/types";

function summary(over: Partial<AnalyticsSummary> = {}): AnalyticsSummary {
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
      total_cost: 10,
      total_cost_split: { measured: 7.5, estimated: 2.5 },
      total_cost_by_type: [],
      weekly_cost: 4,
      weekly_cost_split: { measured: 3, estimated: 1 },
      weekly_cost_by_day: [],
    },
    velocity: [],
    cost_by_type: [
      { label: "feature", dollars: 8, measured_dollars: 6, estimated_dollars: 2, count: 2 },
      { label: "bug", dollars: 2, measured_dollars: 1.5, estimated_dollars: 0.5, count: 1 },
    ],
    cost_by_agent: [{ label: "agent-a", dollars: 10, measured_dollars: 7.5, estimated_dollars: 2.5, count: 3 }],
    agents: [
      {
        agent: "agent-a",
        total: 3,
        done: 2,
        success_rate: 66.7,
        total_cost: 10,
        total_cost_split: { measured: 7.25, estimated: 2.75 },
        avg_cost: 5,
      },
    ],
    spec_progress: [],
    acceptance_rate: 100,
    total_done: 2,
    first_attempt_done: 2,
    ...over,
  } as AnalyticsSummary;
}

function show(data: AnalyticsSummary) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(JSON.stringify({ data }), { status: 200 })),
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/p/analytics"]}>
        <Routes>
          <Route path="/projects/:slug/analytics" element={<AnalyticsPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("analytics page", () => {
  it("shows every cost total split into measured and estimated", async () => {
    const { container } = show(summary());

    // Total spend and this week's spend.
    expect(await screen.findByText("$7.50 measured · $2.50 estimated", { selector: "span.block.text-sm" })).toBeTruthy();
    expect(screen.getByText("$3.00 measured · $1.00 estimated")).toBeTruthy();
    // By type, by agent (same figures as the total here), and per agent.
    expect(screen.getByText("$6.00 measured · $2.00 estimated")).toBeTruthy();
    expect(screen.getByText("$1.50 measured · $0.50 estimated")).toBeTruthy();
    expect(screen.getByText("$7.25 measured · $2.75 estimated")).toBeTruthy();
    // The totals are still there.
    expect(screen.getByText("$10.00", { selector: "p" })).toBeTruthy();

    // The feature row's bar: 6 of 10 measured, 2 of 10 estimated.
    const measured = container.querySelectorAll<HTMLElement>('[data-part="measured"]');
    const estimated = container.querySelectorAll<HTMLElement>('[data-part="estimated"]');
    expect(measured[0].style.width).toBe("60%");
    expect(estimated[0].style.width).toBe("20%");
    expect(estimated[0].className).toContain("opacity-40");
  });

  it("still shows totals from a server that sends no split", async () => {
    const old = summary();
    delete old.overview.total_cost_split;
    delete old.overview.weekly_cost_split;
    old.cost_by_type = [{ label: "feature", dollars: 8, count: 2 }];
    old.cost_by_agent = [];
    old.agents = [{ agent: "agent-a", total: 3, done: 2, success_rate: 66.7, total_cost: 10, avg_cost: 5 }];
    const { container } = show(old);

    expect(await screen.findByText("$8.00")).toBeTruthy();
    expect(screen.queryByText(/measured/)).toBeNull();
    expect(container.querySelector<HTMLElement>('[data-part="measured"]')!.style.width).toBe("100%");
    expect(container.querySelector('[data-part="estimated"]')).toBeNull();
  });
});

describe("cost split pieces", () => {
  it("draw an empty bar when there is no cost at all", () => {
    const { container } = render(<CostSplitBar dollars={0} measured={0} estimated={0} of={0} color="bg-chart-1" />);
    expect(container.querySelector<HTMLElement>('[data-part="measured"]')!.style.width).toBe("0%");
  });

  it("show no text without a split", () => {
    expect(render(<CostSplitText />).container.innerHTML).toBe("");
    expect(rowSplit({})).toBeUndefined();
    expect(rowSplit({ measured_dollars: 1, estimated_dollars: 2 })).toEqual({ measured: 1, estimated: 2 });
  });
});

describe("CostDisplay", () => {
  it("shows the total and says in its hover text how it splits", () => {
    render(
      <CostDisplay
        cost={{
          tokens_in: 1200,
          tokens_out: 300,
          dollars: 1.5,
          measured: { tokens_in: 1000, tokens_out: 200, dollars: 1.25 },
          estimated: { tokens_in: 200, tokens_out: 100, dollars: 0.25 },
        }}
      />,
    );
    const el = screen.getByText("$1.50 · 1.5k tokens");
    expect(el.getAttribute("title")).toBe("1200 in / 300 out; $1.25 and 1.2k tokens measured, $0.25 and 300 tokens estimated");
  });

  it("keeps the old hover text for a cost with no split, and a dash for no cost", () => {
    render(<CostDisplay cost={{ tokens_in: 5, tokens_out: 6, dollars: 2 }} />);
    expect(screen.getByText("$2.00 · 11 tokens").getAttribute("title")).toBe("5 in / 6 out");
    cleanup();
    render(<CostDisplay />);
    expect(screen.getByText("-")).toBeTruthy();
  });

  it("draws the velocity to the scale of its largest day", async () => {
    const days = [1, 7, 60, 164].map((count, i) => ({ date: `2026-12-0${i + 1}`, count }));
    show(summary({ velocity: days }));
    const bar = async (i: number) => (await screen.findByText(days[i].date)).parentElement!.querySelector<HTMLElement>(".bg-primary")!;
    expect((await bar(3)).style.width).toBe("120px");
    expect(parseFloat((await bar(2)).style.width)).toBeCloseTo((60 / 164) * 120, 1);
    expect(parseFloat((await bar(1)).style.width)).toBeCloseTo((7 / 164) * 120, 1);
    // A day with one ticket is still seen.
    expect((await bar(0)).className).toContain("min-w-0.5");
  });
});
