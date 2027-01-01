// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryRouter, Link, RouterProvider } from "react-router-dom";
import { DashboardPage } from "./dashboard";
import { listTickets, summarise, ticket } from "@/test/fixtures";
import { paginate, refuse, strictServer, type Answer } from "@/test/strict-server";

// The dashboard's ticket table and the address it is at.

const subProjects = [
  { id: "sp-api", slug: "api", name: "The API" },
  { id: "sp-web", slug: "web", name: "The web UI" },
];
// Newest first is from Ticket 1 on.
const many = Array.from({ length: 60 }, (_, i) =>
  ticket({ id: `t${i}`, display_id: `HDN-${i + 1}`, title: `Ticket ${i + 1}`, status: "ready" }),
).reverse();

function open(query = "", answers: Record<string, Answer> = {}) {
  const server = strictServer({
    "GET /projects/{slug}": { id: "p", name: "Demo", slug: "p" },
    "GET /projects/{slug}/analytics": {
      overview: {
        tickets_total: 1, tickets_by_status: [], specs_active: 0, specs_draft: 0, specs_total: 0,
        active_agents: 0, total_cost: 0, weekly_cost: 0,
      },
    },
    "GET /projects/{slug}/sub-projects": ({ query: q }) => paginate(subProjects, q),
    "GET /projects/{slug}/tickets": listTickets(many),
    "GET /projects/{slug}/tickets/summary": summarise(many),
    ...answers,
  });
  const router = createMemoryRouter(
    [
      { path: "/projects/:slug", element: <><Link to="/projects/p">plain</Link><DashboardPage /></> },
      { path: "*", element: <p>a ticket</p> },
    ],
    { initialEntries: ["/before", `/projects/p${query}`] },
  );
  const entries: string[] = [];
  router.subscribe(({ historyAction }) => entries.push(historyAction));
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  const asked = () => new URLSearchParams(server.calls.filter((c) => c.path.endsWith("/tickets")).at(-1)?.query);
  return { server, router, entries, asked, at: () => router.state.location.search };
}

const field = () => screen.getByPlaceholderText<HTMLInputElement>("Search tickets...");
async function choose(now: string, option: string) {
  fireEvent.keyDown(screen.getAllByRole("combobox").find((c) => c.textContent === now)!, { key: "Enter" });
  fireEvent.click(await screen.findByRole("option", { name: option }));
}

beforeEach(() => {
  Element.prototype.hasPointerCapture = () => false;
  Element.prototype.scrollIntoView = () => {};
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the dashboard's address", () => {
  it("opens the table it describes", async () => {
    const { asked } = open("?search=Ticket&status=ready&type=feature&sub_project=web&page=1");
    await waitFor(() => expect(asked().get("sub_project_id")).toBe("sp-web"));
    expect(asked().get("search")).toBe("Ticket");
    expect(asked().get("status")).toBe("ready");
    expect(asked().get("ticket_type")).toBe("feature");
    expect(field().value).toBe("Ticket");
    expect(screen.getAllByRole("combobox").map((c) => c.textContent)).toEqual(["ready", "feature", "The web UI", "No grouping"]);
  });

  it("follows the filters in place, from the first page", async () => {
    const { at, asked, entries } = open("?page=2");
    await screen.findByText(/^Page 2 of 3/);
    await choose("All statuses", "ready");
    expect(at()).toBe("?status=ready");
    await choose("All types", "feature");
    await choose("All sub-projects", "The API");
    expect(at()).toBe("?status=ready&type=feature&sub_project=api");
    await waitFor(() => expect(asked().get("sub_project_id")).toBe("sp-api"));
    await choose("ready", "All statuses");
    fireEvent.click(screen.getByRole("switch", { name: "Hide closed" }));
    expect(at()).toBe("?type=feature&sub_project=api&closed=shown");
    await waitFor(() => expect(asked().has("status")).toBe(false));
    expect(new Set(entries)).toEqual(new Set(["REPLACE"]));
  });

  it("takes a search once it is submitted, not as it is typed", async () => {
    const { at, entries } = open();
    await screen.findByText("Ticket 1");
    for (const text of ["T", "Ti", "Ticket 7 "]) fireEvent.change(field(), { target: { value: text } });
    expect(entries).toEqual([]);
    fireEvent.submit(field().form!);
    expect(at()).toBe("?search=Ticket+7");
    expect(field().value).toBe("Ticket 7");
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(at()).toBe("");
    expect(field().value).toBe("");
  });

  it("is found again by Back and Forward, and left by a link without filters", async () => {
    const { router, at } = open("?search=Ticket&page=3");
    await screen.findByText(/^Page 3 of 3/);
    await router.navigate("/projects/p/tickets/HDN-1");
    await screen.findByText("a ticket");
    await router.navigate(-1);
    await screen.findByText(/^Page 3 of 3/);
    expect(field().value).toBe("Ticket");
    await router.navigate(-1);
    await router.navigate(1);
    await screen.findByText(/^Page 3 of 3/);
    fireEvent.click(screen.getByRole("link", { name: "plain" }));
    await screen.findByText(/^Page 1 of 3/);
    expect(at()).toBe("");
    expect(field().value).toBe("");
  });

  it("ignores a sub-project the project does not have, and asks for nothing before it knows", async () => {
    let answer = () => {};
    const waiting = new Promise<void>((done) => (answer = done));
    const { server, asked } = open("?sub_project=gone", {
      "GET /projects/{slug}/sub-projects": async ({ query }) => {
        await waiting;
        return paginate(subProjects, query);
      },
    });
    await screen.findByText("Loading tickets...");
    expect(server.calls.some((c) => c.path.endsWith("/tickets"))).toBe(false);
    answer();
    await screen.findByText("Ticket 1");
    expect(asked().has("sub_project_id")).toBe(false);
  });

  it("says when the sub-project could not be looked up", async () => {
    let broken = true;
    open("?sub_project=api", {
      "GET /projects/{slug}/sub-projects": ({ query }) =>
        broken ? refuse(500, "INTERNAL_ERROR", "no list today") : paginate(subProjects, query),
    });
    await screen.findByText("no list today");
    broken = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.queryByText("no list today")).toBeNull());
    expect(await screen.findByText("The API")).toBeTruthy();
  });

  it("goes to the last page when the one asked for is no more", async () => {
    const { at } = open("?page=9");
    await screen.findByText(/^Page 3 of 3/);
    expect(at()).toBe("?page=3");
  });

  it("keeps the page shown until the next one is here", async () => {
    const list = listTickets(many);
    let answer = () => {};
    const waiting = new Promise<void>((done) => (answer = done));
    const { at } = open("", {
      "GET /projects/{slug}/tickets": async (call) => {
        if (call.query.get("page") === "3") await waiting;
        return (list as (c: typeof call) => unknown)(call);
      },
    });
    await screen.findByText("Ticket 1");
    const buttons = screen.getByText(/^Page 1 of 3/).parentElement!.querySelectorAll("button");
    fireEvent.click(buttons[3]);
    expect(at()).toBe("?page=3");
    expect(screen.getByText("Ticket 1")).toBeTruthy();
    answer();
    await screen.findByText("Ticket 60");
    fireEvent.click(buttons[1]);
    await screen.findByText("Ticket 26");
    fireEvent.click(buttons[2]);
    await screen.findByText("Ticket 60");
    fireEvent.click(buttons[0]);
    await screen.findByText("Ticket 1");
    expect(at()).toBe("");
  });
});
