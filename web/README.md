# Hadron web UI

The React app a person uses to watch and steer the work: dashboard, board, specs, lanes,
decisions, analytics and the in-app docs. It is a client of the REST API and nothing else.
In a release build it is compiled into the `hadron` binary, which serves it at `/`.

React 19, TypeScript, Vite, Tailwind 4, shadcn/ui on Radix, react-router, TanStack Query,
react-markdown with GFM. There is no chart library: the telemetry charts are drawn by the
app's own components in `src/components/telemetry`.

## Commands

Node 22, as CI and the image build use.

```bash
npm ci
npm run dev             # Vite dev server on port 18882
npm run lint            # eslint
npm test                # vitest, once
npm run test:coverage   # the same, with coverage (what CI runs)
npm run build           # tsc -b, then vite build into dist/
```

CI runs `npm ci`, `lint`, `test:coverage` and `build` on every pull request, and fails a pull
request whose changed lines are less than 80% covered by tests. `npm run build` type-checks
with `strict`, `noUnusedLocals` and `noUnusedParameters`, so an unused import fails the build
even when the tests pass.

### Running it against an API

The dev server proxies `/api` and `/health` to `http://api:18881`, the name of the API
service in `docker-compose.yml`, so the usual way to run it is from the repository root:

```bash
docker compose --profile dev up -d    # API on 18881, this dev server on 18882
```

The API accepts a browser's keyless writes only from its own host and from the origins in
`CORS_ORIGINS`, which defaults to `http://localhost:18882`. Open the dev server at another
address and writes are refused with 401 until that origin is added.

The dev server has no build id, so the "Hadron was updated" notice never shows there, and it
reads the release notes once: restart it to see a new note.

### In the binary

`web/embed.go` embeds `dist/` behind the Go build tag `embedspa`. `make build` leaves the
tag out and builds a binary with no UI; `npm run build` followed by `make build-full` builds
one with it, as the Dockerfile does. The server answers an unknown path with `index.html`
(the app routes in the browser), serves `/assets/*` as immutable, has the browser check
`index.html` with the server on every use, and never lets `build.json` be stored.

## Layout

| Path | What |
|---|---|
| `src/app.tsx` | Every route, and the update notice and What's new dialog that sit above them |
| `src/pages/index.ts` | The pages as parts of the build that are fetched when first shown |
| `src/main.tsx` | The React root, the query client and the router |
| `src/pages/` | One file per page, with its tests beside it. `pages/docs/content.ts` is the in-app documentation, as Markdown |
| `src/components/ui/` | shadcn/ui components, as generated. Not linted for exports, not counted for coverage |
| `src/components/shared/`, `lanes/`, `telemetry/`, `activity/` | The app's own components |
| `src/hooks/` | TanStack Query hooks, one file per resource (`use-tickets.ts`, `use-lanes.ts`, ...) |
| `src/lib/api.ts` | The API client: every request the app makes goes through it |
| `src/lib/` | Types and logic with no React in it, each with its tests |
| `src/test/` | The stand-in server and the fixtures the tests share |
| `build/` | Vite plugins: the build id, the release notes, the preloads of each page and the limit on the first load |
| `release-notes/` | One JSON file per change a person can see; see its README |

## Rules a change has to keep

- **The server decides.** The app does not carry its own copy of a rule the server enforces.
  It sends the request and shows the server's answer, refusals included, in full.
- **Two files are written from the server, never by hand.**
  `src/lib/ticket-transitions.json` (the status buttons on a ticket's page) and
  `src/test/server-routes.json` (what the stand-in server accepts). A Go test fails when
  either differs from the server. After a change to a route, a query parameter, a request
  body or the ticket transitions, run this from the repository root and commit the result:

  ```bash
  HADRON_UPDATE_WEB=1 go test ./internal/models ./internal/api -run TestWeb
  ```

- **Colours come from theme tokens.** Style through the token names in `src/index.css`
  (`bg-background`, `text-muted-foreground`, `--status-*`, ...), never a fixed palette
  colour, so that the three themes (Light, Dark, Tokyo Night) all work. Status, type and
  priority colours are defined once, in `src/lib/tones.ts`. Text in one of them has a shade of
  its own (`--text-status-*`), which `text-status-warning` and the like already use. `index.html` applies the theme
  before the first paint and has to be kept in step with `src/lib/theme.ts`.
- **Nothing is wider than the window.** A row of controls wraps, and a row of tabs scrolls in
  `components/shared/scroll-row.tsx`. A name, a title or a link can be one long word: the text
  has `break-words` or `[overflow-wrap:anywhere]`, and what holds it in a flex row or a grid
  `min-w-0`. A dialog scrolls inside `DialogContent`, which needs no height of its own. On a
  touch screen a control is at least 24 pixels high; `tap` gives a text link that. CI opens
  the pages in Chrome with long names, at three widths (`test/web/fits.mjs`): add a new page
  to its list.
- **A change a person can see ships with a release note** in `release-notes/`, in the same
  pull request. [`release-notes/README.md`](release-notes/README.md) has the fields; an
  invalid note fails the build and the tests.
- **The in-app docs are part of the change.** When a page changes what it shows or does,
  `src/pages/docs/content.ts` changes with it. A new docs page is registered in four
  places: the route in `src/app.tsx`, the sidebar in `src/pages/docs/docs-layout.tsx`, the
  content map in `src/pages/docs/docs-page.tsx`, and `src/lib/release-note-format.ts` if a
  release note may link to it.
- **A page is a part of its own.** Add a new page to `src/pages/index.ts` and import it from
  there in `src/app.tsx`, never from its file. Each part is fetched when its page is first
  shown, and the others while the browser is idle, so that an open tab still has them after a
  deploy. Add its path to `build/page-preloads.ts` as well, so that `index.html` asks for the
  page's files together with the first load, not after it. Show Markdown with `components/shared/markdown.tsx`, which fetches the renderer.
  `npm run build` fails when the script of the first load passes `FIRST_LOAD_LIMIT`
  (`build/plugins.ts`).
- **A page that fails does not take the app with it.** `PageArea`
  (`components/shared/page-area.tsx`) stands around the routes and around the `<Outlet />` of
  each layout, and shows a message with a Reload button in the page's place. What has to stay
  on screen, like the update notice, goes outside it.
- **What a list shows is in its address.** The dashboard's ticket table reads its search,
  filters, grouping and page from the query string and changes them in place
  (`src/lib/ticket-view.ts`), so Back, a reload and a shared link find the same tickets. A
  default is left out of the address, and a value it does not know is ignored.
- **Everything that can be clicked is reached with the keyboard, and nothing else takes a tab
  stop.** Use a button or a link, and give one that shows only an icon, and every select, an
  `aria-label`. An element that scrolls by itself gets `ref={keyboardScroll}`
  (`src/lib/keyboard-scroll.ts`), which makes it a stop only while it has more to show and no
  control inside. `DialogContent` puts the focus back where it was; a dialog does not do it itself.
- **Every page has a title.** It calls `usePageTitle` (`src/hooks/use-page-title.ts`) above any
  return, so that it has one while it loads and when there is nothing at the address.
- **Pages that follow live work ask again by themselves.** The lanes pages and a
  lane's telemetry refetch every 15 seconds while the tab is visible, the project's telemetry
  every 60 (`LANE_REFRESH_MS` and `PROJECT_TELEMETRY_REFRESH_MS` in `src/lib/lanes.ts`).

## The owner key

The app sends no API key on its reads and ordinary writes: the server accepts a browser's
writes by their origin. The owner-only actions (deciding a gate, reopening a ticket, changing
an agent cap) need an owner key, and the rules for holding it are strict because it is the
one credential that can approve an agent's work:

- It lives in a module-level map in `src/lib/owner-key.ts`, per project, in memory only. It
  is never written to `localStorage`, `sessionStorage`, a cookie, the address or the
  console, and never rendered after it is entered.
- It is forgotten on `pagehide` (reload, close, leaving the page), after 30 minutes without
  use, when the owner chooses **Forget the key**, and when the server answers an owner-only
  request with 401 or `OWNER_KEY_REQUIRED`.
- Only `ownerRequest` in `src/lib/api.ts` attaches it, and only to the owner-only requests,
  plus the one read that checks a key when it is entered (`GET /keys`, which says whether the
  key's role is `owner`).
- Only `api.ts` and `owner-key.ts` may read the secret. A test in
  `src/pages/gate-approval.test.tsx` fails when another file does.

The server is the control, not the app: a request without an owner key is refused there
whatever the page does.

## Tests

Vitest with `@testing-library/react`. A test that renders needs jsdom and says so on its
first line:

```tsx
// @vitest-environment jsdom
```

A page test renders the page inside a `QueryClientProvider` (with `retry: false`) and a
`MemoryRouter`, with its real hooks and the real API client. Only `fetch` is replaced, by
`strictServer` from `src/test/strict-server.ts`:

```tsx
const server = strictServer({
  "GET /projects/{slug}/lanes": () => ({ items: [lane()], pagination }),
  "POST /projects/{slug}/gates/{gateID}/decide": () => refuse(403, "OWNER_KEY_REQUIRED", "..."),
});
// ... render, act, assert ...
expect(server.refusals).toEqual([]);
```

An answer is keyed by a route pattern or by an exact request, which wins. The stand-in
refuses, as the server would, a route the server does not have, a query parameter or body
field the route does not take, and a number out of range; it keeps each refusal in
`refusals`, so ending a test with the line above catches a request the page should not have
sent. `src/pages/lanes.test.tsx` is a good one to copy from, and `src/test/lane-fixtures.ts`
and `telemetry-fixtures.ts` build the answers.

Coverage is measured over `src` and `build`, leaving out `src/components/ui`, `src/test`,
`src/main.tsx` and the tests themselves.
