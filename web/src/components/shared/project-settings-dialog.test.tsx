// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ProjectSettingsDialog } from "./project-settings-dialog";
import { expiryFromDateInput } from "@/lib/api-keys";
import type { ApiKey, Project } from "@/lib/types";

const project: Project = {
  id: "p1",
  name: "Demo",
  slug: "demo",
  code: "DMO",
  default_branch: "main",
  created_at: "2030-01-01T00:00:00Z",
  updated_at: "2030-01-01T00:00:00Z",
};

const baseKey = {
  tool_set: "core" as const,
  access: "contributor" as const,
  project_id: "p1",
  created_at: "2030-01-01T00:00:00Z",
};

let keys: ApiKey[];
let posted: Record<string, unknown>[];
let patched: Record<string, unknown>[];
let keyPatches: { url: string; body: Record<string, unknown> }[];
let keyPatchFails: boolean;
let patchReply: () => Response;

function envelope(data: unknown, status = 200) {
  return new Response(JSON.stringify({ data }), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  keys = [
    { ...baseKey, id: "k1", name: "default", key_prefix: "hdn_proj_aaaaaaaa", role: "agent" },
    {
      ...baseKey,
      id: "k2",
      name: "boss",
      key_prefix: "hdn_proj_bbbbbbbb",
      role: "owner",
      agent_id: "chris",
      expires_at: "2999-03-04T12:00:00Z",
    },
    {
      ...baseKey,
      id: "k3",
      name: "old-worker",
      key_prefix: "hdn_proj_cccccccc",
      role: "agent",
      agent_id: "claude-old",
      expires_at: "2001-02-03T12:00:00Z",
    },
  ];
  posted = [];
  patched = [];
  keyPatches = [];
  keyPatchFails = false;
  patchReply = () => envelope({ ...project, name: "Renamed" });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith("/projects/demo/keys") && init?.method === "POST") {
        const body = JSON.parse(String(init.body));
        posted.push(body);
        const created = {
          ...baseKey,
          id: `k${keys.length + 1}`,
          key_prefix: "hdn_proj_dddddddd",
          role: "agent" as const,
          ...body,
        };
        keys = [...keys, created];
        return envelope({ ...created, api_key: "hdn_proj_dddddddd_secret" }, 201);
      }
      if (url.endsWith("/projects/demo/keys")) return envelope(keys);
      if (url.includes("/projects/demo/keys/") && init?.method === "PATCH") {
        if (keyPatchFails)
          return new Response(JSON.stringify({ error: { code: "NOT_FOUND", message: "no such key" } }), {
            status: 404,
            headers: { "Content-Type": "application/json" },
          });
        const id = url.split("/").pop()!;
        const body = JSON.parse(String(init.body));
        keyPatches.push({ url: id, body });
        keys = keys.map((k) => (k.id === id ? { ...k, ...body } : k));
        return envelope(keys.find((k) => k.id === id));
      }
      if (url.endsWith("/projects/demo") && init?.method === "PATCH") {
        patched.push(JSON.parse(String(init.body)));
        return patchReply();
      }
      return new Response("not found", { status: 404 });
    }),
  );
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function openDialog(shown: Project = project) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ProjectSettingsDialog project={shown} />
    </QueryClientProvider>,
  );
  fireEvent.click(screen.getByRole("button", { name: "Project settings" }));
}

// The row of the key list that holds the key with this name.
async function keyRow(name: string) {
  const label = await screen.findByText(name);
  return within(label.closest("div.rounded-md") as HTMLElement);
}

describe("ProjectSettingsDialog key list", () => {
  it("shows each key's role", async () => {
    openDialog();
    expect((await keyRow("default")).getByText("agent")).toBeTruthy();
    const owner = (await keyRow("boss")).getByText("owner");
    expect(owner.className).toContain("text-chart-4");
  });

  it("shows the agent label, or says there is none", async () => {
    openDialog();
    expect((await keyRow("boss")).getByText("chris")).toBeTruthy();
    expect((await keyRow("default")).getByText(/No agent label/)).toBeTruthy();
  });

  it("shows the expiry, or says there is none", async () => {
    openDialog();
    expect((await keyRow("default")).getByText(/no expiry/)).toBeTruthy();
    const row = await keyRow("boss");
    expect(row.getByText(/expires .*2999/)).toBeTruthy();
    expect(row.queryByText("expired")).toBeNull();
  });

  it("marks a key that is past its expiry", async () => {
    openDialog();
    const row = await keyRow("old-worker");
    expect(row.getByText("expired").className).toContain("text-status-error");
    expect(row.getByText(/expired .*2001/)).toBeTruthy();
  });
});

describe("ProjectSettingsDialog owner keys", () => {
  it("offers rotate and revoke for an agent key but not for an owner key", async () => {
    openDialog();
    const agent = await keyRow("default");
    expect(agent.getByTitle("Rotate secret")).toBeTruthy();
    expect(agent.getByTitle("Revoke key")).toBeTruthy();

    const owner = await keyRow("boss");
    expect(owner.queryByTitle("Rotate secret")).toBeNull();
    expect(owner.queryByTitle("Revoke key")).toBeNull();
    expect(owner.getByText(/with an owner key/)).toBeTruthy();
  });

  it("says how an owner key is made instead of offering one", async () => {
    openDialog();
    await keyRow("default");
    expect(screen.getByText(/cannot be created in the browser/)).toBeTruthy();
    expect(
      screen.getByText(/hadron keys create --project demo --name owner --role owner/),
    ).toBeTruthy();
    // The form has no way to ask for a role.
    expect(screen.queryByLabelText(/role/i)).toBeNull();
  });
});

describe("ProjectSettingsDialog MCP tools of a key", () => {
  it("shows an agent key's tools and changes them", async () => {
    openDialog();
    await keyRow("default");
    const select = screen.getByLabelText("MCP tools of default") as HTMLSelectElement;
    expect(select.value).toBe("core");

    fireEvent.change(select, { target: { value: "planner" } });
    await waitFor(() => expect(keyPatches).toEqual([{ url: "k1", body: { tool_set: "planner" } }]));
    await waitFor(() => expect((screen.getByLabelText("MCP tools of default") as HTMLSelectElement).value).toBe("planner"));
  });

  it("only shows an owner key's tools", async () => {
    openDialog();
    expect((await keyRow("boss")).getByText(/MCP tools: core/)).toBeTruthy();
    expect(screen.queryByLabelText("MCP tools of boss")).toBeNull();
  });

  it("says why a change was refused", async () => {
    keyPatchFails = true;
    openDialog();
    await keyRow("default");
    fireEvent.change(screen.getByLabelText("MCP tools of default"), { target: { value: "planner" } });
    expect(await screen.findByText("no such key")).toBeTruthy();
  });
});

describe("ProjectSettingsDialog key creation", () => {
  it("sends the agent label and expiry with the name", async () => {
    openDialog();
    await keyRow("default");

    fireEvent.change(screen.getByLabelText("New key name"), { target: { value: " planner " } });
    fireEvent.change(screen.getByLabelText("Agent label"), { target: { value: " claude-a " } });
    fireEvent.change(screen.getByLabelText("MCP tools of the new key"), { target: { value: "coordinator" } });
    fireEvent.change(screen.getByLabelText("Expires on"), { target: { value: "2999-01-02" } });
    fireEvent.click(screen.getByRole("button", { name: /Create Key/ }));

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0]).toEqual({
      name: "planner",
      access: "contributor",
      agent_id: "claude-a",
      tool_set: "coordinator",
      expires_at: expiryFromDateInput("2999-01-02"),
    });

    // The new key appears with its secret, and the form is cleared.
    expect(await screen.findByText("hdn_proj_dddddddd_secret")).toBeTruthy();
    expect((await keyRow("planner")).getByText("claude-a")).toBeTruthy();
    expect((screen.getByLabelText("Agent label") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("Expires on") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("MCP tools of the new key") as HTMLSelectElement).value).toBe("core");
  });

  it("sends the name and the core tools when the optional fields are empty", async () => {
    openDialog();
    await keyRow("default");

    const name = screen.getByLabelText("New key name");
    fireEvent.change(name, { target: { value: "plain" } });
    fireEvent.submit(name.closest("form")!);

    await waitFor(() => expect(posted).toHaveLength(1));
    expect(posted[0]).toEqual({ name: "plain", access: "contributor", tool_set: "core" });
  });

  it("does nothing without a name", async () => {
    openDialog();
    await keyRow("default");
    fireEvent.submit(screen.getByLabelText("New key name").closest("form")!);
    expect(posted).toHaveLength(0);
  });

  it("offers an eleventh key: how many there may be is the server's to say", async () => {
    keys = Array.from({ length: 10 }, (_, i) => ({ ...keys[0], id: `k${i}`, name: `key ${i}` }));
    openDialog();
    await keyRow("key 9");
    fireEvent.change(screen.getByLabelText("New key name"), { target: { value: "eleventh" } });
    fireEvent.click(screen.getByRole("button", { name: "Create Key" }));
    await waitFor(() => expect(posted).toHaveLength(1));
  });
});

describe("ProjectSettingsDialog project fields", () => {
  it("saves the edited fields and never sends the code", async () => {
    openDialog();
    fireEvent.change(screen.getByDisplayValue("Demo"), { target: { value: " Renamed " } });
    fireEvent.click(screen.getByRole("button", { name: "Save Changes" }));

    expect(await screen.findByText("Saved")).toBeTruthy();
    expect(patched).toEqual([
      { name: "Renamed", description: "", repository: "", default_branch: "main" },
    ]);
  });

  it("shows the server's message when the update is refused", async () => {
    const message = "name is too long: 300 characters, the limit is 255";
    patchReply = () =>
      new Response(JSON.stringify({ error: { code: "BAD_REQUEST", message } }), {
        status: 400,
        headers: { "Content-Type": "application/json" },
      });
    openDialog();
    fireEvent.click(screen.getByRole("button", { name: "Save Changes" }));

    expect(await screen.findByText(`Failed to save: ${message}`)).toBeTruthy();
    expect(screen.queryByText("Saved")).toBeNull();
  });
});

describe("ProjectSettingsDialog workflow settings", () => {
  const closeOnMerge = () =>
    screen.getByRole("switch", { name: "Close tickets when their pull request merges" });
  const minutes = (label: string) => screen.getByLabelText(label) as HTMLInputElement;

  it("shows the defaults for a project that has set nothing", () => {
    openDialog();
    expect(closeOnMerge().getAttribute("aria-checked")).toBe("false");
    expect(minutes("Lane is stale after (minutes)").value).toBe("30");
    expect(minutes("Implementer").value).toBe("120");
    expect(minutes("Reviewer").value).toBe("45");
    expect(minutes("Chore").value).toBe("30");
    expect(minutes("Other").value).toBe("60");
  });

  it("says what closing on merge does and how a wrong close is undone", () => {
    openDialog();
    const help = screen.getByText(/a reported merge closes it as\s+done/);
    expect(help.textContent).toMatch(/from in\s+progress to in review/);
    expect(help.textContent).toMatch(/reopened with an owner\s+key \(hadron reopen\)/);
    // The switch is described by that sentence.
    expect(closeOnMerge().getAttribute("aria-describedby")).toBe(help.id);
  });

  it("shows the project's own settings", () => {
    openDialog({
      ...project,
      settings: {
        merged_means_done: true,
        lane_stale_minutes: 12,
        run_overdue_minutes: { implementer: 200, reviewer: 20, chore: 5, other: 9 },
      },
    });
    expect(closeOnMerge().getAttribute("aria-checked")).toBe("true");
    expect(minutes("Lane is stale after (minutes)").value).toBe("12");
    expect(minutes("Implementer").value).toBe("200");
    expect(minutes("Other").value).toBe("9");
  });

  it("shows whether the GitHub sync is on, and the owner's command that changes it", () => {
    openDialog();
    expect(screen.getByTestId("github-sync").textContent).toBe("off");
    expect(screen.getByText("hadron settings set github-sync on")).toBeTruthy();
    cleanup();

    openDialog({ ...project, settings: { github_sync: true } });
    expect(screen.getByTestId("github-sync").textContent).toBe("on");
    expect(screen.getByText("hadron settings set github-sync off")).toBeTruthy();
    // It is shown, not offered: nothing here switches it.
    expect(screen.queryByRole("switch", { name: /GitHub sync/ })).toBeNull();
  });

  it("saves the switches and every threshold, and nothing else", async () => {
    openDialog();
    fireEvent.click(closeOnMerge());
    fireEvent.click(screen.getByRole("switch", { name: "Keep coordinator's notes" }));
    fireEvent.change(minutes("Lane is stale after (minutes)"), { target: { value: "20" } });
    fireEvent.change(minutes("Reviewer"), { target: { value: "90" } });
    fireEvent.click(screen.getByRole("button", { name: "Save Workflow" }));

    expect(await screen.findByText("Workflow saved")).toBeTruthy();
    expect(patched).toEqual([
      {
        settings: {
          merged_means_done: true,
          coordinator_notes: true,
          lane_stale_minutes: 20,
          run_overdue_minutes: { implementer: 120, reviewer: 90, chore: 30, other: 60 },
        },
      },
    ]);
    // Saving the settings is not saving the project's fields.
    expect(screen.queryByText("Saved")).toBeNull();

    // A further edit takes the confirmation away.
    fireEvent.click(closeOnMerge());
    expect(screen.queryByText("Workflow saved")).toBeNull();
  });

  it("shows the server's refusal beside the settings", async () => {
    const message =
      "settings.lane_stale_minutes: expected a whole number of minutes from 1 to 10080, got 0";
    patchReply = () =>
      new Response(JSON.stringify({ error: { code: "BAD_REQUEST", message } }), {
        status: 400,
        headers: { "Content-Type": "application/json" },
      });
    openDialog();
    fireEvent.change(minutes("Lane is stale after (minutes)"), { target: { value: "0" } });
    fireEvent.click(screen.getByRole("button", { name: "Save Workflow" }));

    expect(await screen.findByText(`Failed to save: ${message}`)).toBeTruthy();
    expect(patched).toHaveLength(1);
    expect(screen.queryByText("Workflow saved")).toBeNull();
  });

  it("does not send a threshold that is empty", () => {
    openDialog();
    fireEvent.change(minutes("Chore"), { target: { value: "" } });
    const save = screen.getByRole("button", { name: "Save Workflow" }) as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    expect(screen.getByText("Every threshold needs a number of minutes.")).toBeTruthy();
    fireEvent.click(save);
    expect(patched).toHaveLength(0);

    fireEvent.change(minutes("Chore"), { target: { value: "15" } });
    expect(save.disabled).toBe(false);
    expect(screen.queryByText("Every threshold needs a number of minutes.")).toBeNull();
  });

  it("starts again from the project's settings when it is reopened", () => {
    openDialog();
    fireEvent.change(minutes("Other"), { target: { value: "5" } });
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    fireEvent.click(screen.getByRole("button", { name: "Project settings" }));
    expect(minutes("Other").value).toBe("60");
  });
});
