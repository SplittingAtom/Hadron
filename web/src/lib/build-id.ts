// How an open page knows which build it is. `vite build` writes one id in two
// places (build/plugins.ts): a meta tag in index.html and the file build.json.
// The page reads its own id from the tag; the server hands out build.json
// uncached, and that is the build being served now.

export const BUILD_META = "hadron-build";
export const BUILD_FILE = "build.json";

interface MetaSource {
  querySelector(selector: string): { getAttribute(name: string): string | null } | null;
}

/**
 * The id of the build this page was loaded from, or undefined when it has
 * none: under `npm run dev` and in tests. A page without an id never checks
 * for a newer build.
 */
export function pageBuildId(doc: MetaSource): string | undefined {
  const id = doc.querySelector(`meta[name="${BUILD_META}"]`)?.getAttribute("content");
  return id ? id : undefined;
}
