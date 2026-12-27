// What a release note may say. The build checks every file in
// release-notes/ against these lists (build/release-notes.ts), and the
// What's new dialog draws from them.

/** The part of Hadron a note is about; the dialog groups notes by it. */
export const NOTE_AREAS = [
  "Board",
  "Tickets",
  "Decisions",
  "Lanes",
  "Specs",
  "Projects",
  "Analytics",
  "Hadron",
] as const;

/** The pages of the in-app docs a note may link to. Keep in step with the /docs routes in app.tsx. */
export const NOTE_LINKS = [
  "/docs",
  "/docs/onboarding",
  "/docs/specs-and-tickets",
  "/docs/lanes",
  "/docs/analytics",
] as const;

export const NOTE_ICONS = [
  "sparkles",
  "board",
  "ticket",
  "question",
  "link",
  "coins",
  "folder",
  "bell",
  "wrench",
] as const;

export interface ReleaseNote {
  /** The file's name without `.json`: `<YYYY-MM-DD>-<HHMM>-<slug>`. Sorts by time. */
  id: string;
  title: string;
  summary: string;
  area: (typeof NOTE_AREAS)[number];
  link?: (typeof NOTE_LINKS)[number];
  icon: (typeof NOTE_ICONS)[number];
}
