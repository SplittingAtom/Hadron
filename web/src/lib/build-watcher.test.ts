// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { pageBuildId } from "./build-id";
import {
  BUILD_URL,
  createBuildWatcher,
  fetchServedBuildId,
  isImportError,
  MIN_CHECK_GAP_MS,
  PERIODIC_CHECK_MS,
  watchForNewBuild,
  type BuildWatcher,
} from "./build-watcher";

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  document.head.innerHTML = "";
  document.body.innerHTML = "";
});

describe("pageBuildId", () => {
  it("reads the id the build stamped into the page", () => {
    document.head.innerHTML = '<meta name="hadron-build" content="abc123">';
    expect(pageBuildId(document)).toBe("abc123");
  });

  it("is undefined for a page without one (the dev server), or with an empty one", () => {
    expect(pageBuildId(document)).toBeUndefined();
    document.head.innerHTML = '<meta name="hadron-build" content="">';
    expect(pageBuildId(document)).toBeUndefined();
  });
});

function setup(served: Array<string | undefined | Promise<string | undefined>>) {
  let now = 1_000_000;
  const fetchServedId = vi.fn(async () => (served.length > 1 ? served.shift() : served[0]));
  const watcher = createBuildWatcher({ current: "build-1", fetchServedId, now: () => now });
  return { watcher, fetchServedId, advance: (ms: number) => void (now += ms) };
}

describe("createBuildWatcher", () => {
  it("is not stale while the server serves the page's own build", async () => {
    const { watcher, fetchServedId } = setup(["build-1"]);
    expect(await watcher.check("visible")).toBe(false);
    expect(watcher.isStale()).toBe(false);
    expect(fetchServedId).toHaveBeenCalledTimes(1);
  });

  it("becomes stale when the server serves another build, and tells its listeners once", async () => {
    const { watcher } = setup(["build-2"]);
    const listener = vi.fn();
    const stop = watcher.subscribe(listener);
    expect(await watcher.check("visible")).toBe(true);
    expect(watcher.isStale()).toBe(true);
    expect(listener).toHaveBeenCalledTimes(1);
    stop();
  });

  it("stays stale and asks no more, even if the old build answers again", async () => {
    const { watcher, fetchServedId, advance } = setup(["build-2", "build-1"]);
    await watcher.check("visible");
    advance(PERIODIC_CHECK_MS);
    expect(await watcher.check("periodic")).toBe(true);
    expect(await watcher.check("load-error")).toBe(true);
    expect(fetchServedId).toHaveBeenCalledTimes(1);
  });

  it("treats an unreachable server as unchanged", async () => {
    const { watcher } = setup([undefined]);
    expect(await watcher.check("visible")).toBe(false);
    expect(await watcher.check("periodic")).toBe(false);
    expect(watcher.isStale()).toBe(false);
  });

  it("treats an unreachable server as a deploy when a file of the page just failed to load", async () => {
    const { watcher } = setup([undefined]);
    expect(await watcher.check("load-error")).toBe(true);
  });

  it("asks at most once per 30 seconds", async () => {
    const { watcher, fetchServedId, advance } = setup(["build-1"]);
    await watcher.check("visible");
    advance(MIN_CHECK_GAP_MS - 1);
    expect(await watcher.check("visible")).toBe(false);
    expect(await watcher.check("periodic")).toBe(false);
    expect(fetchServedId).toHaveBeenCalledTimes(1);
    advance(1);
    await watcher.check("visible");
    expect(fetchServedId).toHaveBeenCalledTimes(2);
  });

  it("asks at once after a failed load, whatever was asked just before", async () => {
    const { watcher, fetchServedId } = setup(["build-1", "build-2"]);
    await watcher.check("visible");
    expect(await watcher.check("load-error")).toBe(true);
    expect(fetchServedId).toHaveBeenCalledTimes(2);
  });

  it("shares one request between overlapping checks", async () => {
    let answer!: (id: string) => void;
    const { watcher, fetchServedId } = setup([new Promise<string | undefined>((r) => (answer = r))]);
    const first = watcher.check("visible");
    const second = watcher.check("periodic");
    expect(fetchServedId).toHaveBeenCalledTimes(1);
    answer("build-2");
    expect(await Promise.all([first, second])).toEqual([true, true]);
  });

  it("shares one request between several failed loads", async () => {
    const { watcher, fetchServedId } = setup(["build-2"]);
    await Promise.all([watcher.check("load-error"), watcher.check("load-error"), watcher.check("visible")]);
    expect(fetchServedId).toHaveBeenCalledTimes(1);
  });

  it("does not let a failed load inherit 'unreachable means unchanged' from a request under way", async () => {
    let answer!: (id: string | undefined) => void;
    const { watcher, fetchServedId } = setup([
      new Promise<string | undefined>((r) => (answer = r)),
      undefined,
    ]);
    const routine = watcher.check("visible");
    const afterFailure = watcher.check("load-error");
    expect(fetchServedId).toHaveBeenCalledTimes(2);
    answer(undefined);
    expect(await afterFailure).toBe(true);
    await routine;
    expect(watcher.isStale()).toBe(true);
  });

  it("stops telling a listener that unsubscribed", async () => {
    const { watcher } = setup(["build-2"]);
    const listener = vi.fn();
    watcher.subscribe(listener)();
    await watcher.check("visible");
    expect(listener).not.toHaveBeenCalled();
  });
});

describe("fetchServedBuildId", () => {
  function answer(response: Response | Error) {
    const fetchMock = vi.fn(async () => {
      if (response instanceof Error) throw response;
      return response;
    });
    vi.stubGlobal("fetch", fetchMock);
    return fetchMock;
  }

  it("reads the id from build.json, uncached", async () => {
    const fetchMock = answer(new Response('{"id":"build-2"}'));
    expect(await fetchServedBuildId()).toBe("build-2");
    expect(fetchMock).toHaveBeenCalledWith(BUILD_URL, { cache: "no-store" });
    expect(BUILD_URL).toBe("/build.json");
  });

  it.each([
    ["the server is unreachable", new TypeError("Failed to fetch")],
    ["the file is missing", new Response("not found", { status: 404 })],
    ["the answer is the page, not JSON", new Response("<!doctype html>")],
    ["the answer has no id", new Response("{}")],
    ["the id is empty", new Response('{"id":""}')],
    ["the id is not text", new Response('{"id":7}')],
    ["the answer is null", new Response("null")],
  ])("is undefined when %s", async (_what, response) => {
    answer(response);
    expect(await fetchServedBuildId()).toBeUndefined();
  });
});

describe("isImportError", () => {
  it("knows each browser's wording for a dynamic import that failed", () => {
    expect(isImportError(new TypeError("Failed to fetch dynamically imported module: /assets/x.js"))).toBe(true);
    expect(isImportError(new TypeError("Importing a module script failed."))).toBe(true);
    expect(isImportError(new TypeError("error loading dynamically imported module"))).toBe(true);
    expect(isImportError(new Error("Unable to preload CSS for /assets/x.css"))).toBe(true);
    expect(isImportError(new Error("boom"))).toBe(false);
    expect(isImportError("Failed to fetch dynamically imported module")).toBe(false);
  });
});

describe("watchForNewBuild", () => {
  let watcher: BuildWatcher & { check: ReturnType<typeof vi.fn> };
  let stop: () => void;
  let visibility: DocumentVisibilityState;

  beforeEach(() => {
    vi.useFakeTimers();
    visibility = "visible";
    vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visibility);
    watcher = {
      check: vi.fn(async () => false),
      isStale: () => false,
      subscribe: () => () => {},
    };
    stop = watchForNewBuild(window, watcher);
  });
  afterEach(() => {
    stop();
    vi.restoreAllMocks();
  });

  it("does not check when it starts", () => {
    expect(watcher.check).not.toHaveBeenCalled();
  });

  it("checks when the tab becomes visible, and not when it is hidden", () => {
    visibility = "hidden";
    document.dispatchEvent(new Event("visibilitychange"));
    expect(watcher.check).not.toHaveBeenCalled();
    visibility = "visible";
    document.dispatchEvent(new Event("visibilitychange"));
    expect(watcher.check).toHaveBeenCalledExactlyOnceWith("visible");
  });

  it("checks when the window gains focus", () => {
    window.dispatchEvent(new Event("focus"));
    expect(watcher.check).toHaveBeenCalledExactlyOnceWith("visible");
  });

  it("checks every ten minutes", () => {
    vi.advanceTimersByTime(PERIODIC_CHECK_MS - 1);
    expect(watcher.check).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(watcher.check).toHaveBeenCalledExactlyOnceWith("periodic");
    vi.advanceTimersByTime(PERIODIC_CHECK_MS);
    expect(watcher.check).toHaveBeenCalledTimes(2);
  });

  it("checks at once when a script or a stylesheet of the build fails to load", () => {
    const script = document.createElement("script");
    script.src = "/assets/index-Ab12.js";
    document.body.append(script);
    script.dispatchEvent(new Event("error"));
    expect(watcher.check).toHaveBeenCalledExactlyOnceWith("load-error");

    const link = document.createElement("link");
    link.href = "/assets/index-Cd34.css";
    document.body.append(link);
    link.dispatchEvent(new Event("error"));
    expect(watcher.check).toHaveBeenCalledTimes(2);
  });

  it("ignores a failed load that is not a file of the build, and other errors", () => {
    const script = document.createElement("script");
    script.src = "https://example.com/widget.js";
    const image = document.createElement("img");
    image.src = "/assets/logo.png";
    document.body.append(script, image);
    script.dispatchEvent(new Event("error"));
    image.dispatchEvent(new Event("error"));
    document.body.dispatchEvent(new ErrorEvent("error", { error: new Error("boom") }));
    window.dispatchEvent(Object.assign(new Event("unhandledrejection"), { reason: new Error("boom") }));
    expect(watcher.check).not.toHaveBeenCalled();
  });

  it("checks at once when a dynamic import fails, thrown or rejected", () => {
    const failure = new TypeError("Failed to fetch dynamically imported module: /assets/page-Ef56.js");
    document.body.dispatchEvent(new ErrorEvent("error", { error: failure }));
    window.dispatchEvent(Object.assign(new Event("unhandledrejection"), { reason: failure }));
    expect(watcher.check.mock.calls).toEqual([["load-error"], ["load-error"]]);
  });

  it("checks at once on Vite's preload error", () => {
    window.dispatchEvent(new Event("vite:preloadError"));
    expect(watcher.check).toHaveBeenCalledExactlyOnceWith("load-error");
  });

  it("stops every check when stopped", () => {
    stop();
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event("focus"));
    window.dispatchEvent(new Event("vite:preloadError"));
    document.body.dispatchEvent(new ErrorEvent("error", { error: new TypeError("Importing a module script failed.") }));
    vi.advanceTimersByTime(PERIODIC_CHECK_MS * 2);
    expect(watcher.check).not.toHaveBeenCalled();
  });
});
