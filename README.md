# Hadron

AI Agent Work Management System — Jira reimagined for AI coding agents.

Hadron manages the full lifecycle of software work from specification through implementation when the implementer is an AI agent. It provides machine-readable task specifications, structured acceptance criteria, cost tracking and execution logs, and, for a larger stretch of work run by a coordinating agent, lanes with waves, deploy records, telemetry and a gate that only the project's owner approves.

## Why Hadron

Traditional issue trackers were designed for human workflows: sprint planning, story points, daily standups. AI agents need something different. The industry sees a ~67% AI-generated PR rejection rate because specifications lack context and acceptance criteria are vague.

Hadron addresses this by making **specs first-class entities**. A spec captures architecture decisions, constraints, design rationale, and success criteria. When a spec spawns tickets, each ticket inherits that context. When an agent picks up a ticket, it reads the full spec.

### Design Principles

1. **Spec-Driven Development** — Specs are the unit of planning. Tickets are the unit of execution.
2. **API-First** — Every feature accessible via REST API. The UI is a client of the API.
3. **Agent-Native** — Designed for AI agents as primary consumers.
4. **Human Oversight** — Humans write specs, approve architecture, review PRs. Agents implement bounded tasks.
5. **Standalone** — Single binary + PostgreSQL. Zero shared dependencies.
6. **Observable** — Every agent action is logged. Cost per ticket. Success rate per agent.

## Tech Stack

| Component | Technology |
|-----------|-----------|
| Backend | Go 1.27 + chi v5 |
| Database | PostgreSQL 16 |
| Frontend | React 19 + TypeScript + Tailwind + shadcn/ui |
| Agent Integration | MCP Server + CLI + REST API |

## Install

**Helm on Kubernetes is the only supported way to deploy Hadron.** The chart is in
[`charts/hadron`](charts/hadron). Docker Compose is for local development and the tests only
(see [Local development](#local-development)).

You need a Kubernetes cluster (1.28 or later) with an ingress controller, and either
cert-manager or a TLS certificate of your own. For the bundled database you also need the
[CloudNativePG](https://cloudnative-pg.io) operator; otherwise bring a PostgreSQL 16 or later.

```bash
git clone https://github.com/SplittingAtom/Hadron && cd Hadron

helm install hadron charts/hadron --namespace hadron --create-namespace \
  --set image.digest=sha256:<digest> \
  --set ingress.host=hadron.example.com \
  --set ingress.tls.issuer=letsencrypt-prod \
  --wait
```

- **`image.digest`** is required. CI publishes one image per commit on `main` to
  `ghcr.io/splittingatom/hadron`, tagged with the commit SHA, and prints its digest in the
  run's summary. `docker buildx imagetools inspect ghcr.io/splittingatom/hadron:<commit sha>`
  shows it too. The running server reports its commit at `/api/v1/version`.
- **`ingress.host`** is the name Hadron is served at, over HTTPS only. Set
  `ingress.tls.issuer` to a cert-manager issuer, or `ingress.tls.secretName` to a TLS Secret
  you manage.
- **Database.** The default, `postgres.mode: cnpg`, creates a CloudNativePG cluster in the
  namespace. With `postgres.mode: external`, put a connection URL in a Secret and name it in
  `postgres.external.existingSecret`.
- **Migrations** run in a Job on install and on every upgrade. Pods take traffic only once
  the schema is current.
- **Backups** of the bundled database go to S3-compatible storage, through CloudNativePG's
  built-in Barman Cloud support or the Barman Cloud plugin; see
  [docs/backup-restore.md](docs/backup-restore.md).
- **Monitoring.** `GET /api/v1/metrics` serves Prometheus metrics for every project; see
  [Metrics](#metrics) for what they are and the chart's `metrics.*` values.
- **Credentials** are never values: the chart reads them from Kubernetes Secrets.

[`charts/hadron/values.yaml`](charts/hadron/values.yaml) documents every setting, and
[`charts/hadron/examples`](charts/hadron/examples) has a values file for each database mode.

A new instance has no projects and therefore no API keys. Open `https://<ingress.host>` and
click **New Project** to create the first project and its key, or load an existing project
with [`hadron project import`](#moving-a-project-between-instances).

To upgrade, run `helm upgrade` with the new `image.digest`.

The chart only ever runs `hadron migrate up`. Reversing a migration is an operator's command,
run by hand with `DATABASE_URL` set, and it destroys what the migration added (columns,
tables and the data in them), so take a backup first:

```bash
hadron migrate status                      # applied and pending migrations
hadron migrate down                        # reverse the newest applied migration, and only that one
hadron migrate down 3                      # reverse the newest three
hadron migrate down --to 012_soft_delete   # reverse everything newer; 012_soft_delete stays applied
hadron migrate down 3 --dry-run            # print what would be reversed and change nothing
hadron migrate down --all                  # reverse every migration: an empty database
```

`down` prints the migrations it is about to reverse, newest first, before it touches the
database. A count larger than what is applied, or a target that is unknown or not applied, is
refused and nothing changes. Reversing every migration drops every table, so it is refused
unless `--all` is given, and then the tables and their row counts are listed first. There is
no prompt to answer. Each migration is reversed in its own transaction: if one fails, it and
the older ones stay applied. Run the `hadron` version that applied the newest migration, since
an older binary has no file to reverse it with.

Reversing `009_project_api_keys` returns to a schema that keeps exactly one API key on every
project, so two kinds of project do not survive it unchanged:

- **A project with no key** (one created in the web UI and never given a key, or one whose
  keys were all deleted) cannot be stored there, and Hadron does not invent a credential.
  `down` refuses, names the projects, and changes nothing: not even the newer migrations in
  the same command are reversed. Create a key for each
  (`hadron keys create --project <slug> --name <name>`, or in the project's settings in the
  web UI) or delete the projects, then run it again. The down file makes the same check
  itself, so it also refuses when it is run any other way.
- **A project with several keys** keeps its oldest. The others stop working and
  `migrate up` does not bring them back. `down` and `down --dry-run` list each such project
  with the key it keeps and how many it loses.

`migrate up` and `migrate down` hold a PostgreSQL advisory lock while they work, so two of
them (two migration Jobs, or a Job and a person) never change the schema at the same time.
The second one waits for the first, prints that it is waiting, and then carries on from
what the first one left: an `up` usually finds nothing left to apply. It waits for
`MIGRATE_LOCK_TIMEOUT` (default `5m`; `0` refuses at once) and then stops with an error,
having changed nothing. `migrate status` and `down --dry-run` only read, take no lock and are
never held up. `serve` with `AUTO_MIGRATE` takes the same lock when it has migrations to
apply.

The lock is a session-level advisory lock with the fixed key `7521403295343996263` (in
`pg_locks`: `classid` 1751213170, `objid` 1869507943). It belongs to one database session
and is freed when that session ends, so a `migrate` that is killed leaves nothing to clean
up. For the same reason **`migrate` must connect to PostgreSQL directly, or through a pooler
in session mode**. Through a pooler in transaction mode (PgBouncer `pool_mode = transaction`,
or a CloudNativePG `Pooler` of type `transaction`) each statement can land on a different
server session: the lock excludes nothing, and it can stay held on a pooled session after
the command has finished, which makes the next `migrate` wait and time out. The chart
connects to the database service directly and creates no pooler. If you put one in front of
an external database, give `migrate` a direct `DATABASE_URL`.

An upgrade is a rolling update that is meant to drop no requests:

- A new pod is started and must be ready before an old one is told to stop
  (`maxUnavailable: 0`, `maxSurge: 1`), with any number of replicas.
- A pod that is told to stop keeps serving for `config.shutdownDrainSeconds` (default 5)
  while it reports not ready, because the nodes and the ingress controller stop sending to it
  a moment after Kubernetes removes it from the Service, not at the same instant. Then it
  stops listening and gives requests in flight up to 10 seconds to finish. Raise the value if
  your ingress controller or an external load balancer takes longer than that to notice.
- What this does not cover: a request that runs for more than 10 seconds after the drain is
  cut off, and a client that reuses an idle kept-alive connection at the instant the pod
  closes it sees that one request fail (during the drain the server asks clients to close
  their connections, which makes this rare).
- With `replicas: 1` an upgrade is still served throughout, but there is no second pod for
  anything else: a node drain, a node failure or a crash is an outage until the replacement
  is ready. Use 2 or more (the default) if that matters.

### Running two instances side by side

A project lives on exactly one instance. When you move to a new instance you do not have to
move everything at once: move one project at a time with the
[project move runbook](docs/project-move.md), and leave the rest where they are. While both
instances run, each project's agents use the address of the instance that holds their
project, so the address is configured per project, not once for all of them. Create new
projects only on the new instance.

## Local development

Docker Compose runs Hadron on your own machine for development. It is not a supported
deployment: it has no backups, no TLS and a default database password.

```bash
cp .env.example .env    # optional — defaults work as-is
docker compose up -d
```

This starts PostgreSQL and the API server. The React frontend is embedded in the Go binary, and pending database migrations are applied automatically on startup (set `AUTO_MIGRATE=false` to run `hadron migrate up` yourself instead).

| Service | Port |
|---------|------|
| PostgreSQL | 18880 |
| API + Frontend | 18881 |

Open http://localhost:18881 in your browser and click **New Project** to create your first project and API key.

For frontend hot-reload:

```bash
docker compose --profile dev up -d
```

This adds a Vite dev server on port 18882.

To build and run without Docker (requires Go 1.27+ and Node 22+):

```bash
make build          # Build binary
make dev            # Run with hot-reload
make migrate-up     # Run database migrations
make migrate-down   # Reverse the newest migration (one step)
make test           # Run tests
```

## Access Control

Hadron assumes a trusted network. These rules govern the REST API; the
[MCP endpoint](#mcp-server) always needs a key:

- **Send the key as `X-API-Key`.** A request that carries a credential in a
  header the server does not read (`Authorization`, for example) is refused with
  401 and a message naming `X-API-Key`. It is never treated as keyless.
- **An API key is scoped to its project.** Addressing another project's URL with
  it returns 403 rather than silently operating on the key's own project.
- **A key has a role, and may have an agent label and an expiry.** `POST
  /api/v1/projects/{slug}/keys` takes `name` and, optionally, `role`, `agent_id` (a
  label naming the agent the key is for), `tool_set` (the [MCP tools](#mcp-server) it sees)
  and `expires_at` (RFC 3339, in the future);
  the key list shows them, and when each was last used, to within a minute. An expired key gets 401 with code `KEY_EXPIRED` and a
  message saying when it expired. Rotating a key keeps its role, label, tool set and expiry.
- **A key can be read-only.** `"access": "viewer"` makes one that reads and changes nothing, over REST and
  MCP, where it sees the three [`reader` tools](#mcp-server). The default is `contributor`.
- **Owner-only actions need an owner key.** The role is `agent` unless the request
  asks for `owner`. Deciding a gate, reopening a closed ticket, setting an agent cap
  and creating, rotating or revoking an owner key take an owner key of the project. An
  agent key gets 403 with code `OWNER_KEY_REQUIRED`, and so does a request with no key,
  the web UI included until the owner enters an owner key in the page. Agent keys are
  managed by any key of the project or the web UI. [Owner keys](#owner-keys) has the
  complete list and how the first one is created.
- **Reads need no key** unless sign-in is [required](#requiring-sign-in). Without one, the project comes from the URL slug. Set
  `REQUIRE_API_KEY=true` to require a key for reads as well; the bundled web UI
  sends no key, so its project pages stop working in that mode.
- **The metrics endpoint has a token of its own.** `GET /api/v1/metrics` is open like the
  other reads unless `HADRON_METRICS_TOKEN` is set; then it takes that token as
  `Authorization: Bearer <token>` and nothing else. The metrics name every project, so a server that
  requires sign-in refuses them until there is a token. See [Metrics](#metrics).
- **Every write needs a key or the web UI.** `POST`, `PATCH`, `PUT` and `DELETE` are
  accepted with a valid key for the project, or from the web UI in a browser,
  identified by an `Origin` that is the server's own host or one of
  `CORS_ORIGINS`. Anything else gets 401.
- **Writes outside a project** (creating a project, suggestions) accept a valid
  key for any project, or the web UI. On an empty instance no key exists yet, so
  the first project is created in the web UI or by `hadron project import`.

The `Origin` check keeps an agent that forgot its key from writing
unattributed; it is not a security boundary, since `Origin` can be set by any
client. Put Hadron on a trusted network, or [require sign-in](#requiring-sign-in): then every
request needs a session or a key, reads included, and `Origin` lets nothing through.

### Owner keys

A key made in the web UI or with an agent key is an agent key. An owner key is for the
person who owns the project: the owner-only actions accept nothing else. Because the API
never gives an owner key to a caller that does not already hold one, the first is created
by a command that runs on the server and writes to the database directly:

```bash
kubectl -n hadron exec deploy/hadron -- \
  hadron keys create --project <slug> --name owner --role owner
```

Use the namespace and deployment name of your release; the chart's install notes print the
command for it. The secret is the only line written to standard output, and it is shown once:
Hadron stores a hash of it, like every key, and it is not logged. Lines about the key (its
role, id and expiry) go to standard error. The command also takes `--agent-id <label>` and
`--expires-at <RFC 3339 time>`, and without `--role` it creates an agent key. The limit of
50 keys of its own per project applies (`HADRON_PROJECT_KEY_LIMIT`). `--access viewer` makes a key that
can only read.

With an owner key you can create further owner keys through the API:

```bash
curl -X POST -H "X-API-Key: $HADRON_OWNER_KEY" -H "Content-Type: application/json" \
  https://hadron.example.com/api/v1/projects/<slug>/keys \
  -d '{"name": "owner-2", "role": "owner"}'
```

**What only an owner key can do.** This is the whole list; every other write takes any key
of the project, or the web UI:

| Action | Call |
|--------|------|
| Approve or reject a lane's gate | `POST /gates/{id}/decide` |
| Reopen a `done` or `cancelled` ticket | `POST /tickets/{id}/reopen`, `hadron reopen` |
| Erase a project memory and its history for good | `POST /memories/{id}/erase`, `hadron memory erase` |
| Create an owner key; rotate or revoke one | `POST /keys` with `"role": "owner"`, `POST /keys/{id}/rotate`, `DELETE /keys/{id}` |
| Create a lane with an agent cap other than the project's default | `agent_cap` on `POST /lanes`, `hadron lane new --cap=N` |
| Change a lane's agent cap | `agent_cap` on `PATCH /lanes/{id}`, `hadron lane edit --cap=N` |
| Change the agent cap new lanes get | `settings.default_agent_cap` on `PATCH /projects/{slug}`, `hadron settings set default-agent-cap N` |
| Turn the GitHub sync on or off for the project | `settings.github_sync` on `PATCH /projects/{slug}`, `hadron settings set github-sync on` |

Without one, each is refused with 403 `OWNER_KEY_REQUIRED` and nothing in the request is
stored. A request that sends the cap already in effect is not a change and is not refused.

**In the web UI.** The web UI sends no key on its reads and ordinary writes. When the owner
approves or rejects a gate, reopens a ticket or changes an agent cap in a page, the page asks
for an owner key, checks it with the server, and then sends it on those requests only. It
holds the key in the memory of that browser tab: it is never written to `localStorage`,
`sessionStorage`, a cookie or the address, and it is forgotten on a reload, when the tab is
closed or the page is left, after 30 minutes without use, and when the owner chooses **Forget
the key**. The web UI creates agent keys only; owner keys are created, rotated and revoked
through the API or the command above.

**Keep owner keys away from agents.** Whoever holds one can act as the owner. A coordinating
agent must never hold one, in its environment, its prompt, its `CLAUDE.md` or a file it can
read: the gate is where the owner checks the coordinator's work, the agent cap is the owner's
limit on it, and a coordinator with an owner key would be approving itself. Give agents agent
keys, one per agent with `agent_id` set if you want their writes told apart, and keep the
owner key where you keep your own passwords.

## Testing

API integration tests run the real router against a real PostgreSQL database —
middleware, handlers, services, repositories and SQL in one pass.

```bash
make test-integration              # throwaway Postgres container, Docker only
make test-integration ARGS="-run TestAuthMatrix -v"
```

To run them against a database you manage, set `HADRON_TEST_DATABASE_URL` and
use `go test ./...`. Point it at a scratch database: the suite migrates it and
leaves its data behind. With the variable unset the tests skip rather than fail,
so `go test ./...` stays green without Docker.

CI runs these checks on every pull request (`.github/workflows/ci.yml`): `gofmt`, `go vet`,
the Go tests with the integration suite, web lint, tests and build, a chart lint and render,
and a check that the lines a pull request changes are at least 80% covered by tests. Web
tests use Vitest: `cd web && npm test`.

Each test creates its own project. Every entity in Hadron is project-scoped, so
that isolates tests without truncating tables between runs.

CI also runs the official MCP conformance suite against the server (`test/mcp/conformance.sh`). To
run it against an instance of yours, with a key of one of its projects:

```bash
TARGET=https://hadron.example.com HADRON_API_KEY=hdn_proj_... sh test/mcp/conformance.sh
```

It writes nothing. Checks that need something Hadron does not offer are listed with the reason in
`test/mcp/not-applicable.yml`; any other failure fails the run.

`test/mcp/measure.sh` counts what the server costs an agent, in tokens: the tool definitions and
one task worked from briefing to completion. CI fails when a target of
[Specs/Hadron-MCP-server.md](Specs/Hadron-MCP-server.md) is exceeded.

`test/bench` measures how fast a running Hadron is, without writing to it: see
[test/bench/README.md](test/bench/README.md), and [Benchmarks](#benchmarks) for the chart's CronJob.

## Moving a project between instances

Two commands move one project, with its whole history, from one Hadron instance to another.
They work on the database directly, not through the API.

```bash
# On the source: write everything the project owns to one file. Read-only.
DATABASE_URL=postgres://... hadron project export my-project
#   -> my-project.hadron-export.json, and a row count per table

# On the target: load it in one transaction. Prints the same counts.
DATABASE_URL=postgres://... hadron project import my-project.hadron-export.json
```

- **What moves:** the project and its settings, sub-projects, specs, tickets, execution logs,
  dependencies, links, memories with their history, decisions, suggestions, API keys, and its lanes, waves, lane
  log, agent runs, milestone events, deploy records, gates with their checklist items, and benchmarks with
  their runs, baselines and changes.
  Every id, display id, ticket and lane counter and
  timestamp is kept. API keys are stored hashed and exported as stored, so existing keys
  keep working against the target and the file never holds a usable key.
- **All or nothing:** the import refuses a project whose slug or code already exists, and any
  error leaves the target unchanged.
- **Across versions:** the file records the source's schema version, and the import upgrades
  the data to the target's schema. Exports from v0.1.0 (migration 009) onward are supported.
- **Projects without a code** (created before a code was required):
  `hadron project import <file> --code ABC` gives the project a code and numbers its tickets
  `ABC-1`, `ABC-2`, ... in creation order.
- **In a cluster:** `-` reads or writes the file on a standard stream, for example
  `kubectl exec -i deploy/hadron -- hadron project import - < my-project.hadron-export.json`.

## Data Model

```
Project
├── Sub-Project (optional grouping)
├── Spec (planning document)
│   └── Ticket (unit of work)
│       ├── Acceptance Criteria
│       ├── Execution Log
│       ├── Cost Tracking
│       ├── Completion Evidence (summary, commit SHA, verification, evidence items)
│       ├── Dependencies (blocks / blocked-by — enforced)
│       ├── Links (duplicates / supersedes / related)
│       ├── Milestone Events (PR opened, CI, review, merged, deployed) → derived Stage
│       └── Decisions (questions for the owner, and their answers)
├── Lane (a planned stretch of work with a goal; optional)
│   ├── Wave (a batch of tickets in rank order, merged together)
│   │   └── Deploy Records (one per deploy of the wave, with its result)
│   ├── Gate (a checklist and evidence the owner approves or rejects; one per lane)
│   ├── Lane Log (plan changes, next, status changes, decisions)
│   └── Agent Runs (one per sub-agent launch: role, model, usage)
├── Memories (durable notes agents carry between sessions)
├── Benchmarks (numbers the project watches, each with its baselines and changes)
│   └── Benchmark Runs (what a job measured, one result per benchmark)
├── Settings (close on merge, stale and overdue thresholds, default agent cap)
└── API Keys (up to 10 per project, each an agent key or an owner key)
```

Tickets have display IDs like `HDN-1`, `CAT-19` for easy reference across all APIs, CLI output, and web URLs.
The prefix is the project's `code`, which is required when a project is created (in the web UI
or with `POST /api/v1/projects`): 2 to 10 capital letters and digits, starting with a letter.
A project created before the code was required gets one from `hadron project import --code`.

## Agent Integration

Hadron provides three integration paths for AI agents:

### Installing the `hadron` binary

The CLI is a thin HTTP client: no database or local state. An agent that uses the
[MCP server](#mcp-server) does not need it.
The binary is static (CGO disabled). Get it onto an agent machine with any of:

```bash
# Build it from a clone (needs Go):
make build && cp bin/hadron ~/.local/bin/hadron

# Download a release build (after `make release` + gh release create):
curl -L https://github.com/SplittingAtom/Hadron/releases/latest/download/hadron-linux-amd64 \
  -o ~/.local/bin/hadron && chmod +x ~/.local/bin/hadron

# Or build from source (no web/dist needed — the SPA embed is behind a build tag):
go install github.com/splittingatom/hadron/cmd/hadron@latest
```

Binaries built without `-tags embedspa` serve no web UI; everything else
(CLI, API server, MCP server, migrations) works identically. The Docker
image builds with the tag and carries the UI. `make release` cross-compiles
linux/darwin × amd64/arm64 into `bin/release/` with checksums.

**Releases.** A release is a tag `vX.Y.Z` on a commit of `main`. CI runs its checks on the tagged
commit, publishes the image as `ghcr.io/splittingatom/hadron:vX.Y.Z` with that version built in
(`hadron version` and `GET /api/v1/version` report it instead of `dev`), and attaches the CLI
binaries and the release's section of `CHANGELOG.md` to a GitHub release. A tag on a commit
that is not on `main` fails.

### REST API

```bash
export HADRON_API_KEY=hdn_proj_...
export HADRON_API_URL=http://localhost:18881

# Get next ready ticket (a ticket of an active wave first, then by priority, then the oldest)
curl -H "X-API-Key: $HADRON_API_KEY" $HADRON_API_URL/api/v1/projects/myproject/tickets/next

# Get ticket by display ID
curl -H "X-API-Key: $HADRON_API_KEY" $HADRON_API_URL/api/v1/projects/myproject/tickets/HDN-1

# Claim a ticket
curl -X POST -H "X-API-Key: $HADRON_API_KEY" \
  $HADRON_API_URL/api/v1/projects/myproject/tickets/HDN-1/claim \
  -d '{"agent_id": "claude-code-myhost", "agent_provider": "claude-code"}'

# Search for similar tickets before creating one (ranked by similarity)
curl -H "X-API-Key: $HADRON_API_KEY" \
  "$HADRON_API_URL/api/v1/projects/myproject/tickets/search?q=add+pagination"

# Create a ticket (idempotent — retrying with the same key never duplicates)
curl -X POST -H "X-API-Key: $HADRON_API_KEY" \
  -H "Idempotency-Key: my-unique-key-001" \
  $HADRON_API_URL/api/v1/projects/myproject/tickets \
  -d '{"title": "Add pagination", "description": "..."}'
```

All ticket endpoints accept either a UUID or a display ID (e.g. `HDN-1`).

Before creating a ticket, agents should call `GET /tickets/search?q=...` with
a draft title or short description. Results are ranked by trigram similarity
(score 0–1) across title, description, and display ID. A high-scoring match
(≥ 0.5) usually means the work is already tracked — reference or update the
existing ticket instead of filing a near-duplicate.

Agents creating tickets should always send an `Idempotency-Key` header (or
`idempotency_key` body field). The first request creates the ticket and
returns `201`; any replay with the same key returns the original ticket with
`200` instead of creating a duplicate. Keys are scoped per project.

Completing a ticket is an explicit claim and requires evidence: `summary`
is mandatory on `POST /tickets/{id}/complete`, and `commit_sha` and
`verification` (how the work was checked, e.g. test results) should be
included so reviewers can audit what the agent did. `evidence` is a list for
anything else that shows it, each item a URL or Markdown: a CI run, a table of
measured figures, a statement of what was checked by hand.

Blocking dependencies are enforced: `GET /tickets/next` skips tickets with
unfinished blockers, and claiming a blocked ticket or moving it to
`in_progress` returns an error naming the blockers. Add and remove them after
creation with `POST` and `DELETE /tickets/{id}/dependencies`, or `hadron block`
and `hadron unblock`. Tickets can also carry informational links — `duplicates`,
`supersedes`, `related` — via `POST /tickets/{id}/links`; use them when a
search turns up overlapping work.

### Lanes, waves, runs, events, stage and decisions

A coordinator that runs several sub-agents through a batch of tickets records its plan and the
pipeline in Hadron. None of it is required: a project without lanes works as before.

- **Lanes and waves.** A lane (`HDN-L1`) is a planned stretch of work with a goal, an agent
  cap and a `next` line. The cap is the owner's: a new lane gets the project's
  `default_agent_cap` setting (3 unless the owner changed it), and only an owner key changes
  that setting or a lane's cap. An agent key and the web UI get 403 `OWNER_KEY_REQUIRED`. Its waves (`HDN-L1-W1`) are batches of tickets in rank order. While
  a wave is active, `GET /tickets/next` hands out its tickets first.
- **Agent runs.** One record per sub-agent launch (`POST /runs`), ended with its outcome and
  token usage (`POST /runs/{id}/end`). A ticket's cost includes its ended runs. Starting a
  run over the lane's agent cap succeeds with a warning. A run that names a ticket belongs to
  the ticket's open wave and its lane.
- **Milestone events and stage.** `POST /tickets/{id}/events` records a pipeline step
  (`pr_opened`, `ci`, `review`, `fix_round`, `merge_queued`, `merge_dropped`, `merged`,
  `flaky_test`, `deployed`). Every ticket read carries a `stage` derived from them:
  `building`, `in_ci`, `in_review`, `in_merge_queue`, `merged`, `deployed`, or
  `waiting_on_owner` while a decision about the ticket is open. Nobody sets the stage.
  An event belongs to the ticket's open wave, or to the closed wave it was in last.
- **Decisions.** `POST /decisions` asks the owner a question about a ticket, a spec or a
  lane; `POST /decisions/{id}/answer`, or the Decisions tab of the web UI, records the
  answer. Records are superseded, never edited. A decision about a lane is written to the
  lane's log when it is asked, answered or superseded.
- **Deploy records.** `POST /waves/{id}/deploys` records that a deploy of a merged wave has
  begun and `POST /deploys/{id}/finish` how it ended. A succeeded deploy moves the wave to
  `deployed` and writes a `deployed` event on each of its merged tickets; a failed one
  changes only the record.
- **Gates.** A lane the owner has to approve ends at a gate (`HDN-L1-G1`): agents open it,
  add checklist items, resolve or waive each, and submit it with evidence; the owner approves
  or rejects it with an owner key. Approval closes the lane.
- **Telemetry.** `GET /lanes/{id}/telemetry` and `GET /telemetry?days=` give progress, stage
  durations, rework, cost, concurrency against the cap and health; the web UI draws them, and
  [`/api/v1/metrics`](#metrics) exposes the same record to Prometheus. A lane whose
  coordinator has been silent too long is flagged **stale** and a run that has gone on too
  long **overdue**; both are computed when read.

#### How a lane runs

1. **Plan.** The coordinator creates the lane, adds its waves and puts tickets in each, in
   rank order. Every change of plan is logged with its reason.
2. **Start** the lane, then a wave. A wave starts only in an active lane.
3. **Run.** For each ticket the coordinator starts a sub-agent and records an agent run. A run
   over the lane's agent cap is recorded with a warning; the cap is the owner's to change.
4. **Report** each milestone as it happens: pull request opened, CI, review, merged. The
   ticket's stage follows.
5. **Mark the wave merged** once every ticket is done or has a `merged` event.
6. **Deploy**, if the project deploys its waves: start a deploy record and finish it with the
   result.
7. **Close the wave** once every ticket is done or cancelled, and start the next.
8. **Gate.** With every wave closed or cancelled, no run or deploy running and no decision
   open, the coordinator submits the lane's gate. The lane waits as `at_gate`.
9. **The owner decides** in the web UI, on the Gate tab of the lane's page, with an owner key.
   Approval closes the lane; a rejection, with the owner's notes, returns it to the
   coordinator, who submits the same gate again. A lane without a gate is closed by its
   coordinator instead.

A step the record does not bear out is refused, and the refusal names what is in the way and
the call that deals with it; nothing is forced. The in-app docs (**Docs → Lanes** in the web
UI) tell this at length for a person, with what each refusal means and who may do what. For
an agent, `GET /api/v1/agent-api` has every call: "Coordinating a lane" is one lane from
planning to closed and how a fresh session resumes it from `ignite`, with curl and with the
CLI commands below; "Lane gates" is the gate, with a table of refusals and the way out of
each; "Keys and who may do what" is the owner's part. The tests run those walkthroughs
against the server.

#### Project settings

Read with the project (`GET /api/v1/projects/{slug}`, under `settings`, each with the value
in effect) and changed with `PATCH /api/v1/projects/{slug}`, `hadron settings set`, or
Project Settings in the web UI. Only the settings sent change.

| Setting | Default | What it does | Who may change it |
|---------|---------|--------------|-------------------|
| `merged_means_done` | `false` | When on, a `pr_opened` event moves its ticket from `in_progress` to `in_review`, and a `merged` event closes its ticket as `done` with the merge as evidence. When off, events never change a ticket's status | Any key, the web UI |
| `coordinator_notes` | `false` | When on, the project's memories are [coordinator's notes](#coordinators-notes). Switching it off again loses nothing | Any key, the web UI |
| `lane_stale_minutes` | `30` | Minutes after a lane's last heartbeat at which an active lane is stale | Any key, the web UI |
| `run_overdue_minutes` | implementer `120`, reviewer `45`, chore `30`, other `60` | Minutes a run of each role may be running before it is overdue | Any key, the web UI |
| `default_agent_cap` | `3` | The agent cap a lane gets when it is created (1 to 100). A change applies to lanes created afterwards | An owner key only |
| `benchmark_environment` | `production` | The environment whose [benchmark](#benchmarks) runs and flags a gate needs. Runs under another name, such as heavy tests, never count for a gate | An owner key only |
| `benchmarks_not_needed` | `false` | Marks a project that needs no benchmarks. It changes no gate | Any key, the web UI |
| `github_sync` | `false` | When on, and the deployment runs the [GitHub sync](#github-sync) job, pull requests in the project's repository record milestone events on the tickets they name | An owner key only |

A threshold is a whole number of minutes from 1 to 10080. With `merged_means_done` on, a
ticket closed wrongly is opened again with the owner-only reopen.

#### Coordinator's notes

A project's memories are short texts that every session's briefing starts with. With the
setting `coordinator_notes` on (`hadron settings set coordinator-notes on`) they are notes that
somebody keeps in order:

- Each has a reference (`HDN-N12`), a title, a type, a status and a history of every version.
- Any agent suggests a note, and edits its own until it is reviewed. A coordinator, which says
  so with `"as_coordinator": true` or `--coordinator`, or a person in the web UI accepts, edits,
  pins (10 at most) and restores any. The claim is a convention that keeps agents from tidying
  each other's notes by mistake: nobody checks it, and the history keeps it.
- A note can have a date after which it may be out of date. A plan gets one, 14 days on.
- An edit that started from an older version is refused with 409 `NOTE_CHANGED`.
- The briefing starts with the pinned notes, each with its title and the start of its text, and
  says how many notes are unreviewed or past their date. Until one is pinned, or when every
  pinned one is past its date, it has the newest notes that are not.
- Agents name in the ticket's work log each note they used and each that was wrong.
- People sort the notes on the project's **Notes** page; the switch is in Project settings.

A note is information and not the owner's approval. **The code, the spec and the ticket always
win over a note**, and **no secret belongs in one**: Hadron takes its own API keys out of the
text and knows no other. `hadron memory` with no arguments lists the commands.

In every project, deleting a memory takes it out of lists, search and briefings and keeps it:
`GET /memories?status=removed` lists what was deleted and `hadron memory restore` brings one
back. Erasing it removes the text and the history for good, and is the owner's. A backup or an
export made before that still has it.

#### Benchmarks

A benchmark is one number a project watches, such as the time to read one ticket or the size of a
page's script. The project measures itself and sends the results; Hadron stores them, compares them
and says which are worse. It measures nothing, in this project or another.

- A benchmark has a reference (`HDN-B3`), a key for the script, a unit, a direction and a kind.
  A **timed** one is measured twice and is worse only when both measurements are, an **exact** one
  (a size, a count) once, and an **observed** one is read from records of normal use.
- The **baseline** is the median of the benchmark's own first 3 results, per environment and method, and
  stays where it is, so that a decline of 2 % a run ends as worse. Worse is more than the limit from it: 15 %, and
  5 % for an exact number.
- Making a baseline, a limit or a target stricter takes a reason. Making one looser, switching a
  benchmark off, giving it a new method while it is worse, or voiding a run that shows it worse
  takes the name of the Project Admin or owner who approved it, or the answer is 403 `APPROVAL_REQUIRED`. Both that name and the one that
  entered it are kept. An agent key's word is taken for it. Somebody signed in
  approves as themselves and has to be a Project Admin, a browser with nobody signed in needs an
  owner key, and a personal key cannot approve.
- A target is a proposal until it is approved, and a proposal is not missed. Hadron asks the owner about each with a decision.
- A run is sent once: its key makes a retry harmless. It is never changed, only voided with a reason.
- The list shows one environment, and names every other where the benchmark is worse or over target, also for one that is switched off.
- Results are due when the newest run is more than 7 days old or older than the last deployment on record. The project's
  dashboard says so, and the briefing tells an agent to mention it once and to collect nothing until asked.
- The project's **Benchmarks** page shows what waits for the owner first, then every benchmark by area with its trend, and a chart for each.
- When one becomes worse or misses its target, Hadron asks the owner with a decision, one for each
  benchmark and environment, and carries out the answer: file a ticket, accept the result (as the
  question shows it, for 90 days unless it says otherwise, and no longer once the result gets worse by more than the limit or wrong in another way than the accepted one, its run is voided, or the benchmark is held to another baseline or method or to something stricter), or
  change the baseline or the target. No ticket is filed without that answer. The flag closes by itself when
  the benchmark recovers. Accepting and changing take the approval above.
- A number can be proposed to the owner the same way; approving it puts it in force.
- Accepting and approving name the number that was read. When a newer run or proposal has changed it, the answer is refused.
- In a project with active benchmarks, a lane's gate is approved only when each has a measured result for the
  gate's version, or the owner says why not, and none is worse or over target without being
  accepted. Only the environment in the setting `benchmark_environment` counts. A benchmark that is measured
  only elsewhere, such as in CI, needs no result for the version, and must not be worse there without being accepted.

```bash
hadron bench define ticket-read --name="Read one ticket" --area=API --unit=ms --better=lower --kind=timed --how="bench/run.sh ticket-read"
hadron bench send run.json         # the body of POST /benchmark-runs, for a scheduled job
hadron decision answer HDN-B1-F1 "Accept 31 ms for 30 days" --by=owner   # or "File a ticket", "Change the baseline to 31"
hadron decision ask T-1 "People notice more" --benchmark=HDN-B1 --target=40    # the owner answers "Approve 40 ms" or Reject
hadron bench list                  # HDN-B1 [worse] API: Read one ticket (ticket-read) 31 ms in production, +24.0 % from 25
```

A project can be shown to everyone who signs in, so keep hostnames, addresses and secrets out of
names, notes and errors. The agent API reference has the format of a run.

### CLI

```bash
export HADRON_API_URL=http://localhost:18881
export HADRON_API_KEY=hdn_proj_...
export HADRON_PROJECT=myproject

hadron ignite                  # Session briefing: active lanes, your work, ready queue, recent activity
hadron next                    # Get next ready ticket
hadron search "add pagination" # Duplicate check before creating a ticket
hadron claim HDN-1             # Claim a ticket
hadron ticket HDN-1            # View ticket details
hadron note HDN-1 "Started work on auth module"
hadron criterion HDN-1 ac-1 pass "All tests passing"
hadron cost HDN-1 --tokens-in=1000 --tokens-out=500 --dollars=0.05 --model=claude-sonnet-4
hadron done HDN-1 --summary="Added login endpoint with tests" \
  --commit=abc1234 --verified="go test ./... — 42/42 passed"
hadron close HDN-1 --pr 12     # Merged pull request -> evidence, done, logged (reads it with gh)
hadron close HDN-1 HDN-2 --pr 12   # One pull request that closes several tickets; it must name each
hadron link HDN-2 duplicates HDN-1   # Mark HDN-2 as a duplicate of HDN-1
hadron block HDN-1 HDN-2       # HDN-2 cannot start until HDN-1 is finished
hadron unblock HDN-1 HDN-2     # Remove that dependency
hadron remember "Deploys go through Helm; no Go on the host"
hadron log HDN-1 "Implemented login endpoint"
hadron reopen HDN-1 --reason="Regressed on staging"   # done or cancelled -> ready; needs an owner key
hadron settings set merged-means-done on   # Also lane-stale-minutes N, run-overdue-minutes <role> N
```

`hadron` with no arguments prints every command with its flags. `hadron keys create`,
`hadron project export|import` and `hadron migrate` run on the server, against the database.

A coordinator records a lane with the commands below. Each prints one line; an error prints
the API's message and exits non-zero. A lane is named `HDN-L3`, a wave `HDN-L3-W2`, and a run
by the UUID that `run start` prints.

```bash
hadron lane new "Phase 2 API" --goal="Lanes recorded"   # lane HDN-L3 created (planned, cap 3): Phase 2 API. The cap is the project's default
hadron lane ls --status=active
hadron lane show HDN-L3                  # The lane, its waves and their tickets in rank order
hadron lane telemetry HDN-L3             # lane HDN-L3 active: 2/4 done (50%), lead time p50 3h50m (n=3), cost $10.50 over 5 runs, running 1/2, 1 overdue, not stale
hadron lane edit HDN-L3 --name="Phase 2" # Also --goal, --spec, --coordinator, --requires
hadron lane edit HDN-L3 --cap=4          # Needs an owner key, as --cap on lane new does; the change is written to the lane log
hadron settings set default-agent-cap 4  # Needs an owner key: the cap of lanes created from now on
hadron lane start HDN-L3                 # planned -> active
hadron lane next HDN-L3 "Merge wave 1, then plan wave 2"
hadron lane log HDN-L3 "CI is slow today"          # A note; --kind=plan_change --reason="..." or --kind=decision --decision=CR-4
hadron lane log HDN-L3                   # No message: read the log, newest first (--kind=K to filter)
hadron lane close HDN-L3                 # -> closed: every wave closed or cancelled, no run or deploy running, no open
                                         # decision. A lane with a gate closes by its approval instead
hadron lane close HDN-L3 --abandon --reason="Scope moved"   # -> abandoned; the reason is required
hadron hb HDN-L3                         # Heartbeat while waiting; every other write on the lane is one too

hadron wave plan HDN-L3 "schema"         # Adds wave HDN-L3-W1, planned and empty; --tickets=HDN-11,HDN-12 fills it
hadron wave set HDN-L3-W1 HDN-11 HDN-12 --reason="first plan"   # The whole wave, in rank order; --empty for none
hadron wave start HDN-L3-W1              # planned -> active
hadron wave merged HDN-L3-W1             # active -> merged
hadron wave close HDN-L3-W1              # merged or deployed -> closed, once every ticket is done or cancelled
hadron wave cancel HDN-L3-W2 --reason="Moved to the next lane"   # From planned or active; the reason is required
hadron wave rename HDN-L3-W1 "schema and REST"
hadron deploy start HDN-L3-W1 --env=production --version=v0.2.0 --commit=abc1234
                                         # deploy 5c0f... running: HDN-L3-W1 to production (v0.2.0, abc1234)
hadron deploy finish HDN-L3-W1 succeeded --browser-passed=12   # By the wave, or by the deploy's id: a merged wave
                                         # becomes deployed and its merged tickets get a deployed event; failed leaves it merged
hadron deploy ls HDN-L3                  # The lane's deploys, newest first (or a wave's)
hadron deploy show 5c0f...               # One deploy record

hadron gate new HDN-L3 "Phase 2 is ready to ship"       # Opens gate HDN-L3-G1; one gate per lane
hadron gate item add HDN-L3-G1 --ticket=HDN-12 "Load test at 200 requests a second"   # --kind=check|decision|deploy_step
hadron gate item done HDN-L3-G1 1        # An item is its number in `gate show`, or its UUID; also `reopen`
hadron gate item waive HDN-L3-G1 2 --note="Staging has no mail server"
hadron gate accept add HDN-L3-G1 --expect="The new page lists it" --url=https://app.example.com "Create a report"
                                         # What a person tries before approving; `accept remove` takes one off. Only a
                                         # person marks them, in the web UI
hadron gate submit HDN-L3-G1 --evidence-file=evidence.md   # Or --evidence="..."; the lane moves to at_gate
hadron gate show HDN-L3-G1               # The checklist, the round, the evidence and the owner's decision
hadron gate withdraw HDN-L3-G1           # Take a submission back before the owner decides
                                         # There is no command that decides a gate: the owner does, in the web UI

hadron run start HDN-12 --wave=HDN-L3-W1 --role=implementer --model=fable
                                         # run 7f3a... started (HDN-12, implementer, fable): lane HDN-L3 3/3 agents
hadron run update 7f3a... --tokens-in=1200 --tokens-out=300 --dollars=0.42   # Totals so far; they replace the run's
hadron run end 7f3a... succeeded --tokens-in=5000 --tokens-out=900 --dollars=1.5 --measured
hadron run ls --status=running --lane=HDN-L3

hadron event HDN-12 pr_opened pr_number=41 pr_url=https://example.com/pulls/41 branch=hdn-12-rest
hadron event HDN-12 ci result=pass minutes=4.5 attempt=1
hadron event HDN-12 merged pr_number=41 commit_sha=1234567
hadron event HDN-12                      # No type: list the ticket's events, oldest first

hadron decision ask CR-4 "Keep the v1 export format?" --ticket=HDN-12 --option=keep --option=drop
hadron decision answer CR-4 keep --by=owner --note="Two customers still read it"   # --supersede replaces an answer
hadron decision ls --status=open
```

`hadron event` types each value by the event type's own fields, not by how the value looks:
`commit_sha=1234567` is sent as a string and `pr_number=41` as a number, and only the first `=`
splits a pair, so a URL with a query string is taken whole. `hadron event` with no arguments
lists the types and their fields. Starting a run in a lane that is at its agent cap still
starts it, and prints the server's warning at the end of the line
(`; warning: over agent cap 3/2 in lane HDN-L3`).

### MCP Server

`hadron serve` answers MCP clients at `/mcp`, on the same address as the REST API and the web
UI: no second process, and nothing to install where the agent runs. It speaks MCP revision
2026-07-28 over Streamable HTTP and also serves clients of older revisions that open with a
handshake. What it is for and why it is built this way is in
[Specs/Hadron-MCP-server.md](Specs/Hadron-MCP-server.md).

```bash
claude mcp add --transport http hadron https://hadron.example.com/mcp \
  --header "Authorization: Bearer $HADRON_API_KEY"
```

Other clients need the same address and header; the onboarding guide
(`GET /api/v1/onboarding`) shows them.

- **Every request needs a project API key**, reads included, as `Authorization: Bearer <key>`
  or `X-API-Key`. The key fixes the project. An unknown, wrong or expired key gets 401; 503 says that the key could not be checked.
- **POST only.** The server keeps no session, so GET and DELETE answer 405.
- **A request with an `Origin`**, which a browser sends, passes only from one of `CORS_ORIGINS`;
  any other gets 403.
- **Who did the work** is recorded as the key's agent label (`agent_id`), or the client's name
  when the key has none, or the key's name when the client sends none. With a personal key the
  person follows: `claude-code for Ada`.

- **The tools an agent sees follow its key**, never the connection. A key has one of four sets:
  `reader` to look and change nothing, `core` to work a task as well, `planner` to file and shape
  work as well, and `coordinator` to run a lane of agents as well. It is chosen when the key is
  created and changed where the web UI lists the key, with `hadron keys set <name> --tools=<set>` or
  with `PATCH /projects/{slug}/keys/{id}`. A tool outside the set is refused with the name of the set
  that has it.
- **A read-only key has the `reader` set** and takes no other. So has a personal key while its owner is a
  Viewer. The set is only what an agent is shown: each call is checked against what the key may do, as
  over REST.

The `reader` set:

| Tool | What it does |
|---|---|
| `hadron_brief` | Where the project stands, for the start of a session: notes, lanes, gates waiting for the owner, open decisions, work in progress, ready and blocked tasks. With `lane`, what it takes to resume that lane |
| `hadron_read` | Reads a task, spec, lane, wave, gate, run, decision or coordinator's note by its reference, or one `part` of it. A long spec answers with its outline |
| `hadron_find` | Searches or lists tasks, or decisions, lanes, specs and notes. Text and filters combine; 20 rows a page, one line each. [Coordinator's notes](#coordinators-notes) come with their reference and status |

What the `core` set adds:

| Tool | What it does |
|---|---|
| `hadron_take` | Claims the next ready task, or the one named, and returns all that is needed to start on it. Agents that call at the same time never get the same task |
| `hadron_report` | Records a message, results of acceptance criteria, cost, one milestone event, and that a task is blocked or no longer is: any of them in one call, stored together or not at all |
| `hadron_complete` | Finishes a task with a summary and evidence, and moves it to review |
| `hadron_decision` | Asks a question about a task, spec or lane, records the answer with who decided, or replaces an answer |
| `hadron_remember` | Stores a project note |

What the `planner` set adds:

| Tool | What it does |
|---|---|
| `hadron_file` | Files a task, with its criteria, spec, wave, blockers and related tasks. When tasks with nearly its title exist, finished ones included, it returns them and creates nothing; `anyway` creates it all the same. The same call sent again returns the first task |
| `hadron_update` | Changes one task or several: status with a reason, fields, added criteria, labels, blockers, links. With status `done` and a commit and pull request it closes merged tasks. Each task is changed whole or not at all, and one that is refused does not stop the others |
| `hadron_spec` | Creates a spec, revises its title, its text or one `section`, and moves it between statuses: any of them in one call, stored together or not at all. A section is named by its number or heading, as `hadron_read` shows them, and is replaced with the sections inside it; `end` adds one. Revisions of different sections that arrive together are both kept. Approval needs `approved_by` |

What the `coordinator` set adds, beside those:

| Tool | What it does |
|---|---|
| `hadron_lane` | Creates a lane from a plan, or changes one: goal, waves in order with their tasks and the reason, status, what is next, a log note. One call, stored whole or not at all |
| `hadron_wave` | Moves a wave to active, merged, deployed, closed or cancelled, and records the start and the result of its deploys. A refusal says what the wave waits for |
| `hadron_run` | Records a sub-agent: its launch, its usage so far, its end with an outcome. Warns when the lane is over its agent cap |
| `hadron_gate` | Opens the lane's gate, adds items, marks them done or waived by their number, submits it with evidence, withdraws it. No tool decides a gate: that is the owner's, in the web UI |

## API Overview

All endpoints are under `/api/v1`. Writes need an `X-API-Key` header, or come from the web
UI; reads need neither unless `REQUIRE_API_KEY=true` (see [Access Control](#access-control)).

The server describes its own API in two documents, both served without a key:

- `GET /api/v1/openapi.json` is the OpenAPI 3.0 document: every endpoint with its request and
  response schemas, enum values, status codes, error codes and who may call it. It is
  generated from the router and the Go structs of the running build, not written by hand.
- `GET /api/v1/agent-api` is a short Markdown reference with curl examples, for agents. CI
  checks it against the OpenAPI document.

**Compression.** The server sends large JSON and Markdown answers, and the web UI's scripts,
stylesheets, SVG images and page, gzip-encoded to a client that sends `Accept-Encoding: gzip`.
Browsers, Go's HTTP client and the CLI do; with curl, add `--compressed`. Of the API only `GET`
answers with status 200 and at least 1 KB are compressed, and only on the routes listed in
`internal/api/compressed.go`. Answers that list keys, say who people are or repeat what the
request said (`/keys`, `/members`, `/audit`, `/tickets/search`, `/ignite` and others), sign-in,
the metrics, the CSV exports and `/mcp` never are: the size of a compressed answer can give away
what is in it. For the same reason do not put a proxy or an ingress middleware that compresses
in front of Hadron; the chart sets up none. The `size` in the request log is the bytes sent.

| Resource | Endpoints |
|----------|-----------|
| Projects | CRUD, settings |
| API keys | List, create (agent or owner role, agent label, expiry), rotate, revoke |
| Sub-Projects | CRUD under project |
| Specs | CRUD, status transitions, list tickets |
| Tickets | CRUD, transitions, next, search, count, summary, claim, complete, cost, notes, criteria, log, links, dependencies, reopen, bulk transition/label/link/close |
| Milestone events | Record and list a ticket's pipeline events; every ticket read carries the derived `stage` |
| Lanes | Create, list, read with waves, tickets, gates and deploys, update, transitions, `next`, heartbeat, lane log |
| Waves | Add to a lane, rename, transitions, set tickets in rank order |
| Deploys | Start on a merged wave, finish with a result, read, list by wave or lane |
| Gates | Open on a lane, add and resolve checklist items, submit, withdraw, decide (owner key) |
| Telemetry | A lane over its life, the project over a window |
| Agent runs | Start, update usage, end, list by status, lane, wave or ticket |
| Decisions | Ask, answer, supersede, list and search, read with history |
| Ignite | Agent session briefing |
| Memories | Store, list, delete, restore, erase durable project notes; review, edit, pin and read their history with [coordinator's notes](#coordinators-notes) |
| Benchmarks | Define, change, set the baseline, read with the state and history; send, list and void runs (see [Benchmarks](#benchmarks)) |
| Analytics | Overview, velocity, costs, agents, CSV export |
| Suggestions | Cross-project feedback inbox |
| Activity | Recent activity across projects: a timeline, stale lanes and overdue runs |
| Metrics, version | Prometheus metrics for every project; the running build |
| Onboarding | Getting-started guide |

### Ticket Statuses

```
backlog → ready → assigned → in_progress → in_review → done
                                    ↓              ↓
                                 blocked    changes_requested
```

Any open ticket can also be cancelled, with a reason. `done` and `cancelled` are closed and
final; both record `closed_at` and `closed_by`.

## Web UI

The React app (embedded in the binary, served on :18881) is the human
oversight surface:

- **Dashboard** — metric tiles that switch the list panel between tickets and specs, full ticket table with similarity-backed search, filters and a hide-done toggle, all kept in the page's address, and in-page ticket creation
- **Specs** — list, detail, and editor for planning documents; each spec card shows a color-coded strip of its tickets (one square per ticket, hover for details, click to jump to the ticket; the spec's page lists the same tickets as links)
- **Board** — drag-and-drop kanban by status
- **Lanes** — every lane with its status, coordinator, running agents against the cap, gate and waves, the gates awaiting the owner first, and the project's telemetry; a lane's own page has tabs for its plan, runs, log, gate, decisions and telemetry
- **Decisions** — the open questions for the owner, answered in the page, and the decisions already made
- **Notes** — in a project with [coordinator's notes](#coordinators-notes) only: filter them by status and by what may be out of date, accept, edit, pin, remove with a reason, restore, read the history, and erase one for good (a Project Admin, or with an owner key)
- **Activity** — a project's most recently changed tickets; **Live**, in the header, is the feed across projects: log entries, milestones, runs and lane events on one timeline, with stale lanes and overdue runs called out
- **Analytics** — velocity, cost breakdowns, per-agent success rates, spec progress, CSV export
- **Ticket detail** — markdown rendering with syntax highlighting, acceptance criteria indicators, completion evidence, dependencies, decisions, linked tickets, execution log
- **Docs** — the user documentation, rendered in-app: getting started, specs and tickets, lanes, analytics
- **Suggestions** — lightweight feedback inbox across projects
- **Project settings** (gear icon) — edit project fields and the workflow settings, and, where nobody signs in, create, rotate and revoke agent keys and copy a ready-made agent onboarding snippet (a key just created or rotated is embedded in the snippet)
- **API keys** (key icon, for people signed in) — create, rotate and revoke your own keys and copy the agent onboarding snippet; a Project Admin also manages the project's keys, and sees and revokes everybody's
- **Owner actions** — approving or rejecting a gate, reopening a closed ticket, erasing a note and changing an agent cap ask for an owner key, which the page holds in memory only (see [Owner keys](#owner-keys))
- A notice when a new version has been deployed, and a **What's new** dialog after the reload
- Three themes (Light, Dark, Tokyo Night) on a toggle; the choice is remembered, and the first visit follows the system preference

The look comes from theme tokens in `web/src/index.css`: components are styled through the token names (`--background`, `--primary`, `--status-*`, ...) and never with fixed colours, and status, type and priority colours are defined once in `web/src/lib/tones.ts`. Fonts are bundled into the build; nothing is fetched from a third party at run time.

## Configuration

Environment variables for the API server:

| Variable | Default | Description |
|----------|---------|-------------|
| `DATABASE_URL` | — | PostgreSQL connection string (required) |
| `DB_CONNECT_TIMEOUT` | `30s` | How long `serve` and `migrate` wait at start-up for a database that does not answer yet, as a duration (`90s`, `10m`). `0` means one attempt. The chart sets it from `config.databaseWaitSeconds` (default 600) |
| `PORT` | 18881 | API server port |
| `CORS_ORIGINS` | `http://localhost:18882` | Comma-separated origins allowed to call the API from a browser. A keyless write is accepted from these and from the server's own host (see [Access Control](#access-control)). The [MCP endpoint](#mcp-server) accepts a browser's request from these only |
| `AUTO_MIGRATE` | true | Apply pending migrations when `serve` starts |
| `MIGRATE_LOCK_TIMEOUT` | `5m` | How long `migrate up`, `migrate down` and a migrating `serve` wait for another migration that is running, as a duration. `0` means do not wait |
| `REQUIRE_API_KEY` | false | Require an API key for reads too. Writes always need a key or the web UI |
| `LOG_LEVEL` | info | `debug` logs at debug level; any other value logs at info |
| `HADRON_METRICS_TOKEN` | — | Bearer token that `GET /api/v1/metrics` requires. Unset or empty: the endpoint is open. The chart sets it from the Secret named in `metrics.token.existingSecret` |
| `HADRON_MEMORY_LIMIT` | — | The memory the process may use, in bytes. `serve` collects garbage more often when it nears three quarters of it. The chart sets it to the container's memory limit (`resources.limits.memory`). `GOMEMLIMIT`, when set, is used instead |
| `SHUTDOWN_DRAIN` | `0` | How long `serve` keeps serving after SIGTERM or an interrupt before it shuts down, as a duration (`5s`). During it `/ready` answers 503 and responses ask clients to close their connections. The chart sets it from `config.shutdownDrainSeconds` (default 5) |
| `SHUTDOWN_TIMEOUT` | `10s` | How long requests in flight get to finish once the server has stopped listening; after that they are cut off. The chart sets `10s` and a termination grace period of drain + 15 seconds |

### Sign-in

People signing in to the web UI with a Catalyst account
([requirement](Specs/Hadron-sign-in.md)): people sign in and are held to their role, given in
Project Settings, under Members, or over REST. With `optional` the header offers to sign in, and
whoever does not keeps the access they have with `off`. With `required` nobody gets in without
[signing in or a key](#requiring-sign-in). The server does not start when a setting is
missing or malformed.

With sign-in on, `/auth/sign-in`, `/auth/callback` and `/auth/sign-out` must reach Hadron through
any proxy, and Hadron must reach Catalyst's API. `GET /api/v1/me` says who is signed in. Hadron
asks Catalyst about a person again at least every 60 seconds while they work, so somebody
deactivated there is out within that time. While sign-in is `optional`, an API key works as it does without it.

A member of the group in `HADRON_ADMIN_GROUP_ID` is a Hadron Admin, one of the group in
`HADRON_USER_GROUP_ID` a Hadron User, and one of both an Admin. Anyone else is refused. The groups
are known by id, so renaming one in Catalyst changes nothing.

Somebody signed in has a role in each project, or none:

| Role | May |
|------|-----|
| Viewer | Read everything in the project |
| Contributor | Also create and edit tickets, specs, decisions, notes and sub-projects, and run lanes |
| Project Admin | Also delete tickets, specs and sub-projects, approve a spec, decide a gate, reopen a ticket, set an agent cap, and change the project's settings and keys |
| Hadron Admin | Is a Project Admin of every project, creates and deletes projects, and makes provisioning keys |

A role is given to a person or to a Catalyst group in Project Settings, under **Members**, or under
`/api/v1/projects/{slug}/members`, and somebody has the highest of theirs. The web UI offers people
what their role allows. Only a signed-in Project Admin can give one: no API key can, and
nor can the web UI with nobody signed in. The first is given by a Hadron Admin, whose visits to
projects they are not a member of are in the [audit log](#the-audit-log), once a session. Members do not move with
`hadron project export`, because their ids belong to one Catalyst.

A project somebody has no role in answers 404, as one that does not exist, and is left out of the
project list, the activity feed and the suggestions, their counts included. Anything beyond their
role is 403 `ROLE_REQUIRED`, and the message names the role it takes.

A signed-in Project Admin decides gates, reopens tickets and sets agent caps without an owner key, and
is named in the record and the audit log. They can revoke an owner key and cannot get one. Owner keys
keep working beside this while sign-in is optional.

**Personal API keys.** Everyone with a role in a project can make keys of their own for it, for their
agents: under the key button in the project's header, or `POST /api/v1/projects/{slug}/keys` with
`"personal": true` from a signed-in browser. A key's rights are its access
or its person's role now, whichever is less, and never a Project Admin's. A role changed in Hadron
counts at the key's next request, and a change in Catalyst within 60 seconds. While its person has no
access the key is suspended (403 `KEY_SUSPENDED`), and it works again when they do. It expires after
90 days unless `expires_at` says otherwise, 365 at most. People see and revoke their own keys; a
Project Admin sees and revokes every key of the project, and makes the ones that belong to the project
and not to a person. Personal keys need `HADRON_CATALYST_DIRECTORY_KEY`, stop working while sign-in is
`off`, and do not move with `hadron project export`.

**Provisioning keys** are for a script that sets up projects. A Hadron Admin makes one on the home page, under
**Provisioning Keys**, with the day it expires, a year away at most: make the script a new one before then.
The key belongs to no project and does two
things: it creates a project, which returns the project's first API key once, and it revokes the keys it
made. Any other request with it is 403 `PROVISIONING_KEY_REFUSED`, over REST and MCP, reads and the
projects it created included. Each use is in the audit log under the key's name. Revoking it leaves its
projects and their keys as they are. It stops working while sign-in is `off`, and does not move with
`hadron project export`.

This creates a project and leaves its key in a file for the agent that will work there. It needs `curl`
and `jq`, and `HADRON_PROVISIONING_KEY` from wherever the script keeps its secrets:

```bash
set -eu
umask 077   # the file holds a key
HADRON_API_URL=https://hadron.example.com

project=$(curl -sS --fail-with-body -X POST "$HADRON_API_URL/api/v1/projects" \
  -H "X-API-Key: $HADRON_PROVISIONING_KEY" -H "Content-Type: application/json" \
  -d '{"name": "Team Blue", "slug": "team-blue", "code": "BLUE"}')

# The key is in this answer and in no later one. Its id is what revokes it.
printf '%s' "$project" | jq -r --arg url "$HADRON_API_URL" '.data |
  "HADRON_API_URL=\($url)", "HADRON_PROJECT=\(.slug)", "HADRON_API_KEY=\(.api_key)", "HADRON_KEY_ID=\(.key_id)"' > team-blue.env
```

A slug or code that is taken is 409, and nothing is created. The key may read and write in its project
and does not expire, even when the provisioning key does. When the project's work is over, or the key has leaked, the script revokes it:

```bash
. ./team-blue.env
curl -sS --fail-with-body -X DELETE "$HADRON_API_URL/api/v1/provisioned-keys/$HADRON_KEY_ID" \
  -H "X-API-Key: $HADRON_PROVISIONING_KEY"
```

The project stays, and a Project Admin can make it another key. A new project has no members, so a Hadron
Admin gives the first people their role.

**Records name the person.** What somebody signed in does is recorded under their name, whatever name the
request sends. Work done with a personal key is recorded as the agent's for them, `claude-code for Ada`,
and with a key of the project as the agent's or the key's name, as before. Beside each name the database
keeps the person's user id. Records from before that keep their names and have no id. Both move with
`hadron project export`, and the names read the same on an instance that does not know the people.

**Archiving and deleting a project** is for Hadron Admins. An archived project is read-only over REST
and MCP, for its own keys too (409 `PROJECT_ARCHIVED`), and is left out of the project list, the
activity feed, the suggestions, the GitHub sync and the metrics; `GET /projects?archived=true` lists
them. Restoring brings everything back as it was. A signed-in person deletes only an archived project
and types its name. With sign-in off, whoever may delete a project may do all three, and deleting
works as it always has.

#### Requiring sign-in

With `HADRON_AUTH_MODE=required` (`signIn.mode` in the chart) every request needs a session or a valid API
key. Anything else is 401, reads included, and an `Origin` header no longer makes up for a missing key.
Public are only `/health`, `/ready`, the sign-in addresses, the web UI's own files and, under `/api/v1`,
`/version`, `/me`, `/onboarding`, `/agent-api` and `/openapi.json`. A route that is added and not declared
public is refused.

Look first at who would be refused. While the mode is `optional`, Hadron counts the requests it serves that
came with neither, by route and client, and a Hadron Admin finds them on the home page under **Unsigned
Callers**, or at `GET /api/v1/unsigned-callers`. It also counts a key that no longer works on a read outside a
project, where keys are not checked until sign-in is required, and scrapes of the metrics while they have no
token. A client is the name of the program from its `User-Agent`, such as `curl`; the report has no address,
person, project or key. Clients choose that name themselves, so take it as a hint. About 50 are told apart and the rest
are `other`; a row goes 30 days after its last request. `browser` is any web browser, the web UI before somebody signs in included.

What changes with `required`:

| Who | What to do before |
|-----|-------------------|
| Scripts and dashboards that read without a key, or write with an `Origin` header | Give each an API key, in `X-API-Key`; a read-only one if it only reads |
| People who do not sign in | They need a Catalyst account in one of the two groups, and a role in their projects |
| A Prometheus scrape without a token | Set `HADRON_METRICS_TOKEN`: the metrics are refused until there is one. The chart does not render a `ServiceMonitor` without it |
| Automation that changes settings or keys, deletes, or creates projects with a project's key | No project key does these any more (403 `SIGN_IN_REQUIRED`). A person does, and a [provisioning key](#sign-in) creates projects |
| Owner keys | They work as ordinary keys. Signed-in Project Admins decide gates, reopen tickets and set agent caps |

The CLI and `/mcp` always send a key and go on working, and the GitHub sync works on the database. With a key,
`GET /projects`, `/activity` and `/suggestions` answer for the key's project only.

Only the setting changes, so set it back to `optional` and restart to undo it: nothing is migrated, and
sessions, keys and roles stay as they are.

#### The audit log

Where people sign in, Hadron records what they do beyond the work itself: signing in and out and being
refused; members, API keys and settings changed; gates decided, tickets reopened and notes erased; projects created,
archived, restored and deleted; and a Hadron Admin opening a project they are not a member of. What a
provisioning key does is there under the key's name. An entry says who, what and when, and holds no key or
token. The application never changes one.

| Who | Reads | Where |
|-----|-------|-------|
| Project Admin | The entries of their project | Project Settings, or `GET /api/v1/projects/{slug}/audit` |
| Hadron Admin | Every entry, those of no project and of deleted projects included | **Audit Log** on the home page, or `GET /api/v1/audit` |

It takes somebody signed in: no API key of any kind reads the log. Entries go by the project itself and not by
its slug, so a new project with the slug of a deleted one does not show the old one's. Filter with `person`
(a user id, or a part of a name), `action`, `after` and `before`, and for the whole log `project` (an id or a slug).
Both addresses have an `/export` with the same filters, as CSV. A text in it that a spreadsheet would run as a
formula has an apostrophe before it. If an export breaks off half way the download fails, so one that finished is whole.

The chart's CronJob `hadron-audit-prune` runs `hadron admin prune-audit` once a day, which removes the
entries that are older than `auditLog.retentionDays`. **What it removes is gone**: export it first if you have
to keep it. The setting is a whole number of days, 30 at least. Anything else is refused by the chart and
by the command, which then removes nothing. To see what a run would remove:

```bash
kubectl -n hadron exec deploy/hadron -- hadron admin prune-audit --dry-run
```

Without the chart, run the command on a schedule of your own.

| Value | Default | |
|---|---|---|
| `auditLog.retentionDays` | `365` | How many days entries are kept: 30 to 36500. `HADRON_AUDIT_RETENTION_DAYS` for the command |
| `auditLog.prune` | `true` | Create the CronJob. Without it entries are kept for ever |
| `auditLog.schedule` | `17 3 * * *` | When it runs, in five-field cron |
| `auditLog.startingDeadlineSeconds`, `activeDeadlineSeconds` | `3600`, `1800` | How late a run may start, and how long it may take. The next goes on where a stopped one was |
| `auditLog.successfulJobsHistoryLimit`, `failedJobsHistoryLimit` | `3`, `5` | Finished Jobs kept, for their logs |
| `auditLog.resources` | 20m CPU, 32Mi; limits 200m, 128Mi | The pod's resources |

#### When nobody is an Admin

If nobody who can sign in is an Admin, run this on the server:

```bash
kubectl -n hadron exec deploy/hadron -- hadron admin recover ada@example.com
```

It makes the person with that Catalyst account a Hadron Admin for one hour and is recorded in the
audit log. They sign in as always, so it does not help while Catalyst is down.

| Variable | Default | Description |
|----------|---------|-------------|
| `HADRON_AUTH_MODE` | `off` | `off`, `optional` or [`required`](#requiring-sign-in). With `off` none of the settings below is read |
| `HADRON_PUBLIC_URL` | — | Hadron's address in a browser, with no path: `https://hadron.example.com`. Required. The return address to register in Catalyst is this plus `/auth/callback` |
| `HADRON_CATALYST_URL` | — | The address of Catalyst's API. Required; `https`, or `http` for localhost |
| `HADRON_CATALYST_CLIENT_ID` | — | The client Hadron is registered as in Catalyst. Required |
| `HADRON_ADMIN_GROUP_ID`, `HADRON_USER_GROUP_ID` | — | The ids of the Catalyst groups whose members are Hadron Admins and Hadron Users. Required, and different |
| `HADRON_SESSION_KEY` | — | Encrypts Catalyst's tokens in the database: the output of `openssl rand -base64 32`. Required. The chart reads it from the Secret in `signIn.sessionKey.existingSecret` |
| `HADRON_CATALYST_DIRECTORY_KEY` | — | The key of a Catalyst service account that may read Catalyst's directory and nothing else. Without it nobody can be looked up, and so nobody given a role. The chart reads it from the Secret in `signIn.directoryKey.existingSecret` |
| `HADRON_SESSION_IDLE` | `8h` | A session ends after this long without use |
| `HADRON_SESSION_MAX` | `12h` | A session ends after this long in any case |
| `HADRON_CATALYST_GRACE` | `1h` | How long the last good answer about a person counts while Catalyst cannot be reached, for their session and their personal API keys |
| `HADRON_PERSONAL_KEY_LIMIT` | `10` | How many personal API keys one person may have in a project |
| `HADRON_PROJECT_KEY_LIMIT` | `50` | How many API keys a project may have of its own. Read whatever the mode is |
| `HADRON_AUDIT_RETENTION_DAYS` | `365` | How many days [audit entries](#the-audit-log) are kept, 30 to 36500. Read by `hadron admin prune-audit` and not by the server |

### Health endpoints

| Endpoint | Purpose |
|----------|---------|
| `GET /health` | Liveness. Answers 200 whenever the process is serving; does not touch the database. Reports `version` and `commit`. |
| `GET /ready` | Readiness. 200 when the database answers and no migration is pending; otherwise 503 with a `reason`. Also 503 (`shutting down`) from the moment the server is told to stop. |
| `GET /api/v1/version` | The running build's `version` and `commit`. |
| `GET /api/v1/me` | The sign-in mode, and who is signed in to the web UI. |
| `GET /api/v1/unsigned-callers` | Who still calls without signing in or a key; for a Hadron Admin. See [Requiring sign-in](#requiring-sign-in). |
| `GET /api/v1/audit`, `/api/v1/audit/export` | The audit log; for a Hadron Admin. See [The audit log](#the-audit-log). |
| `GET /api/v1/metrics` | Prometheus metrics; see [Metrics](#metrics). 503 when the database cannot be read in time. |

### Metrics

`GET /api/v1/metrics` answers a Prometheus scrape in the text exposition format, for every
project of the instance at once. It is the one success of the API that is not JSON.

| Metric | Type | Labels | What it is |
|--------|------|--------|------------|
| `hadron_lanes` | gauge | `project`, `status` | Lanes by status; all five statuses, also at 0 |
| `hadron_lane_stale` | gauge | `project`, `lane` | 1 when an active lane's heartbeat is older than the project's `lane_stale_minutes` |
| `hadron_lane_agent_cap` | gauge | `project`, `lane` | The lane's agent cap |
| `hadron_agent_runs_running` | gauge | `project`, `lane`, `role` | Agent runs running now. `lane` is empty for runs outside a lane |
| `hadron_agent_runs_overdue` | gauge | `project`, `lane`, `role` | Runs running for longer than the project's `run_overdue_minutes` for their role |
| `hadron_gates_awaiting_owner` | gauge | `project` | Gates submitted and not decided |
| `hadron_decisions_open` | gauge | `project` | Decisions without an answer |
| `hadron_agent_run_tokens_total` | counter | `project`, `role`, `model` | Tokens of agent runs, in plus out, measured and estimated together |
| `hadron_agent_run_dollars_total` | counter | `project`, `role`, `model` | Dollars of agent runs |
| `hadron_ticket_events_total` | counter | `project`, `type`, `result` | Milestone events. `result` is a `ci` result, a review verdict or a `merge_dropped` reason, and empty for the other types |
| `hadron_stage_seconds` | summary | `project`, `stage`, `quantile` | Stage durations over the last 7 days: quantiles 0.5 and 0.9, and `hadron_stage_seconds_count` |

- **What the endpoint exposes.** Project slugs, the display ids of open lanes (`HDN-L3`),
  counts, and token and dollar totals by role and model. No ticket id, title, description,
  agent name, key or log text is in it. `model` is whatever clients reported as a run's model.
- **Who may read it.** Anyone who can reach the API, as with its other reads, unless
  `HADRON_METRICS_TOKEN` is set, or sign-in is required. Then a request must send `Authorization: Bearer <token>`;
  anything else gets 401, a project API key included.
- **Series are bounded by what is open.** A lane has its own series while it is planned,
  active or at its gate; once closed or abandoned it is only counted in `hadron_lanes`.
- **The two cost counters are sums over the runs on record**, running runs included. A
  correction to a run's figures or model can lower one, which `rate()` and `increase()` read
  as a counter reset. `hadron_stage_seconds_count` is the number of tickets in the 7-day
  window, so it falls as well as rises, and there is no `_sum`.
- **Cost.** One read of the database answers every scrape for 10 seconds, and nothing runs
  between scrapes. Scrape every 15 seconds or slower. A read that takes more than 5 seconds
  is given up and the scrape gets 503.
- **Replicas.** Every pod answers for the whole instance. When each pod is scraped, as a
  `ServiceMonitor` does, every series arrives once per pod: aggregate with
  `max by (project, ...)`, not `sum`.

The chart's values for it:

| Value | Default | What it does |
|-------|---------|--------------|
| `metrics.token.existingSecret` | `""` | A Secret in the release namespace holding the bearer token. Empty: the endpoint is open, or refused where sign-in is required. The pods read it at start, so restart the Deployment after changing it |
| `metrics.token.key` | `token` | The key of that Secret that holds the token |
| `metrics.serviceMonitor.enabled` | `false` | Create a `ServiceMonitor` for the Prometheus Operator, whose CRDs must be installed. It scrapes the Service's `http` port and sends the token when one is configured |
| `metrics.serviceMonitor.interval` | `30s` | How often to scrape. 15s or more |
| `metrics.serviceMonitor.scrapeTimeout` | `10s` | How long a scrape may take |
| `metrics.serviceMonitor.labels` | `{}` | Extra labels on the `ServiceMonitor`, for a Prometheus that selects monitors by label |
| `metrics.dashboard.enabled` | `false` | Create a ConfigMap holding the Grafana dashboard "Hadron lanes", for a Grafana whose sidecar loads dashboards from ConfigMaps |
| `metrics.dashboard.labels` | `grafana_dashboard: "1"` | Labels on that ConfigMap: what the sidecar selects by. Add to them, or set a key to `null` to drop it |
| `metrics.dashboard.annotations` | `{}` | Annotations on that ConfigMap, for a sidecar that reads the folder from one (`grafana_folder: Hadron`) |
| `metrics.prometheusRule.enabled` | `false` | Create a `PrometheusRule` with the alert rules, for the Prometheus Operator, whose CRDs must be installed |
| `metrics.prometheusRule.labels` | `{}` | Extra labels on the `PrometheusRule`, for a Prometheus that selects rules by label |
| `networkPolicy.monitoring.namespace` | `monitoring` | The namespace the Prometheus runs in, which the NetworkPolicy admits to the API |

```bash
kubectl -n hadron create secret generic hadron-metrics --from-literal=token="$(openssl rand -hex 32)"
helm upgrade hadron charts/hadron --namespace hadron --reuse-values \
  --set metrics.token.existingSecret=hadron-metrics \
  --set metrics.serviceMonitor.enabled=true
```

### Dashboard and alerts

The chart carries a Grafana dashboard and Prometheus alert rules over those metrics. Each is a
value of its own and all are off by default, so the chart installs on a cluster that has
neither Grafana nor the Prometheus Operator. In a values file, with the scrape:

```yaml
metrics:
  serviceMonitor:
    enabled: true
    labels:
      release: prometheus        # what your Prometheus selects ServiceMonitors by, if anything
  dashboard:
    enabled: true
    annotations:
      grafana_folder: Hadron     # optional, for a sidecar set up with a folder annotation
  prometheusRule:
    enabled: true
    labels:
      release: prometheus        # what your Prometheus selects PrometheusRules by, if anything
networkPolicy:
  monitoring:
    namespace: monitoring        # the namespace your Prometheus runs in
```

What the cluster's monitoring has to be set up to do:

- **Prometheus reaches the pods.** The chart's NetworkPolicy admits one namespace to the API
  for scraping: `networkPolicy.monitoring.namespace`. Set it to the namespace the Prometheus
  pods run in, or every scrape times out.
- **Prometheus selects the `ServiceMonitor` and the `PrometheusRule`.** A Prometheus Operator's
  `Prometheus` resource picks both by label and by namespace (`serviceMonitorSelector`,
  `serviceMonitorNamespaceSelector`, `ruleSelector`, `ruleNamespaceSelector`). Give the two
  resources the labels yours asks for with `metrics.serviceMonitor.labels` and
  `metrics.prometheusRule.labels`, and make sure its namespace selectors take in the release
  namespace. kube-prometheus-stack by default selects `release: <its Helm release name>` in
  every namespace. Check with `kubectl get prometheus -A -o yaml`.
- **The token.** With `metrics.token.existingSecret` set, the `ServiceMonitor` tells the
  operator to read the token from that Secret in the release namespace, and the scrape sends
  it as `Authorization: Bearer`. A Prometheus configured by hand needs the same token in its
  scrape config (`authorization.credentials_file`), and `metrics_path: /api/v1/metrics`.
- **Grafana loads the dashboard.** The ConfigMap is for Grafana's dashboard sidecar, which
  loads every ConfigMap carrying its label (`grafana_dashboard`, with the value `1`, in
  kube-prometheus-stack; set `metrics.dashboard.labels` to what yours asks for). The sidecar must watch the release namespace:
  all namespaces, or a list with it in it (`sidecar.dashboards.searchNamespace` in the
  Grafana chart). Without a sidecar, import
  [`charts/hadron/dashboards/hadron-lanes.json`](charts/hadron/dashboards/hadron-lanes.json)
  in Grafana by hand. The dashboard has a **Data source** variable and asks for the
  Prometheus to read; it needs no plugin.
- **Alertmanager routes the alerts.** The rules only set a `severity` label (`critical`,
  `warning` or `info`). Where each severity goes is the Alertmanager's configuration.

**The dashboard**, "Hadron lanes" (uid `hadron-lanes`), has a project and a lane variable and
shows: lanes by status; stale lanes; agents running against each lane's cap; overdue runs;
gates awaiting the owner and open decisions, with how long at least one has been waiting;
tokens and dollars by role and model; milestone events per hour by type and result; the CI
fail rate over 24 hours; and the median and 90th percentile of each stage with the number of
tickets behind them. Every query takes the max across pods. The cost panels show the totals
on record, not an increase over the time range, because a correction can lower them. One
Prometheus scraping several Hadron instances shows them together, told apart by project slug.

**The alerts** are in
[`charts/hadron/rules/hadron-alerts.yaml`](charts/hadron/rules/hadron-alerts.yaml), a plain
Prometheus rule file that a Prometheus without the operator can load as it is:

| Alert | Severity | Fires when |
|-------|----------|------------|
| `HadronLaneStale` | warning | A lane has been stale for 15 minutes: with the default `lane_stale_minutes`, 45 minutes after its last heartbeat |
| `HadronAgentRunOverdue` | warning | A lane and role (or the runs outside a lane) has had an overdue run for 15 minutes |
| `HadronAgentsOverCap` | warning | A lane has had more agent runs running than its agent cap for 10 minutes |
| `HadronGateAwaitingOwner` | warning | A project has had a gate awaiting the owner for a day without a break |
| `HadronDecisionsOpen` | info | A project has had an open decision for a day without a break |
| `HadronMetricsDown` | critical | No pod has answered a scrape for 10 minutes, or the scrape has no target |
| `HadronMetricsScrapeFailing` | warning | The scrape of one pod has failed for 15 minutes |

Each names the project and the lane where the metrics have them, and says what to do. The
two day-long alerts start again when Prometheus loses the series for more than five minutes,
and they count gates and decisions, not one in particular: the metrics carry no age. The two
scrape alerts select the scrape by its job, which the chart writes as the release's Service
name and namespace; they need the `ServiceMonitor` (or a scrape job of that name). No alert
reads the token or dollar counters.

`sh charts/hadron/tests/monitoring.sh` checks the dashboard's queries and the rules with
`promtool`, and runs the rules' unit tests (`charts/hadron/tests/alerts_test.yaml`).

Compose-only variables (read from `.env`, see [`.env.example`](.env.example)):

| Variable | Default | Description |
|----------|---------|-------------|
| `POSTGRES_PASSWORD` | hadron_dev | Password for the `hadron` role; only applied when the data volume is first created |

### GitHub sync

An optional CronJob that records what happens to pull requests on GitHub as milestone events,
so that tickets follow their pull requests without an agent reporting anything. It is off by
default, and it is a pod of its own: the API process runs no background work.

Every five minutes it runs `hadron github-sync`, one pass that, for each project whose owner
turned the `github_sync` setting on:

1. reads the open pull requests of the project's repository and the closed ones updated in
   the last 24 hours (`githubSync.lookBack`);
2. finds the tickets each names by key (`HDN-12`, in any case) in its title or branch, or after
   a closing word in its body (`Closes HDN-12`);
3. records `pr_opened`, `ci`, `merge_queued`, `merge_dropped` and `merged` events on them,
   with source `github_sync` and GitHub's times.

With the project's `merged_means_done` setting also on, the `merged` event closes the ticket
with the merge commit and the pull request as evidence, and `closed_by` is `github_sync`.
With it off the events are recorded and nothing moves.

**What it reads and what counts**

| | Rule |
|---|---|
| Ticket key | The project's code, a hyphen and the number, standing alone: `HDN-12`, `hdn-12`, a branch `hdn-12-fix-login`. Other projects' keys are not read. A key that names no ticket is counted in the run's summary and passed over |
| In full | A key in the title or the branch name, or in the body directly after one of GitHub's closing words: `close`, `closes`, `closed`, `fix`, `fixes`, `fixed`, `resolve`, `resolves`, `resolved` (the word covers a list: "Closes HDN-12 and HDN-13"). These tickets get the events |
| Only mentioned | A key anywhere else in the body ("HDN-98 made this possible") is treated as partial: a description that talks about a ticket does not claim to be its work. If the title or branch already names the ticket in full, the mention changes nothing. Code in the body, fenced or in backticks, is not read |
| Partial | A key directly after `part of`, `partial`, `partially`, `partly`, `refs`, `ref`, `references`, `related to`, `relates to`, `see`, `see also`, `towards`, `toward`, `follow-up to`, `prepares`, `prepares for` or `preparation for`, in the title or body (the word covers a list: "Refs HDN-12, HDN-13 and HDN-14"). The ticket gets a line in its log when the pull request is first seen and when it merges; no event is recorded on it and it never moves. Partial in the title or body wins over the branch name |
| Several tickets | Each ticket named in full gets the events, and a merge closes each. More than 10 named in full is taken for a list: all are logged only |
| CI | Read from the GitHub Actions runs on the head commit (each workflow's latest run) and the commit's combined status. Nothing is recorded while any is running, queued or waiting for approval. Then any `failure`, `timed_out` or `startup_failure` run, or a failed or errored status, is `fail`; at least one success and no failure is `pass`. Cancelled, skipped and neutral runs say nothing. `minutes` is from the first start to the last end. Checks that are neither Actions runs nor commit statuses are not seen |
| Merge queue | `merge_queued` each time the pull request is added to the queue, `merge_dropped` each time it is removed without merging, always with reason `failure` (GitHub gives none). Set `githubSync.mergeQueue: false` for repositories without a queue: it saves a request per pull request |
| Closed without merging | No event. A ticket that had the pull request's `pr_opened` gets a line in its log and stays where it is |
| Reported twice | A coordinator may report the same events (`hadron event ...`); each is stored once, whichever comes first. The API reference (`GET /api/v1/agent-api`, "GitHub sync") has the matching rules |

The job keeps no cursor. Each run reads the same window, and the events a ticket already has
say what is done: a pull request whose merge is recorded costs no further request. A run that
was missed or cut short needs no repair. If the job has been off for longer than the
look-back, raise `githubSync.lookBack` for one run to pick up what merged meanwhile.

**The token**

The job reads GitHub with a token it takes from a Secret. It only ever sends `GET`, sends the
token to the API host you name and nowhere else (never over plain http, and it does not
follow redirects), and never prints it.

1. On GitHub, create a **fine-grained personal access token**: Settings, Developer settings,
   Personal access tokens, Fine-grained tokens. Resource owner: the organization or user that
   owns the repositories. Repository access: only the repositories of the projects that sync.
2. Repository permissions, all **Read-only**: **Pull requests** (the pull requests and their
   history), **Actions** (the workflow runs of a commit), **Commit statuses** (the combined
   status of a commit). **Metadata** is added by GitHub. Nothing else: no Contents, and no
   write access to anything. A fine-grained personal access token has no "Checks" permission,
   which is why CI is read from Actions runs and commit statuses and not from check runs.
3. Put it in a Secret in the release namespace, without it passing through your shell's
   history or a values file:

```bash
# Paste the token, press Enter, then Ctrl-D. It is read from standard input.
kubectl -n hadron create secret generic hadron-github-sync --from-file=token=/dev/stdin
```

4. Enable the job and name the Secret:

```bash
helm upgrade hadron charts/hadron --namespace hadron --reuse-values \
  --set githubSync.enabled=true \
  --set githubSync.token.existingSecret=hadron-github-sync
```

5. For each project that should sync: set its repository (`acme/widgets` or the repository's
   URL) and turn the setting on. Only an owner key may, because with `merged_means_done` it
   lets merges on GitHub close the project's tickets.

```bash
hadron settings set github-sync on     # HADRON_API_KEY is an owner key of the project
```

**Checking it**

```bash
kubectl -n hadron get cronjob hadron-github-sync
kubectl -n hadron create job --from=cronjob/hadron-github-sync github-sync-now   # do not wait for the schedule
kubectl -n hadron logs job/github-sync-now
```

A run prints a line for each event it records, a line for each project and a summary:

```
catalyst CAT-12: recorded merged for pull request #65; ticket moved from in_review to done
project catalyst (acme/widgets): 14 pull requests read, 1 events recorded, 0 already known
github-sync: 1 projects, 14 pull requests read, 5 naming a ticket, 1 events recorded, 0 already known, 1 tickets moved, 0 log notes, 0 unknown ticket keys, 9 requests, 4991 left of GitHub's hourly limit
```

`hadron github-sync --dry-run` (in a pod that has the token and `DATABASE_URL`) reads and
decides and records nothing, and `--project <slug>` limits a run to one project. The recorded
events are on the ticket: `hadron event CAT-12`, or the ticket's page.

A run exits 0 when it did its work, and also when it stopped early because GitHub's rate limit
was reached or nearly so, or because it had made `maxRequestsPerRun` requests: it says so and
the next run carries on. It exits 1, and the Job shows as failed, for what a person must look
at: a token GitHub refuses, a missing permission, a repository GitHub does not know or the
project's `repository` not being one, a GitHub server error, the database not answering, or
the run taking longer than its deadline. One pull request or project that fails does not keep the
others from being read; every error is printed at the end. A project with the setting on and no repository is
passed over with a line saying so.

To switch it off for one project: `hadron settings set github-sync off` (owner key). For the
deployment: `--set githubSync.enabled=false`, which removes the CronJob; then delete the Secret
and revoke the token on GitHub. Events already recorded stay.

| Value | Default | |
|---|---|---|
| `githubSync.enabled` | `false` | Create the CronJob |
| `githubSync.schedule` | `*/5 * * * *` | When it runs, in five-field cron |
| `githubSync.token.existingSecret` | `""` | Required when enabled: the Secret that holds the token. The token is never a value |
| `githubSync.token.key` | `token` | The key in that Secret |
| `githubSync.apiUrl` | `https://api.github.com` | The REST API. For GitHub Enterprise Server: `https://<host>/api/v3`. https only |
| `githubSync.lookBack` | `24h` | How far back closed pull requests are read. Open ones are all read |
| `githubSync.maxRequestsPerRun` | `300` | The most requests one run makes |
| `githubSync.rateLimitReserve` | `200` | How many of the token's hourly requests a run leaves unused |
| `githubSync.mergeQueue` | `true` | Read merge queue history |
| `githubSync.activeDeadlineSeconds` | `280` | A run is killed after this long; it ends itself 40 seconds earlier |
| `githubSync.startingDeadlineSeconds` | `120` | A run that could not start within this of its time is skipped |
| `githubSync.successfulJobsHistoryLimit`, `failedJobsHistoryLimit` | `3`, `5` | Finished Jobs kept, for their logs |
| `githubSync.resources` | 20m CPU, 32Mi; limits 200m, 128Mi | The pod's resources |

The CronJob never runs two at once (`concurrencyPolicy: Forbid`) and does not retry a failed
run: the next scheduled run does the same work. The pod needs to reach the database and the
GitHub API over 443. The chart's NetworkPolicies restrict what comes in, not what goes out, so
the only rule the job adds is to admit its pods to the bundled database (with
`postgres.mode: cnpg`). If your cluster denies egress by default, allow the pods labelled
`app.kubernetes.io/component: github-sync` out to the database and to GitHub.

A usual run makes two requests for the lists and two or three for each open pull request that
names a ticket, against the 5,000 an hour a token has. The command reads its settings from
`HADRON_GITHUB_TOKEN`, `HADRON_GITHUB_API_URL`, `HADRON_GITHUB_SYNC_LOOKBACK`,
`HADRON_GITHUB_SYNC_MAX_REQUESTS`, `HADRON_GITHUB_SYNC_RATE_RESERVE`,
`HADRON_GITHUB_SYNC_TIMEOUT` and `HADRON_GITHUB_SYNC_MERGE_QUEUE`, which the chart sets, and
`DATABASE_URL`.

## Benchmarks

With `bench.enabled` the chart creates a CronJob that measures the release once a week: eight
numbers, such as how long the board takes to show its tickets, each measured twice. It only reads
Hadron, and keeps every run as a ConfigMap in the release namespace until somebody removes it. Off by
default. [test/bench/README.md](test/bench/README.md) says what is measured, how a run is started
after a deployment and how the results are collected.

| Value | Default | |
|---|---|---|
| `bench.enabled` | `false` | Create the CronJob, its account and its scripts |
| `bench.project` | `""` | Required when enabled: the slug of the project whose data is measured |
| `bench.ticket` | `""` | The ticket that is read and opened. Empty: the project's oldest |
| `bench.environment` | `production` | The name the results are compared under |
| `bench.url` | `""` | The address that is measured. Empty: the release's Service, without the ingress and TLS |
| `bench.key.existingSecret`, `key` | `""`, `key` | A Secret with a read-only key of the project, where reads need one |
| `bench.schedule` | `23 4 * * 0` | When it runs, in five-field cron |
| `bench.pauseMinutes` | `30` | The minutes between the two measurements |
| `bench.image.repository`, `digest` | Playwright v1.66.1 | An image with Node and Chrome, about 1 GB to pull |
| `bench.activeDeadlineSeconds` | `7200` | A run is stopped after this long, waiting for another run included |
| `bench.startingDeadlineSeconds` | `3600` | A run that could not start within this of its time is skipped |
| `bench.successfulJobsHistoryLimit`, `failedJobsHistoryLimit` | `3`, `3` | Finished Jobs kept, for their logs |
| `bench.resources` | 500m CPU, 512Mi; limits 2, 1536Mi | Of the container that measures |

## License

Copyright 2026 SplittingAtom.

Licensed under the [MIT License](LICENSE).

The web UI bundles the Inter, Outfit, JetBrains Mono and Crimson Pro typefaces, each under the [SIL Open Font License 1.1](https://openfontlicense.org), through the `@fontsource-variable` packages.
