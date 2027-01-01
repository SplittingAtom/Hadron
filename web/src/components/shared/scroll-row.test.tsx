// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render } from "@testing-library/react";
import { ScrollRow } from "./scroll-row";

// jsdom lays nothing out, so the sizes are given: a row 300 wide with ten items
// of 100, each placed from how far the row has scrolled.
const ROW = 300;
let width = 1000;

beforeEach(() => {
  width = 1000;
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(ROW);
  vi.spyOn(HTMLElement.prototype, "scrollWidth", "get").mockImplementation(() => width);
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(100);
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    const at = this.dataset.at;
    const scrolled = at === undefined ? 0 : this.closest<HTMLElement>(".overflow-x-auto")!.scrollLeft;
    return { left: Number(at ?? 0) * 100 - scrolled } as DOMRect;
  });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function row(current: number) {
  return (
    <ScrollRow current={String(current)}>
      {Array.from({ length: 10 }, (_, i) => (
        <a key={i} href={`#${i}`} data-at={i} aria-current={i === current ? "page" : undefined}>
          {i}
        </a>
      ))}
    </ScrollRow>
  );
}
const scroller = (of: HTMLElement) => of.querySelector<HTMLElement>(".overflow-x-auto")!;
const arrows = (of: HTMLElement) => [...of.querySelectorAll<HTMLElement>("button")].map((b) => b.dataset.side);

describe("ScrollRow", () => {
  it("shows neither arrow nor fade when everything fits", () => {
    width = ROW;
    const { container } = render(row(0));
    // A browser does not scroll a row that fits; jsdom does.
    scroller(container).scrollLeft = 0;
    fireEvent.scroll(scroller(container));
    expect(arrows(container)).toEqual([]);
    expect(scroller(container).style.maskImage).toBe("");
  });

  it("points to where there is more", () => {
    const { container } = render(row(0));
    const el = scroller(container);
    el.scrollLeft = 0;
    fireEvent.scroll(el);
    expect(arrows(container)).toEqual(["right"]);
    el.scrollLeft = 350;
    fireEvent.scroll(el);
    expect(arrows(container)).toEqual(["left", "right"]);
    el.scrollLeft = 700;
    fireEvent.scroll(el);
    expect(arrows(container)).toEqual(["left"]);
  });

  it("brings the current item to the middle, also when another becomes current", () => {
    const { container, rerender } = render(row(5));
    expect(scroller(container).scrollLeft).toBe(400);
    rerender(row(7));
    expect(scroller(container).scrollLeft).toBe(600);
  });

  it("does so again when the row or what is in it changes size", () => {
    let resized = () => {};
    const disconnect = vi.fn();
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(callback: () => void) {
          resized = callback;
        }
        observe() {}
        disconnect = disconnect;
      },
    );
    const { container, unmount } = render(row(5));
    scroller(container).scrollLeft = 0;
    resized();
    expect(scroller(container).scrollLeft).toBe(400);
    unmount();
    expect(disconnect).toHaveBeenCalled();
  });

  it("scrolls by the arrows, which the keyboard skips", () => {
    const scrollBy = vi.fn();
    HTMLElement.prototype.scrollBy = scrollBy;
    const { container } = render(row(5));
    const [left, right] = container.querySelectorAll("button");
    fireEvent.click(right);
    fireEvent.click(left);
    expect(scrollBy.mock.calls.map(([to]) => Math.sign(to.left))).toEqual([1, -1]);
    expect(left.tabIndex).toBe(-1);
  });
});
