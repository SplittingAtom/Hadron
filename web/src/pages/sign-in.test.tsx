// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { App } from "@/app";
import { AccountMenu } from "@/components/shared/account-menu";
import { SessionEnded } from "@/components/shared/session-ended";
import { pagePart } from "@/lib/page-parts";
import { session } from "@/lib/session";
import type { Me } from "@/lib/types";
import { otherParts } from "@/pages";
import { SignInWhereRequired } from "@/pages/sign-in";
import { paginate, refuse, SIGN_OUT_REQUEST, strictServer, type Answer } from "@/test/strict-server";
import { ticket } from "@/test/fixtures";

// The dialog of new notes opens by itself in a browser that has seen none.
vi.mock("@/components/shared/whats-new", () => ({ WhatsNew: () => null, WhatsNewButton: () => null }));

// Signing in to the web UI, against a stand-in for the server.

const ada: Me = {
  sign_in: "optional",
  user: { id: "u-1", email: "ada@example.com", display_name: "Ada", site_role: "admin" },
};
const nobody: Me = { sign_in: "optional" };
const project = { id: "p", name: "Hadron", slug: "p", code: "HDN" };

function show(path: string, answers: Record<string, Answer>, page = <App />) {
  const server = strictServer({
    "GET /projects": ({ query }) => paginate([project], query),
    "GET /projects/{slug}": project,
    ...answers,
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>{page}</MemoryRouter>
    </QueryClientProvider>,
  );
  return { server, client };
}

// What a page waits for on its first visit is not what these tests are about.
beforeAll(async () => void (await Promise.all(otherParts.map((load) => load()))), 60_000);
beforeEach(() => session.reset());
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the header", () => {
  it("shows no sign-in control while sign-in is off", async () => {
    const { server } = show("/projects", { "GET /me": { sign_in: "off" } });
    await screen.findByText("Hadron", { selector: "h1" });
    await waitFor(() => expect(server.calls.some((c) => c.path === "/me")).toBe(true));
    expect(screen.queryByText("Sign in")).toBeNull();
    expect(screen.queryByRole("button", { name: /^Account/ })).toBeNull();
  });

  it("offers to sign in and come back to this page", async () => {
    show("/projects/p/decisions?tab=1", { "GET /me": nobody });
    const link = await screen.findByRole("link", { name: "Sign in" });
    expect(link.getAttribute("href")).toBe("/auth/sign-in?return_to=%2Fprojects%2Fp%2Fdecisions%3Ftab%3D1");
  });

  async function openMenu() {
    fireEvent.keyDown(await screen.findByRole("button", { name: "Account: Ada, Hadron Admin" }), { key: "Enter" });
    return screen.findByRole("menuitem", { name: "Sign out" });
  }

  it("says who is signed in, and signs them out", async () => {
    const leave = vi.fn();
    const { server } = show("/", { "GET /me": ada }, <AccountMenu leave={leave} />);
    const signOut = await openMenu();
    expect(screen.getByText("ada@example.com")).toBeTruthy();
    expect(screen.getByText("Hadron Admin")).toBeTruthy();
    fireEvent.click(signOut);
    await waitFor(() => expect(leave).toHaveBeenCalledWith("/sign-in?problem=signed_out"));
    expect(server.calls.find((c) => c.route === SIGN_OUT_REQUEST)?.headers["x-hadron-session"]).toBe("1");
  });

  it("says when signing out failed", async () => {
    const leave = vi.fn();
    show("/", { "GET /me": ada, [SIGN_OUT_REQUEST]: refuse(500, "INTERNAL_ERROR", "x") }, <AccountMenu leave={leave} />);
    fireEvent.click(await openMenu());
    expect(await screen.findByText(/You are still signed in/)).toBeTruthy();
    expect(leave).not.toHaveBeenCalled();
  });
});

describe("the sign-in page", () => {
  it.each([
    ["", "Sign in to Hadron"],
    ["?problem=refused", "You do not have access to Hadron"],
    ["?problem=expired", "That sign-in was not finished"],
    ["?problem=unavailable", "Catalyst is not answering"],
    ["?problem=signed_out", "You are signed out"],
    ["?problem=constructor", "Sign in to Hadron"],
  ])("%s", async (query, title) => {
    show(`/sign-in${query}`, { "GET /me": nobody });
    expect(await screen.findByRole("heading", { level: 1, name: title })).toBeTruthy();
    expect(screen.getByRole("link", { name: "Sign in with Catalyst" }).getAttribute("href")).toBe(
      "/auth/sign-in?return_to=%2Fprojects",
    );
  });

  it("tells a refused person who to ask", async () => {
    show("/sign-in?problem=refused", { "GET /me": nobody });
    expect(await screen.findByText(/Ask your Catalyst administrator to add you/)).toBeTruthy();
  });

  it.each([
    ["nobody signs in here", { sign_in: "off" } as Me],
    ["the person is signed in", ada],
  ])("goes to the projects when %s", async (_name, me) => {
    show("/sign-in", { "GET /me": me });
    expect(await screen.findByRole("button", { name: "New Project" })).toBeTruthy();
  });

  it("ends the tab opened to sign in again", async () => {
    show("/signed-in", { "GET /me": ada });
    expect(await screen.findByText(/Go back to the tab you were working in/)).toBeTruthy();
  });
});

describe("where sign-in is required", () => {
  const required: Me = { sign_in: "required" };
  const unsigned = refuse(401, "UNAUTHORIZED", "this server requires sign-in");

  it.each(["/projects", "/projects/p/decisions?tab=1", "/activity", "/suggestions"])("%s asks to sign in, and comes back", async (page) => {
    show(page, { "GET /me": required, "GET /projects": unsigned, "GET /projects/{slug}": unsigned, "GET /activity": unsigned, "GET /suggestions": unsigned });
    const link = await screen.findByRole("link", { name: "Sign in with Catalyst" });
    expect(link.getAttribute("href")).toBe(`/auth/sign-in?return_to=${encodeURIComponent(page)}`);
    expect(screen.queryByRole("button", { name: "New Project" })).toBeNull();
  });

  it("asks to sign in without waiting for the page's part", async () => {
    const { Page } = pagePart(() => new Promise(() => {}));
    const routes = (
      <Routes>
        <Route element={<SignInWhereRequired />}>
          <Route path="/page" element={<Page />} />
        </Route>
      </Routes>
    );
    show("/page", { "GET /me": required }, routes);
    expect(await screen.findByRole("link", { name: "Sign in with Catalyst" })).toBeTruthy();
  });

  it("opens the page for somebody signed in", async () => {
    show("/projects", { "GET /me": { ...ada, sign_in: "required" } });
    expect(await screen.findByRole("button", { name: "New Project" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Sign in with Catalyst" })).toBeNull();
  });

  it("leaves the guide open", async () => {
    show("/docs/onboarding", { "GET /me": required });
    expect(await screen.findByRole("heading", { name: "When Sign-In Is Required" })).toBeTruthy();
  });
});

describe("a session that ends while a form is open", () => {
  // The server as it is once the session has ended, until signedIn is set.
  function server() {
    const state = { signedIn: true, title: "A ticket" };
    const guarded = (answer: (body: unknown) => unknown): Answer => ({ body }) =>
      state.signedIn ? answer(body) : refuse(401, "SESSION_ENDED", "your session has ended; sign in again");
    const answers: Record<string, Answer> = {
      "GET /me": () => (state.signedIn ? ada : nobody),
      "GET /projects/{slug}": guarded(() => ({ id: "p", slug: "p", name: "Demo", default_branch: "main", your_role: "contributor" })),
      "GET /projects/{slug}/tickets/{ticketID}": guarded(() => ticket({ title: state.title })),
      "PATCH /projects/{slug}/tickets/{ticketID}": guarded((body) => {
        state.title = (body as { title: string }).title;
        return ticket({ title: state.title });
      }),
    };
    return { state, answers };
  }

  async function typeTitle() {
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    const field = await screen.findByDisplayValue("A ticket");
    fireEvent.change(field, { target: { value: "Typed for an hour" } });
  }

  it("keeps what was typed, asks to sign in again, and saves it after", async () => {
    const { state, answers } = server();
    const { server: api, client } = show("/projects/p/tickets/HDN-1", answers);
    await typeTitle();

    state.signedIn = false;
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("dialog", { name: "Your session has ended" })).toBeTruthy();
    const link = screen.getByRole("link", { name: /Sign in again/ });
    expect(link.getAttribute("href")).toBe("/auth/sign-in?return_to=%2Fsigned-in");
    expect(link.getAttribute("target")).toBe("_blank");

    // The page reads again in the meantime, as it does by itself, and the form stays.
    await act(async () => {
      void client.invalidateQueries();
    });
    expect(screen.getByDisplayValue("Typed for an hour")).toBeTruthy();

    state.signedIn = true;
    fireEvent(window, new Event("focus"));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.getByDisplayValue("Typed for an hour")).toBeTruthy();
    // Nothing was saved behind the person's back.
    expect(state.title).toBe("A ticket");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(state.title).toBe("Typed for an hour"));
    expect(api.refusals).toEqual([]);
  });

  it("notices when the server says nobody is signed in any more", async () => {
    const { state, answers } = server();
    const { client } = show("/projects/p/tickets/HDN-1", answers);
    await typeTitle();
    await screen.findByRole("button", { name: /^Account: Ada/ });
    state.signedIn = false;
    await act(async () => {
      await client.refetchQueries({ queryKey: ["me"] });
    });
    expect(await screen.findByRole("dialog", { name: "Your session has ended" })).toBeTruthy();
    expect(screen.getByDisplayValue("Typed for an hour")).toBeTruthy();
  });

  it("looks by itself whether somebody is signed in again", async () => {
    let me = nobody;
    show("/", { "GET /me": () => me }, <SessionEnded checkEvery={10} />);
    act(() => session.markEnded());
    await screen.findByRole("dialog");
    me = ada;
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });
});
