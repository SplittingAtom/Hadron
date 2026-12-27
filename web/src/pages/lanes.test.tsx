// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { paginate, refuse, strictServer, type Answer, type Call } from "@/test/strict-server";
import {
  deploy,
  gate,
  gateItem,
  lane,
  laneDetail,
  logEntry,
  minutesAgo,
  run,
  wave,
  waveTicket,
} from "@/test/lane-fixtures";
import { emptyTelemetry } from "@/test/telemetry-fixtures";
import { LANE_REFRESH_MS } from "@/lib/lanes";
import type { AgentRun, Decision, LaneDetail, LaneLogEntry } from "@/lib/types";
import { ENDED_RUNS_SHOWN } from "@/components/lanes/lane-runs";
import { LOG_PAGE_SIZE } from "@/components/lanes/lane-log";
import { DecisionsPage } from "./decisions";
import { DocsLayout } from "./docs/docs-layout";
import { DocsPage } from "./docs/docs-page";
import { LaneDetailPage } from "./lane-detail";
import { LanesPage } from "./lanes";
import { ProjectLayout } from "./project-layout";

// The lane pages run with their real hooks and API client against the strict
// stand-in for the server, which answers the lane, run, log and decision
// routes from the records below the way the server does.

function decision(over: Partial<Decision>): Decision {
  return {
    id: "d1",
    project_id: "p",
    key: "CAP-1",
    question: "Raise the agent cap to 5?",
    options: null,
    status: "open",
    asked_by: "claude-coordinator",
    lane_id: "lane-2",
    lane_display_id: "HDN-L2",
    created_at: minutesAgo(20),
    updated_at: minutesAgo(20),
    ...over,
  };
}

interface World {
  details: LaneDetail[];
  runs: AgentRun[];
  decisions: Decision[];
  log: LaneLogEntry[];
}

let world: World;
let client: QueryClient;

function serverFor(extra: Record<string, Answer> = {}) {
  return strictServer({
    "GET /projects/{slug}": { id: "p", name: "Demo", slug: "p", code: "HDN", default_branch: "main" },
    "GET /projects/{slug}/lanes": ({ query }: Call) => {
      const statuses = query.get("status")?.split(",");
      // The list carries the lanes themselves, without their waves.
      const list = world.details.map((d) => ({ ...d, waves: undefined, gates: undefined, deploys: undefined }));
      return paginate(
        list.filter((l) => !statuses || statuses.includes(l.status)),
        query,
      );
    },
    "GET /projects/{slug}/lanes/{laneID}": ({ params }: Call) =>
      world.details.find((d) => d.display_id === params.laneID || d.id === params.laneID) ??
      refuse(404, "NOT_FOUND", "lane not found"),
    "GET /projects/{slug}/lanes/{laneID}/log": ({ query }: Call) => paginate(world.log, query),
    // The Lanes page also shows the project's telemetry (telemetry.test.tsx).
    "GET /projects/{slug}/telemetry": emptyTelemetry({ scope: "project", lane: undefined }),
    "GET /projects/{slug}/lanes/{laneID}/telemetry": emptyTelemetry(),
    "GET /projects/{slug}/runs": ({ query }: Call) => {
      const status = query.get("status");
      const laneId = query.get("lane");
      return paginate(
        world.runs.filter((r) => (!status || r.status === status) && (!laneId || r.lane_display_id === laneId)),
        query,
      );
    },
    "GET /projects/{slug}/decisions": ({ query }: Call) => {
      const status = query.get("status");
      return paginate(
        world.decisions.filter((d) => (status ? d.status === status : d.status !== "superseded")),
        query,
      );
    },
    ...extra,
  });
}

function Where() {
  const { pathname, search } = useLocation();
  return <p data-testid="where">{pathname + search}</p>;
}

function renderAt(path: string) {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Where />
        <Routes>
          <Route path="/projects/:slug/lanes" element={<LanesPage />} />
          <Route path="/projects/:slug/lanes/:laneId" element={<LaneDetailPage />} />
          <Route path="/projects/:slug/tickets/:ticketId" element={<p>the ticket page</p>} />
          <Route path="/projects/:slug/decisions" element={<DecisionsPage />} />
          <Route path="/docs" element={<DocsLayout />}>
            <Route path="lanes" element={<DocsPage />} />
          </Route>
          <Route path="/projects/:slug" element={<ProjectLayout />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const where = () => screen.getByTestId("where").textContent;

// Radix tabs change on mouse down, and on focus when moved to by keyboard.
function openTab(name: RegExp | string) {
  fireEvent.mouseDown(screen.getByRole("tab", { name }), { button: 0 });
}

beforeEach(() => {
  world = {
    details: [laneDetail()],
    runs: [
      run(3),
      run(4, { model: "sonnet", started_at: minutesAgo(200), ticket_id: "t4", ticket_display_id: "HDN-4" }),
      run(1, {
        status: "succeeded",
        outcome: "merged #41",
        wave_id: "wave-1",
        wave_display_id: "HDN-L2-W1",
        ended_at: minutesAgo(300),
        duration_seconds: 3900,
        tokens_in: 120_000,
        tokens_out: 30_000,
        dollars: 1.25,
        estimated: false,
      }),
      run(2, {
        role: "reviewer",
        label: "",
        model: "",
        status: "failed",
        outcome: "context ran out",
        ended_at: minutesAgo(250),
        duration_seconds: 600,
        tokens_in: 50_000,
        tokens_out: 2_000,
      }),
    ],
    decisions: [
      decision({}),
      decision({
        id: "d2",
        key: "EXP-2",
        question: "Keep the v1 export format?",
        lane_id: undefined,
        lane_display_id: undefined,
        ticket_id: "t3",
        ticket_display_id: "HDN-3",
        status: "decided",
        chosen: "keep",
        decided_by: "chris",
        note: "Clients depend on it",
      }),
      decision({ id: "d3", key: "ELSE-3", lane_id: "lane-9", lane_display_id: "HDN-L9", question: "Another lane's?" }),
    ],
    log: [
      logEntry(1, { kind: "next", message: "Wait for wave 2 to merge", metadata: { actor: "claude-coordinator" } }),
      logEntry(2, {
        kind: "plan_change",
        message: "Moved HDN-6 to wave 3",
        reason: "It needs the telemetry endpoints",
        wave_id: "wave-3",
      }),
      logEntry(3, { kind: "cap_exceeded", message: "over agent cap 4/3 in lane HDN-L2" }),
      logEntry(4, { kind: "status", message: "Wave HDN-L2-W1: merged -> deployed" }),
      logEntry(5, { kind: "decision", message: "Decision CAP-1 asked" }),
      logEntry(6, { kind: "note", message: "Started" }),
    ],
  };
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("Lanes page", () => {
  it("shows a loading state, then each lane's facts, waves and next", async () => {
    const server = serverFor();
    renderAt("/projects/p/lanes");
    expect(screen.getByText("Loading lanes...")).toBeTruthy();

    const card = await screen.findByRole("article", { name: /Lanes in the web UI/ });
    expect(within(card).getByRole("link", { name: /HDN-L2 Lanes in the web UI/ }).getAttribute("href")).toBe(
      "/projects/p/lanes/HDN-L2",
    );
    expect(within(card).getAllByText("active")[0].getAttribute("data-slot")).toBe("badge");
    expect(within(card).getByText("Show a lane's progress to the owner")).toBeTruthy();
    expect(within(card).getByText("claude-coordinator")).toBeTruthy();
    expect(within(card).getByText("12 min ago")).toBeTruthy();

    // What comes from the lane's own read, the runs and the decisions.
    await within(card).findByRole("list", { name: "Waves" });
    expect(within(card).getByText("2 of 5")).toBeTruthy();
    expect(within(card).getByText("1 cancelled")).toBeTruthy();
    expect(within(card).getByRole("progressbar", { name: "40% of tickets done" }).getAttribute("aria-valuenow")).toBe("40");
    expect(await within(card).findByText("2 of 3")).toBeTruthy();
    expect(within(card).queryByText("over the cap")).toBeNull();
    expect(within(card).getByRole("link", { name: "HDN-L2-G1" }).getAttribute("href")).toBe(
      "/projects/p/lanes/HDN-L2?tab=gate",
    );
    expect(within(card).getByText("rejected")).toBeTruthy();
    expect((await within(card).findByRole("link", { name: "1 waiting" })).getAttribute("href")).toBe(
      "/projects/p/lanes/HDN-L2?tab=decisions",
    );
    expect(within(card).getByText("Wait for wave 2 to merge")).toBeTruthy();
    expect(within(card).getByText("set 5 min ago")).toBeTruthy();

    // The waves, in order, each with its status in words and its count.
    const waves = within(within(card).getByRole("list", { name: "Waves" })).getAllByRole("listitem");
    expect(waves.map((w) => w.textContent)).toEqual(["W12/2deployed", "W20/2active", "W30/1planned"]);
    expect(within(waves[0]).getByRole("progressbar").getAttribute("aria-valuenow")).toBe("100");

    // Nothing says stale or overdue when the server does not.
    expect(within(card).queryByText("stale")).toBeNull();
    expect(within(card).queryByText(/overdue/)).toBeNull();
    expect(server.refusals).toEqual([]);
  });

  it("flags a stale lane, an overdue run and a lane over its cap when the server says so", async () => {
    world.details = [laneDetail({ stale: true, heartbeat_age_seconds: 7200, last_heartbeat_at: minutesAgo(120) })];
    world.runs = [run(3, { overdue: true, overdue_after_seconds: 7200 }), run(4), run(5), run(6)];
    serverFor();
    renderAt("/projects/p/lanes");
    const card = await screen.findByRole("article", { name: /Lanes in the web UI/ });
    expect(await within(card).findByText("4 of 3")).toBeTruthy();
    expect(within(card).getByText("over the cap")).toBeTruthy();
    expect(within(card).getByText("stale").getAttribute("title")).toContain("heartbeat");
    expect(within(card).getByText("1 overdue")).toBeTruthy();
    expect(within(card).getByText("2 h ago")).toBeTruthy();
  });

  it("lists active lanes first and keeps closed and abandoned ones behind a filter with a count", async () => {
    world.details = [
      laneDetail({ id: "l1", number: 1, display_id: "HDN-L1", name: "Finished", status: "closed", waves: [], gates: [], deploys: [] }),
      laneDetail({ id: "l3", number: 3, display_id: "HDN-L3", name: "Planned one", status: "planned", coordinator: "", last_heartbeat_at: undefined, next: "", waves: [], gates: null, deploys: [] }),
      laneDetail(),
      laneDetail({ id: "l4", number: 4, display_id: "HDN-L4", name: "Waiting", status: "at_gate", gates: [gate({ status: "submitted", round: 1 })] }),
      laneDetail({ id: "l5", number: 5, display_id: "HDN-L5", name: "Dropped", status: "abandoned", waves: [], gates: [], deploys: [] }),
    ];
    const server = serverFor();
    renderAt("/projects/p/lanes");
    await screen.findByRole("article", { name: /Lanes in the web UI/ });
    const names = () => screen.getAllByRole("article").map((a) => within(a).getByRole("heading").textContent);
    expect(names()).toEqual(["HDN-L2 Lanes in the web UI", "HDN-L4 Waiting", "HDN-L3 Planned one"]);
    // Finished lanes are not read until they are asked for.
    expect(server.calls.some((c) => c.path.endsWith("/lanes/HDN-L1"))).toBe(false);

    // A planned lane with nothing yet says so in words.
    const planned = screen.getByRole("article", { name: /Planned one/ });
    await within(planned).findByText("No waves planned yet.");
    expect(within(planned).getByText("never")).toBeTruthy();
    expect(within(planned).getByText("nothing recorded.")).toBeTruthy();
    expect(within(planned).getByText("no tickets")).toBeTruthy();
    expect(within(planned).getAllByText("none").length).toBeGreaterThanOrEqual(2);
    const waiting = screen.getByRole("article", { name: /Waiting/ });
    expect(await within(waiting).findByText("awaiting owner")).toBeTruthy();
    expect(within(waiting).getByText("at gate")).toBeTruthy();

    const toggle = screen.getByRole("button", { name: "Show closed and abandoned (2)" });
    expect(toggle.getAttribute("aria-pressed")).toBe("false");
    fireEvent.click(toggle);
    await screen.findByRole("article", { name: /Finished/ });
    expect(names().slice(3)).toEqual(["HDN-L1 Finished", "HDN-L5 Dropped"]);
    await waitFor(() => expect(server.calls.some((c) => c.path.endsWith("/lanes/HDN-L1"))).toBe(true));
    fireEvent.click(screen.getByRole("button", { name: "Hide closed and abandoned (2)" }));
    expect(names()).toHaveLength(3);
    expect(server.refusals).toEqual([]);
  });

  it("says so when every lane is finished", async () => {
    world.details = [laneDetail({ status: "closed" })];
    serverFor();
    renderAt("/projects/p/lanes");
    expect(await screen.findByText(/No lane is planned or in progress\. 1 lane is closed or abandoned\./)).toBeTruthy();
    expect(screen.queryByRole("article")).toBeNull();
    world.details = [laneDetail({ status: "closed" }), laneDetail({ id: "x", number: 9, display_id: "HDN-L9", status: "abandoned" })];
    cleanup();
    renderAt("/projects/p/lanes");
    expect(await screen.findByText(/2 lanes are closed or abandoned\./)).toBeTruthy();
  });

  it("explains what a lane is when the project has none, with a link to the docs", async () => {
    world.details = [];
    const server = serverFor();
    renderAt("/projects/p/lanes");
    expect(await screen.findByText("No lanes yet")).toBeTruthy();
    expect(screen.getByText(/A lane is a planned stretch of work with a goal/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: /closed and abandoned/ })).toBeNull();
    fireEvent.click(screen.getByRole("link", { name: "Read about lanes" }));
    expect(where()).toBe("/docs/lanes");
    // The docs page says what each word means.
    expect(await screen.findByRole("heading", { name: "Lanes", level: 1 })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Lanes" }).getAttribute("href")).toBe("/docs/lanes");
    for (const word of ["Lane", "Wave", "Run", "Gate", "Deploy record"]) {
      expect(screen.getByRole("cell", { name: word })).toBeTruthy();
    }
    expect(server.refusals).toEqual([]);
  });

  it("shows the server's error with a retry, and a lane whose waves cannot be read", async () => {
    let fail = true;
    serverFor({
      "GET /projects/{slug}/lanes": ({ query }: Call) =>
        fail ? refuse(500, "INTERNAL", "the database is away") : paginate([lane()], query),
      "GET /projects/{slug}/lanes/{laneID}": () => refuse(500, "INTERNAL", "no waves today"),
    });
    renderAt("/projects/p/lanes");
    expect(await screen.findByText("the database is away")).toBeTruthy();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    const card = await screen.findByRole("article", { name: /Lanes in the web UI/ });
    expect((await within(card).findByRole("alert")).textContent).toContain("no waves today");
    // The facts the list itself carries are still shown.
    expect(within(card).getByText("claude-coordinator")).toBeTruthy();
  });

  it("asks again while the page is open", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const server = serverFor();
    renderAt("/projects/p/lanes");
    await screen.findByRole("article", { name: /Lanes in the web UI/ });
    const lists = () => server.calls.filter((c) => c.route === "GET /projects/{slug}/lanes").length;
    const before = lists();
    world.details = [laneDetail({ next: "Deploy wave 2" })];
    await vi.advanceTimersByTimeAsync(LANE_REFRESH_MS + 100);
    await waitFor(() => expect(lists()).toBeGreaterThan(before));
    expect(await screen.findByText("Deploy wave 2")).toBeTruthy();
  });

  it("is in the project's navigation", async () => {
    serverFor();
    renderAt("/projects/p");
    const link = await screen.findByRole("link", { name: "Lanes" });
    expect(link.getAttribute("href")).toBe("/projects/p/lanes");
  });

  it("is linked from a decision about a lane", async () => {
    serverFor();
    renderAt("/projects/p/decisions");
    const link = await screen.findByRole("link", { name: "Lane HDN-L2" });
    expect(link.getAttribute("href")).toBe("/projects/p/lanes/HDN-L2?tab=decisions");
  });
});

describe("Lane page", () => {
  it("shows a loading state, then the header and the plan with every wave's tickets", async () => {
    const server = serverFor();
    renderAt("/projects/p/lanes/HDN-L2");
    expect(screen.getByText("Loading lane...")).toBeTruthy();

    const title = await screen.findByRole("heading", { level: 2, name: /HDN-L2 Lanes in the web UI/ });
    expect(screen.getByRole("link", { name: "All lanes" }).getAttribute("href")).toBe("/projects/p/lanes");
    const header = within(title.closest<HTMLElement>('[data-slot="card"]')!);
    expect(header.getByText("active")).toBeTruthy();
    expect(header.getByText("claude-coordinator")).toBeTruthy();
    expect(header.getByText("12 min ago")).toBeTruthy();
    expect(header.getByText("2 of 5")).toBeTruthy();
    expect(await header.findByText("2 of 3")).toBeTruthy();
    expect(header.getByText("Wait for wave 2 to merge")).toBeTruthy();

    // The tabs, with what they hold.
    const tabs = await waitFor(() => {
      const names = screen.getAllByRole("tab").map((t) => t.textContent);
      expect(names).toEqual(["Plan", "Runs (2 running)", "Log", "Gate (rejected)", "Decisions (1 open)", "Telemetry"]);
      return names;
    });
    expect(tabs).toHaveLength(6);
    expect(screen.getByRole("tab", { name: "Plan" }).getAttribute("aria-selected")).toBe("true");

    // Wave 1: deployed, both tickets done, each with its stage, milestone and pull request.
    const one = screen.getByRole("region", { name: /HDN-L2-W1 Wave number 1/ });
    expect(within(one).getAllByText("deployed").length).toBeGreaterThan(0);
    expect(within(one).getByText("2 of 2 done")).toBeTruthy();
    const tickets = within(one).getByRole("table", { name: "Tickets of HDN-L2-W1, in rank order" });
    expect(within(tickets).getAllByRole("columnheader").map((h) => h.textContent)).toEqual([
      "#",
      "Ticket",
      "Status",
      "Stage",
      "Last milestone",
      "Pull request",
    ]);
    const rows = within(tickets).getAllByRole("row").slice(1);
    expect(rows).toHaveLength(2);
    expect(within(rows[0]).getByRole("link", { name: "HDN-1" }).getAttribute("href")).toBe("/projects/p/tickets/HDN-1");
    expect(within(rows[0]).getByText("done")).toBeTruthy();
    expect(within(rows[0]).getByLabelText("Stage: deployed")).toBeTruthy();
    expect(within(rows[0]).getByText("deployed to production")).toBeTruthy();
    expect(within(rows[0]).getByRole("link", { name: /#41/ }).getAttribute("href")).toBe("https://example.com/pull/41");
    // A pull request without an address is its number.
    expect(within(rows[1]).getByText("#42")).toBeTruthy();
    expect(within(rows[1]).queryByRole("link", { name: /#42/ })).toBeNull();
    expect(within(rows[1]).getByText("merged #42")).toBeTruthy();

    // Wave 2: a failed CI run stands out in words; a ticket with nothing reported says so.
    const two = screen.getByRole("region", { name: /HDN-L2-W2/ });
    expect(within(two).getByText("0 of 2 done, 1 cancelled")).toBeTruthy();
    expect(within(two).getByText("CI failed (attempt 2)").className).toContain("text-status-error");
    expect(within(two).getByText("8 min ago")).toBeTruthy();
    expect(within(two).getAllByText("none yet")).toHaveLength(2);
    expect(within(two).getByLabelText("Stage: in review")).toBeTruthy();
    expect(within(two).queryByText(/Deploys/)).toBeNull();

    fireEvent.click(within(two).getByRole("link", { name: "HDN-3" }));
    expect(where()).toBe("/projects/p/tickets/HDN-3");
    expect(server.refusals).toEqual([]);
  });

  it("shows each wave's deploy records with a failed one evident", async () => {
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2");
    const one = await screen.findByRole("region", { name: /HDN-L2-W1/ });
    expect(within(one).getByRole("heading", { name: /Deploys \(2\)\s*1 failed/ })).toBeTruthy();
    const rows = within(within(one).getByRole("table", { name: /Deploy records of HDN-L2-W1/ })).getAllByRole("row").slice(1);
    expect(rows).toHaveLength(2);
    expect(within(rows[0]).getByText("succeeded")).toBeTruthy();
    expect(within(rows[0]).getByText("production")).toBeTruthy();
    expect(within(rows[0]).getByText("v0.2.0-rc1")).toBeTruthy();
    expect(within(rows[0]).getByText("abc1234")).toBeTruthy();
    expect(within(rows[0]).getByText("12 passed")).toBeTruthy();
    expect(within(rows[0]).getByText("1 h 40 min ago")).toBeTruthy();
    expect(within(rows[0]).getByText("8 min")).toBeTruthy();
    expect(within(rows[1]).getByText("failed")).toBeTruthy();
    expect(rows[1].className).toContain("bg-status-error");
    expect(within(rows[1]).getByText(", 3 failed")).toBeTruthy();
    expect(within(rows[1]).getByText("Board page did not load")).toBeTruthy();
  });

  it("shows a running deploy and one with nothing recorded", async () => {
    world.details = [
      laneDetail({
        deploys: [
          deploy({
            id: "d9",
            status: "running",
            environment: "",
            version: "",
            commit_sha: "",
            started_by: "",
            browser_passed: 0,
            finished_at: undefined,
            started_at: minutesAgo(3),
          }),
          deploy({ id: "d8", status: "rolled_back" }),
        ],
      }),
    ];
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2");
    const one = await screen.findByRole("region", { name: /HDN-L2-W1/ });
    const rows = within(within(one).getByRole("table", { name: /Deploy records/ })).getAllByRole("row").slice(1);
    expect(within(rows[0]).getByText("running")).toBeTruthy();
    expect(within(rows[0]).getByText("running for 3 min")).toBeTruthy();
    expect(within(rows[0]).getAllByText("not given")).toHaveLength(2);
    expect(within(rows[0]).getByText("none")).toBeTruthy();
    expect(within(rows[0]).getByText("unknown")).toBeTruthy();
    expect(within(rows[1]).getByText("rolled back")).toBeTruthy();
  });

  it("lists running runs first with their age and the overdue flag, then ended runs with outcome and cost", async () => {
    world.runs[1] = { ...world.runs[1], overdue: true, overdue_after_seconds: 7200 };
    const server = serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=runs");
    const running = await screen.findByRole("region", { name: "Running (2 of 3)" });
    const rows = within(running).getAllByRole("row").slice(1);
    // The longest running first.
    expect(rows).toHaveLength(2);
    expect(within(rows[0]).getByText("implementer")).toBeTruthy();
    expect(within(rows[0]).getByText("impl-4")).toBeTruthy();
    expect(within(rows[0]).getByText("sonnet")).toBeTruthy();
    expect(within(rows[0]).getByRole("link", { name: "HDN-4" })).toBeTruthy();
    expect(within(rows[0]).getByText("HDN-L2-W2")).toBeTruthy();
    expect(within(rows[0]).getByText("3 h 20 min")).toBeTruthy();
    expect(within(rows[0]).getByText("overdue").getAttribute("title")).toContain("2 h");
    expect(within(rows[1]).getByText("30 min")).toBeTruthy();
    expect(within(rows[1]).queryByText("overdue")).toBeNull();
    // The run's pull request is its ticket's.
    expect(within(rows[1]).getByRole("link", { name: /#43/ })).toBeTruthy();
    // The header counts the overdue run too.
    expect(screen.getByText("1 overdue")).toBeTruthy();

    const ended = screen.getByRole("region", { name: "Ended (2)" });
    const done = within(ended).getAllByRole("row").slice(1);
    // The latest ended first.
    expect(within(done[0]).getByText("reviewer")).toBeTruthy();
    expect(within(done[0]).getByText("failed")).toBeTruthy();
    expect(within(done[0]).getByText("context ran out")).toBeTruthy();
    expect(within(done[0]).getByText("10 min")).toBeTruthy();
    expect(within(done[0]).getByText(/52k tokens/)).toBeTruthy();
    expect(within(done[0]).getByText("estimated")).toBeTruthy();
    expect(within(done[0]).getAllByText("none")).toHaveLength(2);
    expect(within(done[1]).getByText("succeeded")).toBeTruthy();
    expect(within(done[1]).getByText("merged #41")).toBeTruthy();
    expect(within(done[1]).getByText("1 h 5 min")).toBeTruthy();
    expect(within(done[1]).getByText(/\$1\.25 · 150k tokens/)).toBeTruthy();
    expect(within(done[1]).getByText("measured")).toBeTruthy();
    expect(within(done[1]).getByText("5 h ago")).toBeTruthy();

    // The runs asked for are this lane's.
    const asked = server.calls.find((c) => c.route === "GET /projects/{slug}/runs");
    expect(asked?.query.get("lane")).toBe("HDN-L2");
    expect(server.refusals).toEqual([]);
  });

  it("says so when the lane has no runs, and when the runs cannot be read", async () => {
    world.runs = [run(9, { ticket_id: undefined, ticket_display_id: undefined, wave_display_id: undefined, status: "running" })];
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=runs");
    const running = await screen.findByRole("region", { name: "Running (1 of 3)" });
    // A run with no ticket and no wave says none for each, and for its pull request.
    expect(within(running).getAllByText("none")).toHaveLength(3);
    expect(screen.getByText("No run has ended yet.")).toBeTruthy();

    cleanup();
    world.runs = [];
    renderAt("/projects/p/lanes/HDN-L2?tab=runs");
    expect(await screen.findByText("No agent is running in this lane.")).toBeTruthy();

    cleanup();
    vi.unstubAllGlobals();
    serverFor({ "GET /projects/{slug}/runs": () => refuse(500, "INTERNAL", "runs are away") });
    renderAt("/projects/p/lanes/HDN-L2?tab=runs");
    expect((await screen.findByRole("alert")).textContent).toContain("runs are away");
  });

  it("shows the log a page at a time under the pinned next, each entry with its kind in words", async () => {
    const server = serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=log");
    const pinned = await screen.findByRole("region", { name: "Next" });
    expect(within(pinned).getByText("Wait for wave 2 to merge")).toBeTruthy();

    const log = await screen.findByRole("list", { name: "Lane log, newest first" });
    const entries = within(log).getAllByRole("listitem");
    expect(entries).toHaveLength(6);
    expect(entries.map((e) => within(e).getByText(/^(note|plan change|next|status|decision|cap exceeded)$/).textContent)).toEqual([
      "next",
      "plan change",
      "cap exceeded",
      "status",
      "decision",
      "note",
    ]);
    expect(within(entries[0]).getByText("by claude-coordinator")).toBeTruthy();
    expect(within(entries[0]).getByText("1 min ago")).toBeTruthy();
    expect(within(entries[1]).getByText("Reason: It needs the telemetry endpoints")).toBeTruthy();
    expect(within(entries[1]).getByText("HDN-L2-W3")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Log (6)" })).toBeTruthy();
    // One page: no pager.
    expect(screen.queryByRole("navigation", { name: "Log pages" })).toBeNull();
    const asked = server.calls.find((c) => c.route === "GET /projects/{slug}/lanes/{laneID}/log");
    expect(asked?.query.get("per_page")).toBe(String(LOG_PAGE_SIZE));
    expect(server.refusals).toEqual([]);
  });

  it("pages through a long log", async () => {
    world.log = Array.from({ length: LOG_PAGE_SIZE * 2 + 10 }, (_, i) => logEntry(i + 1));
    const server = serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=log");
    const pager = await screen.findByRole("navigation", { name: "Log pages" });
    expect(within(pager).getByText("Page 1 of 3")).toBeTruthy();
    expect(screen.getByText("Entry 1")).toBeTruthy();
    expect(screen.queryByText(`Entry ${LOG_PAGE_SIZE + 1}`)).toBeNull();
    const newer = within(pager).getByRole("button", { name: "Newer" }) as HTMLButtonElement;
    expect(newer.disabled).toBe(true);

    fireEvent.click(within(pager).getByRole("button", { name: "Older" }));
    expect(await screen.findByText(`Entry ${LOG_PAGE_SIZE + 1}`)).toBeTruthy();
    expect(screen.getByText("Page 2 of 3")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Older" }));
    expect(await screen.findByText(`Entry ${LOG_PAGE_SIZE * 2 + 10}`)).toBeTruthy();
    expect((screen.getByRole("button", { name: "Older" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Newer" }));
    expect(await screen.findByText("Page 2 of 3")).toBeTruthy();
    expect(server.calls.filter((c) => c.route.endsWith("/log")).map((c) => c.query.get("page"))).toContain("3");
    expect(server.refusals).toEqual([]);
  });

  it("says so when the log is empty or cannot be read", async () => {
    world.log = [];
    world.details = [laneDetail({ next: "", next_updated_at: undefined })];
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=log");
    expect(await screen.findByText("Nothing has been logged in this lane yet.")).toBeTruthy();
    expect(screen.getAllByText("nothing recorded.").length).toBeGreaterThan(0);

    cleanup();
    vi.unstubAllGlobals();
    serverFor({ "GET /projects/{slug}/lanes/{laneID}/log": () => refuse(500, "INTERNAL", "the log is away") });
    renderAt("/projects/p/lanes/HDN-L2?tab=log");
    expect((await screen.findByRole("alert")).textContent).toContain("the log is away");
  });

  it("shows the gate read only: its items and their state, the round, who submitted and what the owner said", async () => {
    const server = serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=gate");
    const panel = await screen.findByRole("region", { name: /HDN-L2-G1 Lanes pages are ready/ });
    expect(within(panel).getAllByText("rejected").length).toBeGreaterThan(0);
    expect(within(panel).getByText("round 1")).toBeTruthy();
    expect(within(panel).getAllByText(/by claude-coordinator,/)[0].tagName).toBe("DD");
    expect(within(panel).getByText("Owner's decision")).toBeTruthy();
    expect(within(panel).getByText(/rejected by chris,/)).toBeTruthy();
    expect(within(panel).getByText("The log needs paging.")).toBeTruthy();
    expect(within(panel).getByRole("heading", { name: "Checklist (2 of 3 resolved)" })).toBeTruthy();

    const rows = within(within(panel).getByRole("table", { name: "Checklist of HDN-L2-G1" })).getAllByRole("row").slice(1);
    expect(rows.map((r) => within(r).getAllByRole("cell")[0].textContent)).toEqual(["done", "waived", "open"]);
    expect(within(rows[0]).getByText(/by claude-b,/)).toBeTruthy();
    expect(within(rows[1]).getByText("deploy step")).toBeTruthy();
    expect(within(rows[1]).getByText("Waived: No migration in this lane")).toBeTruthy();
    expect(within(rows[2]).getByRole("link", { name: "HDN-3" })).toBeTruthy();
    expect(within(rows[2]).getByText("not yet")).toBeTruthy();

    // The evidence is rendered as Markdown, and the lanes it unblocks are linked.
    expect(within(panel).getByRole("heading", { name: "Evidence", level: 2 })).toBeTruthy();
    expect(within(panel).getByText("pages").tagName).toBe("STRONG");
    expect(within(panel).getByRole("link", { name: /HDN-L3 Telemetry/ }).getAttribute("href")).toBe("/projects/p/lanes/HDN-L3");

    // Nothing on the page decides a gate or changes anything.
    expect(within(panel).queryByRole("button")).toBeNull();
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(server.calls.every((c) => c.method === "GET")).toBe(true);
    expect(server.refusals).toEqual([]);
  });

  it("tells a gate waiting for its first decision from one sent back before", async () => {
    world.details = [
      laneDetail({
        status: "at_gate",
        gates: [gate({ status: "submitted", round: 1, submitted_by: "", submitted_at: minutesAgo(10), items: [gateItem(1, { state: "done" })] })],
      }),
    ];
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=gate");
    const panel = await screen.findByRole("region", { name: /HDN-L2-G1/ });
    expect(within(panel).getByText("Waiting for the owner.")).toBeTruthy();
    expect(within(panel).getByText(/by an unnamed agent,/)).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Gate (awaiting owner)" })).toBeTruthy();

    cleanup();
    world.details = [
      laneDetail({
        status: "at_gate",
        gates: [
          gate({
            status: "submitted",
            round: 2,
            submitted_by: "claude-coordinator",
            submitted_at: minutesAgo(5),
            decided_by: "",
            decided_at: minutesAgo(40),
            decision_notes: "The log needs paging.",
          }),
        ],
      }),
    ];
    renderAt("/projects/p/lanes/HDN-L2?tab=gate");
    const again = await screen.findByRole("region", { name: /HDN-L2-G1/ });
    expect(within(again).getByText("Owner's decision in the round before")).toBeTruthy();
    expect(within(again).getByText(/rejected by the owner,/)).toBeTruthy();
    expect(within(again).getByText("round 2")).toBeTruthy();
    expect(within(again).getByText("This gate has no items yet.")).toBeTruthy();
  });

  it("says what a gate is when the lane has none, and names the gate a lane waits on", async () => {
    world.details = [
      laneDetail({
        status: "planned",
        gates: [],
        requires_gate: {
          id: "g9",
          display_id: "HDN-L1-G1",
          lane_id: "lane-1",
          lane_display_id: "HDN-L1",
          title: "Schema is ready",
          status: "approved",
        },
      }),
    ];
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=gate");
    expect(await screen.findByText(/This lane has no gate\./)).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Gate" })).toBeTruthy();
    expect(screen.getByText("Starts after the owner approves")).toBeTruthy();
    expect(screen.getByRole("link", { name: /HDN-L1-G1 Schema is ready/ }).getAttribute("href")).toBe(
      "/projects/p/lanes/HDN-L1?tab=gate",
    );
    expect(screen.getByText("approved")).toBeTruthy();
  });

  it("shows an open gate that has not been submitted", async () => {
    world.details = [laneDetail({ gates: [gate({ open_items: 1, items: [gateItem(1)] })] })];
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=gate");
    const panel = await screen.findByRole("region", { name: /HDN-L2-G1/ });
    expect(within(panel).getByText("Not submitted yet: 1 of 1 item open.")).toBeTruthy();
    expect(within(panel).getByText("None yet.")).toBeTruthy();
    expect(within(panel).queryByText(/round/)).toBeNull();
  });

  it("lists the decisions about the lane or its tickets and links to the Decisions page", async () => {
    const server = serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=decisions");
    const list = await screen.findByRole("list", { name: "Decisions about this lane" });
    const items = within(list).getAllByRole("listitem");
    // The open question first; another lane's is left out.
    expect(items).toHaveLength(2);
    expect(within(items[0]).getByText("CAP-1")).toBeTruthy();
    expect(within(items[0]).getByText("open question")).toBeTruthy();
    expect(within(items[0]).getByText("about the lane")).toBeTruthy();
    expect(within(items[0]).getByText("Raise the agent cap to 5?")).toBeTruthy();
    expect(within(items[0]).getByText("asked 20 min ago by claude-coordinator")).toBeTruthy();
    expect(within(items[1]).getByText("decided")).toBeTruthy();
    expect(within(items[1]).getByRole("link", { name: "HDN-3" })).toBeTruthy();
    expect(within(items[1]).getByText("keep")).toBeTruthy();
    expect(within(items[1]).getByText(/decided by chris/)).toBeTruthy();
    expect(within(items[1]).getByText(/Clients depend on it/)).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Decisions (1 open, 1 decided)" })).toBeTruthy();
    // Read here, answered there.
    expect(screen.queryByRole("textbox")).toBeNull();
    fireEvent.click(screen.getByRole("link", { name: "Answer on the Decisions page" }));
    expect(where()).toBe("/projects/p/decisions");
    expect(server.refusals).toEqual([]);
  });

  it("says so when nothing was asked about the lane, and when the decisions cannot be read", async () => {
    world.decisions = [];
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=decisions");
    expect(await screen.findByText("No question has been asked about this lane or its tickets.")).toBeTruthy();
    expect(screen.getByRole("link", { name: "All decisions of the project" })).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Decisions" })).toBeTruthy();

    cleanup();
    vi.unstubAllGlobals();
    serverFor({ "GET /projects/{slug}/decisions": () => refuse(500, "INTERNAL", "decisions are away") });
    renderAt("/projects/p/lanes/HDN-L2?tab=decisions");
    expect((await screen.findByRole("alert")).textContent).toContain("decisions are away");
  });

  it("moves between tabs with the mouse and the keyboard and keeps the tab in the address", async () => {
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2");
    await screen.findByRole("region", { name: /HDN-L2-W1/ });
    expect(screen.getByRole("tablist", { name: "Parts of the lane" })).toBeTruthy();

    openTab(/^Runs/);
    expect(await screen.findByRole("region", { name: /^Running/ })).toBeTruthy();
    expect(where()).toBe("/projects/p/lanes/HDN-L2?tab=runs");
    expect(screen.getByRole("tab", { name: /^Runs/ }).getAttribute("aria-selected")).toBe("true");
    expect(screen.queryByRole("region", { name: /HDN-L2-W1/ })).toBeNull();

    // Arrow keys move along the tabs; the tab moved to opens.
    const runsTab = screen.getByRole("tab", { name: /^Runs/ });
    runsTab.focus();
    fireEvent.keyDown(runsTab, { key: "ArrowRight" });
    await waitFor(() => expect(where()).toBe("/projects/p/lanes/HDN-L2?tab=log"));
    expect(document.activeElement).toBe(screen.getByRole("tab", { name: "Log" }));
    expect(await screen.findByRole("region", { name: "Next" })).toBeTruthy();
    fireEvent.keyDown(screen.getByRole("tab", { name: "Log" }), { key: "Home" });
    await waitFor(() => expect(where()).toBe("/projects/p/lanes/HDN-L2"));
    expect(await screen.findByRole("region", { name: /HDN-L2-W1/ })).toBeTruthy();

    // The header's links open the tab they name.
    fireEvent.click(screen.getByRole("link", { name: "HDN-L2-G1" }));
    expect(await screen.findByRole("region", { name: /HDN-L2-G1/ })).toBeTruthy();
    fireEvent.click(screen.getByRole("link", { name: "1 waiting" }));
    expect(await screen.findByRole("list", { name: "Decisions about this lane" })).toBeTruthy();
  });

  it("falls back to the plan for a tab it does not have", async () => {
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2?tab=nonsense");
    expect(await screen.findByRole("region", { name: /HDN-L2-W1/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Plan" }).getAttribute("aria-selected")).toBe("true");
  });

  it("says so when the lane has no waves or a wave has no tickets", async () => {
    world.details = [laneDetail({ waves: [wave(1, { name: "", tickets: null })], deploys: null })];
    serverFor();
    renderAt("/projects/p/lanes/HDN-L2");
    const one = await screen.findByRole("region", { name: /HDN-L2-W1 Wave 1/ });
    expect(within(one).getByText("No tickets in this wave yet.")).toBeTruthy();

    cleanup();
    world.details = [laneDetail({ waves: [], goal: "" })];
    renderAt("/projects/p/lanes/HDN-L2");
    expect(await screen.findByText(/This lane has no waves yet\./)).toBeTruthy();
  });

  it("says so for a lane the project does not have, and shows another error with a retry", async () => {
    const server = serverFor();
    renderAt("/projects/p/lanes/HDN-L99");
    expect(await screen.findByText("No lane HDN-L99 in this project")).toBeTruthy();
    expect(screen.getByRole("link", { name: "All lanes" })).toBeTruthy();
    expect(server.refusals).toEqual([]);

    cleanup();
    vi.unstubAllGlobals();
    let fail = true;
    serverFor({
      "GET /projects/{slug}/lanes/{laneID}": () => (fail ? refuse(500, "INTERNAL", "the database is away") : laneDetail()),
    });
    renderAt("/projects/p/lanes/HDN-L2");
    expect(await screen.findByText("the database is away")).toBeTruthy();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("heading", { level: 2, name: /Lanes in the web UI/ })).toBeTruthy();
  });

  it("shows a large lane whole: every wave and ticket, and the ended runs on request", async () => {
    const waves = Array.from({ length: 12 }, (_, w) =>
      wave(w + 1, {
        status: w < 6 ? "closed" : w === 6 ? "active" : "planned",
        tickets: Array.from({ length: 40 }, (_, t) =>
          waveTicket(w * 40 + t + 1, {
            position: t + 1,
            status: w < 6 ? "done" : "ready",
            title: `A ticket with a long title that says what it changes and why, number ${w * 40 + t + 1}`,
          }),
        ),
      }),
    );
    world.details = [laneDetail({ waves, deploys: waves.slice(0, 6).map((w, i) => deploy({ id: `dp-${i}`, wave_id: w.id })) })];
    world.runs = Array.from({ length: 250 }, (_, i) =>
      run(i + 1, {
        status: i < 3 ? "running" : "succeeded",
        ended_at: i < 3 ? undefined : minutesAgo(i),
        duration_seconds: 60 * i,
      }),
    );
    world.log = Array.from({ length: 400 }, (_, i) => logEntry(i + 1));
    const server = serverFor();
    renderAt("/projects/p/lanes/HDN-L2");
    await screen.findByRole("region", { name: /HDN-L2-W12/ });
    expect(screen.getAllByRole("region", { name: /HDN-L2-W\d+/ })).toHaveLength(12);
    expect(screen.getByText("240 of 480")).toBeTruthy();
    expect(screen.getByRole("link", { name: "HDN-480" })).toBeTruthy();
    expect(screen.getAllByRole("table", { name: /Deploy records/ })).toHaveLength(6);

    // The runs take more than one page of the list to read; all are counted.
    openTab(/^Runs/);
    const ended = await screen.findByRole("region", { name: "Ended (247)" });
    expect(screen.getByRole("region", { name: "Running (3 of 3)" })).toBeTruthy();
    expect(within(ended).getAllByRole("row")).toHaveLength(ENDED_RUNS_SHOWN + 1);
    const more = within(ended).getByRole("button", { name: "Show all 247 ended runs" });
    fireEvent.click(more);
    expect(within(ended).getAllByRole("row")).toHaveLength(248);
    fireEvent.click(within(ended).getByRole("button", { name: `Show the latest ${ENDED_RUNS_SHOWN} only` }));
    expect(within(ended).getAllByRole("row")).toHaveLength(ENDED_RUNS_SHOWN + 1);
    expect(server.calls.filter((c) => c.route === "GET /projects/{slug}/runs").map((c) => c.query.get("page"))).toContain("2");

    openTab("Log");
    expect(await screen.findByText("Page 1 of 8")).toBeTruthy();
    expect(within(screen.getByRole("list", { name: /Lane log/ })).getAllByRole("listitem")).toHaveLength(LOG_PAGE_SIZE);
    expect(server.refusals).toEqual([]);
  });
});
