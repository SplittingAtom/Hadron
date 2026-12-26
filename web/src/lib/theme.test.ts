// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { applyTheme, nextTheme, readTheme, STORAGE_KEY, THEMES } from "./theme";

function systemPrefersDark(dark: boolean) {
  window.matchMedia = vi.fn().mockReturnValue({ matches: dark }) as unknown as typeof window.matchMedia;
}

beforeEach(() => {
  window.localStorage.clear();
  document.documentElement.className = "";
  systemPrefersDark(false);
});

describe("readTheme", () => {
  it("returns each stored theme", () => {
    for (const theme of THEMES) {
      window.localStorage.setItem(STORAGE_KEY, theme);
      expect(readTheme()).toBe(theme);
    }
  });

  it("follows the system preference when nothing is stored", () => {
    expect(readTheme()).toBe("light");
    systemPrefersDark(true);
    expect(readTheme()).toBe("dark");
  });

  it("ignores a stored value that is not a theme", () => {
    window.localStorage.setItem(STORAGE_KEY, "solarized");
    expect(readTheme()).toBe("light");
  });

  it("falls back when storage cannot be read", () => {
    const spy = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("denied");
    });
    systemPrefersDark(true);
    expect(readTheme()).toBe("dark");
    spy.mockRestore();
  });
});

describe("applyTheme", () => {
  it("stamps exactly one theme class on <html> and stores the choice", () => {
    applyTheme("dark");
    expect(document.documentElement.className).toBe("dark");
    applyTheme("tokyo-night");
    expect(document.documentElement.className).toBe("tokyo-night");
    expect(window.localStorage.getItem(STORAGE_KEY)).toBe("tokyo-night");
  });

  it("light is the bare root, with no class", () => {
    applyTheme("dark");
    applyTheme("light");
    expect(document.documentElement.className).toBe("");
    expect(window.localStorage.getItem(STORAGE_KEY)).toBe("light");
  });

  it("leaves other classes on <html> alone", () => {
    document.documentElement.className = "keep dark";
    applyTheme("tokyo-night");
    expect(document.documentElement.classList.contains("keep")).toBe(true);
    expect(document.documentElement.classList.contains("dark")).toBe(false);
  });

  it("still applies the theme when storage cannot be written", () => {
    const spy = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("full");
    });
    applyTheme("dark");
    expect(document.documentElement.className).toBe("dark");
    spy.mockRestore();
  });
});

describe("nextTheme", () => {
  it("cycles light, dark, tokyo-night and back", () => {
    expect(nextTheme("light")).toBe("dark");
    expect(nextTheme("dark")).toBe("tokyo-night");
    expect(nextTheme("tokyo-night")).toBe("light");
  });
});
