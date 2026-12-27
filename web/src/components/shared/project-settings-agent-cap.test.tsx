// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ProjectSettingsDialog } from "./project-settings-dialog";
import { defaultAgentCap } from "@/lib/project-settings";
import type { Project } from "@/lib/types";

const project: Project = {
  id: "p1",
  name: "Demo",
  slug: "demo",
  code: "DMO",
  default_branch: "main",
  created_at: "2030-01-01T00:00:00Z",
  updated_at: "2030-01-01T00:00:00Z",
};

let patched: Record<string, unknown>[];

beforeEach(() => {
  patched = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "PATCH") patched.push(JSON.parse(String(init.body)));
      const data = url.endsWith("/keys") ? [] : project;
      return new Response(JSON.stringify({ data }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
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

describe("defaultAgentCap", () => {
  it("is 3 until the owner sets one", () => {
    expect(defaultAgentCap(undefined)).toBe(3);
    expect(defaultAgentCap({ lane_stale_minutes: 12 })).toBe(3);
    expect(defaultAgentCap({ default_agent_cap: 5 })).toBe(5);
  });
});

describe("ProjectSettingsDialog default agent cap", () => {
  it("shows the default for a project whose owner set none", () => {
    openDialog();
    expect(screen.getByTestId("default-agent-cap").textContent).toBe("3");
  });

  it("shows the cap the owner set", () => {
    openDialog({ ...project, settings: { default_agent_cap: 5 } });
    expect(screen.getByTestId("default-agent-cap").textContent).toBe("5");
  });

  it("says that only the owner changes it, and with which command", () => {
    openDialog();
    const help = screen.getByText(/How many agents a new lane may run at once/);
    expect(help.textContent).toMatch(/Lanes that exist\s+keep their caps/);
    expect(help.textContent).toMatch(/Only the project's owner changes it, with an\s+owner key/);
    expect(help.textContent).toContain("hadron settings set default-agent-cap N");
  });

  it("offers no field for it and never sends it", async () => {
    openDialog({ ...project, settings: { default_agent_cap: 5 } });
    expect(screen.queryByLabelText(/agent cap/i)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Save Workflow" }));
    expect(await screen.findByText("Workflow saved")).toBeTruthy();
    expect(patched).toHaveLength(1);
    expect(patched[0].settings).not.toHaveProperty("default_agent_cap");
  });
});
