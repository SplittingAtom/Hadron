// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  autoOpenBlocked,
  browserSeenStore,
  FOLD_DAYS,
  groupByArea,
  latestNotes,
  onWhatsNewRequest,
  RECENT_LIMIT,
  requestWhatsNew,
  SEEN_KEY,
  SEEN_MAX,
  seenAfter,
  unseenNotes,
  type ReleaseNote,
} from "./release-notes";

function note(id: string, area: ReleaseNote["area"] = "Board"): ReleaseNote {
  return { id, title: `Title of ${id}`, summary: "Summary.", area, icon: "sparkles" };
}
const ids = (notes: ReleaseNote[]) => notes.map((n) => n.id);

const dec1 = note("2026-12-01-0900-first");
const dec20a = note("2026-12-20-0900-a", "Tickets");
const dec20b = note("2026-12-20-1500-b");
const dec27a = note("2026-12-27-0900-a");
const dec27b = note("2026-12-27-1000-b", "Tickets");
const all = [dec20b, dec1, dec27b, dec20a, dec27a];

afterEach(() => {
  window.localStorage.clear();
  document.body.innerHTML = "";
});

describe("unseenNotes", () => {
  it("gives a browser with no record the newest day's notes only, newest first", () => {
    expect(ids(unseenNotes(all, null))).toEqual([dec27b.id, dec27a.id]);
  });

  it("gives every note after the mark that was not shown, newest first", () => {
    expect(ids(unseenNotes(all, { mark: dec1.id, seen: [dec20b.id] }))).toEqual([
      dec27b.id,
      dec27a.id,
      dec20a.id,
    ]);
  });

  it("combines several skipped updates", () => {
    expect(ids(unseenNotes(all, { mark: "", seen: [] }))).toEqual(ids(latestNotes(all)));
  });

  it("gives nothing when everything was shown, or when there are no notes", () => {
    expect(unseenNotes(all, { mark: dec27b.id, seen: [] })).toEqual([]);
    expect(unseenNotes([], null)).toEqual([]);
  });

  it("shows a note that merged late, with an earlier date than notes already shown", () => {
    const state = seenAfter([dec27b, dec27a], seenAfter([dec20b], { mark: dec1.id, seen: [] }, all), all);
    const late = note("2026-12-22-0900-merged-late");
    expect(ids(unseenNotes([...all, late], state))).toEqual([late.id, dec20a.id]);
  });
});

describe("latestNotes", () => {
  it("gives the latest notes, newest first, eight unless told otherwise", () => {
    const many = Array.from({ length: 12 }, (_, i) => note(`2026-12-${String(i + 10)}-0900-n`));
    expect(latestNotes(many)).toHaveLength(RECENT_LIMIT);
    expect(latestNotes(many)[0].id).toBe("2026-12-21-0900-n");
    expect(ids(latestNotes(all, 2))).toEqual([dec27b.id, dec27a.id]);
  });
});

describe("groupByArea", () => {
  it("groups by area, keeping the notes' order and the order the areas first appear in", () => {
    expect(groupByArea(latestNotes(all))).toEqual([
      { area: "Tickets", notes: [dec27b, dec20a] },
      { area: "Board", notes: [dec27a, dec20b, dec1] },
    ]);
  });
});

describe("seenAfter", () => {
  it("records what was shown", () => {
    const state = seenAfter([dec27a], { mark: dec1.id, seen: [dec20a.id] }, all);
    expect(state).toEqual({ mark: dec1.id, seen: [dec20a.id, dec27a.id] });
    expect(ids(unseenNotes(all, state))).toEqual([dec27b.id, dec20b.id]);
  });

  it("for a browser with no record, counts the notes older than the ones shown as seen", () => {
    const state = seenAfter(unseenNotes(all, null), null, all);
    expect(unseenNotes(all, state)).toEqual([]);
    // dec20b is 7 days older than the newest: inside the room a late note has.
    expect(state).toEqual({ mark: dec20b.id, seen: [dec27a.id, dec27b.id] });
  });

  it(`folds seen notes ${FOLD_DAYS} days older than the newest into the mark`, () => {
    const early = note("2026-12-13-2359-exactly-14-days");
    const inside = note("2026-12-14-0000-13-days");
    const notes = [dec1, early, inside, dec27a];
    const state = seenAfter(notes, { mark: "", seen: [] }, notes);
    expect(state).toEqual({ mark: early.id, seen: [inside.id, dec27a.id] });
  });

  it("does not move the mark past a note that was not shown", () => {
    const state = seenAfter([dec20a, dec27a], { mark: "", seen: [] }, all);
    expect(state).toEqual({ mark: "", seen: [dec20a.id, dec27a.id] });
    expect(ids(unseenNotes(all, state))).toEqual([dec27b.id, dec20b.id, dec1.id]);
  });

  it(`keeps at most ${SEEN_MAX} ids, folding the oldest into the mark`, () => {
    const day = Array.from({ length: SEEN_MAX + 6 }, (_, i) =>
      note(`2026-12-27-${String(1000 + i)}-n`),
    );
    const state = seenAfter(day, { mark: "", seen: [] }, day);
    expect(state.seen).toHaveLength(SEEN_MAX);
    expect(state.mark).toBe(day[5].id);
    expect(unseenNotes(day, state)).toEqual([]);
  });

  it("drops ids of notes no longer in the build, and never moves the mark back", () => {
    const state = seenAfter([dec27a], { mark: dec20b.id, seen: ["2026-12-21-0900-removed"] }, all);
    expect(state).toEqual({ mark: dec20b.id, seen: [dec27a.id] });
  });

  it("changes nothing when there are no notes", () => {
    expect(seenAfter([], null, [])).toEqual({ mark: "", seen: [] });
    expect(seenAfter([], { mark: "x", seen: ["y"] }, [])).toEqual({ mark: "x", seen: ["y"] });
  });

  it("leaves a browser with no record without a mark when nothing was shown", () => {
    expect(seenAfter([], null, [dec27a])).toEqual({ mark: "", seen: [] });
  });
});

describe("browserSeenStore", () => {
  it("has no record at first, then reads back what it wrote", () => {
    const store = browserSeenStore();
    expect(store.usable()).toBe(true);
    expect(store.read()).toBeNull();
    store.write({ mark: dec1.id, seen: [dec27a.id] });
    expect(store.read()).toEqual({ mark: dec1.id, seen: [dec27a.id] });
    expect(window.localStorage.getItem(SEEN_KEY)).toBe(
      JSON.stringify({ mark: dec1.id, seen: [dec27a.id] }),
    );
    expect(window.localStorage.length).toBe(1);
  });

  it.each([
    ["text that is not JSON", "{"],
    ["a value of another shape", '"2026-12-27"'],
    ["null", "null"],
    ["a record without a list", '{"mark":"a"}'],
    ["a record without a mark", '{"seen":[]}'],
  ])("reads %s as no record", (_what, raw) => {
    window.localStorage.setItem(SEEN_KEY, raw);
    expect(browserSeenStore().read()).toBeNull();
  });

  it("keeps only the ids that are text", () => {
    window.localStorage.setItem(SEEN_KEY, '{"mark":"a","seen":["b",7,null,"c"]}');
    expect(browserSeenStore().read()).toEqual({ mark: "a", seen: ["b", "c"] });
  });

  it("tolerates a storage that is switched off", () => {
    const store = browserSeenStore(() => {
      throw new DOMException("The operation is insecure.", "SecurityError");
    });
    expect(store.usable()).toBe(false);
    expect(store.read()).toBeNull();
    expect(() => store.write({ mark: "", seen: [] })).not.toThrow();
  });

  it("tolerates a storage that is full", () => {
    const full = {
      getItem: () => null,
      removeItem: () => {},
      setItem: vi.fn(() => {
        throw new DOMException("The quota has been exceeded.", "QuotaExceededError");
      }),
    } as unknown as Storage;
    const store = browserSeenStore(() => full);
    expect(store.usable()).toBe(false);
    expect(store.read()).toBeNull();
    expect(() => store.write({ mark: "", seen: [] })).not.toThrow();
  });
});

describe("requestWhatsNew", () => {
  it("reaches the listeners until they stop listening", () => {
    const listener = vi.fn();
    const stop = onWhatsNewRequest(listener);
    requestWhatsNew();
    expect(listener).toHaveBeenCalledTimes(1);
    stop();
    requestWhatsNew();
    expect(listener).toHaveBeenCalledTimes(1);
  });
});

describe("autoOpenBlocked", () => {
  it("is false on a quiet page", () => {
    expect(autoOpenBlocked(document)).toBe(false);
  });

  it("is true while a dialog or an alert dialog is open", () => {
    document.body.innerHTML = '<div role="dialog"></div>';
    expect(autoOpenBlocked(document)).toBe(true);
    document.body.innerHTML = '<div role="alertdialog"></div>';
    expect(autoOpenBlocked(document)).toBe(true);
  });

  it("is true while the focused field has text in it, and false while it is empty", () => {
    document.body.innerHTML = '<input id="i" /><textarea id="t"></textarea><button id="b">Go</button>';
    const input = document.getElementById("i") as HTMLInputElement;
    const area = document.getElementById("t") as HTMLTextAreaElement;
    input.focus();
    expect(autoOpenBlocked(document)).toBe(false);
    input.value = "half a title";
    expect(autoOpenBlocked(document)).toBe(true);
    area.focus();
    expect(autoOpenBlocked(document)).toBe(false);
    area.value = "  ";
    expect(autoOpenBlocked(document)).toBe(false);
    area.value = "a description";
    expect(autoOpenBlocked(document)).toBe(true);
    document.getElementById("b")!.focus();
    expect(autoOpenBlocked(document)).toBe(false);
  });

  it("is true while a focused editable region has text in it", () => {
    document.body.innerHTML = '<div id="e" tabindex="0">draft</div>';
    const editable = document.getElementById("e")!;
    // jsdom does not derive isContentEditable from the attribute.
    Object.defineProperty(editable, "isContentEditable", { value: true });
    editable.focus();
    expect(autoOpenBlocked(document)).toBe(true);
    editable.textContent = "";
    expect(autoOpenBlocked(document)).toBe(false);
  });
});
