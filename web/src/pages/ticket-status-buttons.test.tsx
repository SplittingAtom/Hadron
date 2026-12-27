// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { refuse, strictServer, type Answer } from "@/test/strict-server";
import { ticket } from "@/test/fixtures";
import {
  allTicketStatuses,
  closedTicketStatuses,
  openTicketStatuses,
  statusLabel,
  ticketTransitions,
} from "@/lib/ticket-status";
import type { TicketStatus } from "@/lib/types";
import { TicketDetailPage } from "./ticket-detail";

// The ticket page's status buttons, for a ticket in each status. The moves
// come from ticket-transitions.json, which a Go test holds to the server's
// table, so what is checked here is the page: that it offers each of those
// moves and no other, sends what the server takes, and shows what the server
// answers when it refuses.

const GET = "GET /projects/p/tickets/HDN-1";
const MOVE = "POST /projects/p/tickets/HDN-1/transition";

function show(answers: Record<string, Answer>) {
  const server = strictServer(answers);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/p/tickets/HDN-1"]}>
        <Routes>
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

// The name on the button for a move.
const buttonName = (to: TicketStatus) => (to === "cancelled" ? "cancel" : statusLabel(to));

// The move buttons on the page, by name, in the order shown.
async function moves(): Promise<string[]> {
  await screen.findByRole("heading", { name: "A ticket" });
  const group = screen.queryByRole("group", { name: "Move ticket" });
  if (!group) return [];
  return within(group)
    .getAllByRole("button")
    .map((b) => b.textContent ?? "");
}

function sent(server: ReturnType<typeof strictServer>) {
  return server.calls.filter((c) => c.method !== "GET").map((c) => [c.path, c.body]);
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the ticket page's status buttons", () => {
  it.each(allTicketStatuses)("offers a %s ticket the server's moves and no other", async (status) => {
    const server = show({ [GET]: ticket({ status }) });
    expect(await moves()).toEqual(ticketTransitions[status].map(buttonName));
    expect(server.refusals).toEqual([]);
  });

  // Written out, so that a change of the table shows up as a change of what a
  // person sees. The Go test says whether the table is the server's.
  it.each<[TicketStatus, string[]]>([
    ["backlog", ["ready", "cancel"]],
    ["ready", ["assigned", "cancel"]],
    ["assigned", ["in progress", "ready", "cancel"]],
    ["in_progress", ["in review", "blocked", "cancel"]],
    ["in_review", ["done", "changes requested", "cancel"]],
    ["blocked", ["in progress", "ready", "cancel"]],
    ["changes_requested", ["in progress", "ready", "cancel"]],
    ["done", []],
    ["cancelled", []],
  ])("shows a %s ticket the buttons %j", async (status, buttons) => {
    show({ [GET]: ticket({ status }) });
    expect(await moves()).toEqual(buttons);
  });

  it("sends every plain move as the status alone, and the server takes it", async () => {
    for (const from of openTicketStatuses) {
      for (const to of ticketTransitions[from].filter((s) => s !== "cancelled")) {
        const server = show({
          [GET]: ticket({ status: from }),
          [MOVE]: ticket({ status: to }),
        });
        fireEvent.click(await screen.findByRole("button", { name: buttonName(to) }));
        await waitFor(() =>
          expect(sent(server)).toEqual([["/projects/p/tickets/HDN-1/transition", { status: to }]]),
        );
        expect(server.refusals).toEqual([]);
        expect(screen.queryByRole("alert")).toBeNull();
        cleanup();
        vi.unstubAllGlobals();
      }
    }
  });

  it("asks for a reason before cancelling, from every open status", async () => {
    for (const from of openTicketStatuses) {
      const server = show({
        [GET]: ticket({ status: from }),
        [MOVE]: ticket({ status: "cancelled" }),
      });
      fireEvent.click(await screen.findByRole("button", { name: "cancel" }));
      // Nothing is sent, and nothing can be, until there is a reason.
      const confirm = (await screen.findByRole("button", { name: "Cancel ticket" })) as HTMLButtonElement;
      expect(confirm.disabled).toBe(true);
      expect(sent(server)).toEqual([]);

      fireEvent.change(screen.getByLabelText("Reason"), { target: { value: "  not needed  " } });
      fireEvent.click(confirm);
      await waitFor(() =>
        expect(sent(server)).toEqual([
          ["/projects/p/tickets/HDN-1/transition", { status: "cancelled", reason: "not needed" }],
        ]),
      );
      expect(server.refusals).toEqual([]);
      cleanup();
      vi.unstubAllGlobals();
    }
  });

  it("accepts the work from review with one click", async () => {
    const server = show({
      [GET]: ticket({ status: "in_review" }),
      [MOVE]: ticket({ status: "done" }),
    });
    fireEvent.click(await screen.findByRole("button", { name: "done" }));
    await waitFor(() =>
      expect(sent(server)).toEqual([["/projects/p/tickets/HDN-1/transition", { status: "done" }]]),
    );
  });

  it.each(closedTicketStatuses)(
    "offers a %s ticket no move, and says how it is reopened",
    async (status) => {
      const server = show({ [GET]: ticket({ status }) });
      expect(await moves()).toEqual([]);
      // Reopening is not a move: it takes an owner key, which the notice asks for.
      const note = screen.getByRole("note");
      expect(note.textContent).toContain("hadron reopen HDN-1");
      expect(within(note).getByRole("button", { name: "Reopen..." })).toBeTruthy();
      expect(server.calls.filter((c) => c.method !== "GET")).toEqual([]);
    },
  );

  it("offers a deleted ticket no move", async () => {
    show({ [GET]: ticket({ status: "ready", deleted_at: "2026-12-02T10:00:00Z" }) });
    expect(await moves()).toEqual([]);
  });

  it("shows the server's words when it refuses a move the page offered", async () => {
    // The ticket was moved elsewhere after this page read it.
    const message =
      "invalid transition from done to in_review; a done ticket is closed; only POST /tickets/{id}/reopen with an owner key opens it again";
    const server = show({
      [GET]: ticket({ status: "in_progress" }),
      [MOVE]: () => refuse(400, "BAD_REQUEST", message),
    });
    fireEvent.click(await screen.findByRole("button", { name: "in review" }));

    expect((await screen.findByRole("alert")).textContent).toBe(message);
    expect(sent(server)).toEqual([["/projects/p/tickets/HDN-1/transition", { status: "in_review" }]]);
    // The buttons are back, so the move can be tried again.
    expect((screen.getByRole("button", { name: "in review" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("shows the server's refusal to start a ticket whose blocker the page has not seen", async () => {
    const message = "ticket is blocked by unfinished work: HDN-2 (ready)";
    show({
      [GET]: ticket({ status: "assigned" }),
      [MOVE]: () => refuse(409, "BLOCKED", message),
    });
    const start = (await screen.findByRole("button", { name: "in progress" })) as HTMLButtonElement;
    expect(start.disabled).toBe(false);
    fireEvent.click(start);
    expect((await screen.findByRole("alert")).textContent).toBe(message);
  });

  it.each<TicketStatus>(["assigned", "blocked", "changes_requested"])(
    "does not offer to start a %s ticket with an unfinished blocker, and leaves its other moves",
    async (status) => {
      show({
        [GET]: ticket({
          status,
          dependencies: [
            {
              direction: "blocked_by",
              ticket_id: "uuid-2",
              display_id: "HDN-2",
              title: "Must be first",
              status: "ready",
              blocking: true,
            },
          ],
        }),
      });
      expect(await moves()).toEqual(["in progress", "ready", "cancel"]);
      expect((screen.getByRole("button", { name: "in progress" }) as HTMLButtonElement).disabled).toBe(true);
      expect((screen.getByRole("button", { name: "ready" }) as HTMLButtonElement).disabled).toBe(false);
      expect((screen.getByRole("button", { name: "cancel" }) as HTMLButtonElement).disabled).toBe(false);
    },
  );

  it("shows a refused cancel in the dialog, which stays open with the reason", async () => {
    const message = "ticket is no longer in_progress: another request changed it; read it again and retry";
    show({
      [GET]: ticket({ status: "in_progress" }),
      [MOVE]: () => refuse(400, "BAD_REQUEST", message),
    });
    fireEvent.click(await screen.findByRole("button", { name: "cancel" }));
    const reason = (await screen.findByLabelText("Reason")) as HTMLTextAreaElement;
    fireEvent.change(reason, { target: { value: "not needed" } });
    fireEvent.click(screen.getByRole("button", { name: "Cancel ticket" }));

    expect(await screen.findByText(message)).toBeTruthy();
    expect(reason.value).toBe("not needed");
  });
});

describe("the stand-in server", () => {
  // The ticket filters the stand-in did not know: a page that used them
  // failed its test for a request the server takes.
  it("takes the stage, lane and wave ticket filters, as the server does", async () => {
    const server = strictServer();
    for (const route of ["tickets", "tickets/count", "tickets/summary"]) {
      const res = await fetch(
        `/api/v1/projects/p/${route}?stage=in_ci,merged&lane=HDN-L2&wave=HDN-L2-W2`,
      );
      expect(res.status).toBe(200);
    }
    expect(server.refusals).toEqual([]);
  });

  it("refuses a stage that is not one, and a filter the server does not have", async () => {
    const server = strictServer();
    expect((await fetch("/api/v1/projects/p/tickets?stage=shipping")).status).toBe(400);
    expect((await fetch("/api/v1/projects/p/tickets?lanes=HDN-L2")).status).toBe(400);
    expect(server.refusals).toHaveLength(2);
  });

  it("takes a ticket created into a wave, and a route the web UI does not call yet", async () => {
    const server = strictServer();
    const created = await fetch("/api/v1/projects/p/tickets", {
      method: "POST",
      body: JSON.stringify({ title: "A ticket", wave: "HDN-L2-W2", wave_position: 1 }),
    });
    expect(created.status).toBe(200);
    expect((await fetch("/api/v1/projects/p/lanes?status=active&per_page=200")).status).toBe(200);
    expect(server.refusals).toEqual([]);
  });
});
