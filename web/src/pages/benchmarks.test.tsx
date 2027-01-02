// @vitest-environment jsdom
import type { ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { paginate, refuse, strictServer, type Answer, type Call } from "@/test/strict-server";
import { approvalText,
  changeText,
  chartOf,
  dueText,
  formatNumber,
  newestRuns,
  resultState,
  shortVersion,
  standings,
  withUnit,
} from "@/lib/benchmarks";
import type { Benchmark, BenchmarkChange, BenchmarkFlag, BenchmarkHistory, BenchmarkResult, BenchmarkRun, BenchmarkSummary, BenchmarkWaiting, Decision } from "@/lib/types";
import { BenchmarkDetailPage } from "./benchmark-detail";
import { BenchmarksPage } from "./benchmarks";
import { DashboardPage } from "./dashboard";
import { ProjectLayout } from "./project-layout";

const run = (n: number, over: Partial<BenchmarkRun> = {}): BenchmarkRun => ({
  id: `run${n}`,
  run_key: `k${n}`,
  environment: "production",
  version: `v${n}`,
  measured_at: `2026-12-${String(n).padStart(2, "0")}T12:00:00Z`,
  history: false,
  created_at: `2026-12-${String(n).padStart(2, "0")}T12:05:00Z`,
  result_count: 1,
  failed_count: 0,
  ...over,
});
const result = (n: number, value: number | null, over: Partial<BenchmarkResult> = {}, of: Partial<BenchmarkRun> = {}): BenchmarkResult => ({
  unit: "ms",
  method: 1,
  value,
  compared: value !== null,
  run: run(n, of),
  ...over,
});
const benchmark = (n: number, over: Partial<Benchmark> = {}): Benchmark => ({
  id: `b${n}`,
  display_id: `HDN-B${n}`,
  key: `key-${n}`,
  name: `Number ${n}`,
  area: "API",
  unit: "ms",
  better: "lower",
  kind: "timed",
  limit_percent: 15,
  target: null,
  target_approved: false,
  how: "bench.sh",
  method: 1,
  active: true,
  environment: "production",
  environments: ["production"],
  state: "steady",
  over_target: false,
  change_percent: 1,
  worse_in: [],
  over_target_in: [],
  compared_runs: 9,
  latest: result(9, 101),
  flags: [],
  ...over,
});
const flag = (over: Partial<BenchmarkFlag> = {}): BenchmarkFlag => ({
  id: "f1",
  environment: "production",
  opened_at: "2026-12-01T00:00:00Z",
  decision_key: "HDN-B1-F1",
  accepted: false,
  ...over,
});
const question = (over: Partial<Decision> = {}): Decision => ({
  id: "d1",
  project_id: "p",
  key: "HDN-B1-F1",
  question: "Number 1 is worse",
  options: ["File a ticket", "Accept 31 ms for 90 days"],
  status: "open",
  asked_by: "Hadron",
  benchmark_id: "b1",
  benchmark_display_id: "HDN-B1",
  benchmark_environment: "production",
  benchmark_flag_id: "f1",
  created_at: "2026-12-02T10:00:00Z",
  updated_at: "2026-12-02T10:00:00Z",
  ...over,
});
const summary = (over: Partial<BenchmarkSummary> = {}): BenchmarkSummary => ({
  total: 1,
  active: 1,
  not_needed: false,
  environment: "production",
  results_due: false,
  flagged: 0,
  proposed: 0,
  waiting: [],
  ...over,
});
// What the server lists for a question.
const waits = (d: Decision): BenchmarkWaiting => ({
  kind: d.benchmark_flag_id ? "flagged" : d.benchmark_proposal ? "proposed" : "asked",
  decision_key: d.key,
  benchmark_display_id: d.benchmark_display_id!,
  environment: d.benchmark_environment,
  proposal: d.benchmark_proposal,
  since: d.created_at,
});

const words = (b: Benchmark, newest = run(9)) => standings(b, newest).map((s) => s.words).join(" | ");
const details = (b: Benchmark) => standings(b, run(9)).map((s) => s.detail).join(" | ");

describe("who approved a change, in words", () => {
  const change = { field: "baseline", old_value: null, new_value: 100, reason: "r", entered_by: "default", created_at: "2026-12-01T00:00:00Z" };
  it("says what Hadron did itself, and who entered the rest", () => {
    expect(approvalText(change)).toBe("No approval needed: Hadron set it from the first 3 runs");
    expect(approvalText({ ...change, old_value: 110 })).toBe("No approval needed. Entered by default");
    expect(approvalText({ ...change, approved_by: "Ada" })).toBe("Ada");
  });
});

describe("how a benchmark stands, in words", () => {
  it("tells every state apart", () => {
    expect(words(benchmark(1))).toBe("steady");
    expect(words(benchmark(1, { state: "better" }))).toBe("better");
    expect(words(benchmark(1, { state: "worse", over_target: true }))).toBe("worse | over target");
    expect(words(benchmark(1, { better: "higher", over_target: true, over_target_in: ["production", "ci"] }))).toBe("steady | under target | under target in ci");
    expect(words(benchmark(1, { state: "new", compared_runs: 1 }))).toBe("new, 1 of 3 runs");
    expect(words(benchmark(1, { state: "new", method: 2, compared_runs: 0 }))).toBe("new method 2, 0 of 3 runs");
    expect(words(benchmark(1, { worse_in: ["production", "ci"] }))).toBe("steady | worse in ci");

    const failed = benchmark(1, { state: "failed", latest: result(9, null, { error: "no login" }) });
    expect(words(failed)).toBe("failed");
    expect(details(failed)).toContain("no login");

    const few = benchmark(1, { latest: result(9, 90, { compared: false, first: { value: 90, samples: 3 } }), judged: result(8, 100) });
    expect(words(few)).toBe("steady | few samples");
    expect(details(few)).toContain("only 3 samples, so it is not compared. It is judged by the result of Dec 8, 2026.");

    expect(words(benchmark(1), run(10))).toBe("steady | last measured Dec 9, 2026");
    // The list of another environment, while this one is read.
    expect(words(benchmark(1), run(10, { environment: "ci" }))).toBe("steady");
    // Measured in that run, with the method before.
    expect(words(benchmark(1, { state: "new", method: 2, compared_runs: 0, latest: undefined }), run(10))).toBe("new method 2, 0 of 3 runs");
    const elsewhere = benchmark(1, { environments: ["ci"], latest: undefined });
    expect(words(elsewhere)).toBe("not measured here");
    expect(details(elsewhere)).toBe("No result in production yet. It has results in ci.");
  });

  it("says until when something is accepted, and the ticket", () => {
    const accepted = flag({ accepted: true, accepted_until: "2031-01-31", accepted_by: "Ada", ticket_display_id: "HDN-7" });
    const b = benchmark(1, { state: "worse", flags: [accepted, flag({ environment: "ci", ticket_display_id: "HDN-8" })] });
    expect(words(b)).toBe("worse | accepted until Jan 31, 2031 | ticket HDN-7");
  });

  it("does not count one that is switched off as needing anybody", () => {
    const off = benchmark(1, { active: false, state: "worse", worse_in: ["production", "ci"], flags: [flag()] });
    expect(words(off, run(10))).toBe("switched off | worse");
    expect(standings(off).every((s) => s.tone === "neutral")).toBe(true);
  });

  it("tells results apart", () => {
    expect(resultState(result(1, 5), 1)).toBe("Compared");
    expect(resultState(result(1, 5), 2)).toBe("Compared, with method 1");
    expect(resultState(result(1, 5, { compared: false }), 1)).toBe("Too few samples, not compared");
    expect(resultState(result(1, null, { error: "down" }), 1)).toBe("Failed: down");
    expect(resultState(result(1, 5, { compared: false }, { history: true }), 1)).toContain("measured differently");
    expect(resultState(result(1, 5, {}, { voided_at: "x", void_reason: "busy" }), 1)).toBe("Voided: busy");
  });

  it("writes numbers, versions, changes and why results are due", () => {
    expect([formatNumber(1234.56), formatNumber(0.012345), formatNumber(1234567, true), withUnit(5, "%")]).toEqual(["1,235", "0.01235", "1.23M", "5 %"]);
    expect([shortVersion("a".repeat(40)), shortVersion("release-2026")]).toEqual(["aaaaaaa", "release-2026"]);
    const change = (field: string, from: BenchmarkChange["old_value"], to: BenchmarkChange["new_value"]) =>
      changeText({ field, old_value: from, new_value: to, reason: "r", entered_by: "e", created_at: "" }, "ms");
    expect([
      change("target", null, 50),
      change("limit", 15, 20),
      change("method", 1, 2),
      change("active", true, false),
      change("active", false, true),
      change("acceptance", null, "2031-01-31"),
      change("acceptance", "2031-01-31", null),
      change("target", 50, null),
    ]).toEqual([
      "Target: 50 ms",
      "Limit: 15 % to 20 %",
      "Method: 1 to 2",
      "Switched off",
      "Switched on",
      "Accepted until Jan 31, 2031",
      "Acceptance ended",
      "Target: 50 ms to none",
    ]);
    expect(dueText(summary({ due_reason: "none" }))).toBe("no results from production yet");
    expect(dueText(summary({ due_reason: "week" }))).toContain("7 days");
    expect(dueText(summary({ due_reason: "deployment" }))).toContain("was deployed after");
  });

  it("finds the newest run that counts", () => {
    const runs = [run(9, { voided_at: "x" }), run(8, { history: true }), run(7), run(6, { voided_at: "x" })];
    expect(newestRuns(runs)).toEqual({ counts: runs[2], voided: runs[0] });
    expect(newestRuns([runs[0]])).toEqual({ counts: undefined, voided: runs[0] });
    expect(newestRuns([])).toEqual({ counts: undefined, voided: undefined });
  });
});

const history: BenchmarkHistory = {
  results: [
    result(9, 60, { method: 2, data_size: { count: 1151, of: "tickets" } }),
    result(8, null, { method: 2, error: "no login" }),
    result(7, 90, { compared: false }, { voided_at: "x", void_reason: "busy" }),
    result(6, 104, { compared: false }),
    result(5, 101),
    result(4, 100),
    result(3, 300, { compared: false }, { history: true }),
  ],
  baselines: [
    { environment: "production", method: 2, value: 60, created_at: "2026-12-09T13:00:00Z" },
    { environment: "production", method: 1, value: 100, created_at: "2026-12-04T13:00:00Z" },
  ],
  changes: [
    { field: "method", old_value: 1, new_value: 2, reason: "Another query", approved_by: "Ada", entered_by: "bot", created_at: "2026-12-08T00:00:00Z" },
    { field: "target", old_value: null, new_value: 50, reason: "Quick", entered_by: "bot", created_at: "2026-12-01T00:00:00Z" },
  ],
};

it("gives the chart each kind of result by itself", () => {
  const c = chartOf(history, 2);
  const none = null;
  expect(c.history).toEqual([300, none, none, none, none, none, none]);
  expect(c.compared).toEqual([none, 100, 101, none, none, none, 60]);
  expect(c.few).toEqual([none, none, none, 104, none, none, none]);
  expect(c.voided).toEqual([none, none, none, none, 90, none, none]);
  expect(c.baseline).toEqual([none, 100, 100, 100, 100, 60, 60]);
  expect(c.breaks).toEqual([5]);
  expect(c.failed).toEqual([Date.parse("2026-12-08T12:00:00Z")]);
  expect(c.notes[6]).toEqual(["Compared", "Version v9", "Measured with 1,151 tickets"]);
});

let list: Benchmark[];
let decisions: Decision[];
let said: BenchmarkSummary;
let client: QueryClient;

/** The questions that the server has, and lists as what needs the owner. */
function ask(...of: Decision[]) {
  decisions = of;
  said = { ...said, waiting: of.map(waits) };
}

function open(path: string, pattern: string, page: ReactElement, extra: Record<string, Answer> = {}) {
  const server = strictServer({
    "GET /projects/{slug}": { id: "p", name: "Demo", slug: "p", code: "HDN", default_branch: "main" },
    "GET /projects/{slug}/benchmark-summary": () => said,
    "GET /projects/{slug}/benchmarks": ({ query }: Call) => paginate(list, query),
    "GET /projects/{slug}/benchmarks/{benchmarkRef}": ({ params }: Call) =>
      list.find((b) => b.display_id === params.benchmarkRef) ?? refuse(404, "NOT_FOUND", "benchmark not found"),
    "GET /projects/{slug}/benchmarks/{benchmarkRef}/history": history,
    "GET /projects/{slug}/benchmark-runs": ({ query }: Call) => paginate([run(9, { result_count: 1, failed_count: 1 })], query),
    "GET /projects/{slug}/decisions": ({ query }: Call) => paginate(decisions.filter((d) => d.status === query.get("status")), query),
    "GET /projects/{slug}/decisions/{decisionID}": ({ params }: Call) => ({ ...decisions.find((d) => d.key === params.decisionID), history: [] }),
    ...extra,
  });
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path={pattern} element={page} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}
const openList = (extra?: Record<string, Answer>, query = "") =>
  open(`/projects/p/benchmarks${query}`, "/projects/:slug/benchmarks", <BenchmarksPage />, extra);
const openOne = (ref = "HDN-B1", extra?: Record<string, Answer>) =>
  open(`/projects/p/benchmarks/${ref}`, "/projects/:slug/benchmarks/:benchmarkRef", <BenchmarkDetailPage />, extra);
const text = (el: Element) => el.textContent!.replace(/\s+/g, " ");

beforeEach(() => {
  list = [benchmark(1)];
  decisions = [];
  said = summary();
  window.localStorage.clear();
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the Benchmarks page", () => {
  it("shows what needs the owner first, then the benchmarks by area", async () => {
    list = [
      benchmark(1, { state: "worse", flags: [flag()], trend: [1, 2].map((value) => ({ measured_at: "2026-12-01T00:00:00Z", value, compared: true })) }),
      benchmark(2, { area: "Pages", target: 90, latest: result(8, 95) }),
      benchmark(3, { area: "Pages", latest: result(9, null, { error: "down" }), state: "failed", change_percent: null }),
      benchmark(4, { area: "Pages", latest: undefined, environments: [], change_percent: null }),
    ];
    said = summary({ results_due: true, due_reason: "week" });
    ask(question());
    decisions.push(question({ id: "d9", key: "CR-1", benchmark_id: undefined, question: "Another matter" }));
    const server = openList();

    const needs = await screen.findByRole("region", { name: "Needs the owner" });
    await within(needs).findByRole("article", { name: "Decision HDN-B1-F1" });
    expect(text(needs)).toContain("Needs the owner (1)");
    expect(screen.queryByText("Another matter")).toBeNull();
    expect(needs.compareDocumentPosition(screen.getByRole("region", { name: "API" }))).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    const pages = screen.getByRole("region", { name: "Pages" });
    expect(text(pages)).toContain("Proposed target90 ms");
    expect(text(pages)).toContain("last measured Dec 8, 2026");
    expect(text(pages)).toContain("Not measured");
    expect(screen.getByRole("link", { name: "Number 2" }).getAttribute("href")).toBe("/projects/p/benchmarks/HDN-B2?env=production");
    expect(screen.getByRole("img", { name: "The last 2 results, from 1 to 2 ms" })).toBeTruthy();
    await waitFor(() => expect(text(document.body)).toContain("That run was partial: 1 benchmark could not be measured."));
    expect(text(document.body)).toContain("Newest run in production: Dec 9, 2026, version v9, 1 result.");
    expect(text(document.body)).toContain("Results are due: the newest are more than 7 days old.");
    expect(server.calls.find((c) => c.path === "/projects/p/benchmarks")!.query.get("environment")).toBe("production");
    expect(server.refusals).toEqual([]);
  });

  it("shows forty, and the questions after the fifth when asked", async () => {
    list = Array.from({ length: 40 }, (_, i) => benchmark(i + 1));
    ask(...Array.from({ length: 7 }, (_, i) => question({ id: `d${i}`, key: `HDN-B${i + 1}-F1`, benchmark_display_id: `HDN-B${i + 1}` })));
    openList();
    const rows = () => within(screen.getByRole("region", { name: "Needs the owner" })).getAllByRole("button", { expanded: false });
    await waitFor(() => expect(rows()).toHaveLength(5));
    expect(screen.queryByRole("article")).toBeNull();
    expect(within(screen.getByRole("region", { name: "API" })).getAllByRole("link")).toHaveLength(40);
    fireEvent.click(screen.getByRole("button", { name: "Show all 7" }));
    expect(rows()).toHaveLength(7);
  });

  it("shows several questions as rows, which open to the whole of each and keep an answer that was begun", async () => {
    list = [
      benchmark(1, { state: "worse", change_percent: 35.6, worse_in: ["production"], over_target_in: ["production"], target: 90, latest: result(9, 130), flags: [flag()] }),
      benchmark(2, { flags: [flag({ id: "f2", environment: "ci", decision_key: "HDN-B2-F1" })] }),
      benchmark(3),
    ];
    ask(
      question({ created_at: new Date(Date.now() - 2 * 24 * 3600_000).toISOString() }),
      question({ id: "d2", key: "HDN-B2-F1", benchmark_id: "b2", benchmark_display_id: "HDN-B2", benchmark_environment: "ci" }),
      question({ id: "d3", key: "HDN-B3-T1", benchmark_id: "b3", benchmark_display_id: "HDN-B3", benchmark_environment: undefined, benchmark_flag_id: undefined, benchmark_proposal: { field: "target", value: 80 } }),
    );
    const server = openList({
      "GET /projects/{slug}/benchmarks/{benchmarkRef}": () =>
        benchmark(2, { environment: "ci", state: "worse", change_percent: 20, worse_in: ["ci"], latest: result(9, 120) }),
    });
    const row = await screen.findByRole("button", { name: /HDN-B1-F1/ });
    expect(text(row)).toBe("HDN-B1-F1 Number 1 130 ms: worse, +35.6 % against the baseline and over the target of 90 ms production, 2 d ago");
    await waitFor(() => expect(text(screen.getByRole("button", { name: /HDN-B2-F1/ }))).toContain("120 ms: worse, +20 % against the baseline ci, "));
    expect(text(screen.getByRole("button", { name: /HDN-B3-T1/ }))).toContain("Number 3 Proposed target: 80 ms");
    expect(row.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(row);
    expect(row.getAttribute("aria-expanded")).toBe("true");
    const note = within(await screen.findByRole("article")).getByPlaceholderText(/Why, or anything/) as HTMLTextAreaElement;
    fireEvent.change(note, { target: { value: "begun" } });
    fireEvent.click(row);
    expect(screen.queryByRole("article")).toBeNull();
    fireEvent.click(row);
    expect((screen.getByPlaceholderText(/Why, or anything/) as HTMLTextAreaElement).value).toBe("begun");
    expect(server.refusals).toEqual([]);
  });

  it("takes the owner key for an answer as the Decisions tab does", async () => {
    ask(question());
    const server = openList();
    fireEvent.click(await screen.findByLabelText("Accept 31 ms for 90 days"));
    fireEvent.change(screen.getByPlaceholderText(/Who decided/), { target: { value: "Ada" } });
    fireEvent.click(screen.getByRole("button", { name: "Record answer" }));
    expect(await screen.findByLabelText("Owner key")).toBeTruthy();
    expect(server.calls.filter((c) => c.method === "POST")).toEqual([]);
  });

  it("asks again about an acceptance that has ended", async () => {
    list = [benchmark(1, { state: "worse", flags: [flag({ accepted_until: "2026-01-01" })] })];
    ask(question({ status: "decided", chosen: "Accept 31 ms until 2026-01-01", decided_by: "Ada" }));
    openList();
    expect(await screen.findByText(/Its acceptance has ended/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Change the answer" })).toBeTruthy();
  });

  it("says when that question cannot be read", async () => {
    ask(question());
    openList({ "GET /projects/{slug}/decisions/{decisionID}": () => refuse(500, "INTERNAL_ERROR", "broken") });
    expect(text(await screen.findByRole("alert"))).toBe("HDN-B1-F1: broken");
  });

  it("says that nothing needs the owner, and that a later run was voided", async () => {
    openList({ "GET /projects/{slug}/benchmark-runs": ({ query }: Call) => paginate([run(10, { voided_at: "x", void_reason: "busy" })], query) });
    expect(await screen.findByText(/No benchmark is flagged/)).toBeTruthy();
    await waitFor(() => expect(text(document.body)).toContain("A later run, of Dec 10, 2026, was voided and does not count: busy"));
    expect(text(document.body)).toContain("No run in production counts yet.");
  });

  it("shows another environment", async () => {
    list = [benchmark(1, { environments: ["ci", "production"] })];
    const server = openList({}, "?env=ci");
    const choice = await screen.findByRole("combobox", { name: "Environment" });
    expect(text(choice)).toBe("ci");
    fireEvent.keyDown(choice, { key: "Enter" });
    fireEvent.click(await screen.findByRole("option", { name: "production" }));
    await waitFor(() =>
      expect(server.calls.filter((c) => c.path === "/projects/p/benchmarks").map((c) => c.query.get("environment"))).toEqual(["ci", "production"]),
    );
  });

  const choose = async (label: string) => {
    fireEvent.click(await screen.findByLabelText(label));
    fireEvent.change(screen.getByPlaceholderText(/Who decided/), { target: { value: "Ada" } });
    fireEvent.click(screen.getByRole("button", { name: "Record answer" }));
  };
  const answered = (chosen: string, by: string): Decision => question({ status: "decided", chosen, decided_by: by });

  it("says what was recorded, where the question was, and takes the focus there", async () => {
    ask(question());
    openList({
      "POST /projects/{slug}/decisions/{decisionID}/answer": () => {
        ask();
        return { ...answered("File a ticket", "Ada"), benchmark_ticket: "HDN-7" };
      },
    });
    await choose("File a ticket");
    const line = await screen.findByText("HDN-B1-F1 is answered: File a ticket. Its ticket is HDN-7.");
    await waitFor(() => expect(screen.queryByRole("article")).toBeNull());
    expect(line.isConnected && line.getAttribute("role")).toBe("status");
    expect(document.activeElement).toBe(line);
  });

  it("says that an answer was not recorded, and who was first", async () => {
    ask(question());
    openList({
      "POST /projects/{slug}/decisions/{decisionID}/answer": () => {
        ask();
        decisions = [answered("Accept 31 ms until 2031-01-01", "Grace")];
        return refuse(409, "DECISION_DECIDED", "decided already");
      },
    });
    await choose("File a ticket");
    const line = await screen.findByText('Your answer to HDN-B1-F1, "File a ticket", was not recorded: Grace had answered "Accept 31 ms until 2031-01-01".');
    await waitFor(() => expect(screen.queryByRole("article")).toBeNull());
    expect(document.activeElement).toBe(line);
  });

  it("keeps the question, without the old choice, when it has changed meanwhile", async () => {
    ask(question());
    openList({
      "POST /projects/{slug}/decisions/{decisionID}/answer": () => {
        ask(question({ id: "d2", options: ["File a ticket", "Accept 45 ms for 90 days"] }));
        return refuse(409, "ANSWER_OUT_OF_DATE", "it is 45 ms now");
      },
    });
    await choose("File a ticket");
    expect(text(await screen.findByRole("alert"))).toBe("it is 45 ms now");
    await screen.findByLabelText("Accept 45 ms for 90 days");
    expect((screen.getByLabelText("File a ticket") as HTMLInputElement).checked).toBe(false);
    expect((screen.getByRole("button", { name: "Record answer" }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByText(/was not recorded/)).toBeNull();
  });

  it("keeps what was typed when a refresh fails, and while another environment is read", async () => {
    list = [benchmark(1, { environments: ["ci", "heavy", "production"] })];
    ask(question());
    let broken = false;
    let release = () => {};
    openList({
      "GET /projects/{slug}/benchmarks": async ({ query }: Call) => {
        if (broken) return refuse(500, "INTERNAL_ERROR", "broken");
        if (query.get("environment") === "ci") await new Promise<void>((done) => (release = done));
        return paginate([{ ...list[0], environment: query.get("environment")! }], query);
      },
    });
    const note = (await screen.findByPlaceholderText(/Why, or anything/)) as HTMLTextAreaElement;
    fireEvent.change(note, { target: { value: "begun" } });
    broken = true;
    await client.refetchQueries({ queryKey: ["benchmarks", "p", "list"] });
    expect(text(await screen.findByRole("alert"))).toContain("Could not be read again, so this may be out of date: broken");
    expect(note.isConnected && note.value).toBe("begun");
    broken = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());

    fireEvent.keyDown(screen.getByRole("combobox", { name: "Environment" }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("option", { name: "ci" }));
    expect(await screen.findByText("Loading ci...")).toBeTruthy();
    expect(note.isConnected).toBe(true);
    release();
    await waitFor(() => expect(screen.queryByText("Loading ci...")).toBeNull());
    expect(note.isConnected && note.value).toBe("begun");
    // And it says of which environment the figures are when the other cannot be read.
    broken = true;
    fireEvent.keyDown(screen.getByRole("combobox", { name: "Environment" }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("option", { name: "heavy" }));
    expect(text(await screen.findByRole("alert"))).toContain("heavy could not be read, and this is still ci: broken");
    expect(note.isConnected && note.value).toBe("begun");
  });

  it("calls a run partial only for what it could not measure", async () => {
    // One of another group, measured the day before, and one whose method changed after the run.
    list = [benchmark(1, { latest: result(8, 95) }), benchmark(2, { state: "new", method: 2, compared_runs: 0, latest: undefined, change_percent: null })];
    openList({ "GET /projects/{slug}/benchmark-runs": ({ query }: Call) => paginate([run(9, { result_count: 1 })], query) });
    await screen.findByText(/Newest run in production: Dec 9, 2026/);
    expect(screen.queryByText(/partial/)).toBeNull();
    expect(screen.getByText("last measured Dec 8, 2026")).toBeTruthy();
    expect(screen.queryByText(/not in the newest run/)).toBeNull();
  });

  it("shows that there are none, and marks the project as not needing them", async () => {
    list = [];
    said = summary({ total: 0, active: 0 });
    const server = openList({
      "PATCH /projects/{slug}": ({ body }: Call) => {
        said = { ...said, not_needed: (body as { settings: { benchmarks_not_needed: boolean } }).settings.benchmarks_not_needed };
        return {};
      },
    });
    expect(await screen.findByText("No benchmarks yet")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "This project needs none" }));
    expect(await screen.findByText("This project needs no benchmarks")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "It needs benchmarks after all" }));
    expect(await screen.findByText("No benchmarks yet")).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });

  it("shows the server's errors", async () => {
    openList({ "GET /projects/{slug}/benchmarks": () => refuse(500, "INTERNAL_ERROR", "broken") });
    expect(await screen.findByText("broken")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    cleanup();
    openList({
      "GET /projects/{slug}/benchmark-runs": () => refuse(500, "INTERNAL_ERROR", "no runs"),
    });
    expect(await screen.findByText("no runs")).toBeTruthy();
  });
});

describe("the page of one benchmark", () => {
  it("shows the chart with each kind of result, the changes and the earlier methods", async () => {
    list = [
      benchmark(1, {
        method: 2,
        target: 50,
        target_reason: "Quick",
        baseline: history.baselines[0],
        latest: history.results[0],
        flags: [flag()],
        state: "worse",
        earlier_methods: [{ method: 1, baseline: history.baselines[1], last: history.results[4], change_percent: 1 }],
      }),
    ];
    ask(question());
    const server = openOne();
    expect(await screen.findByRole("article", { name: "Decision HDN-B1-F1" })).toBeTruthy();
    const chart = await screen.findByRole("group", { name: /Number 1 over time, in ms/ });
    const panel = screen.getByRole("region", { name: "Results in production" });
    for (const name of ["Result", "Baseline", "Too few samples", "History, measured differently", "Voided", "Proposed target 50", "Something was changed", "Could not be measured"]) {
      expect(within(panel).getAllByText(name).length, name).toBeGreaterThan(0);
    }
    // The line starts anew with the new method.
    expect(chart.querySelector('[data-series="result"]')!.getAttribute("d")!.match(/M/g)).toHaveLength(2);
    expect(chart.querySelectorAll('[data-mark="change"]')).toHaveLength(1);
    expect(chart.querySelectorAll('[data-mark="failed"]')).toHaveLength(1);
    expect(chart.querySelector('[data-series="voided"]')).toBeNull();

    fireEvent.focus(chart);
    const readout = screen.getByRole("status");
    expect(text(readout)).toContain("60Result");
    expect(text(readout)).toContain("Version v9");
    expect(text(readout)).toContain("Measured with 1,151 tickets");
    fireEvent.keyDown(chart, { key: "ArrowLeft" });
    expect(text(screen.getByRole("status"))).toContain("Failed: no login");
    fireEvent.pointerMove(chart.querySelector("svg")!, { clientX: 0 });
    expect(text(screen.getByRole("status"))).toContain("History");

    const rows = within(screen.getByRole("table", { name: "Results in production" })).getAllByRole("row");
    expect(rows).toHaveLength(8);
    expect(text(rows[3])).toContain("Voided: busy");
    expect(text(screen.getByRole("table", { name: "Changes" }))).toContain("Method: 1 to 2AdaAnother query");
    expect(text(screen.getByRole("table", { name: "Changes" }))).toContain("No approval needed. Entered by bot");
    expect(text(screen.getByRole("table", { name: "Earlier methods" }))).toContain("1100 ms101 ms+1 %");
    expect(text(screen.getByRole("region", { name: "Now" }))).toContain("Not approved, so it cannot be missed");
    expect(server.refusals).toEqual([]);
  });

  it("shows more results when asked", async () => {
    const results = Array.from({ length: 25 }, (_, i) => result(1, i, {}, { id: `r${i}` }));
    openOne("HDN-B1", { "GET /projects/{slug}/benchmarks/{benchmarkRef}/history": { results, baselines: [], changes: [] } });
    fireEvent.click(await screen.findByRole("button", { name: "Show more of 25" }));
    expect(within(screen.getByRole("table", { name: "Results in production" })).getAllByRole("row")).toHaveLength(26);
  });

  it("says that there is no result, with an approved target", async () => {
    list = [benchmark(1, { environments: [], latest: undefined, target: 5, target_approved: true, target_approved_by: "Ada", change_percent: null })];
    openOne("HDN-B1", { "GET /projects/{slug}/benchmarks/{benchmarkRef}/history": { ...history, results: [] } });
    expect(await screen.findByText("No result in production yet.", { selector: "[data-empty]" })).toBeTruthy();
    expect(screen.getByText("Approved by Ada")).toBeTruthy();
    expect(screen.getByRole("table", { name: "Changes" })).toBeTruthy();
  });

  it("keeps what was typed when a refresh fails, and while another environment is read", async () => {
    list = [benchmark(1, { environments: ["ci", "production"] })];
    ask(question());
    let broken = false;
    openOne("HDN-B1", {
      "GET /projects/{slug}/benchmarks/{benchmarkRef}": ({ query }: Call) =>
        broken ? refuse(500, "INTERNAL_ERROR", "broken") : { ...list[0], environment: query.get("environment")! },
    });
    const note = (await screen.findByPlaceholderText(/Why, or anything/)) as HTMLTextAreaElement;
    fireEvent.change(note, { target: { value: "begun" } });
    broken = true;
    await client.refetchQueries({ queryKey: ["benchmarks", "p", "one"] });
    expect(text(await screen.findByRole("alert"))).toContain("so this may be out of date: broken");
    fireEvent.keyDown(screen.getByRole("combobox", { name: "Environment" }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("option", { name: "ci" }));
    await waitFor(() => expect(text(screen.getByRole("alert"))).toContain("ci could not be read, and this is still production: broken"));
    expect(screen.getByRole("region", { name: "Results in production" })).toBeTruthy();
    broken = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("region", { name: "Results in ci" })).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(note.isConnected && note.value).toBe("begun");
  });

  it("does not say that nothing waits before it knows", async () => {
    let release = () => {};
    open("/projects/p/benchmarks/HDN-B1?env=production", "/projects/:slug/benchmarks/:benchmarkRef", <BenchmarkDetailPage />, {
      "GET /projects/{slug}/benchmark-summary": async () => {
        await new Promise<void>((done) => (release = done));
        return said;
      },
    });
    const needs = await screen.findByRole("region", { name: "Needs the owner" });
    expect(text(needs)).toContain("Loading...");
    expect(text(needs)).not.toContain("Nothing.");
    release();
    await waitFor(() => expect(text(needs)).toContain("Nothing."));
  });

  it("has its headings in order, and so has the list", async () => {
    const levels = () => screen.getAllByRole("heading").map((h) => Number(h.tagName[1]));
    const inOrder = (of: number[]) => of[0] === 1 && of.every((l, i) => i === 0 || (l > 1 && l <= of[i - 1] + 1));
    openOne();
    await screen.findByRole("heading", { level: 1, name: /Number 1/ });
    expect(inOrder(levels()), String(levels())).toBe(true);
    cleanup();
    openList();
    expect(await screen.findByRole("heading", { level: 1, name: "Benchmarks" })).toBeTruthy();
    expect(inOrder(levels()), String(levels())).toBe(true);
    cleanup();
    list = [];
    openList();
    expect(await screen.findByRole("heading", { level: 1, name: "Benchmarks" })).toBeTruthy();
  });

  it("asks again there, and says when there is no such benchmark", async () => {
    list = [benchmark(1, { flags: [flag()] })];
    ask(question({ status: "decided", chosen: "Accept 31 ms until 2031-01-01", decided_by: "Ada" }));
    openOne();
    expect(await screen.findByText(/Its acceptance has ended/)).toBeTruthy();
    cleanup();
    openOne("HDN-B9");
    expect(await screen.findByText("benchmark not found")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  });
});

describe("the dashboard's line", () => {
  const analytics = { overview: { total_cost: 0, weekly_cost: 0, total_tokens: 0, weekly_tokens: 0, weekly_cost_by_day: [], tickets_by_status: [] } };
  const line = async (s: BenchmarkSummary) => {
    said = s;
    open("/projects/p", "/projects/:slug", <DashboardPage />, { "GET /projects/{slug}/analytics": analytics });
    await screen.findByText("Active Agents");
    await waitFor(() => expect(client.isFetching()).toBe(0));
    const link = screen.queryByRole("link", { name: "Open Benchmarks" });
    const out = link && text(link.parentElement!);
    // Told from the text around it by more than its colour.
    if (link) expect(link.className.split(" ")).toContain("underline");
    cleanup();
    return out;
  };
  it("is there only when there is something to say", async () => {
    expect(await line(summary())).toBeNull();
    expect(await line(summary({ total: 0, active: 0 }))).toBe("No benchmarks yet. Open Benchmarks");
    expect(await line(summary({ total: 0, active: 0, not_needed: true }))).toBeNull();
    expect(await line(summary({ results_due: true, due_reason: "deployment", flagged: 2, proposed: 1, waiting: [question(), question(), question(), question()].map(waits) }))).toBe(
      "Benchmark results are due: production was deployed after the newest results. Benchmarks wait for the owner: 2 flagged, 1 proposed, 1 question. Open Benchmarks",
    );
  });
});

it("the tab counts what the page lists, by the server's rule", async () => {
  // The acceptance of one has ended; the other question is about something else.
  ask(question({ status: "decided", chosen: "Accept 31 ms until 2026-01-01", decided_by: "Ada" }));
  decisions.push(question({ id: "d2", key: "CR-1", benchmark_id: undefined }));
  open("/projects/p", "/projects/:slug", <ProjectLayout />);
  expect(await screen.findByLabelText("1 about benchmarks waits for the owner")).toBeTruthy();
  expect(screen.getByLabelText("1 open question")).toBeTruthy();
  cleanup();
  openList();
  expect(await screen.findByRole("heading", { name: "Needs the owner (1)" })).toBeTruthy();
});
