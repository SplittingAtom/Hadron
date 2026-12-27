// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { CostDisplay } from "@/components/shared/cost-display";
import { formatCost, hasCost, tokensOf } from "@/lib/cost";
import type { AgentCost } from "@/lib/types";

// HDN-13: a ticket with agent runs keeps what cost reports added (reported)
// apart from what its runs cost (runs). The totals and the measured and
// estimated sides stay the sum of both, so everything that shows a cost reads
// it as before and counts nothing twice.

// One estimated report of $1.00 and one measured run of $2.00.
const withRuns: AgentCost = {
  tokens_in: 1200,
  tokens_out: 120,
  dollars: 3,
  model: "model-a",
  measured: { tokens_in: 200, tokens_out: 20, dollars: 2 },
  estimated: { tokens_in: 1000, tokens_out: 100, dollars: 1 },
  reported: {
    measured: { tokens_in: 0, tokens_out: 0, dollars: 0 },
    estimated: { tokens_in: 1000, tokens_out: 100, dollars: 1 },
  },
  runs: {
    count: 1,
    measured: { tokens_in: 200, tokens_out: 20, dollars: 2 },
    estimated: { tokens_in: 0, tokens_out: 0, dollars: 0 },
    by_model: [
      {
        model: "model-a",
        runs: 1,
        tokens_in: 200,
        tokens_out: 20,
        dollars: 2,
        measured: { tokens_in: 200, tokens_out: 20, dollars: 2 },
        estimated: { tokens_in: 0, tokens_out: 0, dollars: 0 },
      },
    ],
  },
};

afterEach(cleanup);

describe("a cost made of reports and runs", () => {
  it("is read from the totals, not from its parts", () => {
    expect(hasCost(withRuns)).toBe(true);
    expect(tokensOf(withRuns)).toBe(1320);
    expect(formatCost(withRuns.dollars, tokensOf(withRuns))).toBe("$3.00 · 1.3k tokens");
  });

  it("is shown once, with the split of the whole", () => {
    render(<CostDisplay cost={withRuns} />);
    const el = screen.getByText("$3.00 · 1.3k tokens");
    expect(el.getAttribute("title")).toBe(
      "1200 in / 120 out; $2.00 and 220 tokens measured, $1.00 and 1.1k tokens estimated",
    );
  });

  it("is still a cost when only runs made it", () => {
    const runsOnly: AgentCost = { ...withRuns, tokens_in: 200, tokens_out: 20, dollars: 2, estimated: withRuns.runs!.estimated };
    runsOnly.reported = { measured: withRuns.runs!.estimated, estimated: withRuns.runs!.estimated };
    render(<CostDisplay cost={runsOnly} />);
    expect(screen.getByText("$2.00 · 220 tokens")).toBeTruthy();
  });
});
