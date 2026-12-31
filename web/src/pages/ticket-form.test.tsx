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

  it("leaves the sub-project and the spec out of a save that changed neither", async () => {
    const server = serveTicket({ sub_project_id: "sp-web", spec_id: "s-1" });
    show();

    await edit();
    await screen.findByRole("combobox", { name: "Sub-project" });
    save();

    await waitFor(() => expect(server.calls.some((c) => c.method === "PATCH")).toBe(true));
    // Everything the form sends, and nothing the server refuses.
    expect(server.calls.find((c) => c.method === "PATCH")?.body).toEqual({
      title: "A ticket",
      description: "What to do",
      ticket_type: "feature",
      priority: "medium",
      acceptance_criteria: [],
    });
    expect(server.refusals).toEqual([]);
  });
});

describe("ticket edit form", () => {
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

  it("sends criteria and an effort the server accepts", async () => {
    const server = serveTicket({
      effort: "small",
      labels: ["ui"],
      acceptance_criteria: [{ id: "ac-1", description: "It works", passed: true }],
    });
    show();

    await edit();
    fireEvent.click(await screen.findByRole("button", { name: "Add" }));
    save();

    await waitFor(() => expect(server.calls.some((c) => c.method === "PATCH")).toBe(true));
    expect(server.calls.find((c) => c.method === "PATCH")?.body).toMatchObject({
      effort: "small",
      acceptance_criteria: [
        { id: "ac-1", description: "It works", passed: true },
        { id: "ac-2", description: "" },
      ],
    });
    // Tags are changed by themselves: a save must not write over them.
    expect(server.calls.find((c) => c.method === "PATCH")?.body).not.toHaveProperty("labels");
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
    save();
    expect((await screen.findByRole("alert")).textContent).toBe("title: must not be empty");
    expect(screen.getByRole("button", { name: "Save" })).toBeTruthy();
  });
});
