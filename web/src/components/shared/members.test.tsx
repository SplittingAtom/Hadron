// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { refuse, strictServer, type Answer, type Call } from "@/test/strict-server";
import { session } from "@/lib/session";
import type { Member, SiteRole } from "@/lib/types";
import { Members } from "./members";

let server: ReturnType<typeof strictServer>;
let list: Member[];

const member = (over: Partial<Member>): Member => ({
  id: "m1", kind: "person", principal_id: "ada", role: "admin", name: "Ada", email: "ada@example.com",
  created_at: "2026-12-01T00:00:00Z", updated_at: "2026-12-01T00:00:00Z", ...over,
});

afterEach(() => {
  cleanup();
  session.reset();
  vi.unstubAllGlobals();
});

function open(site: SiteRole = "user", over: Record<string, Answer> = {}) {
  server = strictServer({
    "GET /me": { sign_in: "optional", user: { id: "ada", email: "ada@example.com", display_name: "Ada", site_role: site } },
    "GET /projects/{slug}/members": () => list,
    "GET /projects/{slug}/members/search": ({ query }: Call) => ({
      items: query.get("q") === "nobody" ? [] : [
        { kind: "person", principal_id: "ada", name: "Ada", email: "ada@example.com" },
        { kind: "person", principal_id: "bob", name: "Bob", email: "bob@example.com" },
        { kind: "group", principal_id: "ops", name: "Operations" },
      ],
      more: query.get("q") === "many",
    }),
    "POST /projects/{slug}/members": ({ body }: Call) => {
      const added = member({ id: "new", name: "Bob", email: "bob@example.com", ...(body as object) });
      list = [...list, added];
      return added;
    },
    "PATCH /projects/{slug}/members/{memberID}": ({ params, body }: Call) => {
      list = list.map((m) => (m.id === params.memberID ? { ...m, ...(body as object) } : m));
      return list.find((m) => m.id === params.memberID)!;
    },
    "DELETE /projects/{slug}/members/{memberID}": ({ params }: Call) => {
      list = list.filter((m) => m.id !== params.memberID);
      return {};
    },
    ...over,
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <Members slug="p" />
    </QueryClientProvider>,
  );
}

const sent = (method: string) => server.calls.filter((c) => c.method === method);
const role = (name: string) => screen.findByLabelText(new RegExp(`^Role of ${name}(,|$)`)) as Promise<HTMLSelectElement>;
const type = (q: string) => fireEvent.change(screen.getByLabelText("Add a person or a group"), { target: { value: q } });

it("adds a person with a role, from a search that waits for the typing to pause", async () => {
  list = [member({})];
  open();
  await role("Ada");
  type("b");
  type("bo");
  type("bob");
  const found = await screen.findByRole("list", { name: "Matches in Catalyst" });
  expect(sent("GET").filter((c) => c.path.endsWith("/search")).map((c) => c.query.get("q"))).toEqual(["bob"]);
  expect(within(found).getByText("Already a member")).toBeTruthy();
  expect(within(found).queryByRole("button", { name: "Add Ada, ada@example.com" })).toBeNull();
  fireEvent.change(screen.getByLabelText("Role to give"), { target: { value: "viewer" } });
  fireEvent.click(within(found).getByRole("button", { name: "Add Bob, bob@example.com" }));
  expect((await role("Bob")).value).toBe("viewer");
  expect(sent("POST")[0].body).toEqual({ kind: "person", principal_id: "bob", role: "viewer" });
  expect(server.refusals).toEqual([]);
});

it("changes a role at once, and removes a group after a yes", async () => {
  list = [member({}), member({ id: "m2", kind: "group", principal_id: "ops", name: "Operations", email: undefined, role: "viewer", missing: true })];
  open();
  fireEvent.change(await role("Operations"), { target: { value: "contributor" } });
  await waitFor(() => expect(sent("PATCH")[0].body).toEqual({ role: "contributor" }));
  expect(screen.getByText(/Catalyst no longer has/)).toBeTruthy();
  await waitFor(() => expect((screen.getByRole("button", { name: "Remove Operations" }) as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(screen.getByRole("button", { name: "Remove Operations" }));
  expect(sent("DELETE")).toHaveLength(0);
  fireEvent.click(within(screen.getByRole("group", { name: "Confirm the change to Operations" })).getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(screen.queryByLabelText("Role of Operations")).toBeNull());
});

it("asks before you give up your own Admin role, by removing or by lowering it", async () => {
  list = [member({}), member({ id: "m2", principal_id: "bob", name: "Bob" })];
  open();
  fireEvent.change(await role("Ada"), { target: { value: "viewer" } });
  expect(await screen.findByText(/You give up your own Project Admin role/)).toBeTruthy();
  expect(sent("PATCH")).toHaveLength(0);
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect((await role("Ada")).value).toBe("admin");
  fireEvent.click(screen.getByRole("button", { name: "Remove Ada, ada@example.com" }));
  expect(screen.getByText(/You give up your own Project Admin role/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  // Somebody else's is lowered without a question.
  fireEvent.change(await role("Bob"), { target: { value: "viewer" } });
  await waitFor(() => expect(sent("PATCH")).toHaveLength(1));
  cleanup();
  session.reset();
  // A Hadron Admin loses nothing by it.
  list = [member({})];
  open("admin");
  await screen.findByText("(you)");
  fireEvent.change(await role("Ada"), { target: { value: "viewer" } });
  await waitFor(() => expect(sent("PATCH")).toHaveLength(1));
});

it("says what went wrong, and when there is nobody", async () => {
  list = [];
  open("user", { "GET /projects/{slug}/members/search": refuse(503, "DIRECTORY_UNAVAILABLE", "Catalyst cannot be asked now") });
  expect(await screen.findByText(/Nobody yet/)).toBeTruthy();
  type("bob");
  expect((await screen.findByRole("alert")).textContent).toContain("Catalyst cannot be asked now");
  cleanup();
  list = [member({ id: "m2", principal_id: "bob", name: "Bob" })];
  open("user", { "PATCH /projects/{slug}/members/{memberID}": refuse(404, "NOT_FOUND", "member not found") });
  fireEvent.change(await role("Bob"), { target: { value: "viewer" } });
  expect((await screen.findByRole("alert")).textContent).toBe("member not found");
  type("nobody");
  expect(await screen.findByText('Nobody in Catalyst matches "nobody".')).toBeTruthy();
  type("many");
  expect(await screen.findByText(/There are more matches/)).toBeTruthy();
});
