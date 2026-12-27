// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createBuildWatcher } from "@/lib/build-watcher";
import { BUILD_FILE_REQUEST, strictServer } from "@/test/strict-server";
import { UpdateNotice } from "./update-notice";

const NOTICE = "Hadron was updated. Reload to get the latest version.";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  document.head.innerHTML = "";
});

function watcherServing(served: string | undefined) {
  return createBuildWatcher({
    current: "build-1",
    fetchServedId: async () => served,
    now: () => Date.now(),
  });
}

describe("UpdateNotice", () => {
  it("is an empty status region until the build changes", async () => {
    const watcher = watcherServing("build-1");
    render(<UpdateNotice watcher={watcher} />);
    await act(() => watcher.check("visible"));
    const region = screen.getByRole("status");
    expect(region.textContent).toBe("");
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("fills the same region when another build is served, without reloading", async () => {
    const reload = vi.fn();
    const watcher = watcherServing("build-2");
    render(<UpdateNotice watcher={watcher} reload={reload} />);
    const region = screen.getByRole("status");
    await act(() => watcher.check("visible"));
    expect(screen.getByRole("status")).toBe(region);
    expect(region.textContent).toContain(NOTICE);
    expect(reload).not.toHaveBeenCalled();
  });

  it("reloads the page when Reload is pressed, and offers nothing to dismiss it", async () => {
    const reload = vi.fn();
    const watcher = watcherServing("build-2");
    render(<UpdateNotice watcher={watcher} reload={reload} />);
    await act(() => watcher.check("visible"));
    const buttons = screen.getAllByRole("button");
    expect(buttons.map((b) => b.textContent)).toEqual(["Reload"]);
    fireEvent.click(buttons[0]);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it("stays empty when the server cannot be reached", async () => {
    const watcher = watcherServing(undefined);
    render(<UpdateNotice watcher={watcher} />);
    await act(() => watcher.check("visible"));
    expect(screen.getByRole("status").textContent).toBe("");
  });

  it("asks the server for build.json when the window gains focus, and shows the notice on another id", async () => {
    document.head.innerHTML = '<meta name="hadron-build" content="build-1">';
    const server = strictServer({ [BUILD_FILE_REQUEST]: { id: "build-2" } });
    render(<UpdateNotice />);
    // Nothing is asked when the page starts.
    expect(server.calls).toEqual([]);
    fireEvent.focus(window);
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain(NOTICE));
    expect(server.calls.map((c) => c.route)).toEqual([BUILD_FILE_REQUEST]);
    expect(server.refusals).toEqual([]);
  });

  it("shows nothing while the server serves the page's own build", async () => {
    document.head.innerHTML = '<meta name="hadron-build" content="build-under-test">';
    const server = strictServer();
    render(<UpdateNotice />);
    fireEvent.focus(window);
    await waitFor(() => expect(server.calls).toHaveLength(1));
    await act(async () => {});
    expect(screen.getByRole("status").textContent).toBe("");
  });

  it("never asks on a page without a build id (the dev server)", async () => {
    const server = strictServer();
    render(<UpdateNotice />);
    fireEvent.focus(window);
    document.dispatchEvent(new Event("visibilitychange"));
    await act(async () => {});
    expect(server.calls).toEqual([]);
    expect(screen.getByRole("status").textContent).toBe("");
  });

  it("stops watching when it is removed", async () => {
    document.head.innerHTML = '<meta name="hadron-build" content="build-1">';
    const server = strictServer();
    render(<UpdateNotice />).unmount();
    fireEvent.focus(window);
    await act(async () => {});
    expect(server.calls).toEqual([]);
  });
});
