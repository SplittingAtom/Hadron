// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { AgentActivityPage } from "./agent-activity";
import { formatSpan } from "@/lib/activity";
import { refuse, strictServer, type Answer } from "@/test/strict-server";
import type { ActivityFeed, ActivityItem } from "@/lib/types";

// The cross-project feed draws the server's timeline: log entries, milestone
// events, run starts and ends with role and model, and lane entries, each
// linking to its ticket or its lane, a burst folded into one row, and the
// stale lanes and overdue runs flagged above it.

const minutesAgo = (n: number) => new Date(Date.now() - n * 60_000).toISOString();

function item(over: Partial<ActivityItem>): ActivityItem {
  return {
    id: "log:1",
    kind: "log",
    at: minutesAgo(1),
    event: "progress",
    summary: "Working",
    attention: false,
    project_slug: "p",
    project_name: "Demo",
    ...over,
  };
}

const onTicket = {
  ticket_id: "t1",
  ticket_display_id: "HDN-5",
  ticket_title: "Add search",
  ticket_status: "in_progress" as const,
};
const run = {
  id: "r1",
  role: "implementer",
  model: "model-a",
  label: "impl-1",
  status: "running",
  started_at: minutesAgo(200),
  duration_seconds: 12000,
  overdue: false,
};

const timeline: ActivityItem[] = [
  item({
    id: "lane:1",
    kind: "lane",
    event: "gate_rejected",
    summary: "Gate HDN-L2-G1 rejected (round 1): lane HDN-L2 at_gate -> active",
    detail: "The limit has to be per account.",
    attention: true,
    lane_display_id: "HDN-L2",
    lane_name: "Rate limits",
    actor: "owner",
  }),
  item({
    id: "milestone:1",
    kind: "milestone",
    event: "ci",
    summary: "ci fail",
    attention: true,
    ...onTicket,
    lane_display_id: "HDN-L2",
    wave_display_id: "HDN-L2-W1",
    run,
    earlier: [
      item({ id: "milestone:0", kind: "milestone", event: "pr_opened", summary: "pr_opened #41", ...onTicket, run }),
      item({ id: "log:0", summary: "Pushed the branch", ...onTicket }),
      item({ id: "milestone:9", kind: "milestone", event: "ci", summary: "ci fail", attention: true, ...onTicket }),
    ],
  }),
  item({
    id: "run_started:r1",
    kind: "run_started",
    event: "running",
    summary: "Run started: implementer, model-a (impl-1)",
    attention: true,
    ...onTicket,
    run: { ...run, overdue: true },
  }),
  item({
    id: "run_ended:r2",
    kind: "run_ended",
    event: "succeeded",
    summary: "Run succeeded after 42 min: reviewer",
    detail: "Approved with two notes",
    lane_display_id: "HDN-L2",
    lane_name: "Rate limits",
    run: { ...run, id: "r2", role: "reviewer", model: "", status: "succeeded" },
  }),
  item({
    id: "run_ended:r3",
    kind: "run_ended",
    event: "abandoned",
    summary: "Run abandoned after 3h: chore",
    attention: true,
    run: { ...run, id: "r3", role: "chore", status: "abandoned" },
  }),
  item({ id: "log:2", event: "started", summary: "Claimed", ticket_id: "abcdef0123", ticket_title: "No number", actor: "agent-7" }),
  item({ id: "log:3", event: "completed", summary: "Done", ...onTicket }),
  item({ id: "log:4", event: "error", summary: "Tests failed", ...onTicket }),
  item({ id: "log:5", event: "merge_note", summary: "A note", ...onTicket }),
  item({ id: "run_started:r4", kind: "run_started", event: "running", summary: "Run started: other", run: { ...run, id: "r4" }, ...onTicket }),
  item({ id: "milestone:2", kind: "milestone", event: "merged", summary: "merged #41", ...onTicket }),
  item({ id: "lane:2", kind: "lane", event: "deploy_succeeded", summary: "Deploy of HDN-L2-W1 to production succeeded", lane_display_id: "HDN-L2", lane_name: "Rate limits" }),
];

const feed: ActivityFeed = {
  events: [],
  tickets: [],
  agents: [],
  timeline,
  attention: {
    stale_lanes: [
      {
        project_slug: "p",
        project_name: "Demo",
        display_id: "HDN-L2",
        name: "Rate limits",
        coordinator: "coord-1",
        last_heartbeat_at: minutesAgo(95),
        heartbeat_age_seconds: 95 * 60,
        stale_after_seconds: 1800,
      },
      { project_slug: "p", project_name: "Demo", display_id: "HDN-L3", name: "Never touched", stale_after_seconds: 1800 },
    ],
    overdue_runs: [
      {
        project_slug: "p",
        project_name: "Demo",
        id: "r1",
        role: "implementer",
        model: "model-a",
        lane_display_id: "HDN-L2",
        ticket_display_id: "HDN-5",
        ticket_title: "Add search",
        started_at: minutesAgo(200),
        running_seconds: 12000,
        overdue_after_seconds: 7200,
        overdue_by_seconds: 4800,
      },
      {
        project_slug: "p",
        project_name: "Demo",
        id: "r5aaaaaaaa",
        role: "chore",
        lane_display_id: "HDN-L2",
        started_at: minutesAgo(200),
        running_seconds: 12000,
        overdue_after_seconds: 3600,
        overdue_by_seconds: 8400,
      },
      {
        project_slug: "p",
        project_name: "Demo",
        id: "r6aaaaaaaa",
        role: "other",
        label: "cleanup",
        started_at: minutesAgo(200),
        running_seconds: 200000,
        overdue_after_seconds: 3600,
        overdue_by_seconds: 196400,
      },
    ],
  },
};

const projects = [
  { id: "1", slug: "p", name: "Demo" },
  { id: "2", slug: "q", name: "Other" },
];

function show(answers: Record<string, Answer>) {
  const server = strictServer({
    "GET /projects": { items: projects, pagination: { total: 2, page: 1, per_page: 200, pages: 1 } },
    ...answers,
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/activity"]}>
        <Routes>
          <Route path="/activity" element={<AgentActivityPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

function rowOf(text: string) {
  return screen.getByText(text).closest("[data-kind]") as HTMLElement;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the cross-project activity feed", () => {
  it("shows runs with role and model, milestones and lane entries, each linking to its ticket or lane", async () => {
    const server = show({ "GET /activity": feed });

    const started = await screen.findByText("Run started: implementer, model-a (impl-1)");
    const startRow = started.closest("[data-kind]") as HTMLElement;
    expect(startRow.dataset.kind).toBe("run_started");
    expect(startRow.textContent).toContain("implementer · model-a");
    expect(within(startRow).getByRole("link", { name: "HDN-5" }).getAttribute("href")).toBe("/projects/p/tickets/HDN-5");
    // The run is overdue now, and its start says so.
    expect(within(startRow).getByText("Overdue")).toBeTruthy();

    // A run with no ticket links to its lane; one with neither says so.
    const ended = rowOf("Run succeeded after 42 min: reviewer");
    expect(ended.dataset.kind).toBe("run_ended");
    expect(within(ended).getByRole("link", { name: "HDN-L2" }).getAttribute("href")).toBe("/projects/p/lanes/HDN-L2");
    expect(ended.textContent).toContain("Approved with two notes");
    expect(ended.textContent).toContain("reviewer");
    expect(rowOf("Run abandoned after 3h: chore").textContent).toContain("No ticket or lane");
    expect(within(rowOf("Run abandoned after 3h: chore")).getByText("Needs a look")).toBeTruthy();

    // A lane entry links to the lane and shows the owner's notes.
    const rejected = rowOf("Gate HDN-L2-G1 rejected (round 1): lane HDN-L2 at_gate -> active");
    expect(rejected.dataset.kind).toBe("lane");
    expect(within(rejected).getByRole("link", { name: "HDN-L2" }).getAttribute("href")).toBe("/projects/p/lanes/HDN-L2");
    expect(rejected.textContent).toContain("The limit has to be per account.");
    expect(rejected.textContent).toContain("owner");
    expect(rejected.className).toContain("border-status-warning");
    expect(rowOf("Deploy of HDN-L2-W1 to production succeeded").className).not.toContain("border-status-warning");

    // A milestone links to its ticket and, beside it, to its lane by its wave.
    const merged = rowOf("merged #41");
    expect(merged.dataset.kind).toBe("milestone");
    expect(merged.textContent).toContain("Milestone");
    const ci = rowOf("ci fail");
    expect(within(ci).getByRole("link", { name: "HDN-L2-W1" }).getAttribute("href")).toBe("/projects/p/lanes/HDN-L2");

    // Log entries keep their type, and a ticket without a display id its id.
    expect(rowOf("Claimed").textContent).toContain("Log: started");
    expect(within(rowOf("Claimed")).getByRole("link", { name: "abcdef01" }).getAttribute("href")).toBe("/projects/p/tickets/abcdef0123");
    expect(rowOf("A note").textContent).toContain("Log: merge note");
    expect(rowOf("Claimed").textContent).toContain("agent-7");

    expect(screen.getByText("Feed Rows").previousElementSibling?.textContent).toBe(String(timeline.length));
    expect(server.calls.map((c) => `${c.method} ${c.path}?${c.query}`)).toContain("GET /activity?limit=50");
    expect(server.refusals).toEqual([]);
  });

  it("folds a burst into one row that opens", async () => {
    show({ "GET /activity": feed });
    const ci = (await screen.findByText("ci fail")).closest("[data-kind]") as HTMLElement;
    expect(screen.queryByText("pr_opened #41")).toBeNull();

    const toggle = within(ci).getByRole("button", { name: "3 earlier in this burst" });
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(toggle);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    const opened = within(ci).getByText("pr_opened #41").closest("li")!;
    expect(opened.textContent).toContain("(implementer, model-a)");
    expect(within(ci).getByText("Pushed the branch")).toBeTruthy();

    fireEvent.click(toggle);
    expect(screen.queryByText("pr_opened #41")).toBeNull();
  });

  it("flags stale lanes and overdue runs, each linking to where it is", async () => {
    show({ "GET /activity": feed });
    const card = (await screen.findByText("Needs attention")).closest("[class*=border-status-warning]") as HTMLElement;
    expect(card.textContent).toContain("2 stale lanes, 3 overdue runs");

    const links = within(card).getAllByRole("link");
    expect(links.map((l) => l.getAttribute("href"))).toEqual([
      "/projects/p/lanes/HDN-L2",
      "/projects/p/lanes/HDN-L3",
      "/projects/p/tickets/HDN-5",
      "/projects/p/lanes/HDN-L2",
      "/projects/p",
    ]);
    expect(links[0].textContent).toContain("no write for 1 h (stale after 30 min)");
    expect(links[0].textContent).toContain("coordinator coord-1");
    expect(links[1].textContent).toContain("never written to");
    expect(links[1].textContent).toContain("no coordinator named");
    expect(links[2].textContent).toContain("implementer · model-a · running 3 h, overdue by 1 h · HDN-L2");
    expect(links[3].textContent).toContain("chore");
    expect(links[4].textContent).toContain("cleanup");
    expect(links[4].textContent).toContain("running 2 d");
  });

  it("counts one of each in the singular", async () => {
    show({
      "GET /activity": {
        ...feed,
        attention: { stale_lanes: feed.attention.stale_lanes.slice(0, 1), overdue_runs: feed.attention.overdue_runs.slice(0, 1) },
      },
    });
    expect((await screen.findByText("Needs attention")).parentElement!.textContent).toContain("1 stale lane, 1 overdue run");
  });

  it("shows no attention card and says the feed is empty when nothing happened", async () => {
    show({ "GET /activity": { events: [], tickets: [], agents: [], timeline: [], attention: { stale_lanes: [], overdue_runs: [] } } });
    expect(await screen.findByText(/No activity yet\./)).toBeTruthy();
    expect(screen.queryByText("Needs attention")).toBeNull();
  });

  it("asks the server for the chosen projects only, and says so when they have no activity", async () => {
    const server = show({
      "GET /activity": ({ query }) =>
        query.has("projects") ? { events: [], tickets: [], agents: [], timeline: [], attention: { stale_lanes: [], overdue_runs: [] } } : feed,
    });
    await screen.findByText("ci fail");
    fireEvent.click(screen.getByRole("button", { name: "Demo" }));
    expect(await screen.findByText("No activity for the selected projects.")).toBeTruthy();
    expect(server.calls.some((c) => c.path === "/activity" && c.query.get("projects") === "q")).toBe(true);
    expect(screen.queryByText("Needs attention")).toBeNull();
    expect(server.refusals).toEqual([]);
  });
});

describe("a refresh that fails", () => {
  const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());

  it("keeps the feed, says so, and is not called live until the next one works", async () => {
    let down = false;
    const server = show({ "GET /activity": () => (down ? refuse(503, "UNAVAILABLE", "the database cannot be reached") : feed) });
    await pass(100);
    expect(screen.getByText("ci fail")).toBeTruthy();
    expect(screen.getByText("Live")).toBeTruthy();
    const read = screen.getByText(/^Updated /).textContent!.replace("Updated ", "");

    down = true;
    await pass(15_100);
    expect(screen.getByText("ci fail")).toBeTruthy();
    const note = () => screen.getByText(/could not be refreshed/).textContent;
    expect(note()).toBe(`The feed could not be refreshed: the database cannot be reached. Below is what was read at ${read}.`);
    expect(screen.queryByText("Live")).toBeNull();
    expect(screen.getByText("Not up to date")).toBeTruthy();
    // It goes on trying, and the message does not come and go.
    const before = server.calls.length;
    await pass(15_000);
    expect(server.calls.length).toBeGreaterThan(before);
    expect(note()).toContain(read);

    down = false;
    await pass(15_100);
    expect(screen.queryByText(/could not be refreshed/)).toBeNull();
    expect(screen.getByText("Live")).toBeTruthy();
  });

  it("reads every 15 seconds until another interval is chosen", async () => {
    const server = show({});
    const reads = () => server.calls.filter((c) => c.path === "/activity").length;
    await pass(100);
    expect(screen.getByRole("combobox", { name: "Refresh" }).textContent).toBe("Every 15s");
    await pass(14_000);
    expect(reads()).toBe(1);
    await pass(1_000);
    expect(reads()).toBe(2);
  });

  it("says so without a network", async () => {
    show({});
    await pass(100);
    act(() => onlineManager.setOnline(false));
    await pass(15_100);
    expect(screen.getByText(/could not be refreshed: there is no network connection/)).toBeTruthy();
    expect(screen.queryByText("Live")).toBeNull();
    act(() => onlineManager.setOnline(true));
    await pass(15_100);
    expect(screen.getByText("Live")).toBeTruthy();
  });

  it("says that there is nothing to show when no answer ever came", async () => {
    let down = true;
    show({ "GET /activity": () => (down ? refuse(503, "UNAVAILABLE", "x") : feed) });
    await pass(100);
    expect(screen.getByText("The agent activity could not be read.")).toBeTruthy();
    expect(screen.queryByText("Live")).toBeNull();
    expect(screen.queryByText(/Below is what was read/)).toBeNull();
    down = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await pass(100);
    expect(screen.getByText("ci fail")).toBeTruthy();
  });

  it("is asked for by hand, and the focus stays on the button and in the project filter", async () => {
    const server = show({});
    await pass(100);
    const button = screen.getByRole("button", { name: "Refresh now" });
    button.focus();
    const before = server.calls.length;
    fireEvent.click(button);
    fireEvent.click(button);
    await pass(100);
    expect(server.calls.length).toBe(before + 1);
    expect(document.activeElement).toBe(button);
    const project = screen.getByRole("button", { name: "Demo" });
    project.focus();
    fireEvent.click(project);
    expect(screen.getByText("Loading agent activity...")).toBeTruthy();
    await pass(100);
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Demo" }));
  });
});

describe("formatSpan", () => {
  it("uses the largest unit that fits", () => {
    expect([-5, 45, 60, 3599, 3600, 47 * 3600, 48 * 3600].map(formatSpan)).toEqual([
      "0 s", "45 s", "1 min", "59 min", "1 h", "47 h", "2 d",
    ]);
  });
});
