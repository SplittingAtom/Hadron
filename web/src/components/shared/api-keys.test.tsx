// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { ProjectLayout } from "@/pages/project-layout";
import { expiryFromDateInput, lastPersonalExpiry } from "@/lib/api-keys";
import { session } from "@/lib/session";
import { paginate, refuse, strictServer, type Call } from "@/test/strict-server";
import type { ApiKey, ProjectRole } from "@/lib/types";

// The API keys dialog of the project header, as each role, against a server
// that hands out what the real one would (internal/service/project_keys.go).

const at = "2030-01-01T00:00:00Z";
const later = "2999-01-01T00:00:00Z";
const key = (over: Partial<ApiKey>): ApiKey => ({
  id: "k", project_id: "p", name: "k", key_prefix: "hdn_proj_aaaaaaaa", role: "agent", access: "contributor", tool_set: "core", created_at: at, ...over,
});
const own = key({ id: "own", name: "laptop", owner_id: "ada", owner_name: "Ada", expires_at: later });
const bobs = key({ id: "bobs", name: "bobs desk", owner_id: "bob", owner_name: "Bob", expires_at: later, last_used_at: "2030-02-03T12:00:00Z" });
const build = key({ id: "build", name: "build job" });

let keys: ApiKey[];
let refusal: ReturnType<typeof refuse> | null;

beforeEach(() => {
  keys = [own, bobs, build];
  refusal = null;
});
afterEach(() => {
  cleanup();
  session.reset();
  vi.unstubAllGlobals();
});

async function open(role: ProjectRole) {
  const project = { id: "p", name: "Demo", slug: "p", code: "HDN", default_branch: "main", your_role: role, created_at: at, updated_at: at };
  const find = (id: string) => keys.find((k) => k.id === id)!;
  const server = strictServer({
    "GET /me": { sign_in: "optional", user: { id: "ada", email: "ada@example.com", display_name: "Ada", site_role: "user" } },
    "GET /projects/{slug}": project,
    "GET /projects/{slug}/decisions": ({ query }: Call) => paginate([], query),
    "GET /projects/{slug}/lanes": ({ query }: Call) => paginate([], query),
    "GET /projects/{slug}/keys": () => (role === "admin" ? keys : keys.filter((k) => k.owner_id === "ada")),
    "POST /projects/{slug}/keys": ({ body }: Call) => {
      if (refusal) return refusal;
      const { personal, ...rest } = body as Record<string, unknown>;
      const made = key({ id: "made", ...rest, ...(personal ? { owner_id: "ada", owner_name: "Ada", expires_at: later } : {}) });
      keys = [...keys, made];
      return { ...made, api_key: "hdn_proj_made_secret" };
    },
    "PATCH /projects/{slug}/keys/{keyID}": ({ params, body }: Call) => ({ ...find(params.keyID), ...(body as object) }),
    "POST /projects/{slug}/keys/{keyID}/rotate": ({ params }: Call) => refusal ?? { ...find(params.keyID), api_key: "hdn_proj_new_secret" },
    "DELETE /projects/{slug}/keys/{keyID}": ({ params }: Call) => {
      keys = keys.filter((k) => k.id !== params.keyID);
      return {};
    },
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={["/projects/p"]}>
        <Routes>
          <Route path="/projects/:slug" element={<ProjectLayout />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  fireEvent.click(await screen.findByRole("button", { name: "API keys" }));
  await waitFor(() => expect(screen.queryByText("Loading keys…")).toBeNull());
  return server;
}

const section = (name: string) => within(screen.getByRole("region", { name }));
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
const bodies = (server: ReturnType<typeof strictServer>, method: string) => server.calls.filter((c) => c.method === method).map((c) => c.body);

describe("your keys", () => {
  it("a Contributor makes one and sees it once", async () => {
    const server = await open("contributor");
    type("Name of your key", " desk ");
    type("MCP tools of your key", "planner");
    type("Your key expires on", lastPersonalExpiry());
    press("Create Your Key");

    expect(await screen.findByText("hdn_proj_made_secret")).toBeTruthy();
    expect(bodies(server, "POST")).toEqual([
      { name: "desk", personal: true, access: "contributor", tool_set: "planner", expires_at: expiryFromDateInput(lastPersonalExpiry()) },
    ]);
    // The text for an agent has it too, and nothing has it after closing.
    expect((screen.getByLabelText("Setup text for a coding agent") as HTMLTextAreaElement).value).toContain("hdn_proj_made_secret");
    expect((screen.getByLabelText("Name of your key") as HTMLInputElement).value).toBe("");
    press("Close");
    press("API keys");
    expect(await screen.findByText("desk")).toBeTruthy();
    expect(document.body.innerHTML).not.toContain("hdn_proj_made_secret");
    expect(server.refusals).toEqual([]);
  });

  it("are all a Contributor is shown", async () => {
    await open("contributor");
    expect(section("Your keys").getByText("laptop")).toBeTruthy();
    expect(screen.queryByRole("region", { name: "The project's keys" })).toBeNull();
    expect(screen.queryByRole("region", { name: "Other people's keys" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Project settings" })).toBeNull();
  });

  it("a Viewer is offered a read-only key only", async () => {
    const server = await open("viewer");
    expect(screen.getByText(/your keys are read-only/)).toBeTruthy();
    expect(screen.queryByLabelText("Access of your key")).toBeNull();
    expect(screen.queryByLabelText("MCP tools of your key")).toBeNull();
    type("Name of your key", "reader");
    press("Create Your Key");
    expect(await section("Your keys").findByText("read-only")).toBeTruthy();
    expect(bodies(server, "POST")).toEqual([{ name: "reader", personal: true, access: "viewer", tool_set: "reader" }]);
  });

  it("a read-only one has the reader tools, whatever was chosen before", async () => {
    const server = await open("contributor");
    type("Name of your key", "reader");
    type("MCP tools of your key", "coordinator");
    type("Access of your key", "viewer");
    press("Create Your Key");
    await screen.findByText("hdn_proj_made_secret");
    expect(bodies(server, "POST")).toEqual([{ name: "reader", personal: true, access: "viewer", tool_set: "reader" }]);
  });

  it("are rotated, changed and revoked, the last one too", async () => {
    const server = await open("contributor");
    type("MCP tools of laptop", "planner");
    await waitFor(() => expect(bodies(server, "PATCH")).toEqual([{ tool_set: "planner" }]));

    press("Rotate laptop");
    press("Cancel");
    press("Rotate laptop");
    press("Confirm");
    expect(await screen.findByText("hdn_proj_new_secret")).toBeTruthy();

    press("Revoke laptop");
    press("Revoke");
    expect(await screen.findByText("You have no keys here.")).toBeTruthy();
    expect((screen.getByLabelText("Setup text for a coding agent") as HTMLTextAreaElement).value).not.toContain("hdn_proj_new_secret");
  });

  it("says why the server refused, and keeps what was typed", async () => {
    const message = "the limit of API keys is reached: you have 10 personal keys in this project";
    refusal = refuse(409, "KEY_LIMIT_REACHED", message);
    await open("contributor");
    type("Name of your key", "one more");
    press("Create Your Key");
    expect((await screen.findByRole("alert")).textContent).toContain(message);
    expect((screen.getByLabelText("Name of your key") as HTMLInputElement).value).toBe("one more");
    press("Rotate laptop");
    press("Confirm");
    await waitFor(() => expect(screen.getAllByRole("alert")).toHaveLength(2));
  });
});

describe("a Project Admin", () => {
  it("sees every key where it belongs, with its owner and last use", async () => {
    await open("admin");
    expect(section("Your keys").getByText("laptop")).toBeTruthy();
    expect(section("The project's keys").getByText("build job")).toBeTruthy();
    const others = section("Other people's keys");
    expect(others.getByText("Belongs to Bob")).toBeTruthy();
    expect(others.getByText(/last used .*2030/)).toBeTruthy();
    expect(others.queryByText("laptop")).toBeNull();
  });

  it("revokes another person's key, and is offered nothing else with it", async () => {
    const server = await open("admin");
    const others = section("Other people's keys");
    expect(others.queryByRole("button", { name: "Rotate bobs desk" })).toBeNull();
    expect(others.queryByLabelText("MCP tools of bobs desk")).toBeNull();
    press("Revoke bobs desk");
    press("Revoke");
    expect(await screen.findByText("Nobody else has a key here.")).toBeTruthy();
    expect(server.calls.find((c) => c.method === "DELETE")?.params.keyID).toBe("bobs");
  });

  it("makes a key of the project, and does not revoke its last one", async () => {
    const server = await open("admin");
    expect((screen.getByRole("button", { name: "Revoke build job" }) as HTMLButtonElement).disabled).toBe(true);
    type("New key name", "nightly");
    press("Create Key");
    expect(await section("The project's keys").findByText("nightly")).toBeTruthy();
    expect(bodies(server, "POST")).toEqual([{ name: "nightly", access: "contributor", tool_set: "core" }]);
    await waitFor(() => expect((screen.getByRole("button", { name: "Revoke build job" }) as HTMLButtonElement).disabled).toBe(false));
  });

  it("is told in Project Settings where the keys are", async () => {
    await open("admin");
    press("Close");
    press("Project settings");
    expect(await screen.findByText(/under the key button/)).toBeTruthy();
    expect(screen.queryByLabelText("New key name")).toBeNull();
  });
});
