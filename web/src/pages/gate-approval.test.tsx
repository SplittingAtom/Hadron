// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { paginate, refuse, strictServer, type Answer, type Call } from "@/test/strict-server";
import { gate, gateItem, laneDetail, minutesAgo } from "@/test/lane-fixtures";
import { emptyTelemetry } from "@/test/telemetry-fixtures";
import { forgetOwnerKey, heldOwnerKey, holdOwnerKey, ownerKeySecret, OWNER_KEY_IDLE_MS } from "@/lib/owner-key";
import { gates, OwnerKeyNeededError } from "@/lib/api";
import type { ApiKey, Gate, LaneDetail, Project, Ticket } from "@/lib/types";
import { lanes as lanesDoc } from "./docs/content";
import { LaneDetailPage } from "./lane-detail";
import { LanesPage } from "./lanes";
import { ProjectLayout } from "./project-layout";
import { TicketDetailPage } from "./ticket-detail";

// The owner's actions in the web UI, run with the real pages, hooks and API
// client against the strict stand-in for the server. The stand-in does what
// the server does with a key: it refuses one it does not know, lists the
// project's keys with their roles, and refuses an owner-only request that
// carries no owner key.
//
// The keys below are made up for these tests and open nothing.
const OWNER = "hdn_proj_ownerAAA_made-up-for-the-tests_0a";
const AGENT = "hdn_proj_agentBBB_made-up-for-the-tests_0b";
const WRONG = "hdn_proj_wrongCCC_made-up-for-the-tests_0c";
const EXPIRED = "hdn_proj_expirDDD_made-up-for-the-tests_0d";
const ELSEWHERE = "hdn_proj_otherEEE_made-up-for-the-tests_0e";
const UNLISTED = "hdn_proj_ghostFFF_made-up-for-the-tests_0f";
const everyKey = [OWNER, AGENT, WRONG, EXPIRED, ELSEWHERE, UNLISTED];

const listedKeys: ApiKey[] = [
  { id: "k1", project_id: "p", name: "boss", key_prefix: OWNER.slice(0, 17), role: "owner", access: "contributor", tool_set: "core", created_at: minutesAgo(900) },
  { id: "k2", project_id: "p", name: "builder", key_prefix: AGENT.slice(0, 17), role: "agent", access: "contributor", tool_set: "core", created_at: minutesAgo(900) },
];

const project: Project = {
  id: "p",
  name: "Demo",
  slug: "p",
  code: "HDN",
  default_branch: "main",
  settings: { default_agent_cap: 3 },
  created_at: minutesAgo(900),
  updated_at: minutesAgo(900),
};

function submittedGate(over: Partial<Gate> = {}): Gate {
  return gate({
    status: "submitted",
    round: 1,
    evidence: "All pages checked.",
    submitted_by: "claude-coordinator",
    submitted_at: minutesAgo(10),
    items: [
      gateItem(1, { state: "done", resolved_by: "claude-b", resolved_at: minutesAgo(70) }),
      gateItem(2, { state: "waived", waive_note: "No migration in this lane", resolved_at: minutesAgo(65) }),
    ],
    unblocks: [{ id: "lane-3", display_id: "HDN-L3", name: "Telemetry", status: "planned" }],
    ...over,
  });
}

interface World {
  project: Project;
  lanes: LaneDetail[];
  ticket: Ticket;
  // What the server answers an approval with instead of approving.
  approveRefusal?: string;
}

let world: World;
let server: ReturnType<typeof strictServer>;
let client: QueryClient;

const keyOf = (call: Call) => call.headers["x-api-key"];

// The answer of an owner-only route: the server's refusals first.
function ownerOnly(then: (call: Call) => unknown) {
  return (call: Call) => {
    const key = keyOf(call);
    if (key !== undefined && key !== OWNER && key !== AGENT) return refuse(401, "UNAUTHORIZED", "invalid API key");
    if (key !== OWNER) {
      return refuse(
        403,
        "OWNER_KEY_REQUIRED",
        "this action requires an owner API key for this project in the X-API-Key header; an agent key and the web UI cannot perform it",
      );
    }
    return then(call);
  };
}

function serve(extra: Record<string, Answer> = {}) {
  server = strictServer({
    "GET /projects/{slug}": () => world.project,
    // The Lanes page also shows the project's telemetry (telemetry.test.tsx).
    "GET /projects/{slug}/telemetry": emptyTelemetry({ scope: "project", lane: undefined }),
    "GET /projects/{slug}/keys": (call: Call) => {
      const key = keyOf(call);
      if (key === undefined || key === OWNER || key === AGENT || key === UNLISTED) return listedKeys;
      if (key === EXPIRED) return refuse(401, "KEY_EXPIRED", "API key expired on 2026-12-01T00:00:00Z");
      if (key === ELSEWHERE) return refuse(403, "FORBIDDEN", "API key does not belong to project p");
      return refuse(401, "UNAUTHORIZED", "invalid API key");
    },
    "PATCH /projects/{slug}": (call: Call) => {
      const cap = (call.body as { settings?: { default_agent_cap?: number } }).settings?.default_agent_cap;
      if (cap === undefined) return world.project;
      return ownerOnly(() => {
        if (cap > 100) return refuse(400, "INVALID_FIELD", "settings.default_agent_cap: expected 1 to 100, got " + cap);
        world.project = { ...world.project, settings: { ...world.project.settings, default_agent_cap: cap } };
        return world.project;
      })(call);
    },
    "GET /projects/{slug}/lanes": ({ query }: Call) => {
      const statuses = query.get("status")?.split(",");
      const list = world.lanes.map((d) => ({ ...d, waves: undefined, gates: undefined, deploys: undefined }));
      return paginate(list.filter((l) => !statuses || statuses.includes(l.status)), query);
    },
    "GET /projects/{slug}/lanes/{laneID}": ({ params }: Call) =>
      world.lanes.find((d) => d.display_id === params.laneID) ?? refuse(404, "NOT_FOUND", "lane not found"),
    "PATCH /projects/{slug}/lanes/{laneID}": ownerOnly(({ params, body }: Call) => {
      const cap = (body as { agent_cap: number }).agent_cap;
      world.lanes = world.lanes.map((l) => (l.id === params.laneID ? { ...l, agent_cap: cap } : l));
      return world.lanes.find((l) => l.id === params.laneID)!;
    }),
    "POST /projects/{slug}/gates/{gateID}/decide": ownerOnly(({ params, body }: Call) => {
      const { decision, notes } = body as { decision: string; notes?: string };
      if (decision === "approve" && world.approveRefusal) return refuse(400, "BAD_REQUEST", world.approveRefusal);
      const approve = decision === "approve";
      let decided: Gate | undefined;
      world.lanes = world.lanes.map((l) => {
        const g = (l.gates ?? []).find((x) => x.id === params.gateID);
        if (!g) return l;
        decided = {
          ...g,
          status: approve ? "approved" : "rejected",
          decided_by: "boss",
          decided_at: new Date().toISOString(),
          decision_notes: notes ?? "",
        };
        return { ...l, status: approve ? "closed" : "active", gates: [decided] };
      });
      return decided ?? refuse(404, "NOT_FOUND", "gate not found");
    }),
    "GET /projects/{slug}/tickets/{ticketID}": () => world.ticket,
    "POST /projects/{slug}/tickets/{ticketID}/reopen": ownerOnly(({ body }: Call) => {
      const reason = (body as { reason: string }).reason;
      if (reason === "refuse me") return refuse(409, "DELETED", "ticket HDN-1 was deleted and cannot be reopened");
      world.ticket = { ...world.ticket, status: "ready", closed_at: undefined };
      return world.ticket;
    }),
    ...extra,
  });
  return server;
}

function renderAt(path: string) {
  client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects/:slug" element={<ProjectLayout />}>
            <Route path="lanes" element={<LanesPage />} />
            <Route path="lanes/:laneId" element={<LaneDetailPage />} />
            <Route path="tickets/:ticketId" element={<TicketDetailPage />} />
          </Route>
          <Route path="/docs/lanes" element={<p>the docs</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const GATE_TAB = "/projects/p/lanes/HDN-L2?tab=gate";

const keyField = () => screen.getByLabelText("Owner key") as HTMLInputElement;

// Types a key into the prompt and submits it.
function enterKey(key: string) {
  fireEvent.change(keyField(), { target: { value: key } });
  fireEvent.click(screen.getByRole("button", { name: "Use this key" }));
}

async function openGate() {
  renderAt(GATE_TAB);
  return screen.findByRole("region", { name: /HDN-L2-G1/ });
}

// Opens the confirmation for a decision, entering the owner key on the way.
async function startDecision(name: "Approve..." | "Reject...", key = OWNER) {
  fireEvent.click(await screen.findByRole("button", { name }));
  enterKey(key);
  return screen.findByRole("dialog", { name: /gate HDN-L2-G1\?/ });
}

const decides = () => server.calls.filter((c) => c.route.endsWith("/decide"));

// Every place a key could have leaked to: the page, the address, storage,
// cookies and the console.
let consoleSpies: ReturnType<typeof vi.spyOn>[];
function expectKeyNowhere(key: string) {
  expect(document.documentElement.outerHTML).not.toContain(key);
  for (const input of document.querySelectorAll("input, textarea")) {
    expect((input as HTMLInputElement).value).not.toContain(key);
  }
  expect(window.location.href).not.toContain(key);
  expect(JSON.stringify({ ...localStorage })).not.toContain(key);
  expect(JSON.stringify({ ...sessionStorage })).not.toContain(key);
  expect(document.cookie).not.toContain(key);
  for (const spy of consoleSpies) {
    expect(JSON.stringify(spy.mock.calls)).not.toContain(key);
  }
  // Nothing the query cache keeps holds it either.
  const cached = client
    .getQueryCache()
    .getAll()
    .map((q) => [q.queryKey, q.state.data]);
  const mutated = client
    .getMutationCache()
    .getAll()
    .map((m) => [m.state.variables, m.state.data, String(m.state.error)]);
  expect(JSON.stringify([cached, mutated])).not.toContain(key);
}

beforeEach(() => {
  world = {
    project,
    lanes: [laneDetail({ status: "at_gate", gates: [submittedGate()] })],
    ticket: {
      id: "t1",
      display_id: "HDN-1",
      project_id: "p",
      title: "A ticket",
      description: "What to do",
      acceptance_criteria: [],
      ticket_type: "feature",
      priority: "medium",
      status: "done",
      attempts: 1,
      closed_at: minutesAgo(30),
      created_at: minutesAgo(900),
      updated_at: minutesAgo(30),
    } as Ticket,
  };
  consoleSpies = (["log", "info", "warn", "error", "debug"] as const).map((m) =>
    vi.spyOn(console, m).mockImplementation(() => {}),
  );
  serve();
});

afterEach(() => {
  cleanup();
  forgetOwnerKey();
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("entering the owner key", () => {
  it("asks for the key when a decision is started without one, in a password field, and sends nothing yet", async () => {
    await openGate();
    expect(screen.queryByRole("status", { name: "Owner key", hidden: true })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Approve..." }));
    const prompt = await screen.findByRole("dialog", { name: "Enter the owner key" });
    expect(keyField().type).toBe("password");
    expect(keyField().autocomplete).toBe("off");
    // What holding the key means, in plain words.
    expect(prompt.textContent).toContain("kept in this tab's memory only and is never saved in the browser");
    expect(prompt.textContent).toContain("after 30 minutes without use");
    expect(prompt.textContent).toContain("sent only to this Hadron server, and only with the actions that need it");
    expect(prompt.textContent).toContain("On a shared computer");
    expect(decides()).toEqual([]);

    // Closing the prompt decides nothing and holds nothing.
    fireEvent.click(within(prompt).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(heldOwnerKey("p")).toBeUndefined();
    expect(server.calls.some((c) => keyOf(c) !== undefined)).toBe(false);
  });

  it("refuses a wrong key at entry with a clear message and does not keep it", async () => {
    await openGate();
    fireEvent.click(screen.getByRole("button", { name: "Approve..." }));
    enterKey(WRONG);

    expect((await screen.findByRole("alert")).textContent).toBe(
      "The server does not know this key. Check that all of it was pasted, and that it was not rotated or revoked.",
    );
    expect(heldOwnerKey("p")).toBeUndefined();
    expect(keyField().value).toBe("");
    expect(screen.queryByRole("status", { name: "Owner key", hidden: true })).toBeNull();
    expect(screen.queryByRole("dialog", { name: /gate HDN-L2-G1/ })).toBeNull();
    expect(decides()).toEqual([]);
    expectKeyNowhere(WRONG);
  });

  it("refuses an agent key at entry, naming it, and does not keep it", async () => {
    await openGate();
    fireEvent.click(screen.getByRole("button", { name: "Reject..." }));
    enterKey(AGENT);

    expect((await screen.findByRole("alert")).textContent).toBe(
      '"builder" is an agent key. Deciding a gate and the other owner-only actions take an owner key, and the server refuses an agent key for them.',
    );
    expect(heldOwnerKey("p")).toBeUndefined();
    expect(screen.queryByRole("status", { name: "Owner key", hidden: true })).toBeNull();
    expect(decides()).toEqual([]);
    expectKeyNowhere(AGENT);
  });

  it.each([
    [EXPIRED, "This key has expired, and the server refuses it (API key expired on 2026-12-01T00:00:00Z)."],
    [ELSEWHERE, "This key belongs to another project, not to this one."],
    [
      UNLISTED,
      "The server accepted the key but does not list it, so it could not be confirmed as an owner key. It was not kept.",
    ],
  ])("refuses an expired key, another project's and one the server does not list", async (key, message) => {
    await openGate();
    fireEvent.click(screen.getByRole("button", { name: "Approve..." }));
    enterKey(key);
    expect((await screen.findByRole("alert")).textContent).toBe(message);
    expect(heldOwnerKey("p")).toBeUndefined();
    expectKeyNowhere(key);
  });

  it.each([
    ["", "Enter the owner key."],
    ["my password", "That is not a Hadron API key: a key starts with hdn_proj_ and has no spaces. Nothing was sent."],
    ["hdn_proj_abc def", "That is not a Hadron API key: a key starts with hdn_proj_ and has no spaces. Nothing was sent."],
  ])("sends nothing for text that is not a key (%j)", async (text, message) => {
    await openGate();
    fireEvent.click(screen.getByRole("button", { name: "Approve..." }));
    enterKey(text);
    expect((await screen.findByRole("alert")).textContent).toBe(message);
    expect(server.calls.filter((c) => c.route.endsWith("/keys"))).toEqual([]);
    expect(server.calls.some((c) => keyOf(c) !== undefined)).toBe(false);
  });

  it("says so when the key cannot be checked, without repeating it", async () => {
    serve({ "GET /projects/{slug}/keys": () => refuse(500, "INTERNAL_ERROR", `could not read ${OWNER}`) });
    await openGate();
    fireEvent.click(screen.getByRole("button", { name: "Approve..." }));
    enterKey(OWNER);
    expect((await screen.findByRole("alert")).textContent).toBe(
      "The key could not be checked: could not read [the key]",
    );
    expect(heldOwnerKey("p")).toBeUndefined();
    expectKeyNowhere(OWNER);
  });

  it("accepts an owner key pasted with spaces around it, shows that one is held, and never shows the key", async () => {
    await openGate();
    await startDecision("Approve...", `  ${OWNER}\n`);

    const held = screen.getByRole("status", { name: "Owner key", hidden: true });
    expect(held.textContent).toContain("Owner key held: boss");
    expect(heldOwnerKey("p")).toEqual({ name: "boss", prefix: OWNER.slice(0, 17) });
    expect(screen.queryByRole("dialog", { name: "Enter the owner key" })).toBeNull();
    expectKeyNowhere(OWNER);
  });
});

describe("deciding a submitted gate", () => {
  it("restates the lane, the gate, the round and the checklist, then approves and shows the result without a reload", async () => {
    const panel = await openGate();
    expect(within(panel).getByText("This gate is waiting for the owner.")).toBeTruthy();
    const confirm = await startDecision("Approve...");

    expect(confirm.textContent).toContain("Approve gate HDN-L2-G1?");
    expect(confirm.textContent).toContain("Approving closes lane HDN-L2. An approved gate and a closed lane are final.");
    expect(confirm.textContent).toContain("HDN-L2 Lanes in the web UI");
    expect(confirm.textContent).toContain("HDN-L2-G1 Lanes pages are ready");
    expect(confirm.textContent).toMatch(/Round1, submitted by claude-coordinator 10 min ago/);
    expect(confirm.textContent).toContain("2 items: 1 done, 1 waived, 0 open.");
    expect(confirm.textContent).toContain("Check number 2 (No migration in this lane)");
    expect(confirm.textContent).toContain("Lets startHDN-L3 Telemetry");
    expect(confirm.textContent).toContain('The decision is sent with the owner key "boss".');
    expect(decides()).toEqual([]);

    // A comment is optional on an approval.
    fireEvent.click(within(confirm).getByRole("button", { name: "Approve gate" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(decides().map((c) => [c.path, c.body, keyOf(c)])).toEqual([
      ["/projects/p/gates/gate-1/decide", { decision: "approve" }, OWNER],
    ]);
    // The lane and its gate, as the server now has them.
    expect(await screen.findByRole("tab", { name: "Gate (approved)" })).toBeTruthy();
    const after = screen.getByRole("region", { name: /HDN-L2-G1/ });
    expect(after.textContent).toContain("approved by boss");
    expect(within(after).queryByRole("button", { name: "Approve..." })).toBeNull();
    expect(screen.getAllByText("closed").length).toBeGreaterThan(0);
    expect(server.refusals).toEqual([]);
    expectKeyNowhere(OWNER);
  });

  it("carries the comment of an approval", async () => {
    await openGate();
    const confirm = await startDecision("Approve...");
    fireEvent.change(within(confirm).getByLabelText("Comment (optional)"), { target: { value: "  Good work.  " } });
    fireEvent.click(within(confirm).getByRole("button", { name: "Approve gate" }));
    await waitFor(() => expect(decides()).toHaveLength(1));
    expect(decides()[0].body).toEqual({ decision: "approve", notes: "Good work." });
  });

  it("does not reject without a comment; with one it rejects and the lane is active again", async () => {
    await openGate();
    const confirm = await startDecision("Reject...");
    expect(confirm.textContent).toContain(
      "Rejecting returns lane HDN-L2 to active. The coordinator reads your comment, makes the changes and submits the gate again as round 2.",
    );
    expect(confirm.textContent).not.toContain("Lets start");

    const reject = within(confirm).getByRole("button", { name: "Reject gate" }) as HTMLButtonElement;
    expect(reject.disabled).toBe(true);
    expect(confirm.textContent).toContain("A rejection needs a comment.");
    fireEvent.click(reject);
    fireEvent.change(within(confirm).getByLabelText("What has to change (required)"), { target: { value: "   " } });
    expect(reject.disabled).toBe(true);
    expect(decides()).toEqual([]);

    fireEvent.change(within(confirm).getByLabelText("What has to change (required)"), {
      target: { value: "The log needs paging." },
    });
    expect(reject.disabled).toBe(false);
    fireEvent.click(reject);

    expect(await screen.findByRole("tab", { name: "Gate (rejected)" })).toBeTruthy();
    expect(decides().map((c) => [c.body, keyOf(c)])).toEqual([
      [{ decision: "reject", notes: "The log needs paging." }, OWNER],
    ]);
    const after = screen.getByRole("region", { name: /HDN-L2-G1/ });
    expect(after.textContent).toContain("rejected by boss");
    expect(after.textContent).toContain("The log needs paging.");
    // Nothing to decide until it is submitted again.
    expect(within(after).queryByRole("button", { name: "Reject..." })).toBeNull();
    expect(within(after).getByRole("note").textContent).toContain("can be decided again once the coordinator submits it again");
    expect(screen.getAllByText("active").length).toBeGreaterThan(0);
  });

  it("shows the server's refusal of an approval in full and leaves the gate as it was", async () => {
    world.approveRefusal =
      "gate HDN-L2-G1 cannot be approved while lane HDN-L2 has 1 open wave (HDN-L2-W3 planned) and 1 running deploy (HDN-L2-W1 to production); approving the gate closes the lane, so close or cancel the wave and finish the deploy first, or reject the gate with notes";
    await openGate();
    const confirm = await startDecision("Approve...");
    fireEvent.click(within(confirm).getByRole("button", { name: "Approve gate" }));

    const alert = await within(confirm).findByRole("alert");
    expect(alert.textContent).toBe("The gate was not approved. The server said:" + world.approveRefusal);
    // The dialog stays, the gate is still with the owner, the key is still held.
    expect(screen.getByRole("tab", { name: "Gate (awaiting owner)", hidden: true })).toBeTruthy();
    expect(heldOwnerKey("p")).toBeDefined();
    // The owner can reject from here after cancelling.
    fireEvent.click(within(confirm).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    fireEvent.click(screen.getByRole("button", { name: "Reject..." }));
    const again = await screen.findByRole("dialog", { name: "Reject gate HDN-L2-G1?" });
    expect(within(again).queryByRole("alert")).toBeNull();
  });

  it("lists the items still open when the gate has any", async () => {
    world.lanes = [
      laneDetail({ status: "at_gate", gates: [submittedGate({ open_items: 1, items: [gateItem(7)], unblocks: [] })] }),
    ];
    await openGate();
    const confirm = await startDecision("Approve...");
    expect(confirm.textContent).toContain("1 item: 0 done, 0 waived, 1 open.");
    expect(confirm.textContent).toContain("Still open:Check number 7");
  });

  it("forgets a key the server stops accepting, says so, and asks for one again", async () => {
    await openGate();
    const confirm = await startDecision("Approve...");
    // The key is revoked on the server while the dialog is open.
    serve({ "POST /projects/{slug}/gates/{gateID}/decide": () => refuse(401, "UNAUTHORIZED", "invalid API key") });
    fireEvent.click(within(confirm).getByRole("button", { name: "Approve gate" }));

    const alert = await within(confirm).findByRole("alert");
    expect(alert.textContent).toContain(
      "The server no longer accepts the owner key (invalid API key). The key was forgotten: enter an owner key and try again.",
    );
    expect(heldOwnerKey("p")).toBeUndefined();
    expect(screen.queryByRole("status", { name: "Owner key", hidden: true })).toBeNull();
    expect(confirm.textContent).toContain("No owner key is held now. Enter it to decide.");
    expect(within(confirm).queryByRole("button", { name: "Approve gate" })).toBeNull();

    serve();
    fireEvent.click(within(confirm).getByRole("button", { name: "Enter the owner key" }));
    enterKey(OWNER);
    fireEvent.click(await within(confirm).findByRole("button", { name: "Approve gate" }));
    expect(await screen.findByRole("tab", { name: "Gate (approved)" })).toBeTruthy();
    expectKeyNowhere(OWNER);
  });

  it("offers no decision on a gate that is not submitted, and says why", async () => {
    world.lanes = [laneDetail({ gates: [gate({ status: "open" })] })];
    const open = await openGate();
    expect(within(open).queryByRole("button", { name: /Approve|Reject/ })).toBeNull();
    expect(within(open).getByRole("note").textContent).toBe(
      "Nothing to decide yet: the owner approves or rejects this gate once the coordinator has submitted it.",
    );
    cleanup();

    world.lanes = [
      laneDetail({
        status: "closed",
        gates: [submittedGate({ status: "approved", decided_by: "boss", decided_at: minutesAgo(1) })],
      }),
    ];
    const approved = await openGate();
    expect(within(approved).queryByRole("button", { name: /Approve|Reject/ })).toBeNull();
    expect(within(approved).queryByRole("note")).toBeNull();
  });

  it("is refused by the server, whatever the page does, without an owner key", async () => {
    // The API client sends nothing when no key is held.
    await expect(gates.decide("p", "gate-1", { decision: "approve" })).rejects.toBeInstanceOf(OwnerKeyNeededError);
    expect(decides()).toEqual([]);
    // And the stand-in, like the server, refuses a decision that carries none.
    const res = await fetch("/api/v1/projects/p/gates/gate-1/decide", {
      method: "POST",
      body: JSON.stringify({ decision: "approve" }),
    });
    expect(res.status).toBe(403);
    expect(world.lanes[0].gates![0].status).toBe("submitted");
  });
});

describe("holding and forgetting the key", () => {
  it("sends the key with the check and the owner-only requests and with no other request", async () => {
    await openGate();
    const confirm = await startDecision("Approve...");
    fireEvent.click(within(confirm).getByRole("button", { name: "Approve gate" }));
    expect(await screen.findByRole("tab", { name: "Gate (approved)" })).toBeTruthy();
    // The page goes on reading with a key held: tabs, refetches, the list.
    await act(() => client.invalidateQueries());
    await waitFor(() => expect(client.isFetching()).toBe(0));

    const keyed = server.calls.filter((c) => keyOf(c) !== undefined);
    expect(keyed.map((c) => `${c.method} ${c.path}`)).toEqual([
      "GET /projects/p/keys",
      "POST /projects/p/gates/gate-1/decide",
    ]);
    expect(keyed.every((c) => keyOf(c) === OWNER)).toBe(true);
    const unkeyed = server.calls.filter((c) => keyOf(c) === undefined);
    expect(unkeyed.length).toBeGreaterThan(5);
    // The key is in a header only: never in an address or a body.
    for (const call of server.calls) {
      expect(call.path + "?" + call.query.toString() + JSON.stringify(call.body ?? "")).not.toContain(OWNER);
    }
    // Every request went to the page's own origin.
    const fetched = vi.mocked(fetch).mock.calls.map(([input]) => String(input));
    expect(fetched.every((url) => url.startsWith("/api/v1/") || url === "/build.json")).toBe(true);
    expectKeyNowhere(OWNER);
  });

  it("forgets the key when asked, and asks for it again at the next decision", async () => {
    await openGate();
    const confirm = await startDecision("Approve...");
    fireEvent.click(within(confirm).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    // With a key held the next decision does not ask.
    fireEvent.click(screen.getByRole("button", { name: "Reject..." }));
    fireEvent.click(within(await screen.findByRole("dialog", { name: /Reject gate/ })).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    fireEvent.click(within(screen.getByRole("status", { name: "Owner key", hidden: true })).getByRole("button", { name: "Forget the key" }));
    expect(screen.queryByRole("status", { name: "Owner key", hidden: true })).toBeNull();
    expect(heldOwnerKey("p")).toBeUndefined();

    fireEvent.click(screen.getByRole("button", { name: "Approve..." }));
    expect(await screen.findByRole("dialog", { name: "Enter the owner key" })).toBeTruthy();
    expect(decides()).toEqual([]);
  });

  it("holds nothing after a reload: the key is in the page's memory and nowhere else", async () => {
    await openGate();
    await startDecision("Approve...");
    expect(heldOwnerKey("p")).toBeDefined();
    // Not in storage, a cookie, the address or the page.
    expectKeyNowhere(OWNER);
    cleanup();

    // A reload runs the page's modules afresh.
    vi.resetModules();
    const reloaded = await import("@/lib/owner-key");
    expect(reloaded.heldOwnerKey("p")).toBeUndefined();
    const api = await import("@/lib/api");
    await expect(api.gates.decide("p", "gate-1", { decision: "approve" })).rejects.toMatchObject({
      name: "OwnerKeyNeededError",
    });
    expect(decides()).toEqual([]);
  });

  it("forgets the key when the page is left, so a page restored from the browser's cache holds none", async () => {
    await openGate();
    await startDecision("Approve...");
    expect(heldOwnerKey("p")).toBeDefined();
    act(() => {
      window.dispatchEvent(new Event("pagehide"));
    });
    expect(heldOwnerKey("p")).toBeUndefined();
    expect(screen.queryByRole("status", { name: "Owner key", hidden: true })).toBeNull();
  });

  it("forgets the key after 30 minutes without use, counted from its last use", () => {
    vi.useFakeTimers();
    holdOwnerKey("p", OWNER, { name: "boss", prefix: OWNER.slice(0, 17) });
    holdOwnerKey("q", AGENT, { name: "other", prefix: AGENT.slice(0, 17) });

    vi.advanceTimersByTime(OWNER_KEY_IDLE_MS - 1000);
    expect(ownerKeySecret("p")).toBe(OWNER);
    vi.advanceTimersByTime(1000);
    // q went unused for the whole time; p was used a second ago.
    expect(heldOwnerKey("q")).toBeUndefined();
    expect(heldOwnerKey("p")).toBeDefined();
    vi.advanceTimersByTime(OWNER_KEY_IDLE_MS);
    expect(heldOwnerKey("p")).toBeUndefined();
    expect(ownerKeySecret("p")).toBeUndefined();
  });

  it("keeps a key to its own project", async () => {
    holdOwnerKey("p", OWNER, { name: "boss", prefix: OWNER.slice(0, 17) });
    expect(ownerKeySecret("q")).toBeUndefined();
    await expect(gates.decide("q", "gate-9", { decision: "approve" })).rejects.toBeInstanceOf(OwnerKeyNeededError);
    expect(server.calls.some((c) => keyOf(c) !== undefined)).toBe(false);
  });

  it("is read by the API client and by no other module", () => {
    // Every source file of the UI that is not a test, as text.
    const sources = import.meta.glob<string>(["/src/**/*.{ts,tsx}", "!/src/**/*.test.{ts,tsx}", "!/src/test/**"], {
      query: "?raw",
      import: "default",
      eager: true,
    });
    expect(Object.keys(sources).length).toBeGreaterThan(50);
    const users = Object.entries(sources)
      .filter(([, text]) => /\b(ownerKeySecret|holdOwnerKey)\b/.test(text))
      .map(([path]) => path);
    expect(users.sort()).toEqual(["/src/lib/api.ts", "/src/lib/owner-key.ts"]);
    // The module that holds the key stores it nowhere and prints nothing.
    const holder = sources["/src/lib/owner-key.ts"].replace(/^\s*\/\/.*$/gm, "");
    expect(holder).not.toMatch(/localStorage|sessionStorage|document\.cookie|console\.|indexedDB/);
  });
});

describe("the in-app docs", () => {
  it("tell the owner how to approve a gate and how the key is held", () => {
    expect(lanesDoc).toContain("## Approving a gate");
    expect(lanesDoc).toContain("Choose **Approve** or **Reject**");
    expect(lanesDoc).toContain("held **in this tab's memory only**");
    expect(lanesDoc).toContain("**Forget the key**");
  });
});

describe("gates awaiting the owner", () => {
  it("lists them on the Lanes page, the longest wait first, with a link to where each is decided", async () => {
    world.lanes = [
      laneDetail({ status: "at_gate", gates: [submittedGate()] }),
      laneDetail({
        id: "lane-4",
        number: 4,
        display_id: "HDN-L4",
        name: "Exports",
        status: "at_gate",
        gates: [
          submittedGate({
            id: "gate-4",
            lane_id: "lane-4",
            display_id: "HDN-L4-G1",
            lane_display_id: "HDN-L4",
            title: "Exports are ready",
            round: 2,
            submitted_by: "",
            submitted_at: minutesAgo(90),
          }),
        ],
      }),
      laneDetail({ id: "lane-5", number: 5, display_id: "HDN-L5", name: "Quiet", gates: [gate()] }),
    ];
    renderAt("/projects/p/lanes");

    const waiting = await screen.findByRole("region", { name: /Awaiting the owner/ });
    await waitFor(() => expect(within(waiting).getAllByRole("listitem")).toHaveLength(2));
    expect(waiting.textContent).toContain("2 gates");
    const rows = within(waiting).getAllByRole("listitem").map((li) => li.textContent);
    expect(rows[0]).toMatch(/HDN-L4-G1 Exports are ready.*lane HDN-L4 Exports, round 2, submitted by an unnamed agent 1 h 30 min ago/);
    expect(rows[1]).toMatch(/HDN-L2-G1 Lanes pages are ready.*round 1, submitted by claude-coordinator 10 min ago/);
    expect(within(waiting).getByRole("link", { name: /HDN-L4-G1/ }).getAttribute("href")).toBe(
      "/projects/p/lanes/HDN-L4?tab=gate",
    );
    expect(within(waiting).getByRole("link", { name: "How to approve a gate" }).getAttribute("href")).toBe("/docs/lanes");
    // And counted on the Lanes tab of the project.
    expect(await screen.findByLabelText("2 gates awaiting the owner")).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });

  it("shows no list and no count when no gate waits", async () => {
    world.lanes = [laneDetail()];
    renderAt("/projects/p/lanes");
    expect(await screen.findByRole("article", { name: /HDN-L2/ })).toBeTruthy();
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(screen.queryByRole("region", { name: /Awaiting the owner/ })).toBeNull();
    expect(screen.queryByLabelText(/awaiting the owner/)).toBeNull();
  });

  it("counts one gate in the singular", async () => {
    renderAt("/projects/p/lanes");
    const waiting = await screen.findByRole("region", { name: /Awaiting the owner/ });
    expect(waiting.textContent).toContain("1 gate");
    expect(await screen.findByLabelText("1 gate awaiting the owner")).toBeTruthy();
  });
});

describe("the other owner-only actions", () => {
  it("changes a lane's agent cap with the owner key and shows the new cap", async () => {
    world.lanes = [laneDetail()];
    renderAt("/projects/p/lanes/HDN-L2");
    fireEvent.click(await screen.findByRole("button", { name: "Change the agent cap of lane HDN-L2" }));
    enterKey(OWNER);

    const field = (await screen.findByLabelText("Agent cap of lane HDN-L2")) as HTMLInputElement;
    expect(field.value).toBe("3");
    const save = screen.getByRole("button", { name: "Save cap" }) as HTMLButtonElement;
    // The cap it has already, and text that is not a whole number, are not sent.
    expect(save.disabled).toBe(true);
    fireEvent.change(field, { target: { value: "2.5" } });
    expect(save.disabled).toBe(true);
    fireEvent.submit(field.form!);
    fireEvent.change(field, { target: { value: "5" } });
    fireEvent.click(save);

    await waitFor(() => expect(screen.queryByLabelText("Agent cap of lane HDN-L2")).toBeNull());
    const patch = server.calls.filter((c) => c.method === "PATCH");
    expect(patch.map((c) => [c.path, c.body, keyOf(c)])).toEqual([
      ["/projects/p/lanes/lane-2", { agent_cap: 5 }, OWNER],
    ]);
    await waitFor(() => expect(world.lanes[0].agent_cap).toBe(5));
    expect(await screen.findByText("5", { selector: "span.tabular-nums" })).toBeTruthy();
    expect(server.refusals).toEqual([]);
    expectKeyNowhere(OWNER);
  });

  it("offers no cap change on a closed lane", async () => {
    world.lanes = [laneDetail({ status: "closed" })];
    renderAt("/projects/p/lanes/HDN-L2");
    expect(await screen.findByRole("tab", { name: "Plan" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Change the agent cap/ })).toBeNull();
  });

  it("changes the default agent cap in Project Settings with the owner key, and shows a refusal", async () => {
    renderAt("/projects/p/lanes");
    fireEvent.click(await screen.findByRole("button", { name: "Project settings" }));
    fireEvent.click(await screen.findByRole("button", { name: "Change the agent cap of new lanes" }));
    enterKey(OWNER);

    const field = (await screen.findByLabelText("Agent cap of new lanes")) as HTMLInputElement;
    fireEvent.change(field, { target: { value: "500" } });
    fireEvent.click(screen.getByRole("button", { name: "Save cap" }));
    expect((await screen.findByRole("alert")).textContent).toBe(
      "settings.default_agent_cap: expected 1 to 100, got 500",
    );

    fireEvent.change(field, { target: { value: "4" } });
    fireEvent.click(screen.getByRole("button", { name: "Save cap" }));
    await waitFor(() => expect(world.project.settings?.default_agent_cap).toBe(4));
    await waitFor(() => expect(screen.queryByLabelText("Agent cap of new lanes")).toBeNull());
    const patches = server.calls.filter((c) => c.method === "PATCH");
    expect(patches.map((c) => [c.path, c.body, keyOf(c)])).toEqual([
      ["/projects/p", { settings: { default_agent_cap: 500 } }, OWNER],
      ["/projects/p", { settings: { default_agent_cap: 4 } }, OWNER],
    ]);

    // Cancel leaves the cap alone.
    fireEvent.click(screen.getByRole("button", { name: "Change the agent cap of new lanes" }));
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(screen.queryByLabelText("Agent cap of new lanes")).toBeNull();
    expect(server.calls.filter((c) => c.method === "PATCH")).toHaveLength(2);
    expectKeyNowhere(OWNER);
  });

  it("reopens a closed ticket with the owner key and a reason", async () => {
    renderAt("/projects/p/tickets/HDN-1");
    fireEvent.click(await screen.findByRole("button", { name: "Reopen..." }));
    enterKey(OWNER);

    const dialog = await screen.findByRole("dialog", { name: "Reopen HDN-1?" });
    const reopen = within(dialog).getByRole("button", { name: "Reopen ticket" }) as HTMLButtonElement;
    expect(reopen.disabled).toBe(true);

    fireEvent.change(within(dialog).getByLabelText("Reason (required)"), { target: { value: "refuse me" } });
    fireEvent.click(reopen);
    expect((await within(dialog).findByRole("alert")).textContent).toBe(
      "ticket HDN-1 was deleted and cannot be reopened",
    );

    fireEvent.change(within(dialog).getByLabelText("Reason (required)"), { target: { value: " Not finished " } });
    fireEvent.click(reopen);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    const posts = server.calls.filter((c) => c.method === "POST");
    expect(posts.map((c) => [c.path, c.body, keyOf(c)])).toEqual([
      ["/projects/p/tickets/t1/reopen", { reason: "refuse me" }, OWNER],
      ["/projects/p/tickets/t1/reopen", { reason: "Not finished" }, OWNER],
    ]);
    // The ticket is open again: the notice is gone.
    await waitFor(() => expect(screen.queryByRole("button", { name: "Reopen..." })).toBeNull());
    expect(server.refusals).toEqual([]);
    expectKeyNowhere(OWNER);
  });

  it("refuses an agent key for a reopen at entry, and can be left closed", async () => {
    renderAt("/projects/p/tickets/HDN-1");
    fireEvent.click(await screen.findByRole("button", { name: "Reopen..." }));
    enterKey(AGENT);
    expect((await screen.findByRole("alert")).textContent).toContain('"builder" is an agent key.');
    expect(screen.queryByRole("dialog", { name: "Reopen HDN-1?" })).toBeNull();
    expect(server.calls.filter((c) => c.method === "POST")).toEqual([]);

    enterKey(OWNER);
    const dialog = await screen.findByRole("dialog", { name: "Reopen HDN-1?" });
    // The key is forgotten while the dialog is open: it asks for it again.
    act(() => forgetOwnerKey("p"));
    fireEvent.click(within(dialog).getByRole("button", { name: "Enter the owner key" }));
    enterKey(OWNER);
    fireEvent.click(await within(dialog).findByRole("button", { name: "Keep closed" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(world.ticket.status).toBe("done");
    for (const key of everyKey) expectKeyNowhere(key);
  });
});
