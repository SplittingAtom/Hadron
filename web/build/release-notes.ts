import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import {
  NOTE_AREAS,
  NOTE_ICONS,
  NOTE_LINKS,
  type ReleaseNote,
} from "../src/lib/release-note-format";

// Reads and checks the release notes in release-notes/ (see its README). The
// build and the tests both go through here, so a note that is wrong, or a
// folder that is missing or empty, stops `npm run build` and `npm test`
// instead of shipping a What's new dialog with nothing in it.

export const TITLE_MAX = 80;
export const SUMMARY_MAX = 240;

// <YYYY-MM-DD>-<HHMM>-<slug>.json: the id sorts by the time the note was written.
const FILE_NAME = /^(\d{4})-(\d{2})-(\d{2})-(\d{2})(\d{2})-[a-z0-9]+(?:-[a-z0-9]+)*\.json$/;
const FIELDS = ["title", "summary", "area", "link", "icon"];

function oneLine(value: unknown, max: number): string | undefined {
  if (typeof value !== "string" || value.trim() === "") return "is required";
  if (value !== value.trim()) return "has a space at the start or the end";
  if (/[\r\n]/.test(value)) return "must be one line";
  if (value.length > max) return `is ${value.length} characters; at most ${max}`;
  return undefined;
}

function realTime(name: string): boolean {
  const [, y, mo, d, h, mi] = FILE_NAME.exec(name)!.map(Number);
  const date = new Date(Date.UTC(y, mo - 1, d, h, mi));
  return (
    date.getUTCFullYear() === y &&
    date.getUTCMonth() === mo - 1 &&
    date.getUTCDate() === d &&
    h < 24 &&
    mi < 60
  );
}

/** One note from its file's text; `problems` gains a line for each thing wrong with it. */
export function parseNote(file: string, text: string, problems: string[]): ReleaseNote | undefined {
  const wrong = (message: string) => void problems.push(`${file}: ${message}`);
  const before = problems.length;

  if (!FILE_NAME.test(file)) {
    wrong("the name must be <YYYY-MM-DD>-<HHMM>-<slug>.json, the slug in lowercase letters, digits and hyphens");
    return undefined;
  }
  if (!realTime(file)) wrong("the name does not start with a real date and time");

  let raw: unknown;
  try {
    raw = JSON.parse(text);
  } catch (err) {
    wrong(`not valid JSON (${(err as Error).message})`);
    return undefined;
  }
  if (typeof raw !== "object" || raw === null || Array.isArray(raw)) {
    wrong("must be a JSON object");
    return undefined;
  }
  const note = raw as Record<string, unknown>;

  for (const field of Object.keys(note)) {
    if (!FIELDS.includes(field)) wrong(`unknown field "${field}"`);
  }
  const title = oneLine(note.title, TITLE_MAX);
  if (title) wrong(`title ${title}`);
  const summary = oneLine(note.summary, SUMMARY_MAX);
  if (summary) wrong(`summary ${summary}`);
  if (!NOTE_AREAS.includes(note.area as never)) {
    wrong(`area must be one of: ${NOTE_AREAS.join(", ")}`);
  }
  if (note.link !== undefined && !NOTE_LINKS.includes(note.link as never)) {
    wrong(`link must be a page of the in-app docs: ${NOTE_LINKS.join(", ")}`);
  }
  if (note.icon !== undefined && !NOTE_ICONS.includes(note.icon as never)) {
    wrong(`icon must be one of: ${NOTE_ICONS.join(", ")}`);
  }
  if (problems.length > before) return undefined;

  return {
    id: file.replace(/\.json$/, ""),
    title: note.title as string,
    summary: note.summary as string,
    area: note.area as ReleaseNote["area"],
    ...(note.link === undefined ? {} : { link: note.link as ReleaseNote["link"] }),
    icon: (note.icon as ReleaseNote["icon"] | undefined) ?? "sparkles",
  };
}

/**
 * Every note in `dir`, newest first. Throws, naming each problem, when the
 * folder is missing, holds no note, or holds a file that is not a valid note.
 */
export function loadReleaseNotes(dir: string): ReleaseNote[] {
  let files: string[];
  try {
    files = readdirSync(dir);
  } catch {
    throw new Error(
      `release notes: the folder ${dir} is missing. The build needs it: check that it is not left out of the build context (.dockerignore).`,
    );
  }
  const problems: string[] = [];
  const notes: ReleaseNote[] = [];
  for (const file of files.sort()) {
    if (file === "README.md") continue;
    let text = "";
    try {
      text = readFileSync(path.join(dir, file), "utf8");
    } catch {
      problems.push(`${file}: is not a file that can be read`);
      continue;
    }
    const note = parseNote(file, text, problems);
    if (note) notes.push(note);
  }
  if (problems.length > 0) {
    throw new Error(`release notes: ${problems.length} problem(s)\n  ${problems.join("\n  ")}`);
  }
  if (notes.length === 0) {
    throw new Error(`release notes: ${dir} holds no notes; the What's new dialog would be empty.`);
  }
  return notes.reverse();
}
