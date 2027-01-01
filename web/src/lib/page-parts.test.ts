// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { IDLE_RETRY_MS, IDLE_START_MS, loadWhenIdle, pagePart } from "./page-parts";

// Loading the other pages while the browser is idle.

function setNavigator(name: string, value: unknown) {
  Object.defineProperty(window.navigator, name, { configurable: true, value });
}

beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(window.navigator, "connection");
  Reflect.deleteProperty(window.navigator, "onLine");
  Reflect.deleteProperty(document, "readyState");
});

const idle = () => false;
const loadsOf = (order: string[]) =>
  ["a", "b", "c"].map((name) => async () => {
    order.push(name);
  });

describe("loadWhenIdle", () => {
  it("loads each part in turn, and nothing before the page had its time", async () => {
    const order: string[] = [];
    let finishFirst = () => {};
    const first = () => {
      order.push("first");
      return new Promise<void>((resolve) => (finishFirst = resolve));
    };
    loadWhenIdle([first, ...loadsOf(order)], idle);
    await vi.advanceTimersByTimeAsync(IDLE_START_MS - 1);
    expect(order).toEqual([]);
    await vi.advanceTimersByTimeAsync(1000);
    expect(order).toEqual(["first"]);
    finishFirst();
    await vi.advanceTimersByTimeAsync(1000);
    expect(order).toEqual(["first", "a", "b", "c"]);
  });

  it("waits for the browser to be idle where the browser can say so", async () => {
    const order: string[] = [];
    const waiting: (() => void)[] = [];
    vi.stubGlobal("requestIdleCallback", (run: () => void) => waiting.push(run));
    loadWhenIdle(loadsOf(order), idle);
    await vi.advanceTimersByTimeAsync(IDLE_START_MS * 5);
    expect(order).toEqual([]);
    waiting.shift()!();
    await vi.advanceTimersByTimeAsync(1000);
    expect(order).toEqual(["a"]);
  });

  it("waits for the page's own load", async () => {
    const order: string[] = [];
    Object.defineProperty(document, "readyState", { configurable: true, value: "interactive" });
    loadWhenIdle(loadsOf(order), idle);
    await vi.advanceTimersByTimeAsync(IDLE_START_MS * 5);
    expect(order).toEqual([]);
    window.dispatchEvent(new Event("load"));
    await vi.advanceTimersByTimeAsync(IDLE_START_MS + 1000);
    expect(order).toEqual(["a", "b", "c"]);
  });

  it("waits while the page is reading data, and while there is no network", async () => {
    const order: string[] = [];
    let busy = true;
    setNavigator("onLine", false);
    loadWhenIdle(loadsOf(order), () => busy);
    await vi.advanceTimersByTimeAsync(IDLE_START_MS * 3);
    busy = false;
    await vi.advanceTimersByTimeAsync(IDLE_RETRY_MS * 3);
    expect(order).toEqual([]);
    setNavigator("onLine", true);
    await vi.advanceTimersByTimeAsync(IDLE_RETRY_MS * 3);
    expect(order).toEqual(["a", "b", "c"]);
  });

  it("loads nothing for somebody who asked for less data", async () => {
    const order: string[] = [];
    setNavigator("connection", { saveData: true });
    loadWhenIdle(loadsOf(order), idle)();
    await vi.advanceTimersByTimeAsync(IDLE_START_MS * 5);
    expect(order).toEqual([]);
  });

  it("stops at a part that fails, and when it is told to", async () => {
    const order: string[] = [];
    loadWhenIdle([() => Promise.reject(new Error("gone")), ...loadsOf(order)], idle);
    const stop = loadWhenIdle(loadsOf(order), idle);
    await vi.advanceTimersByTimeAsync(IDLE_START_MS - 1);
    stop();
    await vi.advanceTimersByTimeAsync(IDLE_START_MS * 5);
    expect(order).toEqual([]);
  });
});

describe("pagePart", () => {
  it("fetches nothing until it is asked to", async () => {
    const fetchPage = vi.fn(async () => () => null);
    const part = pagePart(fetchPage);
    expect(fetchPage).not.toHaveBeenCalled();
    await part.load();
    expect(fetchPage).toHaveBeenCalledTimes(1);
  });
});
