import type { Plugin } from "vite";

// The page's own part would be asked for only once the first script has
// arrived and run. With this, index.html asks for it at the same time.

const MARKDOWN = "src/components/shared/markdown-renderer.tsx";

/**
 * Which files are the page at a path. The first pattern that fits counts.
 * It is a hint and nothing more: a page that is missing here opens a round
 * trip later. Keep in step with the routes in src/app.tsx.
 */
export const PAGE_FILES: [path: string, files: string[]][] = [
  ["^/(projects/?)?$", ["src/pages/project-list.tsx"]],
  ["^/onboarding/?$", ["src/pages/onboarding.tsx", MARKDOWN]],
  ["^/docs(/|$)", ["src/pages/docs/docs-page.tsx", MARKDOWN]],
  ["^/suggestions/?$", ["src/pages/suggestions.tsx"]],
  ["^/activity/?$", ["src/pages/agent-activity.tsx"]],
  ["^/projects/[^/]+/?$", ["src/pages/dashboard.tsx"]],
  ["^/projects/[^/]+/specs/?$", ["src/pages/spec-list.tsx"]],
  ["^/projects/[^/]+/specs/", ["src/pages/spec-detail.tsx", MARKDOWN]],
  ["^/projects/[^/]+/board/?$", ["src/pages/board.tsx"]],
  ["^/projects/[^/]+/sub-projects/?$", ["src/pages/sub-projects.tsx"]],
  ["^/projects/[^/]+/tickets/", ["src/pages/ticket-detail.tsx", MARKDOWN]],
  ["^/projects/[^/]+/activity/?$", ["src/pages/activity.tsx"]],
  ["^/projects/[^/]+/analytics/?$", ["src/pages/analytics.tsx"]],
  ["^/projects/[^/]+/lanes/?$", ["src/pages/lanes.tsx"]],
  ["^/projects/[^/]+/lanes/", ["src/pages/lane-detail.tsx"]],
  ["^/projects/[^/]+/decisions/?$", ["src/pages/decisions.tsx"]],
  ["^/projects/[^/]+/notes/?$", ["src/pages/notes.tsx"]],
];

export interface Chunk {
  type: string;
  fileName: string;
  isEntry?: boolean;
  facadeModuleId?: string | null;
  imports?: string[];
}
type Bundle = Record<string, Chunk>;

/** The given scripts and everything they import statically. */
export function withImports(bundle: Bundle, names: string[]): Set<string> {
  const files = new Set(names);
  // A set also walks what is added to it on the way.
  for (const name of files) for (const imported of bundle[name]?.imports ?? []) files.add(imported);
  return files;
}

export function entries(bundle: Bundle): string[] {
  return Object.values(bundle)
    .filter((file) => file.type === "chunk" && file.isEntry)
    .map((file) => file.fileName);
}

/** For each path pattern, the scripts its page needs beside the first load. Throws when a page's file is no part. */
export function pagePreloads(bundle: Bundle, pages = PAGE_FILES): [string, string[]][] {
  const first = withImports(bundle, entries(bundle));
  return pages.map(([path, sources]) => {
    const own = sources.map((source) => {
      const chunk = Object.values(bundle).find((file) => file.facadeModuleId?.endsWith(`/${source}`));
      if (!chunk) throw new Error(`page preloads: ${source} is not a part of the build (PAGE_FILES in build/page-preloads.ts)`);
      return chunk.fileName;
    });
    return [path, [...withImports(bundle, own)].filter((name) => !first.has(name))];
  });
}

/** The script for index.html. Plain and small: it runs before anything else. */
export function preloadScript(preloads: [string, string[]][]): string {
  const files = [...new Set(preloads.flatMap(([, names]) => names))];
  const table = preloads.map(([path, names]) => [path, names.map((name) => files.indexOf(name))]);
  return `(function(f,t){for(var i=0;i<t.length;i++)if(new RegExp(t[i][0]).test(location.pathname)){t[i][1].forEach(function(n){var l=document.createElement("link");l.rel="modulepreload";l.href="/"+f[n];document.head.appendChild(l)});break}})(${JSON.stringify(files)},${JSON.stringify(table)})`;
}

/** Writes the script into index.html, after the tags of the first load. */
export function preloadPages(): Plugin {
  return {
    name: "hadron:page-preloads",
    apply: "build",
    enforce: "post",
    generateBundle(_options, bundle) {
      const index = bundle["index.html"];
      if (!index || index.type !== "asset") return this.error("page preloads: index.html is not in the bundle");
      const script = preloadScript(pagePreloads(bundle as unknown as Bundle));
      index.source = String(index.source).replace("</head>", () => `  <script>${script}</script>\n  </head>`);
    },
  };
}
