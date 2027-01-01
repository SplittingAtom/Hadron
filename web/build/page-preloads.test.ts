// @vitest-environment jsdom
/// <reference lib="dom" />
/// <reference lib="dom.iterable" />
import { existsSync } from "node:fs";
import path from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { PAGE_FILES, pagePreloads, preloadPages, preloadScript, type Chunk } from "./page-preloads";

// The hint in index.html that fetches a page's files with the first load.

const chunk = (fileName: string, more: Partial<Chunk> = {}): Chunk => ({ type: "chunk", fileName, imports: [], ...more });
// One part for every file named, each importing a shared one and the entry.
const sources = [...new Set(PAGE_FILES.flatMap(([, files]) => files))];
const bundle: Record<string, Chunk & { source?: string }> = Object.fromEntries(
  [
    chunk("assets/entry.js", { isEntry: true, imports: ["assets/react.js"] }),
    chunk("assets/react.js"),
    chunk("assets/shared.js", { imports: ["assets/react.js"] }),
    ...sources.map((source) =>
      chunk(`assets/${path.basename(source, ".tsx")}.js`, {
        facadeModuleId: `/app/web/${source}`,
        imports: ["assets/shared.js", "assets/entry.js"],
      }),
    ),
  ].map((file) => [file.fileName, file]),
);

afterEach(() => {
  document.head.innerHTML = "";
  window.history.replaceState(null, "", "/");
});

/** The files index.html would ask for at a path. */
function preloadedAt(at: string): string[] {
  document.head.innerHTML = "";
  window.history.replaceState(null, "", at);
  new Function(preloadScript(pagePreloads(bundle)))();
  return [...document.head.querySelectorAll<HTMLLinkElement>("link[rel=modulepreload]")].map((link) =>
    link.getAttribute("href")!.replace("/assets/", "").replace(".js", ""),
  );
}

describe("the page preloads", () => {
  it("name files that exist", () => {
    for (const source of sources) expect(existsSync(path.resolve(__dirname, "..", source)), source).toBe(true);
  });

  it.each([
    ["/", ["project-list", "shared"]],
    ["/projects", ["project-list", "shared"]],
    ["/projects/p", ["dashboard", "shared"]],
    ["/projects/p/board", ["board", "shared"]],
    ["/projects/p/tickets/HDN-1?tab=log", ["ticket-detail", "markdown-renderer", "shared"]],
    ["/projects/p/specs", ["spec-list", "shared"]],
    ["/projects/p/specs/HDN-S1", ["spec-detail", "markdown-renderer", "shared"]],
    ["/projects/p/lanes/HDN-L1", ["lane-detail", "shared"]],
    ["/projects/p/activity", ["activity", "shared"]],
    ["/activity", ["agent-activity", "shared"]],
    ["/docs/lanes", ["docs-page", "markdown-renderer", "shared"]],
    ["/sign-in", []],
    ["/nowhere", []],
  ])("at %s are the page and what it imports, without the first load", (at, files) => {
    expect(preloadedAt(at)).toEqual(files);
  });

  it("fail a build in which a page named is no part", () => {
    expect(() => pagePreloads(bundle, [["^/x$", ["src/pages/gone.tsx"]]])).toThrow(/src\/pages\/gone.tsx is not a part/);
  });

  function generate(files: unknown) {
    const context = {
      error: (message: string) => {
        throw new Error(message);
      },
    };
    (preloadPages().generateBundle as (this: unknown, options: unknown, bundle: unknown) => void).call(context, {}, files);
  }

  it("are written at the end of the head of index.html", () => {
    const index = { type: "asset", fileName: "index.html", source: "<html><head><title>x</title></head></html>" };
    generate({ ...bundle, "index.html": index });
    expect(index.source).toMatch(/<\/title> {2}<script>\(function.*<\/script>\n {2}<\/head><\/html>$/);
    expect(() => generate(bundle)).toThrow(/index.html is not in the bundle/);
  });
});
