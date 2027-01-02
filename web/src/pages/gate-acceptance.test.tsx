// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { refuse, strictServer, type Call } from "@/test/strict-server";
import { acceptance, acceptanceItem, gate, laneDetail, minutesAgo } from "@/test/lane-fixtures";
import { forgetOwnerKey } from "@/lib/owner-key";
import { session } from "@/lib/session";
import type { AcceptanceItem, AcceptanceMark, AcceptanceMarkRequest, Gate, Project, ProjectRole } from "@/lib/types";
import { LaneDetailPage } from "./lane-detail";
import { ProjectLayout } from "./project-layout";

// The user acceptance list on the gate page, with the real page, hooks and
// API client against the strict stand-in for the server.

// Made up for these tests; it opens nothing.
const OWNER = "hdn_proj_ownerAAA_made-up-for-the-tests_0a";

let server: ReturnType<typeof strictServer>;
let current: Gate;
let refusal: ReturnType<typeof refuse> | undefined;

const marked = (result: AcceptanceMark["result"], over: Partial<AcceptanceMark> = {}): AcceptanceMark => ({
  submission: 2, result, marked_by: "Ada", marked_at: minutesAgo(3), ...over,
});

function open(role: ProjectRole | null, items: AcceptanceItem[], over: Partial<Gate> = {}) {
  current = gate({
    status: "submitted", round: 1, submission: 2, evidence: "Checked.", submitted_by: "lead",
    submitted_at: minutesAgo(5), acceptance: acceptance(...items), ...over,
  });
  const project: Project = {
    id: "p", name: "Demo", slug: "p", code: "HDN", default_branch: "main", settings: { default_agent_cap: 3 },
    created_at: minutesAgo(9), updated_at: minutesAgo(9), ...(role ? { your_role: role } : {}),
  };
  const change = (id: string, mark?: AcceptanceMark) => {
    current = { ...current, acceptance: acceptance(...current.acceptance.items.map((i) => (i.id === id ? { ...i, mark } : i))) };
    return current.acceptance.items.find((i) => i.id === id)!;
  };
  server = strictServer({
    "GET /me": {
      sign_in: "optional",
      ...(role ? { user: { id: "u", email: "ada@example.com", display_name: "Ada", site_role: "user" } } : {}),
    },
    "GET /projects/{slug}": project,
    "GET /projects/{slug}/keys": [
      { id: "k1", project_id: "p", name: "boss", key_prefix: OWNER.slice(0, 17), role: "owner", tool_set: "core", created_at: minutesAgo(9) },
    ],
    "GET /projects/{slug}/lanes/{laneID}": () => laneDetail({ status: "at_gate", gates: [current] }),
    "PUT /projects/{slug}/gate-acceptance/{acceptanceID}/mark": ({ params, body }: Call) => {
      if (refusal) return refusal;
      const { submission, result, note } = body as AcceptanceMarkRequest;
      return change(params.acceptanceID, marked(result, { submission, note }));
    },
    "DELETE /projects/{slug}/gate-acceptance/{acceptanceID}/mark": ({ params }: Call) => change(params.acceptanceID),
    "POST /projects/{slug}/gates/{gateID}/decide": () => current,
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={["/projects/p/lanes/HDN-L2?tab=gate"]}>
        <Routes>
          <Route path="/projects/:slug" element={<ProjectLayout />}>
            <Route path="lanes/:laneId" element={<LaneDetailPage />} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const list = () => screen.findByRole("region", { name: "User acceptance" });
const buttons = (name: string) => screen.queryAllByRole("button", { name });
const marks = () => server.calls.filter((c) => c.route.endsWith("/mark"));
const approve = () => screen.getByRole("button", { name: "Approve..." }) as HTMLButtonElement;

beforeEach(() => {
  refusal = undefined;
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  session.reset();
  forgetOwnerKey();
  vi.unstubAllGlobals();
});

describe("trying a gate's list", () => {
  it("holds Approve back until every item is marked", async () => {
    open("admin", [
      acceptanceItem(1, { url: "https://app.example.com/a", source_ticket_id: "t1", source_ticket_display_id: "HDN-1" }),
      acceptanceItem(2),
    ]);
    const region = await list();
    expect(within(region).getByRole("status").textContent).toBe("0 of 2 passed, 2 not tried.");
    const link = within(region).getByRole("link", { name: /Open the page/ });
    expect(link.getAttribute("href")).toBe("https://app.example.com/a");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
    expect(within(region).getByRole("link", { name: /HDN-1/ })).toBeTruthy();
    expect(approve().disabled).toBe(true);
    expect(screen.getByText("Approving waits for the user acceptance list: 2 items not tried yet.")).toBeTruthy();

    fireEvent.click(buttons("Pass")[0]);
    await screen.findByText("1 of 2 passed, 1 not tried.");
    expect(marks()[0].body).toEqual({ submission: 2, result: "passed" });
    expect(approve().disabled).toBe(true);
    fireEvent.click(buttons("Pass")[1]);
    await screen.findByText("2 of 2 passed.");
    await waitFor(() => expect(approve().disabled).toBe(false));
    expect(screen.queryByText(/Approving waits/)).toBeNull();

    fireEvent.click(buttons("Clear")[0]);
    await screen.findByText("1 of 2 passed, 1 not tried.");
    expect(marks().at(-1)!.method).toBe("DELETE");
    expect(approve().disabled).toBe(true);
  });

  it("asks what went wrong, and starts the rejection with it", async () => {
    open("admin", [acceptanceItem(1)]);
    await list();
    fireEvent.click(buttons("Fail...")[0]);
    const note = screen.getByLabelText("What went wrong?");
    expect((screen.getByRole("button", { name: "Save as failed" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(note, { target: { value: "  The page is blank " } });
    fireEvent.click(screen.getByRole("button", { name: "Save as failed" }));
    await screen.findByText("0 of 1 passed, 1 failed.");
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("group", { name: /Step 1/ })));
    expect(marks()[0].body).toEqual({ submission: 2, result: "failed", note: "The page is blank" });
    expect(screen.getByText("Approving waits for the user acceptance list: 1 item failed.")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Reject..." }));
    const dialog = await screen.findByRole("dialog", { name: /Reject gate/ });
    expect((within(dialog).getByRole("textbox") as HTMLTextAreaElement).value).toBe(
      "User acceptance failed:\n- Step 1: The page is blank",
    );
  });

  it("names what was skipped before it is approved", async () => {
    open("admin", [acceptanceItem(1, { mark: marked("passed") }), acceptanceItem(2)]);
    await list();
    fireEvent.click(buttons("Skip...")[1]);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(document.activeElement).toBe(screen.getByRole("group", { name: /Step 2/ }));
    expect(marks()).toHaveLength(0);
    fireEvent.click(buttons("Skip...")[1]);
    fireEvent.change(screen.getByLabelText("Why can it not be tried?"), { target: { value: "No test card" } });
    fireEvent.click(screen.getByRole("button", { name: "Save as skipped" }));
    await screen.findByText("1 of 2 passed, 1 skipped.");
    await waitFor(() => expect(approve().disabled).toBe(false));
    fireEvent.click(approve());
    const dialog = await screen.findByRole("dialog", { name: /Approve gate/ });
    expect(within(dialog).getByText("Skipped, so nobody tried them:")).toBeTruthy();
    expect(within(dialog).getByText("(No test card)")).toBeTruthy();
  });

  it("says why a mark was not saved, and keeps what was written", async () => {
    refusal = refuse(409, "SUBMISSION_CHANGED", "the gate was submitted again");
    open("contributor", [acceptanceItem(1)]);
    await list();
    fireEvent.click(buttons("Fail...")[0]);
    fireEvent.change(screen.getByLabelText("What went wrong?"), { target: { value: "Blank" } });
    fireEvent.click(screen.getByRole("button", { name: "Save as failed" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Not saved. the gate was submitted again");
    expect((screen.getByLabelText("What went wrong?") as HTMLTextAreaElement).value).toBe("Blank");
  });
});

describe("who marks", () => {
  it("lets a Contributor pass and fail, and not skip or approve", async () => {
    open("contributor", [acceptanceItem(1)]);
    await list();
    expect(buttons("Pass")).toHaveLength(1);
    expect(buttons("Fail...")).toHaveLength(1);
    expect(buttons("Skip...")).toHaveLength(0);
    expect(buttons("Approve...")).toHaveLength(0);
  });

  it("shows a Viewer the list and no buttons", async () => {
    open("viewer", [acceptanceItem(1, { mark: marked("failed", { note: "Blank" }) })]);
    const region = await list();
    expect(within(region).getByText("Blank")).toBeTruthy();
    expect(within(region).queryAllByRole("button")).toHaveLength(0);
  });

  it("asks for the owner key when nobody is signed in, and sends it with the mark", async () => {
    open(null, [acceptanceItem(1)]);
    await list();
    fireEvent.click(buttons("Pass")[0]);
    fireEvent.change(await screen.findByLabelText("Owner key"), { target: { value: OWNER } });
    expect(marks()).toHaveLength(0);
    fireEvent.click(screen.getByRole("button", { name: "Use this key" }));
    await screen.findByText("1 of 1 passed.");
    expect(marks()[0].headers["x-api-key"]).toBe(OWNER);
  });
});

describe("a gate that is not submitted", () => {
  it("shows what failed last time, and takes no marks", async () => {
    open("admin", [acceptanceItem(1, { mark: marked("failed", { note: "Blank page" }) })], { status: "rejected" });
    const region = await list();
    expect(within(region).getByText("Last time:")).toBeTruthy();
    expect(within(region).getByText("Blank page")).toBeTruthy();
    expect(within(region).getByRole("status").textContent).toBe("1 to try once the gate is submitted.");
    expect(within(region).queryAllByRole("button")).toHaveLength(0);
  });

  it("shows the last result beside an item that is to be tried again", async () => {
    open("admin", [acceptanceItem(1, { previous: marked("failed", { submission: 1, note: "Blank page" }) })]);
    const region = await list();
    expect(within(region).getByText("Last time:")).toBeTruthy();
    expect(within(region).getByRole("status").textContent).toBe("0 of 1 passed, 1 not tried.");
  });

  it("shows no list, and holds nothing back, when a gate has none", async () => {
    open("admin", []);
    expect((await screen.findByRole("button", { name: "Approve..." }) as HTMLButtonElement).disabled).toBe(false);
    expect(screen.queryByRole("region", { name: "User acceptance" })).toBeNull();
  });

  it("does not link an address that is not a web page", async () => {
    open("admin", [acceptanceItem(1, { url: "javascript:void(0)" })]);
    const region = await list();
    expect(within(region).queryByRole("link")).toBeNull();
  });
});

describe("what a gate needs of the benchmarks", () => {
  const none = { environment: "production", version: "abc1234", missing: [], flagged: [] };
  it("holds Approve back while one is worse, and says where to accept it", async () => {
    open("admin", [], {
      benchmarks: { ...none, flagged: [
        { display_id: "HDN-B1", name: "Read one ticket", environment: "production", worse: true, over_target: true, decision_key: "HDN-B1-F1", ticket_display_id: "HDN-7" },
        { display_id: "HDN-B2", name: "Script", environment: "ci", worse: false, over_target: true },
      ] },
    });
    expect(await screen.findByText("HDN-B1 Read one ticket: worse and over target in production, decision HDN-B1-F1, ticket HDN-7")).toBeTruthy();
    expect(screen.getByText("HDN-B2 Script: over target in ci. Nobody was asked yet: the next run there, or a change to the benchmark, asks")).toBeTruthy();
    expect(approve().disabled).toBe(true);
    expect(document.getElementById(approve().getAttribute("aria-describedby")!)!.textContent).toContain("Decisions tab");
  });
  it("asks why a gate is approved without results, and sends it", async () => {
    open("admin", [], {
      benchmarks: { ...none, missing: [{ display_id: "HDN-B1", name: "Read one ticket", error: "no login" }, { display_id: "HDN-B2", name: "Script" }] },
    });
    fireEvent.click(await screen.findByRole("button", { name: "Approve..." }));
    const dialog = await screen.findByRole("dialog", { name: /Approve gate/ });
    expect(within(dialog).getByText(/no result in production for version abc1234/)).toBeTruthy();
    expect(within(dialog).getByText("(failed: no login)")).toBeTruthy();
    const send = within(dialog).getByRole("button", { name: "Approve gate" }) as HTMLButtonElement;
    expect(send.disabled).toBe(true);
    fireEvent.change(within(dialog).getByLabelText("Why approve without them (required)"), { target: { value: " documents only " } });
    fireEvent.click(send);
    await waitFor(() => expect(server.calls.some((c) => c.route.endsWith("/decide"))).toBe(true));
    expect(server.calls.find((c) => c.route.endsWith("/decide"))!.body).toEqual({ decision: "approve", without_results: "documents only" });
  });
  it("asks a rejection for no such reason, and shows the one that was kept", async () => {
    open("admin", [], { benchmarks: { environment: "production", missing: [{ display_id: "HDN-B1", name: "Read one ticket" }], flagged: [] } });
    fireEvent.click(await screen.findByRole("button", { name: "Reject..." }));
    expect(screen.queryByLabelText("Why approve without them (required)")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    fireEvent.click(screen.getByRole("button", { name: "Approve..." }));
    expect(await screen.findByText(/for this gate, which names no version/)).toBeTruthy();
    cleanup();
    open("admin", [], { status: "approved", decided_by: "Ada", decided_at: minutesAgo(1), approved_without_results: "documents only" });
    expect(await screen.findByText(/Without benchmark results for its version: documents only/)).toBeTruthy();
  });
});
