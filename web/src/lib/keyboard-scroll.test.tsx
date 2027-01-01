// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { keyboardScroll } from "./keyboard-scroll";

// jsdom lays nothing out: an element here is 100 wide and 100 high, and holds
// 10 for each letter of its text.
let resized: () => void;
beforeEach(() => {
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(100);
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(100);
  vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(100);
  vi.spyOn(HTMLElement.prototype, "scrollWidth", "get").mockImplementation(function (this: HTMLElement) {
    return 10 * (this.textContent ?? "").length;
  });
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(told: () => void) {
        resized = told;
      }
      observe() {}
      disconnect() {}
    },
  );
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const long = "a line that does not fit";
const box = () => screen.getByTestId("box");

describe("what scrolls by itself", () => {
  it("takes a tab stop while it holds more than it shows", async () => {
    const show = (text: string) => (
      <div ref={keyboardScroll} data-testid="box">
        <p>{text}</p>
      </div>
    );
    const { rerender } = render(show("short"));
    expect(box().hasAttribute("tabindex")).toBe(false);
    rerender(show(long));
    await waitFor(() => expect(box().tabIndex).toBe(0));
    expect(screen.getByRole("group", { name: "Scrolls with the arrow keys" })).toBe(box());
    rerender(show("short"));
    await waitFor(() => expect(box().hasAttribute("tabindex")).toBe(false));
    expect(screen.queryByRole("group")).toBeNull();
  });

  it("leaves the stop to a control inside, and keeps the name it was given", async () => {
    const show = (control: boolean) => (
      <div ref={keyboardScroll} role="group" aria-label="Log" data-testid="box">
        {control ? <a href="/x">{long}</a> : <p>{long}</p>}
      </div>
    );
    const { rerender } = render(show(true));
    expect(box().hasAttribute("tabindex")).toBe(false);
    rerender(show(false));
    await waitFor(() => expect(box().tabIndex).toBe(0));
    rerender(show(true));
    await waitFor(() => expect(box().hasAttribute("tabindex")).toBe(false));
    expect(screen.getByRole("group", { name: "Log" })).toBe(box());
  });

  it("is measured again when its size changes", () => {
    render(<pre ref={keyboardScroll} data-testid="box">{long}</pre>);
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1000);
    resized();
    expect(box().hasAttribute("tabindex")).toBe(false);
  });
});
