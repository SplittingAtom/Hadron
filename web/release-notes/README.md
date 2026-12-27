# Release notes

One small JSON file per change a person using the web UI can see. The **What's new** dialog
shows each browser every note it has not shown before, newest first and grouped by area: once
by itself after a page load that brings new notes, and at any time from the gift button in the
header. Hadron also tells an open page when a new build is deployed, so the usual sequence is
notice, reload, notes.

**A pull request that changes what a person sees in the web UI adds a note in the same pull
request.** A change only an API client, the CLI or an operator sees goes in `CHANGELOG.md`
instead; many changes need both.

Notes are public product text, like the rest of this repository: no host names, addresses,
people or anything secret.

## Writing one

Name the file `<YYYY-MM-DD>-<HHMM>-<slug>.json`: the UTC date and time you write it, then a
lowercase slug of letters, digits and hyphens. The name without `.json` is the note's id, and
ids sort by time.

```json
{
  "title": "Costs show tokens beside dollars",
  "summary": "Wherever a cost is shown, its tokens are shown with it, and tokens alone when no dollar amount was reported.",
  "area": "Analytics",
  "link": "/docs/analytics",
  "icon": "coins"
}
```

| Field | Rule |
|---|---|
| `title` | Required. One line, at most 80 characters. What changed, as the reader would say it. |
| `summary` | Required. One line, at most 240 characters. What it means for the reader, in plain words. |
| `area` | Required. One of `Board`, `Tickets`, `Decisions`, `Lanes`, `Specs`, `Projects`, `Analytics`, `Hadron` (anything general). |
| `link` | Optional. A page of the in-app docs: `/docs`, `/docs/onboarding`, `/docs/specs-and-tickets`, `/docs/lanes` or `/docs/analytics`. Shown as "Learn more". |
| `icon` | Optional. One of `sparkles` (the default), `board`, `ticket`, `question`, `link`, `coins`, `folder`, `bell`, `wrench`. |

Write for the person at the board, not for a client author: say what they can now do or will
now see, not which endpoint or field changed. No ticket ids, no markup. The lists of areas,
links and icons are in `src/lib/release-note-format.ts`; add to them there when a note needs
one that is missing.

## How they are checked

`build/release-notes.ts` reads this folder when the UI is built and when its tests run
(`npm run build`, `npm test`). A file that breaks a rule above, an unknown field, a file that is
not a note, an empty folder or a missing folder fails both, naming the file and the rule. There
is no other gate: nothing checks that a pull request which should have a note has one.

The folder has to reach the image build. `.dockerignore` must never exclude `web/release-notes`.

## What a browser remembers

Hadron has no accounts, so what was shown is kept in the browser's `localStorage`
(`hadron_whats_new`): the ids of the notes shown, and a mark at or before which every note counts
as seen. Notes do not merge in the order they were written, so a note with an earlier date than
ones already shown is still shown once, as long as it is less than 14 days older than the newest
note; seen notes older than that fold into the mark, which keeps the record short (24 ids at
most). A browser with no record is shown the newest day's notes only, not the whole history.
Where storage is switched off, the dialog never opens by itself and the header button shows the
latest notes.
