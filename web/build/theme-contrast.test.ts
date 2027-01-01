import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { pill, type Tone } from "../src/lib/tones";

// WCAG AA asks 4.5:1 of text at the sizes the UI uses. The ratios are computed
// from the theme's own values in index.css, so a token cannot slip below it.
const AA = 4.5;

// Read from disk: vitest hands a test an empty string for an imported stylesheet.
const css = readFileSync(path.resolve(__dirname, "../src/index.css"), "utf8");

type Rgb = [number, number, number];
interface Colour {
  rgb: Rgb;
  alpha: number;
}

const selectors = { light: ":root", dark: ".dark", "tokyo-night": ".tokyo-night" };
type Theme = keyof typeof selectors;

function colour(token: string, value: string | undefined): Colour {
  const hex = value?.match(/^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i);
  if (hex) return { rgb: hex.slice(1).map((part) => parseInt(part, 16)) as Rgb, alpha: 1 };
  const rgb = value?.match(/^rgb\((\d+) (\d+) (\d+) \/ ([\d.]+)\)$/);
  if (rgb) return { rgb: rgb.slice(1, 4).map(Number) as Rgb, alpha: Number(rgb[4]) };
  throw new Error(`--${token}: this test cannot read the colour ${value}`);
}

/** The colour tokens a theme sets, by name. */
function tokensOf(theme: Theme): (token: string) => Colour {
  const start = css.indexOf(`\n${selectors[theme]} {`);
  if (start < 0) throw new Error(`no ${selectors[theme]} block in index.css`);
  const block = css.slice(start, css.indexOf("\n}", start));
  const values = new Map([...block.matchAll(/--([\w-]+):\s*([^;]+);/g)].map((m) => [m[1], m[2]]));
  return (token) => colour(token, values.get(token));
}

/** `top` at the given opacity, as it looks on `under`. */
function over(top: Colour, opacity: number, under: Rgb): Rgb {
  const a = top.alpha * opacity;
  return top.rgb.map((channel, i) => channel * a + under[i] * (1 - a)) as Rgb;
}

/** An oklch() colour with a lightness, a chroma and a hue, as sRGB. */
function fromOklch(l: number, c: number, hue: number): Rgb {
  const a = c * Math.cos((hue * Math.PI) / 180);
  const b = c * Math.sin((hue * Math.PI) / 180);
  const [L, M, S] = [
    l + 0.3963377774 * a + 0.2158037573 * b,
    l - 0.1055613458 * a - 0.0638541728 * b,
    l - 0.0894841775 * a - 1.291485548 * b,
  ].map((v) => v ** 3);
  return [
    4.0767416621 * L - 3.3077115913 * M + 0.2309699292 * S,
    -1.2684380046 * L + 2.6097574011 * M - 0.3413193965 * S,
    -0.0041960863 * L - 0.7034186147 * M + 1.707614701 * S,
  ].map((v) => {
    const u = Math.min(1, Math.max(0, v));
    return Math.round(255 * (u <= 0.0031308 ? 12.92 * u : 1.055 * u ** (1 / 2.4) - 0.055));
  }) as Rgb;
}

/** The colours of highlighted code, by the selectors that take them. */
function codeColours(theme: Theme): [string, Rgb][] {
  const dark = theme !== "light";
  return [...css.matchAll(/((?:[^{}]*\.hljs-[^{}]*))\{\s*color: oklch\(([\d.]+) ([\d.]+) ([\d.]+)\);/g)]
    .filter(([, selector]) => selector.includes(":is(.dark") === dark)
    .map(([, selector, l, c, h]) => [selector.trim().replace(/\s+/g, " "), fromOklch(+l, +c, +h)]);
}

function luminance(rgb: Rgb): number {
  const [r, g, b] = rgb.map((channel) => {
    const c = channel / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: Rgb, b: Rgb): number {
  const [light, dark] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (light + 0.05) / (dark + 0.05);
}

describe.each(Object.keys(selectors) as Theme[])("contrast in the %s theme", (theme) => {
  const token = tokensOf(theme);
  const card = token("card").rgb;
  const page = token("background").rgb;

  // Every surface that muted text is shown on.
  const surfaces: Record<string, Rgb> = {
    page,
    card,
    popover: token("popover").rgb,
    sidebar: token("sidebar").rgb,
    "muted (neutral labels, notices, table headings)": token("muted").rgb,
    secondary: token("secondary").rgb,
    "accent (a row or link under the pointer)": token("accent").rgb,
    "muted at 50% on the page (board columns)": over(token("muted"), 0.5, page),
    "muted at 50% on a card (group headings in tables)": over(token("muted"), 0.5, card),
    "error at 5% on a card (a failed deploy)": over(token("status-error"), 0.05, card),
    "input at 30% on a card (placeholders)": over(token("input"), theme === "light" ? 0 : 0.3, card),
  };

  it.each(Object.entries(surfaces))("muted text reads on %s", (_name, surface) => {
    expect(contrast(token("muted-foreground").rgb, surface)).toBeGreaterThanOrEqual(AA);
  });

  it("keeps muted text quieter than normal text", () => {
    const muted = contrast(token("muted-foreground").rgb, card);
    expect(contrast(token("foreground").rgb, card)).toBeGreaterThan(muted * 1.5);
  });

  // The labels of tones.ts, as their classes say: the text on the tint, on every surface that
  // has one.
  const labelled = ["page", "card", "accent (a row or link under the pointer)", "muted at 50% on the page (board columns)"];
  const labels = (Object.keys(pill) as Tone[]).flatMap((tone) => labelled.map((name) => [tone, name] as const));
  it.each(labels)("the %s label reads on %s", (tone, name) => {
    const text = pill[tone].match(/(?:^| )text-([\w-]+)/)![1];
    const [, fill, percent] = pill[tone].match(/(?:^| )bg-([\w-]+?)(?:\/(\d+))?(?: |$)/)!;
    const ink = css.includes(`--text-color-${text}:`) ? `text-${text}` : text;
    const under = fill === "transparent" ? surfaces[name] : over(token(fill), Number(percent ?? 100) / 100, surfaces[name]);
    expect(contrast(token(ink).rgb, under)).toBeGreaterThanOrEqual(AA);
  });

  it("finds the colours of highlighted code", () => {
    expect(codeColours(theme)).toHaveLength(7);
  });
  it.each(codeColours(theme))("code reads on its background: %s", (_selector, rgb) => {
    expect(contrast(rgb, token("muted").rgb)).toBeGreaterThanOrEqual(AA);
  });
});
