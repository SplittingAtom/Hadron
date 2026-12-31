// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { ProjectListPage } from "@/pages/project-list";
import { expiryFromDateInput, lastKeyExpiry, usualExpiry } from "@/lib/api-keys";
import { session } from "@/lib/session";
import { paginate, refuse, strictServer, type Call } from "@/test/strict-server";
import type { ProvisioningKey, SiteRole } from "@/lib/types";

// The provisioning keys on the home page, against a server that hands out what
// the real one would (internal/api/handlers/provisioning.go).

const key = (over: Partial<ProvisioningKey>): ProvisioningKey => ({
  id: "k", name: "k", key_prefix: "hdn_prov_aaaaaaaa", created_at: "2030-01-01T12:00:00Z", expires_at: "2999-01-01T12:00:00Z", ...over,
});

let keys: ProvisioningKey[];
let refusal: ReturnType<typeof refuse> | null;

beforeEach(() => {
  keys = [
    key({ id: "setup", name: "workspace setup", created_by_name: "Ada", last_used_at: "2030-02-03T12:00:00Z", expires_at: "2999-01-01T12:00:00Z" }),
    key({ id: "old", name: "old script", expires_at: "2020-01-01T12:00:00Z" }),
  ];
  refusal = null;
  window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as unknown as typeof window.matchMedia;
});
afterEach(() => {
  cleanup();
  session.reset();
  vi.unstubAllGlobals();
});

function home(role: SiteRole) {
  const server = strictServer({
    "GET /me": { sign_in: "optional", user: { id: "ada", email: "ada@example.com", display_name: "Ada", site_role: role } },
    "GET /projects": ({ query }: Call) => paginate([], query),
    "GET /provisioning-keys": () => keys,
    "POST /provisioning-keys": ({ body }: Call) => {
      if (refusal) return refusal;
      const made = key({ id: "made", ...(body as object) });
      keys = [...keys, made];
      return { ...made, provisioning_key: "hdn_prov_made_secret" };
    },
    "DELETE /provisioning-keys/{keyID}": ({ params }: Call) => {
      if (refusal) return refusal;
      keys = keys.filter((k) => k.id !== params.keyID);
      return {};
    },
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <ProjectListPage />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return server;
}

async function open() {
  const server = home("admin");
  fireEvent.click(await screen.findByRole("button", { name: "Provisioning Keys" }));
  await screen.findByText("workspace setup");
  return server;
}

const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

describe("provisioning keys", () => {
  it("are not offered to a Hadron User", async () => {
    const server = home("user");
    await screen.findByText(/Ask a Project Admin to add you/);
    expect(screen.queryByRole("button", { name: "Provisioning Keys" })).toBeNull();
    expect(server.calls.some((c) => c.path.includes("provisioning"))).toBe(false);
  });

  it("are listed with who made them, their use and their expiry", async () => {
    const server = await open();
    expect(screen.getByText(/by Ada · last used .* · expires/)).toBeTruthy();
    expect(screen.getByText(/never used · expired/)).toBeTruthy();
    expect(server.refusals).toEqual([]);
  });

  it("a Hadron Admin makes one and sees it once", async () => {
    const server = await open();
    expect((screen.getByRole("button", { name: "Create Key" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.submit(screen.getByRole("form", { name: "Create a provisioning key" })); // nothing to send
    type("Name of the provisioning key", " nightly ");
    type("Expires on", lastKeyExpiry());
    press("Create Key");
    expect(await screen.findByText("hdn_prov_made_secret")).toBeTruthy();
    expect(server.calls.filter((c) => c.method === "POST").map((c) => c.body)).toEqual([
      { name: "nightly", expires_at: expiryFromDateInput(lastKeyExpiry()) },
    ]);
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    press("Provisioning Keys");
    expect(await screen.findByText("nightly")).toBeTruthy();
    expect(screen.queryByText("hdn_prov_made_secret")).toBeNull();
    expect(server.refusals).toEqual([]);
  });

  it("expire in 90 days unless another day is chosen, and always on some day within a year", async () => {
    const server = await open();
    const day = screen.getByLabelText("Expires on") as HTMLInputElement;
    const create = screen.getByRole("button", { name: "Create Key" }) as HTMLButtonElement;
    expect([day.value, day.required, day.max]).toEqual([usualExpiry(), true, lastKeyExpiry()]);
    type("Name of the provisioning key", "nightly");
    for (const [value, said] of [["", /Choose the day/], ["2020-01-01", /in the past/], ["2999-01-01", /a year at most/]] as const) {
      type("Expires on", value);
      expect(screen.getByText(said)).toBeTruthy();
      expect(day.getAttribute("aria-invalid")).toBe("true");
      expect(create.disabled).toBe(true);
      fireEvent.submit(screen.getByRole("form", { name: "Create a provisioning key" }));
    }
    expect(server.calls.some((c) => c.method === "POST")).toBe(false);
    type("Expires on", usualExpiry());
    press("Create Key");
    await screen.findByText("hdn_prov_made_secret");
    expect(server.calls.find((c) => c.method === "POST")?.body).toEqual({ name: "nightly", expires_at: expiryFromDateInput(usualExpiry()) });
  });

  it("revoking one asks first, and takes its secret off the page", async () => {
    const server = await open();
    type("Name of the provisioning key", "nightly");
    press("Create Key");
    await screen.findByText("hdn_prov_made_secret");
    press("Revoke nightly");
    press("Cancel");
    expect(server.calls.some((c) => c.method === "DELETE")).toBe(false);
    press("Revoke nightly");
    press("Revoke");
    await waitFor(() => expect(screen.queryByText("nightly")).toBeNull());
    expect(screen.queryByText("hdn_prov_made_secret")).toBeNull();
  });

  it("says why the server refused", async () => {
    await open();
    refusal = refuse(409, "DUPLICATE_KEY_NAME", "a key with that name already exists");
    type("Name of the provisioning key", "workspace setup");
    press("Create Key");
    expect((await screen.findByRole("alert")).textContent).toContain("already exists");
  });

  it("says so when there are none", async () => {
    keys = [];
    home("admin");
    fireEvent.click(await screen.findByRole("button", { name: "Provisioning Keys" }));
    expect(await screen.findByText("There are no provisioning keys.")).toBeTruthy();
  });
});
