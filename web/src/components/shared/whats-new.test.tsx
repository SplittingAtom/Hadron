// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import bundledNotes from "virtual:release-notes";
import {
  browserSeenStore,
  SEEN_KEY,
  type ReleaseNote,
  type SeenState,
  type SeenStore,
} from "@/lib/release-notes";
import { WhatsNew, WhatsNewButton } from "./whats-new";

function note(id: string, title: string, extra: Partial<ReleaseNote> = {}): ReleaseNote {
  return { id, title, summary: `About ${title}.`, area: "Board", icon: "sparkles", ...extra };
}
const older = note("2026-12-01-0900-older", "Older change", { area: "Tickets" });
const cards = note("2026-12-27-0900-cards", "Cards changed", { icon: "board" });
const costs = note("2026-12-27-1000-costs", "Costs changed", {
  area: "Analytics",
  link: "/docs/analytics",
  icon: "coins",
});
const board = note("2026-12-27-1100-board", "Board changed");
const notes = [older, cards, costs, board];

function memoryStore(initial: SeenState | null, usable = true): SeenStore & { state: SeenState | null } {
  return {
    state: initial,
    usable: () => usable,
    read() {
      return this.state;
    },
    write(state) {
      this.state = state;
    },
  };
}

// "bundled" leaves the notes to the component: the ones compiled into the build.
function show(store: SeenStore | undefined, given: ReleaseNote[] | "bundled" = notes) {
  return render(
    <MemoryRouter initialEntries={["/projects"]}>
      <Routes>
        <Route
          path="/projects"
          element={
            <>
              <WhatsNewButton />
              <input aria-label="Title" />
            </>
          }
        />
        <Route path="/docs/analytics" element={<p>the analytics docs</p>} />
      </Routes>
      <WhatsNew notes={given === "bundled" ? undefined : given} store={store} />
    </MemoryRouter>,
  );
}

// The dialog decides whether to open a moment after the page is up.
const settle = (ms = 0) => act(() => vi.advanceTimersByTime(ms));
const dialog = () => screen.queryByRole("dialog");
const titles = () =>
  within(screen.getByRole("dialog"))
    .getAllByRole("listitem")
    .map((item) => item.querySelector("span")!.textContent);

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  window.localStorage.clear();
});

describe("WhatsNew, by itself after a page load", () => {
  it("opens with every unseen note, newest first and grouped by area", () => {
    show(memoryStore({ mark: "", seen: [] }));
    expect(dialog()).toBeNull();
    settle();
    const opened = screen.getByRole("dialog", { name: "What's new in Hadron" });
    expect(opened.textContent).toContain("What changed since you last looked.");
    expect(titles()).toEqual(["Board changed", "Cards changed", "Costs changed", "Older change"]);
    expect(within(opened).getAllByRole("region").map((r) => r.getAttribute("aria-label"))).toEqual([
      "Board",
      "Analytics",
      "Tickets",
    ]);
    expect(opened.textContent).toContain("About Costs changed.");
  });

  it("starts with the focus on Got it", () => {
    show(memoryStore({ mark: "", seen: [] }));
    settle();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Got it" }));
  });

  it("shows a browser with no record the newest day's notes only", () => {
    show(memoryStore(null));
    settle();
    expect(titles()).toEqual(["Board changed", "Cards changed", "Costs changed"]);
  });

  it("records the notes as seen when closed with Got it, and does not open again", () => {
    const store = memoryStore(null);
    const first = show(store);
    settle();
    fireEvent.click(screen.getByRole("button", { name: "Got it" }));
    expect(dialog()).toBeNull();
    expect(store.state).toEqual({ mark: older.id, seen: [cards.id, costs.id, board.id] });

    // The next page load.
    first.unmount();
    show(store);
    settle(10_000);
    expect(dialog()).toBeNull();
  });

  it("records the notes as seen when closed with Esc", () => {
    const store = memoryStore({ mark: older.id, seen: [] });
    show(store);
    settle();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(dialog()).toBeNull();
    expect(store.state?.seen).toEqual([cards.id, costs.id, board.id]);
  });

  it("records the notes as seen when closed with the close button", () => {
    const store = memoryStore({ mark: older.id, seen: [] });
    show(store);
    settle();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(store.state?.seen).toEqual([cards.id, costs.id, board.id]);
  });

  it("opens once per page load: closing it does not bring it back", () => {
    show(memoryStore({ mark: "", seen: [] }));
    settle();
    fireEvent.click(screen.getByRole("button", { name: "Got it" }));
    settle(60_000);
    expect(dialog()).toBeNull();
  });

  it("shows only what is new after a later update", () => {
    show(memoryStore({ mark: older.id, seen: [cards.id, costs.id] }));
    settle();
    expect(titles()).toEqual(["Board changed"]);
  });

  it("does not open when nothing is new", () => {
    show(memoryStore({ mark: board.id, seen: [] }));
    settle(10_000);
    expect(dialog()).toBeNull();
  });

  it("waits while a field has text in it, and opens once it is empty", () => {
    show(memoryStore({ mark: "", seen: [] }));
    const field = screen.getByLabelText("Title") as HTMLInputElement;
    field.focus();
    field.value = "half a title";
    settle();
    settle(6_000);
    expect(dialog()).toBeNull();
    field.value = "";
    settle(2_000);
    expect(dialog()).not.toBeNull();
  });

  it("waits while another dialog is open", () => {
    const other = document.createElement("div");
    other.setAttribute("role", "dialog");
    document.body.append(other);
    show(memoryStore({ mark: "", seen: [] }));
    settle();
    settle(4_000);
    expect(screen.queryByRole("dialog", { name: "What's new in Hadron" })).toBeNull();
    other.remove();
    settle(2_000);
    expect(screen.getByRole("dialog", { name: "What's new in Hadron" })).not.toBeNull();
  });

  it("never opens by itself when nothing can be stored", () => {
    show(memoryStore(null, false));
    settle(10_000);
    expect(dialog()).toBeNull();
  });

  it("stops waiting when the page goes away", () => {
    const store = memoryStore({ mark: "", seen: [] });
    const read = vi.spyOn(store, "read");
    show(store).unmount();
    settle(10_000);
    expect(read).not.toHaveBeenCalled();
  });
});

describe("WhatsNew, from the header button", () => {
  const press = () => fireEvent.click(screen.getByRole("button", { name: "What's new" }));

  it("has a button with a name", () => {
    show(memoryStore({ mark: board.id, seen: [] }));
    expect(screen.getByRole("button", { name: "What's new" }).getAttribute("title")).toBe("What's new");
  });

  it("lists the latest notes when nothing is new, and records nothing", () => {
    const store = memoryStore({ mark: board.id, seen: [] });
    show(store);
    settle();
    press();
    expect(screen.getByRole("dialog").textContent).toContain(
      "Nothing new since you last looked. The latest changes:",
    );
    expect(titles()).toEqual(["Board changed", "Cards changed", "Costs changed", "Older change"]);
    fireEvent.click(screen.getByRole("button", { name: "Got it" }));
    expect(store.state).toEqual({ mark: board.id, seen: [] });
  });

  it("lists at most the latest eight", () => {
    const many = Array.from({ length: 11 }, (_, i) => note(`2026-12-${10 + i}-0900-n`, `Change ${i}`));
    show(memoryStore({ mark: "2026-12-31", seen: [] }), many);
    press();
    expect(titles()).toHaveLength(8);
    expect(titles()[0]).toBe("Change 10");
  });

  it("lists what is new when something is, and records it on closing", () => {
    const store = memoryStore({ mark: cards.id, seen: [] });
    show(store);
    // Before the dialog opened by itself.
    press();
    expect(screen.getByRole("dialog").textContent).toContain("What changed since you last looked.");
    expect(titles()).toEqual(["Board changed", "Costs changed"]);
    fireEvent.click(screen.getByRole("button", { name: "Got it" }));
    expect(store.state?.seen).toEqual([costs.id, board.id]);
    // The opening that was waiting finds nothing left to show.
    settle(10_000);
    expect(dialog()).toBeNull();
  });

  it("opens again after it was closed", () => {
    show(memoryStore({ mark: "", seen: [] }));
    settle();
    fireEvent.click(screen.getByRole("button", { name: "Got it" }));
    press();
    expect(screen.getByRole("dialog").textContent).toContain("Nothing new since you last looked.");
  });

  it("lists the latest notes when nothing can be stored", () => {
    show(memoryStore(null, false));
    press();
    expect(titles()).toEqual(["Board changed", "Cards changed", "Costs changed", "Older change"]);
  });

  it("links a note to the in-app docs, and following the link closes the dialog and records the notes", () => {
    const store = memoryStore({ mark: older.id, seen: [] });
    show(store);
    settle();
    const links = within(screen.getByRole("dialog")).getAllByRole("link");
    expect(links.map((l) => [l.textContent, l.getAttribute("href")])).toEqual([
      ["Learn more: Costs changed", "/docs/analytics"],
    ]);
    fireEvent.click(links[0]);
    expect(dialog()).toBeNull();
    expect(screen.getByText("the analytics docs")).not.toBeNull();
    expect(store.state?.seen).toEqual([cards.id, costs.id, board.id]);
  });
});

describe("WhatsNew with the notes of this build and the browser's storage", () => {
  it("opens for a new browser, keeps its record in localStorage, and stays closed afterwards", () => {
    const newest = bundledNotes[0].id.slice(0, 10);
    const batch = bundledNotes.filter((n) => n.id.startsWith(newest));
    const first = show(undefined, "bundled");
    settle();
    // Grouping by area changes the order; the same notes are there.
    expect(titles().sort()).toEqual(batch.map((n) => n.title).sort());
    fireEvent.click(screen.getByRole("button", { name: "Got it" }));

    const stored = browserSeenStore().read()!;
    expect(window.localStorage.getItem(SEEN_KEY)).not.toBeNull();
    expect(bundledNotes.filter((n) => n.id > stored.mark && !stored.seen.includes(n.id))).toEqual([]);

    first.unmount();
    show(undefined, "bundled");
    settle(10_000);
    expect(dialog()).toBeNull();
  });
});
