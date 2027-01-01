// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { paginate, refuse, strictServer, type Answer, type Call } from "@/test/strict-server";
import { laneDetail } from "@/test/lane-fixtures";
import {
  emptyTelemetry,
  fullTelemetry,
  largeTelemetry,
  projectTelemetry,
  sparseTelemetry,
} from "@/test/telemetry-fixtures";
import { LANE_REFRESH_MS, PROJECT_TELEMETRY_REFRESH_MS } from "@/lib/lanes";
import { formatMoment } from "@/lib/telemetry";
import type { Telemetry } from "@/lib/types";
import { LaneDetailPage } from "@/pages/lane-detail";
import { LanesPage } from "@/pages/lanes";

// The telemetry tab of a lane and the project's telemetry on the Lanes page,
// with their real hooks and API client against the strict stand-in for the
// server.

const LANE = "GET /projects/{slug}/lanes/{laneID}/telemetry";
const PROJECT = "GET /projects/{slug}/telemetry";

function serverFor(extra: Record<string, Answer> = {}) {
  const detail = laneDetail();
  return strictServer({
    "GET /projects/{slug}/lanes": ({ query }: Call) =>
      paginate([{ ...detail, waves: undefined, gates: undefined, deploys: undefined }], query),
    "GET /projects/{slug}/lanes/{laneID}": detail,
    ...extra,
  });
}

function renderAt(path: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects/:slug/lanes" element={<LanesPage />} />
          <Route path="/projects/:slug/lanes/:laneId" element={<LaneDetailPage />} />
          <Route path="/projects/:slug/tickets/:ticketId" element={<p>the ticket page</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const tab = "/projects/p/lanes/HDN-L2?tab=telemetry";
const panel = (name: string) => screen.findByRole("region", { name }).then((el) => within(el));
// What a panel says, with the spaces between elements as a reader sees them.
const said = (el: HTMLElement) => (el.textContent ?? "").replace(/\s+/g, " ");

async function showLane(data: Telemetry) {
  const server = serverFor({ [LANE]: data });
  renderAt(tab);
  await screen.findByRole("region", { name: "Health" }, { timeout: 5000 });
  return server;
}

beforeEach(() => {
  // Radix Select needs these of the browser, and jsdom has neither.
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("the Telemetry tab of a lane", () => {
  it("asks for the lane's telemetry only when the tab is opened", async () => {
    const server = serverFor({ [LANE]: fullTelemetry() });
    renderAt("/projects/p/lanes/HDN-L2");
    await screen.findByRole("tab", { name: "Telemetry" });
    expect(server.calls.filter((c) => c.route === LANE)).toHaveLength(0);

    fireEvent.mouseDown(screen.getByRole("tab", { name: "Telemetry" }), { button: 0 });
    expect(await screen.findByText("Loading telemetry...")).toBeTruthy();
    await screen.findByRole("region", { name: "Health" });
    expect(server.calls.filter((c) => c.route === LANE).map((c) => c.path)).toEqual([
      "/projects/p/lanes/HDN-L2/telemetry",
    ]);
    expect(server.refusals).toEqual([]);
  });

  it("shows every group of a lane in progress", async () => {
    const server = await showLane(fullTelemetry());

    // The time the figures cover.
    expect(screen.getByText(/Since the lane started/).textContent).toMatch(/until now \(10 h\)\..*steps of 15 min/);

    // Health: the coordinator, the runs against the cap, and the overdue run with its ticket.
    const health = await panel("Health");
    expect(said(health.getByText("Coordinator", { selector: "dt" }).parentElement!)).toContain("heard from");
    expect(said(health.getByText("Running runs", { selector: "dt" }).parentElement!)).toContain("1 of 2");
    expect(said(health.getByText("Gates awaiting the owner", { selector: "dt" }).parentElement!)).toContain("1");
    expect(said(health.getByText("Open decisions", { selector: "dt" }).parentElement!)).toContain("2");
    const overdue = within(health.getByRole("table", { name: "Overdue runs, the longest running first" }));
    expect(overdue.getByRole("link", { name: "HDN-5" }).getAttribute("href")).toBe("/projects/p/tickets/HDN-5");
    expect(said(overdue.getAllByRole("row")[1])).toMatch(/implementer.*impl-5.*opus.*8 h.*overdue.*2 h/);
    expect(health.getByRole("link", { name: "See every run of the lane" }).getAttribute("href")).toBe(
      "/projects/p/lanes/HDN-L2?tab=runs",
    );

    // Progress: the counts, the statuses in words, and the burn-up with its table.
    const progress = await panel("Progress");
    expect(said(progress.getByText("Done", { selector: "dt" }).parentElement!)).toContain("2 of 4");
    expect(progress.getByText("50% of the tickets not cancelled")).toBeTruthy();
    expect(said(progress.getByText("By status", { selector: "dt" }).parentElement!)).toMatch(/cancelled 1.*done 2.*in progress 1.*in review 1/);
    expect(progress.getByRole("img", { name: "Burn-up: scope 4, merged 3, done 2" })).toBeTruthy();
    const burnUp = within(progress.getByRole("table", { name: /Burn-up/ }));
    expect(burnUp.getAllByRole("row")).toHaveLength(5);
    expect(said(burnUp.getAllByRole("row")[3])).toMatch(/5\s*2\s*1$/);
    expect(progress.getByText(/A merged ticket is not done until it is closed/)).toBeTruthy();

    // Planned and added, with the added ticket linked.
    const plan = await panel("Planned and added");
    expect(said(plan.getByText("Planned at the start", { selector: "dt" }).parentElement!)).toContain("4");
    expect(said(plan.getByText("Added after the start", { selector: "dt" }).parentElement!)).toMatch(/1.*20% of the tickets/);
    expect(said(plan.getByText("Plan changes", { selector: "dt" }).parentElement!)).toMatch(/3.*2 after the start/);
    expect(plan.getByRole("img", { name: "4 planned, 1 added" })).toBeTruthy();
    expect(plan.getByRole("link", { name: "HDN-5" }).getAttribute("href")).toBe("/projects/p/tickets/HDN-5");

    // Stage durations: a spread from five samples on, the median alone below, nothing for none.
    const stage = await panel("Stage durations");
    const row = (name: string) => stage.getByText(name, { selector: "p" }).closest("[data-stage]") as HTMLElement;
    expect(said(row("Build"))).toContain("1 h 30 min · p90 2 h 42 min · 6 tickets");
    expect(row("Build").querySelector("[data-part=p90]")).toBeTruthy();
    expect(said(row("Review"))).toContain("45 min · 2 tickets, too few for a spread");
    expect(row("Review").querySelector("[data-part=p50]")).toBeTruthy();
    expect(row("Review").querySelector("[data-part=p90]")).toBeNull();
    expect(said(row("Merged to deployed"))).toContain("no sample yet");
    expect(row("Merged to deployed").querySelector("[data-part=p50]")).toBeNull();
    expect(said(row("Lead time"))).toContain("claim to merged");
    expect(stage.getByText("Fewer than 5 samples: median only")).toBeTruthy();
    expect(stage.getByText("Time in hours")).toBeTruthy();
    expect(stage.getByText(/Lead time runs from the claim to the merge, not to the deploy/)).toBeTruthy();
    const stageTable = within(stage.getByRole("table", { name: /Stage durations/ }));
    expect(said(stageTable.getAllByRole("row")[3])).toMatch(/Review.*45 min.*57 min \(from 2 samples\).*2$/);
    expect(said(stageTable.getAllByRole("row")[5])).toMatch(/Merged to deployed.*none.*none.*0$/);

    // Rework.
    const rework = await panel("Rework");
    expect(said(rework.getByText("Fix rounds", { selector: "dt" }).parentElement!)).toContain("3on 2 tickets, at most 2 on one");
    expect(said(rework.getByText("CI fail rate", { selector: "dt" }).parentElement!)).toMatch(/40%.*3 passed.*2 failed.*of 5 runs/);
    expect(rework.getByRole("img", { name: "3 passed, 2 failed" })).toBeTruthy();
    expect(said(rework.getByText("Dropped from the merge queue", { selector: "dt" }).parentElement!)).toContain(
      "0 conflict · 1 flaky · 0 failure",
    );
    expect(said(rework.getByText("Reviews", { selector: "dt" }).parentElement!)).toMatch(
      /3.*2 approved · 1 changes requested · 0 rejected.*3 to fix now · 3 for a follow-up · 1 dropped/,
    );
    expect(said(rework.getByRole("list", { name: /Flaky tests/ }))).toContain("1×TestFlaky");

    // Cost: measured and estimated apart, the runs with no wave named, and the table.
    const costs = await panel("Cost");
    expect(said(costs.getByText("Total", { selector: "dt" }).parentElement!)).toContain(
      "$10.50 · 5.5k tokens$3.50, 1.9k tokens measured · $7.00, 3.6k tokens estimated",
    );
    expect(said(costs.getByText("Per done ticket", { selector: "dt" }).parentElement!)).toContain("$5.25 · 2.8k tokensover 2 done tickets");
    expect(costs.getByRole("button", { name: "Dollars" }).getAttribute("aria-pressed")).toBe("true");
    expect(costs.queryByText("By lane")).toBeNull();
    const byWave = costs.getByText("By wave").closest("[data-cost-group]") as HTMLElement;
    expect(said(byWave)).toMatch(/HDN-L2-W1.*\$9\.50 · 4 runs.*no wave.*\$1\.00 · 1 run.*US dollars/);
    expect(byWave.querySelectorAll("[data-part=measured]")).toHaveLength(1);
    expect(byWave.querySelectorAll("[data-part=estimated]")).toHaveLength(2);
    expect(costs.getByText(/The cost of agent runs only/).textContent).toMatch(/estimated figures are the agent's own estimate/);
    const costTable = within(costs.getByRole("table", { name: /Cost of agent runs/ }));
    expect(said(costTable.getAllByRole("row")[1])).toBe("Total5$10.50$3.50$7.005.5k1.9k3.6k");
    expect(said(costTable.getAllByRole("row")[3])).toContain("wave: no wave1$1.00$0.00$1.00");

    // The same bars in tokens.
    fireEvent.click(costs.getByRole("button", { name: "Tokens" }));
    expect(said(byWave)).toMatch(/4\.9k tokens · 4 runs.*600 tokens · 1 run.*Tokens, in plus out/);

    // Agents at once, against the cap.
    const agents = await panel("Agents at once");
    expect(said(agents.getByText("Running now", { selector: "dt" }).parentElement!)).toContain("1 of 2");
    expect(said(agents.getByText("Most at once", { selector: "dt" }).parentElement!)).toContain("3above the cap");
    expect(said(agents.getByText("Started over the cap", { selector: "dt" }).parentElement!)).toContain("2");
    expect(agents.getByRole("img", { name: /at most 3, against a cap of 2/ })).toBeTruthy();
    expect(agents.getAllByText("Cap 2").length).toBeGreaterThan(0);
    expect(within(agents.getByRole("table")).getAllByRole("row")).toHaveLength(4);

    expect(document.querySelectorAll("[data-empty]")).toHaveLength(0);
    expect(server.refusals).toEqual([]);
  });

  it("reads a chart point by point with the pointer and the keyboard", async () => {
    // Built once: its times are relative to now, which may pass a minute.
    const data = fullTelemetry();
    await showLane(data);
    const progress = await panel("Progress");
    const chart = progress.getByRole("group", { name: /Burn-up/ });
    expect(progress.queryByRole("status")).toBeNull();

    // Focus reads the last point; the arrows move through the others.
    fireEvent.focus(chart);
    expect(said(progress.getByRole("status"))).toBe(`${formatMoment(data.progress.burn_up[3].at)}4Scope3Merged2Done`);
    fireEvent.keyDown(chart, { key: "ArrowLeft" });
    expect(said(progress.getByRole("status"))).toContain("5Scope2Merged1Done");
    fireEvent.keyDown(chart, { key: "Home" });
    fireEvent.keyDown(chart, { key: "ArrowLeft" });
    expect(said(progress.getByRole("status"))).toContain("4Scope0Merged0Done");
    fireEvent.keyDown(chart, { key: "ArrowRight" });
    fireEvent.keyDown(chart, { key: "End" });
    fireEvent.keyDown(chart, { key: "a" });
    expect(said(progress.getByRole("status"))).toContain("4Scope3Merged2Done");
    fireEvent.blur(chart);
    expect(progress.queryByRole("status")).toBeNull();

    // The pointer reads the point in effect where it is.
    const svg = progress.getByRole("img", { name: /Burn-up/ });
    fireEvent.pointerMove(svg, { clientX: 40 });
    expect(said(progress.getByRole("status"))).toContain("4Scope0Merged0Done");
    fireEvent.pointerMove(svg, { clientX: 600 });
    expect(said(progress.getByRole("status"))).toContain("5Scope2Merged1Done");
    fireEvent.pointerLeave(svg);
    expect(progress.queryByRole("status")).toBeNull();

    // A step of the concurrency chart is a stretch of time: both ends are named.
    const agents = await panel("Agents at once");
    fireEvent.focus(agents.getByRole("group", { name: /Agent runs running at once/ }));
    expect(said(agents.getByRole("status"))).toMatch(/^\w+ \d+, \d\d:\d\d to \d\d:\d\d1Running at once$/);
  });

  it("draws a chart as wide as the room it is given", async () => {
    vi.stubGlobal(
      "ResizeObserver",
      class {
        private report: (entries: { contentRect: { width: number } }[]) => void;
        constructor(report: (entries: { contentRect: { width: number } }[]) => void) {
          this.report = report;
        }
        observe() {
          queueMicrotask(() => this.report([{ contentRect: { width: 912.4 } }]));
        }
        disconnect() {}
      },
    );
    await showLane(fullTelemetry());
    const chart = (await panel("Progress")).getByRole("img", { name: /Burn-up/ });
    await waitFor(() => expect(chart.getAttribute("width")).toBe("912"));
  });

  it("says so where one ticket is all there is", async () => {
    await showLane(sparseTelemetry());

    const stage = await panel("Stage durations");
    const row = (name: string) => stage.getByText(name, { selector: "p" }).closest("[data-stage]") as HTMLElement;
    expect(said(row("Build"))).toContain("1 h 5 min · 1 ticket, too few for a spread");
    expect(said(row("Lead time"))).toContain("1 h 55 min · 1 ticket, too few for a spread");
    expect(document.querySelectorAll("[data-part=p90]")).toHaveLength(0);
    expect(stage.getByText("Time in minutes")).toBeTruthy();

    // Tokens and no dollars: the bars are drawn in tokens, and the total does not read $0.00.
    const costs = await panel("Cost");
    expect(costs.getByRole("button", { name: "Tokens" }).getAttribute("aria-pressed")).toBe("true");
    expect(said(costs.getByText("Total", { selector: "dt" }).parentElement!)).toContain("550k tokens$0.00 measured · 550k tokens estimated");
    expect(said(costs.getByText("Per done ticket", { selector: "dt" }).parentElement!)).toContain("550k tokensover 1 done ticket");
    expect(said(costs.getByText("By model").closest("[data-cost-group]") as HTMLElement)).toContain("no model");
    fireEvent.click(costs.getByRole("button", { name: "Dollars" }));
    expect(costs.getByText(/No run has reported a dollar amount/)).toBeTruthy();

    const rework = await panel("Rework");
    expect(said(rework.getByText("CI fail rate", { selector: "dt" }).parentElement!)).toMatch(/0%.*1 passed.*0 failed.*of 1 run$/);
    expect(said(rework.getByText("Fix rounds", { selector: "dt" }).parentElement!)).toContain("none reported");
    expect((await panel("Planned and added")).getByText("No ticket was added after the start.")).toBeTruthy();
    expect((await panel("Health")).getByText(/No run is overdue/)).toBeTruthy();
    expect((await panel("Progress")).getByRole("img", { name: "Burn-up: scope 5, merged 1, done 1" })).toBeTruthy();
  });

  it("says what will fill each chart of a lane with nothing in it", async () => {
    const data = emptyTelemetry();
    data.lane!.status = "planned";
    data.health.lanes[0] = { ...data.health.lanes[0], status: "planned", last_heartbeat_at: null, heartbeat_age_seconds: null };
    await showLane(data);

    expect(screen.getByText(/Since the lane was created/)).toBeTruthy();
    expect((await panel("Progress")).getByText(/No tickets in this lane yet\. Once tickets are placed in a wave/)).toBeTruthy();
    expect((await panel("Planned and added")).getByText(/Nothing is planned yet/)).toBeTruthy();
    expect((await panel("Stage durations")).getByText(/No stage has a sample yet/)).toBeTruthy();
    expect((await panel("Rework")).getByText(/No rework has been reported/)).toBeTruthy();
    expect((await panel("Cost")).getByText(/No agent run has been recorded in this lane/)).toBeTruthy();
    expect((await panel("Agents at once")).getByText(/how many ran at once against the cap of 3/)).toBeTruthy();
    const health = await panel("Health");
    expect(said(health.getByText("Coordinator", { selector: "dt" }).parentElement!)).toContain("not startedno heartbeat yet");
    expect(health.getByText(/No run is overdue/)).toBeTruthy();
    expect(document.querySelectorAll("[data-empty]")).toHaveLength(6);
    expect(screen.queryAllByRole("img")).toHaveLength(0);
  });

  it("marks a stale lane, and says how a lane that is over ended", async () => {
    const data = emptyTelemetry();
    data.lane!.status = "closed";
    data.health.lanes[0] = { ...data.health.lanes[0], status: "closed", stale: false };
    await showLane(data);
    expect(screen.getByText(/until it ended/)).toBeTruthy();
    expect(said((await panel("Health")).getByText("Coordinator", { selector: "dt" }).parentElement!)).toContain("finished");
    cleanup();

    const stale = emptyTelemetry();
    stale.health.lanes[0].stale = true;
    await showLane(stale);
    expect(within((await panel("Health")).getByText("Coordinator", { selector: "dt" }).parentElement!).getByText("stale")).toBeTruthy();
    cleanup();

    const waiting = emptyTelemetry();
    waiting.health.lanes[0].status = "at_gate";
    await showLane(waiting);
    expect(said((await panel("Health")).getByText("Coordinator", { selector: "dt" }).parentElement!)).toContain("at the gate");
  });

  it("holds a long lane: sixty steps, fifty tickets, long names", async () => {
    await showLane(largeTelemetry());

    const progress = await panel("Progress");
    expect(said(progress.getByText("Done", { selector: "dt" }).parentElement!)).toContain("40 of 4883.3% of the tickets not cancelled");
    expect(within(progress.getByRole("table", { name: /Burn-up/ })).getAllByRole("row")).toHaveLength(62);
    expect(progress.getByRole("img", { name: /Burn-up/ }).querySelectorAll("path[data-series]")).toHaveLength(3);

    const plan = await panel("Planned and added");
    expect(plan.getAllByRole("link")).toHaveLength(50);
    expect(plan.getByText("and 10 more")).toBeTruthy();

    const stage = await panel("Stage durations");
    expect(stage.getByText("Time in days")).toBeTruthy();
    expect(said(stage.getByText("Lead time", { selector: "p" }).closest("[data-stage]") as HTMLElement)).toContain(
      "2 d 2 h · p90 6 d · 44 tickets",
    );

    expect((await panel("Rework")).getByRole("list", { name: /Flaky tests/ }).children).toHaveLength(10);
    const costs = await panel("Cost");
    expect(costs.getByText("By wave").closest("[data-cost-group]")!.querySelectorAll("[data-part=measured]")).toHaveLength(8);
    expect(costs.getByTitle("a-model-with-a-very-long-name-that-does-not-fit-20261227")).toBeTruthy();
    expect(within((await panel("Agents at once")).getByRole("table")).getAllByRole("row")).toHaveLength(61);
  });

  it("offers a retry when the telemetry cannot be read", async () => {
    let fail = true;
    serverFor({ [LANE]: () => (fail ? refuse(500, "INTERNAL", "the database is away") : fullTelemetry()) });
    renderAt(tab);
    expect(await screen.findByText("The telemetry could not be read: the database is away")).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Health" })).toBeNull();

    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("region", { name: "Health" })).toBeTruthy();
  });

  it("refreshes with the page, and keeps the last figures when a refresh fails", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let answer: () => unknown = () => fullTelemetry();
    const server = serverFor({ [LANE]: () => answer() });
    renderAt(tab);
    const done = () => said(screen.getByRole("region", { name: "Progress" }));
    await waitFor(() => expect(done()).toContain("2 of 4"));

    const later = fullTelemetry();
    later.progress.done = 3;
    answer = () => later;
    await vi.advanceTimersByTimeAsync(LANE_REFRESH_MS + 100);
    await waitFor(() => expect(done()).toContain("3 of 4"));
    expect(server.calls.filter((c) => c.route === LANE).length).toBe(2);

    answer = () => refuse(500, "INTERNAL", "the database is away");
    await vi.advanceTimersByTimeAsync(LANE_REFRESH_MS + 100);
    expect((await screen.findByRole("alert")).textContent).toContain(
      "The telemetry could not be refreshed: the database is away. The figures below are the last ones read.",
    );
    expect(done()).toContain("3 of 4");
  });
});

describe("the project's telemetry on the Lanes page", () => {
  async function choose(option: string) {
    fireEvent.keyDown(await screen.findByRole("combobox", { name: "Range of days" }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("option", { name: option }));
  }

  it("is read every 60 seconds and says so, while the lanes are read every 15", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const server = serverFor({ [PROJECT]: ({ query }: Call) => projectTelemetry(Number(query.get("days"))) });
    renderAt("/projects/p/lanes");
    const section = await screen.findByRole("region", { name: "Telemetry for the project" });
    expect(within(section).getByText("Refreshes every 60 seconds")).toBeTruthy();
    await within(section).findByText(/The last 30 days/, undefined, { timeout: 5000 });
    const reads = (route: string) => server.calls.filter((c) => c.route === route).length;
    const lanesAtFirst = reads("GET /projects/{slug}/lanes");

    await vi.advanceTimersByTimeAsync(PROJECT_TELEMETRY_REFRESH_MS - LANE_REFRESH_MS);
    expect(reads(PROJECT)).toBe(1);
    expect(reads("GET /projects/{slug}/lanes")).toBeGreaterThan(lanesAtFirst + 1);
    await vi.advanceTimersByTimeAsync(LANE_REFRESH_MS + 100);
    await waitFor(() => expect(reads(PROJECT)).toBe(2));
  });

  it("shows the project over 30 days, and over the range picked", async () => {
    const server = serverFor({ [PROJECT]: ({ query }: Call) => projectTelemetry(Number(query.get("days"))) });
    renderAt("/projects/p/lanes");
    const section = within(await screen.findByRole("region", { name: "Telemetry for the project" }));
    expect(await section.findByText(/The last 30 days/, undefined, { timeout: 5000 })).toBeTruthy();
    expect(server.calls.filter((c) => c.route === PROJECT).map((c) => c.query.get("days"))).toEqual(["30"]);

    // Every lane with its heartbeat and runs, each linked to its own telemetry.
    const health = await panel("Health");
    expect(said(health.getByText("Stale lanes", { selector: "dt" }).parentElement!)).toContain("1of 2 lanes shown");
    const lanes = within(health.getByRole("table", { name: /Lanes that are open/ }));
    expect(lanes.getByRole("link", { name: /HDN-L3 Rate limits/ }).getAttribute("href")).toBe(
      "/projects/p/lanes/HDN-L3?tab=telemetry",
    );
    expect(said(lanes.getAllByRole("row")[1])).toMatch(/active.*1 min ago.*1 of 2.*1.*2 of 4$/);
    expect(said(lanes.getAllByRole("row")[2])).toMatch(/active.*stale.*never/);
    // Overdue runs name their lane; one outside a lane and a ticket says so.
    const overdue = within(health.getByRole("table", { name: /Overdue runs/ }));
    expect(overdue.getByRole("link", { name: "HDN-L2" }).getAttribute("href")).toBe("/projects/p/lanes/HDN-L2?tab=runs");
    expect(said(overdue.getAllByRole("row")[2])).toMatch(/^no ticketnoneimplementernonenone/);

    // Cost is also split by lane, and the captions speak of the range.
    const costs = await panel("Cost");
    expect(said(costs.getByText("By lane").closest("[data-cost-group]") as HTMLElement)).toContain("HDN-L2");
    expect(costs.getByText(/the runs that started in the range shown/)).toBeTruthy();
    expect((await panel("Stage durations")).getByText(/for the intervals that ended in the range shown/)).toBeTruthy();
    expect((await panel("Agents at once")).getByText(/the sum of the caps of the lanes in progress/)).toBeTruthy();

    await choose("7 days");
    expect(await section.findByText(/The last 7 days/)).toBeTruthy();
    expect(server.calls.filter((c) => c.route === PROJECT).map((c) => c.query.get("days"))).toEqual(["30", "7"]);
    expect(server.refusals).toEqual([]);
  });

  it("has an empty state for a project whose lanes have nothing yet, and none without lanes", async () => {
    const nothing = emptyTelemetry({ scope: "project", lane: undefined });
    nothing.window.days = 30;
    nothing.health.lanes = [];
    serverFor({ [PROJECT]: nothing });
    renderAt("/projects/p/lanes");
    const health = await panel("Health");
    expect(health.getByText(/No lane is planned or in progress, and none closed in the range shown/)).toBeTruthy();
    expect((await panel("Progress")).getByText(/No tickets in any lane yet/)).toBeTruthy();
    expect((await panel("Cost")).getByText(/No agent run has been recorded in the range shown/)).toBeTruthy();
    cleanup();

    const server = strictServer({});
    renderAt("/projects/p/lanes");
    expect(await screen.findByText("No lanes yet")).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Telemetry for the project" })).toBeNull();
    expect(server.calls.filter((c) => c.route === PROJECT)).toHaveLength(0);
  });

  it("says when the project's telemetry cannot be read", async () => {
    serverFor({ [PROJECT]: () => refuse(500, "INTERNAL", "the database is away") });
    renderAt("/projects/p/lanes");
    expect(await screen.findByText("The telemetry could not be read: the database is away")).toBeTruthy();
  });
});
