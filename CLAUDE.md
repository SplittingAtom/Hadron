# Hadron

Ticketing for human and AI coding agents: one Go binary (`hadron`) with an embedded React UI,
and PostgreSQL. The requirements are `Specs/Hadron-v0.2.md` and, for the MCP server,
`Specs/Hadron-MCP-server.md`.

**This repository is public.** Never put API keys, tokens, passwords, private IP addresses,
internal hostnames or cluster details in a tracked file, a commit message, a pull request or
an issue. That includes chart defaults, examples, tests and docs. Use `example.com` hostnames.
Anything local (keys, addresses, your instance's URL) goes in `CLAUDE.local.md`, which is
git-ignored.

## Layout

| Path | What |
|---|---|
| `cmd/hadron` | Entry point: `serve`, `migrate`, and the CLI client |
| `internal/api` | Router, middleware, handlers, and the integration test suite |
| `internal/compress` | gzip for large API answers; `compressedRoutes` in `internal/api/compressed.go` lists the routes, and why others are left out |
| `internal/service` | Business rules |
| `internal/repository` | Plain SQL through pgx. No ORM |
| `internal/models` | Structs, enums, allowed status transitions |
| `internal/database` | Pool and the file-based migration runner |
| `internal/cli` | A thin HTTP client of the REST API |
| `internal/mcpserver` | The MCP server at `/mcp`: tools over the service layer, results as compact text |
| `internal/signin` | Signing in to the web UI with a Catalyst account: settings, flow, sessions |
| `internal/admin` | `hadron admin recover`: one person a Hadron Admin for an hour, on the server |
| `internal/openapi` | Builds the OpenAPI document from the router and the structs |
| `internal/spa` | Serves the embedded web UI |
| `internal/transfer` | `hadron project export` and `import`: move a project between instances |
| `migrations/` | Numbered `NNN_name.up.sql` and `.down.sql` pairs |
| `web/` | React UI (Vite, Tailwind, shadcn/ui); embedded with the `embedspa` build tag |
| `web/release-notes` | One JSON file per user-visible change, shown in the UI's What's new dialog |
| `test/mcp` | The MCP conformance run, with the checks that cannot apply and why, and the token measurement |
| `test/web` | The check that every page of the web UI fits the window, in headless Chrome |
| `test/bench` | Hadron's benchmarks: the script, which only reads, its definitions, and how results are collected |
| `charts/hadron` | Helm chart, the only supported deployment |
| `Specs/`, `docs/` | The release's requirement; operator guides (backup and restore, moving a project) |

## Rules

- **Every change arrives by pull request** to `main`, from a branch named
  `hdn-<ticket>-<slug>`, with the ticket key (`HDN-n`) in the title. CI must pass.
- **Images are built by CI from a commit on `main`.** Never deploy a local build or an
  unpushed branch.
- **Tests.** Every new endpoint has integration tests in `internal/api` (real router, real
  database). New Go and web code meets 80% coverage; CI checks the lines a pull request
  changes. `cmd/hadron/main.go` is exempt, so keep it to dispatch and wiring and put logic
  in `internal/`.
- **Release notes.** A pull request that changes what a person sees in the web UI adds a note
  in the same pull request: one file, `web/release-notes/<YYYY-MM-DD>-<HHMM>-<slug>.json` (UTC,
  the time you write it), with a `title` (one line, 80 characters), a `summary` (one line, 240),
  an `area`, and optionally a `link` into the in-app docs and an `icon`. Write it for the person
  using the UI: what they can now do or see, no endpoints, no ticket ids. The What's new dialog
  shows it after the next deploy. `web/release-notes/README.md` has the fields and the allowed
  values; the web build and tests fail on an invalid note. `CHANGELOG.md` is still where an API
  client or an operator reads about a change.
- **Migrations** are additive and reversible, with up and down files. Each new migration needs
  an entry in `dataUpgrades` (`internal/transfer/upgrade.go`) saying how an export from an
  older schema is brought past it, and a new project-owned table goes in
  `internal/transfer/tables.go`. A test fails otherwise. Never regenerate the v0.1.0 fixture
  in `internal/transfer/testdata/`.
- **Two files of the web UI are written from the server**, never by hand:
  `web/src/lib/ticket-transitions.json` (the ticket page's status buttons, from
  `models.ValidTicketTransitions`) and `web/src/test/server-routes.json` (what the web tests'
  stand-in server accepts, from the OpenAPI document). A Go test fails when either differs
  from the server; `HADRON_UPDATE_WEB=1 go test ./internal/models ./internal/api -run TestWeb`
  writes them again. A change to the transitions changes what a person sees, so it needs a
  release note.
- **Documents say what the code does.** A change to an endpoint, a command, a setting, a
  status flow, an error code or a page changes its documents in the same pull request: the
  agent API reference (`internal/api/handlers/agent_api.go`), the onboarding guide, the
  README, the in-app docs (`web/src/pages/docs/content.ts`) and `CHANGELOG.md`. Tests hold
  them to the code (`internal/api/apidoc_*_test.go`, `internal/cli/docs_commands_test.go`,
  `internal/cli/reference_test.go`) and run the reference's walkthroughs against the server:
  fix the document, not the test.
- **Benchmarks.** `charts/hadron/bench` holds copies of the scripts in `test/bench`: run `make bench-chart`
  after changing one. A change to what a benchmark measures, the image it runs in included, raises its
  `method` in `test/bench/benchmarks.json`, which starts a new baseline.
- **No background workers in the API process.** Scheduled work is a Kubernetes CronJob;
  stale and overdue states are computed when read.
- **The MCP server follows `Specs/Hadron-MCP-server.md`**: its 15 tools in four sets, its token targets
  and its decisions. The handlers call the service layer and hold no rule of their own and no state
  between requests. A new tool, or an owner-only action in one, needs the spec changed first.
- Existing endpoints, statuses and tickets keep working for projects that do not use lanes.
- **Style.** Thin handlers, a service layer, repositories with plain SQL, and the
  `{data, meta}` response envelope. Run `gofmt`.
- **Docker Compose is for local development and the tests only.**

## Commands

```bash
make test-integration            # Go tests against a throwaway Postgres (Docker only)
go vet ./... && gofmt -l ./cmd ./internal
cd web && npm ci && npm run lint && npm run test:coverage && npm run build
sh test/mcp/conformance.sh       # the official MCP suite (needs node, bin/hadron and DATABASE_URL)
sh test/mcp/measure.sh           # tokens of the MCP server against its targets (needs the same)
node test/web/fits.mjs http://localhost:18881   # page widths in Chrome, against a throwaway server with the UI
node --test test/bench/*.test.mjs   # the benchmark script, and that it only reads (needs Chrome)
sh charts/hadron/tests/render.sh    # chart lint and render checks (needs helm)
sh charts/hadron/tests/monitoring.sh   # the dashboard and alert rules (helm, python3, Docker)
```

`charts/hadron/tests/install.sh` installs the chart on a throwaway cluster in both database
modes; CI runs it on kind. Do not point it at a shared cluster.

To run the Go tests against your own scratch database, set `HADRON_TEST_DATABASE_URL`.
Without it the integration tests skip.
