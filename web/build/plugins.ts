import { createHash } from "node:crypto";
import path from "node:path";
import type { Plugin } from "vite";
import { BUILD_FILE, BUILD_META } from "../src/lib/build-id";
import { entries, withImports, type Chunk } from "./page-preloads";
import { loadReleaseNotes } from "./release-notes";

const NOTES_MODULE = "virtual:release-notes";
const RESOLVED_NOTES_MODULE = "\0" + NOTES_MODULE;

/**
 * Compiles release-notes/*.json into the module `virtual:release-notes`. A
 * missing folder or an invalid note fails the build (and any test that loads
 * the module). The dev server reads the notes once: restart it to see a new one.
 */
export function releaseNotes(dir = path.resolve(__dirname, "../release-notes")): Plugin {
  return {
    name: "hadron:release-notes",
    resolveId(id) {
      return id === NOTES_MODULE ? RESOLVED_NOTES_MODULE : undefined;
    },
    load(id) {
      if (id !== RESOLVED_NOTES_MODULE) return undefined;
      return `export default ${JSON.stringify(loadReleaseNotes(dir))};`;
    },
  };
}

interface Emitted {
  type: string;
  fileName: string;
  code?: string;
  source?: string | Uint8Array;
}

/** The id of a build: a digest of every file it emits, so the same UI has the same id. */
export function buildIdOf(files: Emitted[]): string {
  const hash = createHash("sha256");
  for (const file of [...files].sort((a, b) => (a.fileName < b.fileName ? -1 : 1))) {
    hash.update(file.fileName).update("\0");
    hash.update(file.type === "chunk" ? (file.code ?? "") : (file.source ?? "")).update("\0");
  }
  return hash.digest("hex").slice(0, 16);
}

/** index.html with the build id in a meta tag. Throws when there is no <head> to put it in. */
export function stampHtml(html: string, id: string): string {
  if (!html.includes("<head>")) throw new Error("build id: index.html has no <head>");
  return html.replace("<head>", `<head>\n    <meta name="${BUILD_META}" content="${id}" />`);
}

/**
 * Gives a production build its id, in two places written in the same step:
 * a meta tag in index.html, which is how an open page knows the build it came
 * from, and build.json, which the server hands out uncached and is how the
 * page learns the build now being served. Both come out of one `vite build`
 * and are embedded in the binary together, so they cannot disagree. The dev
 * server has neither, and a page without the meta tag never checks.
 */
export function buildId(): Plugin {
  return {
    name: "hadron:build-id",
    apply: "build",
    enforce: "post",
    generateBundle(_options, bundle) {
      const index = bundle["index.html"];
      if (!index || index.type !== "asset") {
        this.error("build id: index.html is not in the bundle");
      }
      const id = buildIdOf(Object.values(bundle));
      index.source = stampHtml(String(index.source), id);
      this.emitFile({ type: "asset", fileName: BUILD_FILE, source: JSON.stringify({ id }) + "\n" });
    },
  };
}

/**
 * The most script, in bytes before compression, that a browser may have to
 * fetch before the first page's own part. It is a little above the figure of
 * the day it was set. Over it, look for a page or a large library that
 * something in the first load imports (src/pages/index.ts) before raising it.
 */
export const FIRST_LOAD_LIMIT = 510_000;

interface Script extends Chunk {
  code?: string;
  modules?: Record<string, { renderedLength: number }>;
}

/**
 * The size of the entry script and of everything it imports statically,
 * without the release notes: those grow with every change by design, and must
 * not fail the build of whoever writes the next one.
 */
export function firstLoadSize(bundle: Record<string, Script>): number {
  let size = 0;
  for (const name of withImports(bundle, entries(bundle))) {
    const file = bundle[name];
    size += Buffer.byteLength(file?.code ?? "") - (file?.modules?.[RESOLVED_NOTES_MODULE]?.renderedLength ?? 0);
  }
  return size;
}

/** Fails a build whose first load is over the limit. */
export function firstLoadLimit(limit = FIRST_LOAD_LIMIT): Plugin {
  return {
    name: "hadron:first-load-limit",
    apply: "build",
    enforce: "post",
    generateBundle(_options, bundle) {
      const size = firstLoadSize(bundle as unknown as Record<string, Script>);
      if (size > limit) {
        this.error(`first load: ${size} bytes of script, over the limit of ${limit} (FIRST_LOAD_LIMIT in build/plugins.ts)`);
      }
      this.info(`first load: ${size} bytes of script without the release notes, limit ${limit}`);
    },
  };
}
