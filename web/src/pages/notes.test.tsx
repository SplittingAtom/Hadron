// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { forgetOwnerKey } from "@/lib/owner-key";
import { session } from "@/lib/session";
import { note, noteVersion } from "@/test/note-fixtures";
import { refuse, strictServer, type Answer, type Call } from "@/test/strict-server";
import type { Note, NoteUpdateRequest, ProjectSettings } from "@/lib/types";
import { NotesPage } from "./notes";
import { ProjectLayout } from "./project-layout";

// The notes the stand-in server has. It changes them as the real one does.
let stored: Note[];
beforeEach(() => {
  stored = [
    note(1, { title: "Queue order", body: "The queue keeps the order of one receiver." }),
    note(2, { status: "accepted", pinned: true, version: 3, updated_by: "lead" }),
    note(3, { status: "accepted", out_of_date: true, type: "plan", review_on: "2026-12-10" }),
    note(4, { status: "removed", removal_reason: "duplicate" }),
  ];
});
afterEach(() => {
  cleanup();
  forgetOwnerKey();
  session.reset();
  vi.unstubAllGlobals();
});

const find = (call: Call) => stored.find((n) => n.id === call.params.memoryID)!;

function change(call: Call, to: Partial<Note>) {
  const now = find(call);
  const sent = (call.body as { version?: number } | undefined)?.version;
  if (sent !== undefined && sent !== now.version) {
    return refuse(409, "NOTE_CHANGED", `note ${now.display_id} is at version ${now.version}`);
  }
  const next = { ...now, ...to, version: now.version + 1, updated_by: "me" };
  stored = stored.map((n) => (n === now ? next : n));
  return next;
}

/** Somebody else changes a note behind the page's back. */
function elsewhere(id: string, to: Partial<Note>) {
  stored = stored.map((n) => (n.id === id ? { ...n, updated_by: "Bea", version: n.version + 1, ...to } : n));
}

function open(address = "notes", settings: ProjectSettings = { coordinator_notes: true }, answers: Record<string, Answer> = {}) {
  const item = "/projects/{slug}/memories/{memoryID}";
  const server = strictServer({
    "GET /projects/{slug}": { id: "p", name: "Demo", slug: "p", code: "HDN", default_branch: "main", settings, created_at: "", updated_at: "" },
    "GET /projects/{slug}/memories": ({ query }: Call) =>
      stored.filter(
        (n) => (query.get("status") ? n.status === query.get("status") : n.status !== "removed") && (!query.get("out_of_date") || n.out_of_date),
      ),
    "GET /projects/{slug}/memories/counts": () => ({
      unreviewed: stored.filter((n) => n.status === "unreviewed").length,
      accepted: stored.filter((n) => n.status === "accepted").length,
      removed: stored.filter((n) => n.status === "removed").length,
      pinned: 1,
      out_of_date: 1,
    }),
    [`GET ${item}`]: (call: Call) => find(call),
    [`GET ${item}/history`]: (call: Call) => [
      noteVersion(find(call), { version: 3, change: "removed", changed_by: "lead", as_coordinator: true, removal_reason: "other" }),
      noteVersion(find(call), { version: 2, change: "edited", changed_by: "lead" }),
      noteVersion(find(call), { version: 1, body: "What it said first." }),
    ],
    [`PATCH ${item}`]: (call: Call) => {
      const to = { ...(call.body as NoteUpdateRequest), status: "accepted" as const };
      return find(call).status === "removed" ? refuse(409, "DELETED", "the note was removed") : change(call, to);
    },
    [`POST ${item}/accept`]: (call: Call) => change(call, { status: "accepted" }),
    [`POST ${item}/pin`]: (call: Call) => change(call, { pinned: true }),
    [`POST ${item}/unpin`]: (call: Call) => change(call, { pinned: false }),
    [`POST ${item}/restore`]: (call: Call) => change(call, { status: "accepted", removal_reason: undefined }),
    [`DELETE ${item}`]: (call: Call) => change(call, { status: "removed", pinned: false }),
    [`POST ${item}/erase`]: (call: Call) => {
      stored = stored.filter((n) => n.id !== call.params.memoryID);
      return {};
    },
    ...answers,
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[`/projects/p/${address}`]}>
        <Routes>
          <Route path="/projects/:slug" element={<ProjectLayout />}>
            <Route path="notes" element={<NotesPage />} />
            <Route path="decisions" element={<p>Another page</p>} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

const card = async (number: number) => within(await screen.findByRole("article", { name: `Note HDN-N${number}` }));
const shown = () => screen.queryAllByRole("article").map((a) => a.getAttribute("aria-label")!.replace("Note HDN-", ""));
const press = async (name: string) => fireEvent.click(await screen.findByRole("button", { name }));
const text = (label: string) => screen.getByLabelText(label) as HTMLInputElement;
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const changes = (server: ReturnType<typeof strictServer>) =>
  server.calls.filter((c) => c.method !== "GET").map((c) => [c.method, c.path.replace("/projects/p/memories", ""), c.body]);

describe("where the setting is off", () => {
  it("there is no tab, and the address asks for no notes", async () => {
    const server = open("notes", {});
    expect(await screen.findByText(/does not keep coordinator's notes/)).toBeTruthy();
    expect(screen.getByRole("link", { name: "Decisions" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Notes" })).toBeNull();
    expect(server.calls.filter((c) => c.path.includes("memories"))).toEqual([]);
  });
});

describe("the list", () => {
  it("says what each note is worth and who wrote it", async () => {
    const server = open();
    const first = await card(1);
    expect(screen.getByRole("link", { name: "Notes" })).toBeTruthy();
    for (const said of ["Unreviewed", "Fact", "Queue order", "The queue keeps the order of one receiver."]) first.getByText(said);
    first.getByText(/Suggested by scout on/);
    const second = await card(2);
    second.getByText("Pinned");
    second.getByText(/Last changed by lead/);
    // A title that is the start of the text is not said twice.
    expect(second.getAllByText(/Note 2/)).toHaveLength(1);
    const third = await card(3);
    third.getByText("May be out of date");
    third.getByText(new RegExp(`Review was due after ${new Date(2026, 11, 10).toLocaleDateString()}`));
    expect(shown()).toEqual(["N1", "N2", "N3"]);
    expect(server.refusals).toEqual([]);
  });

  it("is filtered by status and by what may be out of date", async () => {
    open();
    await card(1);
    await screen.findByRole("option", { name: "Unreviewed (1)" });
    type("Status", "removed");
    expect(await (await card(4)).findByText(/Another note says it/)).toBeTruthy();
    expect(shown()).toEqual(["N4"]);
    fireEvent.click(screen.getByRole("checkbox"));
    expect(await screen.findByText("No note matches the filter.")).toBeTruthy();
    type("Status", "");
    await card(3);
    expect(shown()).toEqual(["N3"]);
  });

  it("starts with the filter of the address, and takes no unknown one", async () => {
    open("notes?status=accepted");
    await card(2);
    expect(shown()).toEqual(["N2", "N3"]);
    cleanup();
    open("notes?status=toString");
    await card(1);
    expect(shown()).toEqual(["N1", "N2", "N3"]);
  });

  it("reads every page of a long list", async () => {
    const many = Array.from({ length: 250 }, (_, i) => note(i + 1));
    open("notes", undefined, {
      "GET /projects/{slug}/memories": ({ query }: Call) => {
        const from = (Number(query.get("page")) - 1) * Number(query.get("limit"));
        return many.slice(from, from + Number(query.get("limit")));
      },
    });
    expect(await screen.findByText("Notes (250)")).toBeTruthy();
  });

  it("says that there are none", async () => {
    stored = [];
    open();
    expect(await screen.findByText(/There are no notes yet/)).toBeTruthy();
  });

  it("says what went wrong, and tries again", async () => {
    let broken = true;
    open("notes", undefined, {
      "GET /projects/{slug}/memories": () => (broken ? refuse(500, "INTERNAL_ERROR", "failed to list memories") : stored),
    });
    expect(await screen.findByText("failed to list memories")).toBeTruthy();
    broken = false;
    await press("Retry");
    await card(1);
  });

  it("says that the project could not be read", async () => {
    open("notes", undefined, { "GET /projects/{slug}": refuse(404, "NOT_FOUND", "no such project") });
    expect(await screen.findByText("no such project")).toBeTruthy();
  });

  it("folds a text that does not fit, and no other", async () => {
    vi.spyOn(Element.prototype, "scrollHeight", "get").mockImplementation(function (this: Element) {
      return this.textContent?.startsWith("word") ? 300 : 0;
    });
    stored = [note(1, { title: "Long", body: "word ".repeat(300) }), note(2)];
    open();
    await card(2);
    expect(screen.queryByRole("button", { name: "Show all of HDN-N2" })).toBeNull();
    await press("Show all of HDN-N1");
    expect(screen.getByRole("button", { name: "Show less of HDN-N1" }).getAttribute("aria-expanded")).toBe("true");
    vi.restoreAllMocks();
  });

  it("shows the history, with the text where it changed", async () => {
    open();
    await press("Show history of HDN-N1");
    const history = within(await screen.findByRole("list", { name: "History of HDN-N1" }));
    const versions = history.getAllByRole("listitem").map((li) => li.textContent);
    expect(versions[0]).toMatch(/^Removed by lead, as coordinator, .*Another reason$/);
    expect(versions[1]).toMatch(/^Edited by lead, .*one receiver\.$/);
    expect(versions[2]).toMatch(/^Suggested by scout, .*What it said first\.$/);
  });
});

describe("keeping notes in order", () => {
  it("accepts, pins, unpins and restores the version that was read", async () => {
    const server = open();
    await press("Accept HDN-N1");
    await press("Pin HDN-N1");
    await press("Unpin HDN-N1");
    await screen.findByRole("button", { name: "Pin HDN-N1" });
    expect(screen.getByText("HDN-N1 unpinned.")).toBeTruthy();
    type("Status", "removed");
    await press("Restore HDN-N4");
    await screen.findByText("No note matches the filter.");
    // What was pressed is gone: the keyboard goes on from what the page says.
    await waitFor(() => expect(document.activeElement).toBe(screen.getByText("HDN-N4 restored.")));
    expect(changes(server)).toEqual([
      ["POST", "/n1/accept", { version: 1 }],
      ["POST", "/n1/pin", { version: 2 }],
      ["POST", "/n1/unpin", { version: 3 }],
      ["POST", "/n4/restore", { version: 1 }],
    ]);
    expect(server.refusals).toEqual([]);
  });

  it("does not accept a note that changed, and shows what it says now", async () => {
    open();
    await card(1);
    elsewhere("n1", { body: "Something else." });
    await press("Accept HDN-N1");
    const first = await card(1);
    expect((await first.findByRole("alert")).textContent).toContain("is at version 2");
    await first.findByText("Something else.");
    first.getByText("Unreviewed");
  });

  it("removes a note with a reason", async () => {
    const server = open();
    await press("Remove... HDN-N2");
    const confirm = screen.getByRole("button", { name: "Remove note" }) as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
    fireEvent.click(screen.getByRole("radio", { name: "It is out of date" }));
    fireEvent.click(confirm);
    await waitFor(() => expect(shown()).toEqual(["N1", "N3"]));
    const sent = server.calls.find((c) => c.method === "DELETE")!;
    expect([sent.path, sent.query.get("reason")]).toEqual(["/projects/p/memories/n2", "out_of_date"]);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("erases a note only after the owner key and a yes", async () => {
    const secret = `hdn_proj_${"a".repeat(40)}`;
    const server = open("notes", undefined, {
      "GET /projects/{slug}/keys": [{ id: "k", name: "boss", role: "owner", key_prefix: secret.slice(0, 17) }],
    });
    // The keyboard goes back to where it was when the prompt is closed.
    const erase = await screen.findByRole("button", { name: "Erase... HDN-N1" });
    erase.focus();
    fireEvent.click(erase);
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(document.activeElement).toBe(erase));
    fireEvent.click(erase);
    type("Owner key", secret);
    await press("Use this key");
    const dialog = within(await screen.findByRole("dialog", { name: "Erase HDN-N1 for good?" }));
    dialog.getByText(/This is permanent/);
    fireEvent.click(dialog.getByRole("button", { name: "Keep it" }));
    expect(changes(server)).toEqual([]);
    await press("Erase... HDN-N1");
    await press("Erase for good");
    await waitFor(() => expect(shown()).toEqual(["N2", "N3"]));
    const sent = server.calls.find((c) => c.method === "POST")!;
    expect([sent.path, sent.headers["x-api-key"]]).toEqual(["/projects/p/memories/n1/erase", secret]);
    expect(server.refusals).toEqual([]);
  });
});

describe("editing", () => {
  it("sends only what changed, with the version it started from", async () => {
    const server = open();
    await press("Edit HDN-N1");
    screen.getByText(/Saving also accepts the note/);
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
    type("Text", "New words.");
    type("Type", "plan");
    screen.getByText(/14 days after it was written/);
    type("Review after", "2027-02-01");
    await press("Save");
    expect(await screen.findByText("HDN-N1 saved.")).toBeTruthy();
    expect(changes(server)).toEqual([["PATCH", "/n1", { version: 1, body: "New words.", type: "plan", review_on: "2027-02-01" }]]);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("does not send a text that is too long", async () => {
    open();
    await press("Edit HDN-N1");
    type("Text", "é".repeat(2001));
    screen.getByText(/4,002 of 4,000 bytes/);
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
    expect(text("Text").getAttribute("aria-invalid")).toBe("true");
  });

  it("keeps what was typed when somebody else changed the note first", async () => {
    const server = open("notes?status=unreviewed");
    await press("Edit HDN-N1");
    type("Text", "What I typed.");
    // The note also leaves the list behind the form.
    elsewhere("n1", { title: "Their title", body: "Their text.", status: "accepted" });
    await press("Save");
    const alert = within(await screen.findByRole("alert"));
    alert.getByText(/Bea changed this note while you were editing it/);
    alert.getByText("Their text.");
    await waitFor(() => expect(shown()).toEqual([]));
    expect(text("Text").value).toBe("What I typed.");
    // What was not touched is as it is now.
    expect(text("Title").value).toBe("Their title");
    await press("Save mine over it");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(changes(server).at(-1)).toEqual(["PATCH", "/n1", { version: 2, body: "What I typed." }]);
    expect(stored[0]).toMatchObject({ title: "Their title", body: "What I typed.", version: 3 });
  });

  it("drops what was typed only when told to", async () => {
    open();
    await press("Edit HDN-N1");
    type("Text", "What I typed.");
    elsewhere("n1", { body: "Their text." });
    await press("Save");
    await press("Drop mine and use this");
    expect(text("Text").value).toBe("Their text.");
    screen.getByText(/The form shows the note as it is now/);
  });

  it("brings back a note that was removed meanwhile, and then saves", async () => {
    open();
    await press("Edit HDN-N1");
    type("Text", "What I typed.");
    elsewhere("n1", { status: "removed" });
    await press("Save");
    expect(await screen.findByText(/Bea removed this note while/)).toBeTruthy();
    expect((screen.getByRole("button", { name: "Save mine over it" }) as HTMLButtonElement).disabled).toBe(true);
    await press("Restore the note");
    await press("Save");
    await waitFor(() => expect(stored[0]).toMatchObject({ status: "accepted", body: "What I typed." }));
  });

  it("keeps the form when the note cannot be read again", async () => {
    open("notes", undefined, { "GET /projects/{slug}/memories/{memoryID}": refuse(404, "NOT_FOUND", "memory not found") });
    await press("Edit HDN-N1");
    type("Text", "What I typed.");
    elsewhere("n1", {});
    await press("Save");
    expect(await screen.findByText("memory not found")).toBeTruthy();
    expect(text("Text").value).toBe("What I typed.");
  });

  it("asks before it throws away what was typed", async () => {
    const server = open();
    await press("Edit HDN-N1");
    type("Title", "Mine");
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await screen.findByText("Discard what you typed?");
    expect(document.activeElement?.textContent).toBe("Keep editing");
    // Escape again is not a yes.
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(screen.queryByText("Discard what you typed?")).toBeNull());
    expect(text("Title").value).toBe("Mine");
    await press("Cancel");
    await press("Keep editing");
    await screen.findByRole("button", { name: "Cancel" });
    expect(changes(server)).toEqual([]);
    await press("Cancel");
    await press("Discard");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });
});
