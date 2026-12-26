// The three themes are the class variants in index.css: light is the bare
// :root, and "dark" or "tokyo-night" is stamped on <html>. index.html applies
// the stored theme before the first paint; keep its inline script in step
// with this file.

export type Theme = "light" | "dark" | "tokyo-night";

export const THEMES: Theme[] = ["light", "dark", "tokyo-night"];
export const STORAGE_KEY = "hadron_theme";

export const NEXT_LABEL: Record<Theme, string> = {
  light: "Switch to Dark",
  dark: "Switch to Tokyo Night",
  "tokyo-night": "Switch to Light",
};

function isTheme(value: string | null): value is Theme {
  return value !== null && (THEMES as string[]).includes(value);
}

/** The stored theme, or the operating system's preference when none is stored. */
export function readTheme(): Theme {
  let stored: string | null = null;
  try {
    stored = window.localStorage.getItem(STORAGE_KEY);
  } catch {
    /* storage is unavailable: fall through to the system preference */
  }
  if (isTheme(stored)) return stored;
  return window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

/** Stamp the theme on <html> and remember it. */
export function applyTheme(theme: Theme): void {
  const root = document.documentElement;
  root.classList.remove("dark", "tokyo-night");
  if (theme !== "light") root.classList.add(theme);
  try {
    window.localStorage.setItem(STORAGE_KEY, theme);
  } catch {
    /* the theme still applies for this visit */
  }
}

export function nextTheme(theme: Theme): Theme {
  return THEMES[(THEMES.indexOf(theme) + 1) % THEMES.length];
}
