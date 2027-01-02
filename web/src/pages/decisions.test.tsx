// @vitest-environment jsdom
import type { ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { paginate, refuse, strictServer, type Answer, type Call } from "@/test/strict-server";
import { ticket } from "@/test/fixtures";
import { DECIDED_BY_KEY, ownerAnswers, readDecidedBy, rememberDecidedBy } from "@/lib/decisions";
import type { Decision } from "@/lib/types";
import { DecisionsPage } from "./decisions";
import { ProjectLayout } from "./project-layout";
import { SpecDetailPage } from "./spec-detail";
import { TicketDetailPage } from "./ticket-detail";

// The pages run with their real hooks and API client against the strict
// stand-in for the server, which keeps a list of decisions and answers the
// decision routes from it the way the server does: the list filters, the
// answer in place, the 409 for a second answer, the new record for a
// superseding one.

const SPEC = "11111111-1111-4111-8111-111111111111";

function decision(over: Partial<Decision>): Decision {
  return {
    id: "d1",
    project_id: "p",
    key: "CR-4",
    question: "Keep the v1 export format?",
    options: ["keep", "drop"],
    status: "open",
    asked_by: "claude-a",
    ticket_id: "t1",
    ticket_display_id: "HDN-1",
    created_at: "2026-12-02T10:00:00Z",
    updated_at: "2026-12-02T10:00:00Z",
    ...over,
  };
}

const spec = {
  id: SPEC,
  project_id: "p",
  title: "Exports",
  description: "What and why",
  goals: [],
  architecture: "",
  acceptance_criteria: [],
  status: "review",
  author: "chris",
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
};

let store: Decision[];
let client: QueryClient;

function serverFor(extra: Record<string, Answer> = {}) {
  return strictServer({
    "GET /projects/{slug}": { id: "p", name: "Demo", slug: "p", code: "HDN", default_branch: "main" },
    "GET /projects/{slug}/tickets/{ticketID}": ticket({ status: "ready", spec_id: SPEC }),
    "GET /projects/{slug}/specs": ({ query }) => paginate([spec], query),
    "GET /projects/{slug}/specs/{specID}": spec,
    "GET /projects/{slug}/specs/{specID}/tickets": [],
    "GET /projects/{slug}/decisions": ({ query }: Call) => {
      const status = query.get("status");
      const q = query.get("q")?.toLowerCase();
      const ticketId = query.get("ticket_id");
      const specId = query.get("spec_id");
      const selected = store.filter(
        (d) =>
          (status ? d.status === status : d.status !== "superseded") &&
          (!q || `${d.key} ${d.question} ${d.chosen ?? ""}`.toLowerCase().includes(q)) &&
          (!ticketId || d.ticket_display_id === ticketId) &&
          (!specId || d.spec_id === specId),
      );
      selected.sort((a, b) => b.created_at.localeCompare(a.created_at));
      return paginate(selected, query);
    },
    "GET /projects/{slug}/decisions/{decisionID}": ({ params }: Call) => {
      const found = store.find((d) => d.id === params.decisionID);
      if (!found) return refuse(404, "NOT_FOUND", "decision not found");
      const history: Decision[] = [];
      for (let at = found; at.supersedes_id; ) {
        at = store.find((d) => d.id === at.supersedes_id)!;
        history.push(at);
      }
      return { ...found, history };
    },
    "POST /projects/{slug}/decisions": ({ body }: Call) => {
      const req = body as Record<string, unknown>;
      const created = decision({
        id: `d${store.length + 1}`,
        key: req.key as string,
        question: req.question as string,
        options: (req.options as string[]) ?? [],
        asked_by: "web_ui",
        ticket_id: req.ticket_id ? "t1" : undefined,
        ticket_display_id: req.ticket_id as string | undefined,
        spec_id: req.spec_id as string | undefined,
      });
      store.push(created);
      return created;
    },
    "POST /projects/{slug}/decisions/{decisionID}/answer": ({ params, body }: Call) => {
      const req = body as { chosen: string; decided_by: string; note?: string; supersede?: boolean };
      const found = store.find((d) => d.id === params.decisionID)!;
      const answer = {
        status: "decided" as const,
        chosen: req.chosen,
        note: req.note,
        decided_by: req.decided_by,
        decided_at: "2026-12-05T10:00:00Z",
        recorded_by: "web_ui",
      };
      if (found.status === "open") return Object.assign(found, answer);
      if (!req.supersede) {
        return refuse(409, "DECISION_ANSWERED", `decision ${found.key} was answered on 2026-12-03 by ${found.decided_by}: "${found.chosen}".`);
      }
      Object.assign(found, { status: "superseded", superseded_at: "2026-12-05T10:00:00Z" });
      const replacement = { ...found, ...answer, id: `d${store.length + 1}`, supersedes_id: found.id, superseded_at: undefined, created_at: "2026-12-05T10:00:00Z" };
      store.push(replacement);
      return replacement;
    },
    ...extra,
  });
}

function open(path: string, pattern: string, page: ReactElement, extra?: Record<string, Answer>) {
  const server = serverFor(extra);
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

const openTicket = (extra?: Record<string, Answer>) =>
  open("/projects/p/tickets/HDN-1", "/projects/:slug/tickets/:ticketId", <TicketDetailPage />, extra);
const openList = () => open("/projects/p/decisions", "/projects/:slug/decisions", <DecisionsPage />);

async function settled() {
  await waitFor(() => {
    expect(client.isFetching()).toBe(0);
    expect(client.isMutating()).toBe(0);
  });
}

const card = (key: string) => screen.findByRole("article", { name: `Decision ${key}` });
const posts = (server: ReturnType<typeof strictServer>) => server.calls.filter((c) => c.method === "POST");

beforeEach(() => {
  store = [];
  window.localStorage.clear();
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("decisions on a ticket's page", () => {
  it("lists the ticket's decisions, open first, and its spec's, marked as the spec's", async () => {
    store = [
      decision({ id: "d1", key: "CR-4" }),
      decision({
        id: "d2",
        key: "CR-2",
        question: "Which database?",
        options: ["postgres", "sqlite"],
        status: "decided",
        chosen: "postgres",
        note: "It is what we run",
        decided_by: "chris",
        decided_at: "2026-12-03T10:00:00Z",
        recorded_by: "claude-a",
        created_at: "2026-12-04T10:00:00Z",
      }),
      decision({ id: "d3", key: "SP-1", question: "CSV too?", options: null, ticket_id: undefined, ticket_display_id: undefined, spec_id: SPEC }),
      decision({ id: "d4", key: "OTHER-1", ticket_id: "t9", ticket_display_id: "HDN-9" }),
    ];
    const server = openTicket();

    const decided = await card("CR-2");
    expect(within(decided).getByText("decided")).toBeTruthy();
    expect(within(decided).getByText("postgres")).toBeTruthy();
    expect(within(decided).getByText(/Decided by chris on .*, recorded by claude-a/)).toBeTruthy();
    expect(within(decided).getByText("It is what we run")).toBeTruthy();
    expect(within(decided).getByText("Options: postgres / sqlite")).toBeTruthy();

    const question = await card("CR-4");
    expect(within(question).getByText("open question")).toBeTruthy();
    expect(within(question).getByText("Keep the v1 export format?")).toBeTruthy();
    expect(within(question).getByText(/Asked by claude-a/)).toBeTruthy();
    expect(within(question).getByRole("radio", { name: "keep" })).toBeTruthy();

    const inherited = await card("SP-1");
    expect(within(inherited).getByText("about this ticket's spec")).toBeTruthy();
    expect(within(await card("CR-4")).queryByText("about this ticket's spec")).toBeNull();

    // Another ticket's decision is not here; the open question comes first.
    expect(screen.queryByRole("article", { name: "Decision OTHER-1" })).toBeNull();
    const order = screen.getAllByRole("article").map((a) => a.getAttribute("aria-label"));
    expect(order).toEqual(["Decision CR-4", "Decision CR-2", "Decision SP-1"]);
    expect(screen.getByText("Decisions (3)")).toBeTruthy();

    await settled();
    const asked = server.calls.filter((c) => c.route.endsWith("/decisions")).map((c) => c.query.toString()).sort();
    expect(asked).toEqual([`spec_id=${SPEC}&per_page=200&page=1`, "ticket_id=HDN-1&per_page=200&page=1"]);
    expect(server.refusals).toEqual([]);
  });

  it("shows the history of a decision that replaced another", async () => {
    store = [
      decision({ id: "d1", status: "superseded", chosen: "keep", decided_by: "chris", decided_at: "2026-12-03T10:00:00Z", note: "Two customers read it", superseded_at: "2026-12-04T10:00:00Z" }),
      decision({ id: "d2", status: "decided", chosen: "drop", decided_by: "chris", decided_at: "2026-12-04T10:00:00Z", supersedes_id: "d1" }),
    ];
    const server = openTicket();

    const current = await card("CR-4");
    const history = await within(current).findByRole("list", { name: "History of CR-4" });
    expect(within(history).getByText("keep")).toBeTruthy();
    expect(within(history).getByText("Two customers read it")).toBeTruthy();
    expect(within(history).getByText(/Replaced on/)).toBeTruthy();
    expect(server.calls.some((c) => c.path === "/projects/p/decisions/d2")).toBe(true);

    fireEvent.click(within(current).getByRole("button", { name: "Hide history" }));
    expect(within(current).queryByRole("list", { name: "History of CR-4" })).toBeNull();
    fireEvent.click(within(current).getByRole("button", { name: "Show history" }));
    expect(await within(current).findByRole("list", { name: "History of CR-4" })).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });

  it("says so when a replaced question was never answered, and when the history cannot be read", async () => {
    store = [
      decision({ id: "d1", key: "CR-3", question: "Keep it?", status: "superseded", superseded_at: "2026-12-04T10:00:00Z" }),
      decision({ id: "d2", supersedes_id: "d1" }),
    ];
    openTicket();
    const history = await within(await card("CR-4")).findByRole("list", { name: "History of CR-4" });
    expect(within(history).getByText("Not answered.")).toBeTruthy();
    expect(within(history).getByText(/as CR-3/)).toBeTruthy();
    expect(within(history).getByText("Keep it?")).toBeTruthy();

    cleanup();
    vi.unstubAllGlobals();
    openTicket({ "GET /projects/{slug}/decisions/{decisionID}": () => refuse(500, "INTERNAL", "history is unavailable") });
    expect(await within(await card("CR-4")).findByText("history is unavailable")).toBeTruthy();
  });

  it("answers an open question with one of its options, a note and who decided", async () => {
    store = [decision({})];
    const server = openTicket();

    const question = await card("CR-4");
    const submit = within(question).getByRole("button", { name: "Record answer" });
    // Nothing is sent without an answer and a name.
    expect(submit).toHaveProperty("disabled", true);
    fireEvent.click(within(question).getByRole("radio", { name: "keep" }));
    expect(submit).toHaveProperty("disabled", true);
    fireEvent.submit(within(question).getByRole("form", { name: "Answer CR-4" }));
    fireEvent.change(within(question).getByLabelText("Note"), { target: { value: " Two customers read it " } });
    fireEvent.change(within(question).getByLabelText("Decided by"), { target: { value: " chris " } });
    fireEvent.click(submit);

    await waitFor(() => expect(posts(server)).toHaveLength(1));
    expect(posts(server)[0]).toMatchObject({
      path: "/projects/p/decisions/d1/answer",
      body: { chosen: "keep", decided_by: "chris", note: "Two customers read it" },
    });
    expect(posts(server)[0].body).not.toHaveProperty("supersede");

    // The list is read again and shows the answer; the form is gone.
    const answered = await card("CR-4");
    await within(answered).findByText("decided");
    expect(within(answered).getByText(/Decided by chris/)).toBeTruthy();
    expect(within(answered).queryByRole("form")).toBeNull();
    expect(window.localStorage.getItem(DECIDED_BY_KEY)).toBe("chris");
    expect(server.refusals).toEqual([]);
  });

  it("takes an answer that is not one of the options, and offers the last name used", async () => {
    rememberDecidedBy("dana");
    store = [decision({}), decision({ id: "d2", key: "CR-5", question: "When?", options: [] })];
    const server = openTicket();

    const withOptions = await card("CR-4");
    expect(within(withOptions).getByLabelText("Decided by")).toHaveProperty("value", "dana");
    expect(within(withOptions).queryByLabelText("Another answer", { selector: "input[type=text], input:not([type])" })).toBeNull();
    fireEvent.click(within(withOptions).getByRole("radio", { name: "Another answer" }));
    fireEvent.change(within(withOptions).getByRole("textbox", { name: "Another answer" }), { target: { value: "keep until March" } });
    fireEvent.click(within(withOptions).getByRole("button", { name: "Record answer" }));
    await waitFor(() => expect(posts(server)).toHaveLength(1));
    expect(posts(server)[0].body).toEqual({ chosen: "keep until March", decided_by: "dana" });
    await settled();

    // A question without options asks for the answer as text.
    const free = await card("CR-5");
    expect(within(free).queryByRole("radio")).toBeNull();
    fireEvent.change(within(free).getByRole("textbox", { name: "Answer" }), { target: { value: "January" } });
    fireEvent.click(within(free).getByRole("button", { name: "Record answer" }));
    await waitFor(() => expect(posts(server)).toHaveLength(2));
    expect(posts(server)[1]).toMatchObject({ path: "/projects/p/decisions/d2/answer", body: { chosen: "January", decided_by: "dana" } });
    expect(server.refusals).toEqual([]);
  });

  it("shows the server's refusal when someone answered first, and the answer that was given", async () => {
    store = [decision({})];
    const server = openTicket();

    const question = await card("CR-4");
    fireEvent.click(within(question).getByRole("radio", { name: "drop" }));
    fireEvent.change(within(question).getByLabelText("Decided by"), { target: { value: "chris" } });
    // Another agent records an answer before this one is sent.
    Object.assign(store[0], { status: "decided", chosen: "keep", decided_by: "dana", decided_at: "2026-12-03T10:00:00Z" });
    fireEvent.click(within(question).getByRole("button", { name: "Record answer" }));

    const refusal = await screen.findByRole("alert");
    expect(refusal.textContent).toBe('decision CR-4 was answered on 2026-12-03 by dana: "keep".');
    // The page is read again: the decision shows as decided, by the other.
    const now = await card("CR-4");
    await within(now).findByText(/Decided by dana/);
    expect(within(now).queryByRole("button", { name: "Record answer" })).toBeNull();
    expect(screen.getByRole("alert")).toBeTruthy();
    // A refused answer is not remembered as the name to offer.
    expect(readDecidedBy()).toBe("");
    expect(server.refusals).toEqual([]);
  });

  it("clears the choice after a conflict, and keeps it after another failure", async () => {
    store = [decision({})];
    let refusal = refuse(500, "INTERNAL_ERROR", "broken");
    openTicket({ "POST /projects/{slug}/decisions/{decisionID}/answer": () => refusal });
    const option = () => within(screen.getByRole("article")).getByLabelText("keep") as HTMLInputElement;
    await screen.findByRole("article");
    fireEvent.click(option());
    fireEvent.change(screen.getByPlaceholderText(/Who decided/), { target: { value: "Ada" } });
    const record = screen.getByRole("button", { name: "Record answer" }) as HTMLButtonElement;
    fireEvent.click(record);
    expect(await screen.findByText("broken")).toBeTruthy();
    expect(option().checked).toBe(true);
    refusal = refuse(409, "CONFLICT", "it has changed");
    fireEvent.click(record);
    expect(await screen.findByText("it has changed")).toBeTruthy();
    expect(option().checked).toBe(false);
    expect(record.disabled).toBe(true);
  });

  it("replaces the answer of a decided one with a new record, on request", async () => {
    store = [decision({ status: "decided", chosen: "keep", decided_by: "chris", decided_at: "2026-12-03T10:00:00Z" })];
    const server = openTicket();

    const decided = await card("CR-4");
    expect(within(decided).queryByRole("form")).toBeNull();
    fireEvent.click(within(decided).getByRole("button", { name: "Change the answer" }));
    fireEvent.click(within(decided).getByRole("button", { name: "Cancel" }));
    expect(within(decided).queryByRole("form")).toBeNull();
    fireEvent.click(within(decided).getByRole("button", { name: "Change the answer" }));
    fireEvent.click(within(decided).getByRole("radio", { name: "drop" }));
    fireEvent.change(within(decided).getByLabelText("Decided by"), { target: { value: "chris" } });
    fireEvent.click(within(decided).getByRole("button", { name: "Record answer" }));

    await waitFor(() => expect(posts(server)).toHaveLength(1));
    expect(posts(server)[0].body).toEqual({ chosen: "drop", decided_by: "chris", supersede: true });
    // The new record replaces the old one in the list and carries its history.
    const history = await screen.findByRole("list", { name: "History of CR-4" });
    expect(within(history).getByText("keep")).toBeTruthy();
    expect(screen.getAllByRole("article")).toHaveLength(1);
    expect(server.refusals).toEqual([]);
  });

  it("asks a new question about the ticket", async () => {
    const server = openTicket();
    expect(await screen.findByText(/No questions have been asked about this ticket/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Ask a question" }));
    const form = screen.getByRole("form", { name: "Ask a question" });
    expect(within(form).getByRole("button", { name: "Ask" })).toHaveProperty("disabled", true);
    fireEvent.change(within(form).getByLabelText("Key"), { target: { value: "CR-7" } });
    fireEvent.change(within(form).getByLabelText("Question"), { target: { value: "Ship on Friday?" } });
    fireEvent.change(within(form).getByLabelText("Options"), { target: { value: "yes\n\n no \n" } });
    fireEvent.click(within(form).getByRole("button", { name: "Ask" }));

    await waitFor(() => expect(posts(server)).toHaveLength(1));
    expect(posts(server)[0]).toMatchObject({
      path: "/projects/p/decisions",
      body: { key: "CR-7", question: "Ship on Friday?", options: ["yes", "no"], ticket_id: "HDN-1" },
    });
    const asked = await card("CR-7");
    expect(within(asked).getByRole("radio", { name: "yes" })).toBeTruthy();
    expect(screen.queryByRole("form", { name: "Ask a question" })).toBeNull();
    expect(server.refusals).toEqual([]);
  });

  it("shows why a question was refused and keeps the form", async () => {
    openTicket({
      "POST /projects/{slug}/decisions": () => refuse(409, "DUPLICATE_DECISION_KEY", "decision CR-4 already exists"),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Ask a question" }));
    fireEvent.change(screen.getByLabelText("Key"), { target: { value: "CR-4" } });
    fireEvent.change(screen.getByLabelText("Question"), { target: { value: "Again?" } });
    fireEvent.submit(screen.getByRole("form", { name: "Ask a question" }));
    expect((await screen.findByRole("alert")).textContent).toBe("decision CR-4 already exists");
    expect(screen.getByLabelText("Key")).toHaveProperty("value", "CR-4");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("form", { name: "Ask a question" })).toBeNull();
  });

  it("shows the refusal when the decisions cannot be read", async () => {
    openTicket({ "GET /projects/{slug}/decisions": () => refuse(500, "INTERNAL", "decisions are unavailable") });
    expect((await screen.findByRole("alert")).textContent).toBe("decisions are unavailable");
  });

  it("offers nothing to ask on a deleted ticket, and no section when it has no decisions", async () => {
    const deleted = ticket({ status: "ready", deleted_at: "2026-12-06T10:00:00Z", deleted_by: "chris" });
    openTicket({ "GET /projects/{slug}/tickets/{ticketID}": deleted });
    await screen.findByText("A ticket");
    await settled();
    expect(screen.queryByText(/^Decisions/)).toBeNull();

    cleanup();
    vi.unstubAllGlobals();
    store = [decision({ status: "decided", chosen: "keep", decided_by: "chris", decided_at: "2026-12-03T10:00:00Z" })];
    openTicket({ "GET /projects/{slug}/tickets/{ticketID}": deleted });
    expect(await card("CR-4")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Ask a question" })).toBeNull();
  });
});

describe("decisions on a spec's page", () => {
  it("lists the spec's decisions and asks about the spec", async () => {
    store = [
      decision({ id: "d3", key: "SP-1", question: "CSV too?", ticket_id: undefined, ticket_display_id: undefined, spec_id: SPEC }),
      decision({ id: "d1", key: "CR-4" }),
    ];
    const server = open(`/projects/p/specs/${SPEC}`, "/projects/:slug/specs/:specId", <SpecDetailPage />);

    const about = await card("SP-1");
    expect(within(about).queryByText("about this ticket's spec")).toBeNull();
    expect(screen.queryByRole("article", { name: "Decision CR-4" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Ask a question" }));
    fireEvent.change(screen.getByLabelText("Key"), { target: { value: "SP-2" } });
    fireEvent.change(screen.getByLabelText("Question"), { target: { value: "JSON too?" } });
    fireEvent.click(screen.getByRole("button", { name: "Ask" }));
    await waitFor(() => expect(posts(server)).toHaveLength(1));
    expect(posts(server)[0].body).toEqual({ key: "SP-2", question: "JSON too?", spec_id: SPEC });
    expect(await card("SP-2")).toBeTruthy();
    await settled();
    expect(server.refusals).toEqual([]);
  });
});

describe("the project's decisions page", () => {
  const all = () => [
    decision({ id: "d1", key: "CR-4", created_at: "2026-12-02T10:00:00Z" }),
    decision({ id: "d2", key: "SP-1", question: "CSV too?", ticket_id: undefined, ticket_display_id: undefined, spec_id: SPEC, created_at: "2026-12-01T10:00:00Z" }),
    decision({ id: "d3", key: "LN-1", question: "Split the lane?", ticket_id: undefined, ticket_display_id: undefined, lane_id: "lane-uuid", lane_display_id: "HDN-L2", created_at: "2026-12-03T10:00:00Z" }),
    decision({ id: "d4", key: "CR-1", question: "Which database?", status: "decided", chosen: "postgres", decided_by: "chris", decided_at: "2026-12-03T10:00:00Z" }),
    decision({ id: "d5", key: "CR-2", question: "Which cache?", status: "decided", chosen: "none", decided_by: "chris", decided_at: "2026-12-03T10:00:00Z", ticket_display_id: undefined, ticket_id: "abcdef12-0000-4000-8000-000000000000" }),
  ];

  it("lists every open question, the longest waiting first, each with a link to what it is about", async () => {
    store = all();
    const server = openList();

    const questions = (await screen.findByText("Open questions (3)")).closest("[data-slot=card]") as HTMLElement;
    const order = within(questions).getAllByRole("article").map((a) => a.getAttribute("aria-label"));
    expect(order).toEqual(["Decision SP-1", "Decision CR-4", "Decision LN-1"]);

    expect(within(await card("CR-4")).getByRole("link", { name: "HDN-1" }).getAttribute("href")).toBe("/projects/p/tickets/HDN-1");
    const specLink = await within(await card("SP-1")).findByRole("link", { name: "Spec: Exports" });
    expect(specLink.getAttribute("href")).toBe(`/projects/p/specs/${SPEC}`);
    // A decision about a lane links to the lane's page, on its Decisions tab.
    const lane = await card("LN-1");
    expect(within(lane).getByRole("link", { name: "Lane HDN-L2" }).getAttribute("href")).toBe(
      "/projects/p/lanes/HDN-L2?tab=decisions",
    );

    const made = screen.getByText("Decided (2)").closest("[data-slot=card]") as HTMLElement;
    expect(within(made).getAllByRole("article")).toHaveLength(2);
    // A ticket without a display id is linked by its id.
    expect(within(await card("CR-2")).getByRole("link", { name: "abcdef12" }).getAttribute("href")).toBe(
      "/projects/p/tickets/abcdef12-0000-4000-8000-000000000000",
    );

    await settled();
    const asked = server.calls.filter((c) => c.route.endsWith("/decisions")).map((c) => c.query.toString()).sort();
    expect(asked).toEqual(["status=decided&per_page=200&page=1", "status=open&per_page=200&page=1"]);
    expect(server.refusals).toEqual([]);
  });

  it("answers a question from the list, which then moves to the decided", async () => {
    store = all();
    const server = openList();
    const lane = await card("LN-1");
    fireEvent.click(within(lane).getByRole("radio", { name: "keep" }));
    fireEvent.change(within(lane).getByLabelText("Decided by"), { target: { value: "chris" } });
    fireEvent.click(within(lane).getByRole("button", { name: "Record answer" }));
    await waitFor(() => expect(posts(server)[0]?.path).toBe("/projects/p/decisions/d3/answer"));
    expect(await screen.findByText("Open questions (2)")).toBeTruthy();
    expect(await screen.findByText("Decided (3)")).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });

  it("searches the decided", async () => {
    store = all();
    const server = openList();
    await screen.findByText("Decided (2)");

    fireEvent.change(screen.getByLabelText("Search decisions"), { target: { value: " cache " } });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByText("Decided (1)")).toBeTruthy();
    expect(screen.queryByRole("article", { name: "Decision CR-1" })).toBeNull();
    expect(server.calls.some((c) => c.query.get("q") === "cache" && c.query.get("status") === "decided")).toBe(true);
    // The open questions are not searched.
    expect(screen.getByText("Open questions (3)")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Search decisions"), { target: { value: "nothing like it" } });
    fireEvent.submit(screen.getByRole("search"));
    expect(await screen.findByText('No decision matches "nothing like it".')).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });

  it("says so when there is nothing, and shows a refusal", async () => {
    const server = openList();
    expect(await screen.findByText(/No question is waiting for an answer/)).toBeTruthy();
    expect(await screen.findByText("No decision has been recorded yet.")).toBeTruthy();
    expect(server.refusals).toEqual([]);

    cleanup();
    vi.unstubAllGlobals();
    open("/projects/p/decisions", "/projects/:slug/decisions", <DecisionsPage />, {
      "GET /projects/{slug}/decisions": () => refuse(500, "INTERNAL", "decisions are unavailable"),
    });
    await waitFor(() => expect(screen.getAllByRole("alert")).toHaveLength(2));
    expect(screen.getAllByRole("alert")[0].textContent).toBe("decisions are unavailable");
  });
});

describe("the Decisions tab", () => {
  it("counts the open questions", async () => {
    store = [decision({}), decision({ id: "d2", key: "CR-5" }), decision({ id: "d3", key: "CR-1", status: "decided", chosen: "x", decided_by: "c" })];
    const server = open("/projects/p", "/projects/:slug", <ProjectLayout />);
    const tab = await screen.findByRole("link", { name: /Decisions/ });
    expect(tab.getAttribute("href")).toBe("/projects/p/decisions");
    expect((await within(tab).findByLabelText("2 open questions")).textContent).toBe("2");
    expect(server.refusals).toEqual([]);
  });

  it("says question for one, and shows no count for none", async () => {
    store = [decision({})];
    open("/projects/p", "/projects/:slug", <ProjectLayout />);
    expect(await screen.findByLabelText("1 open question")).toBeTruthy();

    cleanup();
    vi.unstubAllGlobals();
    store = [];
    open("/projects/p", "/projects/:slug", <ProjectLayout />);
    await screen.findByText("Demo");
    await settled();
    expect(screen.queryByLabelText(/open question/)).toBeNull();
  });
});

describe("the name offered as who decided", () => {
  it("is empty and not kept when the browser has no storage", () => {
    vi.stubGlobal("localStorage", {
      getItem: () => {
        throw new Error("denied");
      },
      setItem: () => {
        throw new Error("denied");
      },
    });
    expect(readDecidedBy()).toBe("");
    expect(() => rememberDecidedBy("chris")).not.toThrow();
  });
});

describe("decisions about a benchmark", () => {
  const flag = (over: Partial<Decision> = {}) =>
    decision({
      key: "HDN-B1-F1", question: "HDN-B1 is worse in production", options: ["File a ticket", "Accept 31 ms for 90 days"],
      ticket_id: undefined, ticket_display_id: undefined, benchmark_id: "b1", benchmark_display_id: "HDN-B1",
      benchmark_environment: "production", benchmark_flag_id: "f1", ...over,
    });
  async function answer(key: string, name: string) {
    const question = await card(key);
    fireEvent.click(within(question).getByRole("radio", { name }));
    fireEvent.change(within(question).getByLabelText("Decided by"), { target: { value: "Ada" } });
    fireEvent.click(within(question).getByRole("button", { name: "Record answer" }));
  }

  it("asks for the owner key before one accepts a slowdown, and for none to file a ticket", async () => {
    store = [flag(), flag({ id: "d2", key: "HDN-B2-F1", benchmark_environment: undefined, benchmark_ticket: "HDN-7" })];
    const server = openList();
    expect(within(await card("HDN-B1-F1")).getByText(/Benchmark HDN-B1 in production/)).toBeTruthy();
    expect(within(await card("HDN-B2-F1")).getByRole("link", { name: "HDN-7" })).toHaveProperty("pathname", "/projects/p/tickets/HDN-7");
    await answer("HDN-B2-F1", "File a ticket");
    await waitFor(() => expect(posts(server)).toHaveLength(1));
    await answer("HDN-B1-F1", "Accept 31 ms for 90 days");
    expect(await screen.findByRole("dialog")).toBeTruthy();
    expect(posts(server)).toHaveLength(1);
  });

  it("knows which answers are the owner's", () => {
    const proposal = flag({ benchmark_flag_id: undefined, benchmark_proposal: { field: "target", value: 50 } });
    expect(ownerAnswers(proposal, " approve 50 ms")).toBe(true);
    expect(ownerAnswers(proposal, "Reject")).toBe(false);
    expect(ownerAnswers(flag(), "change the target to 5")).toBe(true);
    expect(ownerAnswers(flag(), "End the acceptance")).toBe(false);
    expect(ownerAnswers(flag({ benchmark_flag_id: undefined }), "Accept")).toBe(false);
  });
});
