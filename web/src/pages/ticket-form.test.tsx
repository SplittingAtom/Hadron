// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { TicketDetailPage } from "./ticket-detail";
import { paginate, refuse, strictServer, type Answer } from "@/test/strict-server";
import { ticket } from "@/test/fixtures";

// The ticket's edit form, run against a stand-in for the server that refuses
// a body field the server does not accept.

const subProjects = [
  { id: "sp-web", project_id: "p", name: "Web", slug: "web" },
  { id: "sp-api", project_id: "p", name: "API", slug: "api" },
];

function serveTicket(over: Parameters<typeof ticket>[0], answers: Record<string, Answer> = {}) {
  return strictServer({
    "GET /projects/p/tickets/HDN-1": ticket(over),
    "GET /projects/{slug}/sub-projects": ({ query }) => paginate(subProjects, query),
    "PATCH /projects/{slug}/tickets/{ticketID}": ({ body }) => ticket({ ...over, ...(body as object) }),
    ...answers,
  });
}

function show() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/projects/p/tickets/HDN-1"]}>
        <Routes>
          <Route path="/projects/:slug/tickets/:ticketId" element={<TicketDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return client;
}

beforeEach(() => {
  // Radix Select needs these of the browser, and jsdom has neither.
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

async function edit() {
  fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
}

async function choose(select: string, option: string) {
  const trigger = await screen.findByRole("combobox", { name: select });
  fireEvent.keyDown(trigger, { key: "Enter" });
  fireEvent.click(await screen.findByRole("option", { name: option }));
}

function save() {
  fireEvent.click(screen.getByRole("button", { name: "Save" }));
}

describe("ticket sub-project", () => {
  it("takes a ticket out of its sub-project", async () => {
    const server = serveTicket({ sub_project_id: "sp-web" });
    show();

    await edit();
    expect((await screen.findByRole("combobox", { name: "Sub-project" })).textContent).toBe("Web");
    await choose("Sub-project", "No sub-project");
    save();

    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "PATCH")?.body).toMatchObject({
        sub_project_id: null,
      }),
    );
    expect(server.refusals).toEqual([]);
  });

  it("moves a ticket to another sub-project", async () => {
    const server = serveTicket({ sub_project_id: "sp-web" });
    show();

    await edit();
    await choose("Sub-project", "API");
    save();

    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "PATCH")?.body).toMatchObject({
        sub_project_id: "sp-api",
      }),
    );
  });

  it("puts a ticket that has none into a sub-project", async () => {
    const server = serveTicket({});
    show();

    await edit();
    await choose("Sub-project", "Web");
    save();

    await waitFor(() =>
      expect(server.calls.find((c) => c.method === "PATCH")?.body).toMatchObject({
        sub_project_id: "sp-web",
      }),
    );
  });

  it("closes a form that changed nothing, without a request", async () => {
    const server = serveTicket({ sub_project_id: "sp-web", spec_id: "s-1" });
    show();

    await edit();
    await screen.findByRole("combobox", { name: "Sub-project" });
    save();

    expect(await screen.findByRole("button", { name: "Edit" })).toBeTruthy();
    expect(server.calls.some((c) => c.method === "PATCH")).toBe(false);
  });
});

describe("ticket edit form", () => {
  it("sends only what was changed since it opened, not what an agent changed meanwhile", async () => {
    let now = ticket({ title: "Old", description: "Old text", priority: "low" });
    const server = serveTicket({}, { "GET /projects/p/tickets/HDN-1": () => now });
    const client = show();

    await edit();
    fireEvent.change(screen.getByDisplayValue("Old"), { target: { value: "Mine" } });
    // An agent rewrites the ticket, and the page reads it again under the form.
    now = { ...now, description: "An agent's text", priority: "critical", title: "An agent's title" };
    await client.invalidateQueries({ queryKey: ["tickets", "p"] });
    save();

    await waitFor(() => expect(server.calls.some((c) => c.method === "PATCH")).toBe(true));
    expect(server.calls.find((c) => c.method === "PATCH")?.body).toEqual({ title: "Mine" });
  });

  it("sends a description and criteria that were cleared", async () => {
    const server = serveTicket({ acceptance_criteria: [{ id: "ac-1", description: "It works" }] });
    show();

    await edit();
    fireEvent.change(screen.getByDisplayValue("What to do"), { target: { value: "" } });
    fireEvent.click(screen.getByDisplayValue("It works").parentElement!.querySelector("button")!);
    save();

    await waitFor(() => expect(server.calls.some((c) => c.method === "PATCH")).toBe(true));
    expect(server.calls.find((c) => c.method === "PATCH")?.body).toEqual({
      description: "",
      acceptance_criteria: [],
    });
  });

  it("numbers a new criterion after the highest, also when one was removed", async () => {
    serveTicket({
      acceptance_criteria: [
        { id: "ac-1", description: "One" },
        { id: "ac-4", description: "Four" },
      ],
    });
    show();

    await edit();
    fireEvent.click(screen.getByDisplayValue("Four").parentElement!.querySelector("button")!);
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    fireEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(screen.getAllByPlaceholderText("ac-1").map((i) => (i as HTMLInputElement).value)).toEqual([
      "ac-1", "ac-5", "ac-6",
    ]);
  });

  it("offers every spec of a project with more specs than one page holds", async () => {
    const specs = Array.from({ length: 230 }, (_, i) => ({
      id: `s-${i + 1}`,
      project_id: "p",
      title: `Spec ${i + 1}`,
      status: "draft",
    }));
    const server = serveTicket(
      { spec_id: "s-230" },
      { "GET /projects/{slug}/specs": ({ query }) => paginate(specs, query) },
    );
    show();

    await edit();
    // The ticket's own spec is the last of the list, on the second page.
    const trigger = await screen.findByRole("combobox", { name: "Spec" });
    await waitFor(() => expect(trigger.textContent).toBe("Spec 230"));
    fireEvent.keyDown(trigger, { key: "Enter" });
    expect(await screen.findAllByRole("option")).toHaveLength(231);

    const pages = server.calls
      .filter((c) => c.route === "GET /projects/{slug}/specs")
      .map((c) => c.query.toString());
    expect(pages).toEqual(["per_page=200&page=1", "per_page=200&page=2"]);
    expect(server.refusals).toEqual([]);
  });

  it("sends criteria and an effort the server accepts, and leaves the tags alone", async () => {
    const server = serveTicket({
      effort: "small",
      labels: ["ui"],
      acceptance_criteria: [{ id: "ac-1", description: "It works", passed: true }],
    });
    show();

    await edit();
    fireEvent.click(await screen.findByRole("button", { name: "Add" }));
    fireEvent.keyDown(screen.getByText("small").closest("button")!, { key: "Enter" });
    fireEvent.click(await screen.findByRole("option", { name: "large" }));
    save();

    await waitFor(() => expect(server.calls.some((c) => c.method === "PATCH")).toBe(true));
    expect(server.calls.find((c) => c.method === "PATCH")?.body).toEqual({
      effort: "large",
      acceptance_criteria: [
        { id: "ac-1", description: "It works", passed: true },
        { id: "ac-2", description: "" },
      ],
    });
    expect(server.refusals).toEqual([]);
  });

  it("shows a save the server refused and keeps the form open", async () => {
    serveTicket(
      {},
      {
        "PATCH /projects/{slug}/tickets/{ticketID}": () =>
          refuse(400, "BAD_REQUEST", "title: must not be empty"),
      },
    );
    show();

    await edit();
    fireEvent.change(screen.getByDisplayValue("A ticket"), { target: { value: "" } });
    save();
    expect((await screen.findByRole("alert")).textContent).toBe("title: must not be empty");
    expect(screen.getByRole("button", { name: "Save" })).toBeTruthy();
  });
});
