// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { Link, MemoryRouter, Route, Routes, useNavigate } from "react-router-dom";
import { pagePart, SLOW_PART_MS } from "@/lib/page-parts";
import { PageArea } from "./page-area";
import { PageLoading } from "./page-loading";

// What stands in the place of a page that is on its way or cannot be shown.

const TITLE = "This page could not be loaded";

beforeEach(() => {
  // React reports every error a boundary catches.
  vi.spyOn(console, "error").mockImplementation(() => {});
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

function deferred() {
  let arrive = () => {};
  const promise = new Promise<void>((resolve) => (arrive = resolve));
  return { promise, arrive };
}

function Back() {
  const navigate = useNavigate();
  return <button onClick={() => navigate(-1)}>Back</button>;
}

function show(other: React.ReactNode, at = "/", reload = vi.fn()) {
  render(
    <MemoryRouter initialEntries={[at]}>
      <header>
        <Link to="/">Home</Link> <Link to="/other">Other</Link> <Link to="/other?tab=2">Tab</Link>
        <Link to="/broken">Broken</Link> <Back />
      </header>
      <PageArea reload={reload}>
        <Routes>
          <Route path="/" element={<p>home page</p>} />
          <Route path="/other" element={other} />
          <Route path="/broken" element={<Broken />} />
        </Routes>
      </PageArea>
      <PageLoading />
    </MemoryRouter>,
  );
  return reload;
}

function Broken(): React.ReactNode {
  throw new Error("x is undefined");
}

const click = (name: string) => act(async () => void fireEvent.click(screen.getByText(name)));

describe("a page whose part is on its way", () => {
  it("leaves the page before it in place, and says so only when it takes long", async () => {
    vi.useFakeTimers();
    const wait = deferred();
    const part = pagePart(() => wait.promise.then(() => () => <p>other page</p>));
    show(<part.Page />);
    const region = screen.getByRole("status");
    await click("Other");
    await act(() => vi.advanceTimersByTimeAsync(SLOW_PART_MS - 50));
    expect(screen.getByText("home page")).toBeTruthy();
    expect(region.textContent).toBe("");

    await act(() => vi.advanceTimersByTimeAsync(100));
    expect(screen.getByRole("status")).toBe(region);
    expect(region.textContent).toBe("Loading the page...");

    await act(async () => wait.arrive());
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(screen.getByText("other page")).toBeTruthy();
    expect(screen.queryByText("home page")).toBeNull();
    expect(region.textContent).toBe("");
  });

  it("shows the first page as soon as it arrives, without React's 300 ms", async () => {
    vi.useFakeTimers();
    const wait = deferred();
    const part = pagePart(() => wait.promise.then(() => () => <p>other page</p>));
    show(<part.Page />, "/other");
    await act(() => vi.advanceTimersByTimeAsync(20));
    expect(screen.queryByText("other page")).toBeNull();
    await act(async () => wait.arrive());
    expect(screen.getByText("other page")).toBeTruthy();
  });

  it("is shown at once when its part was loaded before", async () => {
    const fetchPage = vi.fn(async () => () => <p>other page</p>);
    const part = pagePart(fetchPage);
    await part.load();
    show(<part.Page />, "/other");
    expect(screen.getByText("other page")).toBeTruthy();
    expect(fetchPage).toHaveBeenCalledTimes(1);
  });
});

describe("a page that cannot be shown", () => {
  const gone = () =>
    pagePart(() => Promise.reject(new TypeError("Failed to fetch dynamically imported module: /assets/x.js")));

  it("says that a part is missing, keeps what is around it, and reloads on request", async () => {
    const part = gone();
    const reload = show(<part.Page />);
    await click("Other");
    expect((await screen.findByRole("alert")).textContent).toContain("Hadron may have been updated");
    expect(screen.getByRole("heading", { name: TITLE })).toBeTruthy();
    expect(screen.getByText("Home")).toBeTruthy();
    expect(reload).not.toHaveBeenCalled();
    await click("Reload");
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it("says something else when the page itself failed", async () => {
    show(null, "/broken");
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain(TITLE);
    expect(alert.textContent).toContain("Something went wrong while showing it");
  });

  it("goes away with Back, and with a link to another page", async () => {
    const part = gone();
    show(<part.Page />);
    await click("Other");
    await screen.findByRole("alert");
    await click("Back");
    expect(await screen.findByText("home page")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();

    await click("Broken");
    expect(screen.getByRole("alert").textContent).toContain("Something went wrong");
    // From one failed page to another: the message is the second one's.
    await click("Other");
    expect((await screen.findByRole("alert")).textContent).toContain("Hadron may have been updated");
    // The same path is the same page.
    await click("Tab");
    expect(screen.getByRole("alert")).toBeTruthy();
    await click("Home");
    expect(await screen.findByText("home page")).toBeTruthy();
  });
});
