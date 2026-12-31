// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { paginate, strictServer, type Call } from "@/test/strict-server";
import { gate, laneDetail, minutesAgo } from "@/test/lane-fixtures";
import { emptyTelemetry } from "@/test/telemetry-fixtures";
import { session } from "@/lib/session";
import type { LaneDetail, Project, ProjectRole, Ticket } from "@/lib/types";
import { LaneDetailPage } from "./lane-detail";
import { LanesPage } from "./lanes";
import { ProjectLayout } from "./project-layout";
import { SpecListPage } from "./spec-list";
import { TicketDetailPage } from "./ticket-detail";

// What is the owner's, for somebody signed in: a Project Admin does it with no
// key, and nobody below that is offered it.

let server: ReturnType<typeof strictServer>;
let lane: LaneDetail;

beforeEach(() => {
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  session.reset();
  vi.unstubAllGlobals();
});

function open(role: ProjectRole, path: string) {
  const project: Project = {
    id: "p", name: "Demo", slug: "p", code: "HDN", default_branch: "main", settings: { default_agent_cap: 3 },
    created_at: minutesAgo(9), updated_at: minutesAgo(9), your_role: role,
  };
  const submitted = gate({ status: "submitted", round: 1, evidence: "Checked.", submitted_by: "lead", submitted_at: minutesAgo(5), items: [] });
  lane = laneDetail({ status: "at_gate", gates: [submitted] });
  const ticket = {
    id: "t1", project_id: "p", display_id: "HDN-1", title: "Closed early", description: "d", ticket_type: "task", priority: "medium",
    status: "done", created_at: minutesAgo(9), updated_at: minutesAgo(9), closed_at: minutesAgo(8),
  } as unknown as Ticket;
  const question = {
    id: "d1", project_id: "p", ticket_id: "t1", key: "CR-4", question: "Keep it?", options: ["keep", "drop"], status: "open",
    asked_by: "scout for Ada", created_at: minutesAgo(9), updated_at: minutesAgo(9),
  };
  server = strictServer({
    "GET /me": { sign_in: "optional", user: { id: "u", email: "ada@example.com", display_name: "Ada", site_role: "user" } },
    "GET /projects/{slug}": project,
    "GET /projects/{slug}/telemetry": emptyTelemetry({ scope: "project", lane: undefined }),
    "GET /projects/{slug}/lanes": ({ query }: Call) => paginate([{ ...lane, waves: undefined, gates: undefined, deploys: undefined }], query),
    "GET /projects/{slug}/lanes/{laneID}": () => lane,
    "PATCH /projects/{slug}/lanes/{laneID}": () => lane,
    "POST /projects/{slug}/gates/{gateID}/decide": () => submitted,
    "GET /projects/{slug}/tickets/{ticketID}": ticket,
    "POST /projects/{slug}/tickets/{ticketID}/reopen": { ...ticket, status: "ready" },
    "GET /projects/{slug}/tickets/{ticketID}/log": ({ query }: Call) => paginate([
      { id: "e1", ticket_id: "t1", attempt: 1, timestamp: minutesAgo(8), event_type: "progress", kind: "info", message: "Half-way", metadata: { agent: "scout for Ada" } },
      { id: "e2", ticket_id: "t1", attempt: 1, timestamp: minutesAgo(9), event_type: "progress", kind: "info", message: "From before" },
    ], query),
    "GET /projects/{slug}/decisions": ({ query }: Call) => paginate([question], query),
    "POST /projects/{slug}/decisions/{decisionID}/answer": () => ({ ...question, status: "decided" }),
    "GET /projects/{slug}/specs": ({ query }: Call) => paginate([], query),
    "GET /projects/{slug}/tickets": ({ query }: Call) => paginate([], query),
    "POST /projects/{slug}/specs": { id: "s1" },
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects/:slug" element={<ProjectLayout />}>
            <Route path="lanes" element={<LanesPage />} />
            <Route path="lanes/:laneId" element={<LaneDetailPage />} />
            <Route path="specs" element={<SpecListPage />} />
            <Route path="tickets/:ticketId" element={<TicketDetailPage />} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const sent = (route: string) => server.calls.filter((c) => c.method !== "GET" && c.route.endsWith(route));

it("lets a Project Admin decide a gate and change a cap with no key", async () => {
  open("admin", "/projects/p/lanes/HDN-L2?tab=gate");
  expect(await screen.findByText("This gate is waiting for a Project Admin.")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Approve..." }));
  const dialog = await screen.findByRole("dialog", { name: /Approve gate/ });
  expect(within(dialog).getByText("The decision is recorded in your name.")).toBeTruthy();
  fireEvent.click(within(dialog).getByRole("button", { name: "Approve gate" }));
  await waitFor(() => expect(sent("/decide")).toHaveLength(1));

  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  fireEvent.click(screen.getByRole("button", { name: /Change the agent cap of lane/ }));
  fireEvent.change(screen.getByRole("spinbutton"), { target: { value: "7" } });
  fireEvent.click(screen.getByRole("button", { name: "Save cap" }));
  await waitFor(() => expect(sent("/lanes/{laneID}")).toHaveLength(1));
  expect(server.calls.some((c) => "x-api-key" in c.headers)).toBe(false);
  expect(screen.queryByText(/owner key/i)).toBeNull();
});

it("lets a Project Admin reopen a ticket with no key", async () => {
  open("admin", "/projects/p/tickets/HDN-1");
  fireEvent.click(await screen.findByRole("button", { name: "Reopen..." }));
  fireEvent.change(await screen.findByLabelText("Reason (required)"), { target: { value: "still wanted" } });
  fireEvent.click(screen.getByRole("button", { name: "Reopen ticket" }));
  await waitFor(() => expect(sent("/reopen")).toHaveLength(1));
  expect(sent("/reopen")[0].headers).not.toHaveProperty("x-api-key");
});

it("tells a Contributor who can, and offers nothing", async () => {
  open("contributor", "/projects/p/lanes/HDN-L2?tab=gate");
  expect(await screen.findByText("This gate is waiting for a Project Admin")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Approve..." })).toBeNull();
  expect(screen.queryByRole("button", { name: /agent cap/ })).toBeNull();
  cleanup();
  open("contributor", "/projects/p/tickets/HDN-1");
  expect(await screen.findByText("This ticket is closed. A Project Admin can reopen it.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Reopen..." })).toBeNull();
});

it("does not speak of an owner on the Lanes page", async () => {
  open("viewer", "/projects/p/lanes");
  expect(await screen.findByRole("region", { name: /Awaiting a Project Admin/ })).toBeTruthy();
  expect(screen.queryByText(/owner key/)).toBeNull();
});

it("names somebody signed in without asking who they are", async () => {
  open("contributor", "/projects/p/tickets/HDN-1");
  const form = await screen.findByRole("form", { name: "Answer CR-4" });
  expect(await within(form).findByText("Decided by Ada")).toBeTruthy();
  expect(within(form).queryByLabelText("Decided by")).toBeNull();
  fireEvent.click(within(form).getByRole("radio", { name: "keep" }));
  fireEvent.click(within(form).getByRole("button", { name: "Record answer" }));
  await waitFor(() => expect(sent("/answer")).toHaveLength(1));
  expect(sent("/answer")[0].body).toMatchObject({ decided_by: "Ada" });

  cleanup();
  open("contributor", "/projects/p/specs");
  fireEvent.click(await screen.findByRole("button", { name: /New Spec/ }));
  await waitFor(() => expect(screen.queryByLabelText("Author")).toBeNull());
  fireEvent.change(screen.getByLabelText("Title"), { target: { value: "Lanes" } });
  fireEvent.change(screen.getByLabelText("Description"), { target: { value: "d" } });
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(sent("/specs")).toHaveLength(1));
  expect(sent("/specs")[0].body).toMatchObject({ author: "Ada" });
});

it("says who wrote a log entry, when the entry says", async () => {
  open("contributor", "/projects/p/tickets/HDN-1");
  expect(await screen.findByText("by scout for Ada")).toBeTruthy();
  expect(screen.getByText("From before").parentElement!.textContent).not.toContain(" by ");
});
