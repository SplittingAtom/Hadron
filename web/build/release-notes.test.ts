import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { NOTE_AREAS } from "../src/lib/release-note-format";
import { buildId, buildIdOf, releaseNotes, stampHtml } from "./plugins";
import { loadReleaseNotes, parseNote, SUMMARY_MAX, TITLE_MAX } from "./release-notes";

const dirs: string[] = [];
function folder(files: Record<string, unknown>): string {
  const dir = mkdtempSync(path.join(tmpdir(), "hadron-notes-"));
  dirs.push(dir);
  for (const [name, content] of Object.entries(files)) {
    writeFileSync(path.join(dir, name), typeof content === "string" ? content : JSON.stringify(content));
  }
  return dir;
}
afterEach(() => {
  for (const dir of dirs.splice(0)) rmSync(dir, { recursive: true, force: true });
});

const good = { title: "A title", summary: "A summary.", area: "Board" };
const NAME = "2026-12-27-0900-a-note.json";

function problemsWith(file: string, note: unknown): string[] {
  const problems: string[] = [];
  parseNote(file, typeof note === "string" ? note : JSON.stringify(note), problems);
  return problems;
}

describe("the notes in this repository", () => {
  const notes = loadReleaseNotes(path.resolve(__dirname, "../release-notes"));

  it("are all valid, and newest first", () => {
    expect(notes.length).toBeGreaterThan(0);
    const ids = notes.map((n) => n.id);
    expect(ids).toEqual([...ids].sort().reverse());
  });

  it("each have an area the dialog knows", () => {
    for (const note of notes) expect(NOTE_AREAS).toContain(note.area);
  });
});

describe("loadReleaseNotes", () => {
  it("reads every note, newest first, and gives an icon to one without", () => {
    const dir = folder({
      "2026-12-01-0900-older.json": good,
      "2026-12-27-0900-newer.json": { ...good, link: "/docs/analytics", icon: "coins" },
      "README.md": "# Release notes",
    });
    expect(loadReleaseNotes(dir)).toEqual([
      { id: "2026-12-27-0900-newer", ...good, link: "/docs/analytics", icon: "coins" },
      { id: "2026-12-01-0900-older", ...good, icon: "sparkles" },
    ]);
  });

  it("fails when the folder is missing, and says where to look", () => {
    const missing = path.join(tmpdir(), "hadron-notes-not-there");
    expect(() => loadReleaseNotes(missing)).toThrow(/is missing.*\.dockerignore/);
  });

  it("fails when the folder holds no notes", () => {
    expect(() => loadReleaseNotes(folder({ "README.md": "# Release notes" }))).toThrow(/holds no notes/);
  });

  it("fails on an invalid note, naming every file and problem", () => {
    const dir = folder({
      [NAME]: good,
      "2026-12-27-0901-no-title.json": { summary: "A summary.", area: "Board" },
      "notes.txt": "not a note",
    });
    expect(() => loadReleaseNotes(dir)).toThrow(
      /2 problem\(s\)[\s\S]*2026-12-27-0901-no-title\.json: title is required[\s\S]*notes\.txt: the name must be/,
    );
  });

  it("fails on a folder inside the folder", () => {
    const dir = folder({ [NAME]: good });
    mkdirSync(path.join(dir, "drafts"));
    expect(() => loadReleaseNotes(dir)).toThrow(/drafts: is not a file that can be read/);
  });
});

describe("parseNote", () => {
  it("accepts a note with every field", () => {
    expect(problemsWith(NAME, { ...good, link: "/docs", icon: "bell" })).toEqual([]);
  });

  it.each([
    ["a name without a time", "2026-12-27-a-note.json", good, /the name must be/],
    ["an uppercase slug", "2026-12-27-0900-A-Note.json", good, /the name must be/],
    ["a YAML file", "2026-12-27-0900-a-note.yaml", good, /the name must be/],
    ["a date that does not exist", "2026-02-30-0900-a-note.json", good, /real date and time/],
    ["a time that does not exist", "2026-12-27-2460-a-note.json", good, /real date and time/],
    ["text that is not JSON", NAME, "title: A title", /not valid JSON/],
    ["a list", NAME, [good], /must be a JSON object/],
    ["no title", NAME, { ...good, title: undefined }, /title is required/],
    ["a blank summary", NAME, { ...good, summary: "  " }, /summary is required/],
    ["a title that is not text", NAME, { ...good, title: 7 }, /title is required/],
    ["a title that is too long", NAME, { ...good, title: "x".repeat(TITLE_MAX + 1) }, /title is 81 characters; at most 80/],
    ["a summary that is too long", NAME, { ...good, summary: "x".repeat(SUMMARY_MAX + 1) }, /summary is 241 characters; at most 240/],
    ["a summary of two lines", NAME, { ...good, summary: "One.\nTwo." }, /summary must be one line/],
    ["a title with a trailing space", NAME, { ...good, title: "A title " }, /title has a space/],
    ["no area", NAME, { ...good, area: undefined }, /area must be one of/],
    ["an unknown area", NAME, { ...good, area: "Kanban" }, /area must be one of/],
    ["a link out of the docs", NAME, { ...good, link: "https://example.com" }, /link must be a page of the in-app docs/],
    ["a docs page that does not exist", NAME, { ...good, link: "/docs/nope" }, /link must be a page/],
    ["an unknown icon", NAME, { ...good, icon: "rocket" }, /icon must be one of/],
    ["an unknown field", NAME, { ...good, audience: "admin" }, /unknown field "audience"/],
  ])("refuses %s", (_what, file, note, problem) => {
    const problems = problemsWith(file, note);
    expect(problems).toHaveLength(1);
    expect(problems[0]).toMatch(problem);
    expect(problems[0].startsWith(`${file}: `)).toBe(true);
  });

  it("accepts a title and a summary of exactly the limit", () => {
    const note = { ...good, title: "x".repeat(TITLE_MAX), summary: "x".repeat(SUMMARY_MAX) };
    expect(problemsWith(NAME, note)).toEqual([]);
  });
});

describe("the release notes plugin", () => {
  const load = (dir: string, id: string) =>
    (releaseNotes(dir).load as (id: string) => string | undefined)(id);
  const resolve = (id: string) =>
    (releaseNotes().resolveId as (id: string) => string | undefined)(id);

  it("serves the notes as the module virtual:release-notes", () => {
    const resolved = resolve("virtual:release-notes")!;
    expect(resolved).toBe("\0virtual:release-notes");
    const code = load(folder({ [NAME]: good }), resolved)!;
    expect(JSON.parse(code.replace(/^export default /, "").replace(/;$/, ""))).toEqual([
      { id: "2026-12-27-0900-a-note", ...good, icon: "sparkles" },
    ]);
  });

  it("leaves other modules alone", () => {
    expect(resolve("react")).toBeUndefined();
    expect(load(folder({}), "react")).toBeUndefined();
  });

  it("fails the build on an invalid note or a missing folder", () => {
    expect(() => load(folder({ [NAME]: { ...good, area: "Nowhere" } }), "\0virtual:release-notes")).toThrow(
      /area must be one of/,
    );
    expect(() => load(path.join(tmpdir(), "hadron-notes-not-there"), "\0virtual:release-notes")).toThrow(
      /is missing/,
    );
  });
});

describe("the build id", () => {
  const files = [
    { type: "chunk", fileName: "assets/index-a.js", code: "console.log(1)" },
    { type: "asset", fileName: "assets/index-b.css", source: "body{}" },
    { type: "asset", fileName: "index.html", source: "<html><head></head></html>" },
  ];

  it("is the same for the same files in any order, and differs when one changes", () => {
    const id = buildIdOf(files);
    expect(id).toMatch(/^[0-9a-f]{16}$/);
    expect(buildIdOf([...files].reverse())).toBe(id);
    expect(buildIdOf([{ ...files[0], code: "console.log(2)" }, files[1], files[2]])).not.toBe(id);
    expect(buildIdOf([files[0], { ...files[1], fileName: "assets/index-c.css" }, files[2]])).not.toBe(id);
    expect(buildIdOf([{ type: "chunk", fileName: "a.js" }, { type: "asset", fileName: "b" }])).toMatch(/^[0-9a-f]{16}$/);
  });

  it("is stamped into index.html", () => {
    expect(stampHtml("<html><head><title>Hadron</title></head></html>", "abc")).toBe(
      '<html><head>\n    <meta name="hadron-build" content="abc" /><title>Hadron</title></head></html>',
    );
    expect(() => stampHtml("<html></html>", "abc")).toThrow(/no <head>/);
  });

  type Bundle = Record<string, { type: string; fileName: string; code?: string; source?: string }>;
  function generate(bundle: Bundle) {
    const emitted: { fileName: string; source: string }[] = [];
    const context = {
      emitFile: (file: { fileName: string; source: string }) => void emitted.push(file),
      error: (message: string) => {
        throw new Error(message);
      },
    };
    const plugin = buildId();
    (plugin.generateBundle as (this: unknown, options: unknown, bundle: Bundle) => void).call(context, {}, bundle);
    return emitted;
  }

  it("writes one id to index.html and to build.json", () => {
    const bundle: Bundle = Object.fromEntries(files.map((file) => [file.fileName, { ...file }]));
    const emitted = generate(bundle);
    const id = buildIdOf(files);
    expect(emitted).toEqual([{ type: "asset", fileName: "build.json", source: `{"id":"${id}"}\n` }]);
    expect(bundle["index.html"].source).toContain(`<meta name="hadron-build" content="${id}" />`);
  });

  it("fails a build that has no index.html", () => {
    expect(() => generate({})).toThrow(/index.html is not in the bundle/);
  });

  it("runs in a production build only, after the other plugins", () => {
    expect(buildId()).toMatchObject({ apply: "build", enforce: "post" });
  });
});
