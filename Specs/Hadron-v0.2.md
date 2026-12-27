# Hadron v0.2: k3s deployment, agent API and lanes

| | |
|---|---|
| Status | Approved by the owner, 2026-12-26 |
| Supersedes | "Lanes, waves, agent runs and telemetry" (2026-12-09) and "Hadron: working better with Claude agents" (2026-12-25) |
| Checked against | Commit `9104fbd` |

> **Repository copy.** This repository is public, so this copy leaves out the values that
> belong to one deployment: the "Current cluster" table of section 3.1, the cluster's
> hostname and the names of the other projects on the owner's instance. Those are held
> outside the repository. Where the original names the hostname, this copy says
> `hadron.<cluster domain>`.

One spec for Hadron's next release. It merges the two draft specs in the `hadron` project and
adds a new owner requirement: Hadron moves from Docker Compose to k3s, deployed by Helm
alongside Kaiju and Catalyst. The reasoning behind the merge is in
the enhancement review that preceded this spec.

## 1. Goals

1. Hadron runs on k3s from a Helm chart, in its own namespace, at `hadron.<cluster domain>`.
2. Agents can do each routine job in one call, and a wrong call says what to fix.
3. Hadron is the record of what work is being done, how, and what is next: lanes, waves,
   agent runs, pipeline milestones, deploys, gates and decisions.
4. The owner can see how a lane is progressing without asking the coordinator.
5. The defects that would undermine the above are fixed first.

## 2. Decisions

### 2.1 Carried over from the lanes spec (owner, 2026-12-08)

These stand unchanged unless a row in 2.3 says otherwise.

| # | Decision |
|---|---|
| D1 | Hierarchy is **Lane → Waves → Tickets**. A lane ends at a gate or a deploy; a wave is a batch that runs in parallel and deploys together; each ticket is worked by one implementer agent. |
| D2 | Sub-agents are recorded as **agent run records**, one per launch. A ticket's cost is the sum of its runs. |
| D3 | Pipeline stages are **typed milestone events**. The ticket status enum and state machine do not change for pipeline stages. |
| D4 | **Planned waves and a lane log.** The coordinator plans waves up front and reorders tickets, each change logged with a reason. Each lane has a log and a current `next` field shown in ignite. |
| D5 | **Deploy records and owner-approved gates.** A lane may end in a gate the owner approves in the web UI; a lane may require another lane's gate before it starts. |
| D6 | Telemetry is a **Lanes page plus a Prometheus `/metrics` endpoint**. |
| D7 | **Heartbeat and thresholds.** Lanes go stale and runs go overdue past per-project thresholds. |
| D8 | Interface is **REST plus `hadron` CLI subcommands** with one-line output. No new MCP tools. |
| D9 | Events move ticket status per a **project setting `merged_means_done`**, off by default. |
| D10 | Several lanes may be active at once. Each lane has an owner-approved **agent cap**; exceeding it warns. |
| D11 | **Start fresh**: no backfill of past lanes. |
| D12 | **API key roles** `agent` and `owner`. Gate decisions and cap changes need an owner key. |
| D13 | Delivery in phases, each closed by a gate. |

### 2.2 New owner requirement (2026-12-26)

| # | Decision |
|---|---|
| K1 | Hadron is deployed on **k3s**, alongside Kaiju and Catalyst, and no longer by Docker Compose. |
| K2 | It is deployed in the **`hadron` namespace**. Any supporting namespace is named `hadron-<purpose>`. |
| K3 | The hostname is `hadron.<cluster domain>`. |

K2 means a single Kubernetes namespace named `hadron` for the application and its database.
`hadron-<purpose>` is reserved for later (owner, 2026-12-26).

### 2.3 Reconciliation (approved by the owner, 2026-12-26)

Each row settles a point where the two specs overlapped or disagreed, or a gap neither covered.

| # | Topic | Proposal | Replaces |
|---|---|---|---|
| R1 | Closing a ticket on merge | **Approved 2026-12-26.** Three layers. (a) `hadron close <ticket>` in the CLI does complete, move to done and log in one command from the pull request, for every project. (b) `merged_means_done` (D9) closes on a `merged` event. (c) An optional **GitHub sync CronJob** in the chart posts `pr_opened`, `ci`, `merge_queued`, `merge_dropped` and `merged` events by polling the GitHub API. The API process still has no background worker; the poller is a separate pod. | H-1's webhook, which cannot reach a private address |
| R2 | What a lane is | **Approved 2026-12-26** (it restates D1). D1. A lane is a planned entity. "Who is working on what" comes from running agent runs. | H-6's lanes as a view of claims |
| R3 | Pipeline state | **Approved 2026-12-26.** D3. No new ticket statuses. A ticket's **`stage`** is a read-only field derived from its latest milestone event (`building`, `in_ci`, `in_review`, `in_merge_queue`, `merged`, `deployed`), plus `waiting_on_owner` when it has an open decision (R7). | H-6's sub-states |
| R4 | Order | **Approved 2026-12-26.** `wave_tickets.position` is the rank. `next` and the ready queue respect wave order, then priority, then age. | H-4's `rank` and `wave` fields |
| R5 | Dependencies | **Approved 2026-12-26.** Keep the existing `blocks` and `blocked_by`. Add routes to add and remove them after creation, show them on both tickets, and document them. | H-4's new link types |
| R6 | Gates | **Approved 2026-12-26.** One kind of gate, the lane gate (D5), gains **checklist items** that any ticket can add. A gate cannot be submitted with unresolved items unless each is waived with a note. | H-7's gate ticket type |
| R7 | Decisions | **Approved 2026-12-26.** A first-class **decision** record on a ticket, spec or lane. The lane log's `decision` kind references it. Any key may record an answer, with `recorded_by` kept beside `decided_by`; built in phase 2. | Free-text decision lines |
| R8 | API keys | **Approved 2026-12-26, in phase 1.** One change to `project_api_keys`: `role` (D12), optional `agent_id` label and optional `expires_at`. A **read-only cross-project key** is deferred. | H-8's per-agent and org keys |
| R9 | Cost | **Approved 2026-12-26.** The `estimated` flag lives on the agent run and on `POST /tickets/{id}/cost`. Ticket cost reports **add** for tickets without runs. Totals are shown split into measured and estimated. The migration marks every existing cost figure as estimated. | Overwriting cost |
| R10 | Access | Mutating routes require an API key or a same-origin browser request, extending the existing `RequireKeyOrBrowser` check. A request carrying an auth header the server does not recognise is rejected with 401. Reads stay keyless on the trusted network. **Approved 2026-12-26**, in phase 0 with no grace period. | "Keyless writes tracked separately" |
| R11 | Compose | **Approved 2026-12-26.** `docker-compose.yml` stays for local development and the integration tests only. It is not a supported way to deploy. | Compose as the deployment |
| R12 | Ticket lifecycle | Add status `cancelled`, reachable from any open status with a required reason. Add `closed_at` and `closed_by`, set on entering `done` or `cancelled`. Both are final except for a **reopen**, owner key only, that returns the ticket to `ready` with a logged reason. All of it lands in phase 1, with key roles (R8). **Approved 2026-12-26.** | H-2's `closed_at`; the missing won't-do state |

## 3. Requirements

### 3.1 Deployment on k3s (K1 to K3)

**Chart.** A Helm chart at `charts/hadron` in the Hadron repo is the supported deployment.

| Item | Requirement |
|---|---|
| Workload | A `Deployment` running `hadron serve`, a `Service`, and an `Ingress` for `hadron.<domain>` on the cluster's ingress class. |
| TLS | HTTPS only. The chart takes either an existing TLS secret name or a cert-manager issuer name. |
| Database | `postgres.mode: cnpg` creates a CloudNativePG cluster in the namespace; `postgres.mode: external` takes a connection secret. The same two modes Kaiju's chart offers. |
| Migrations | Run as a pre-install and pre-upgrade Job. `AUTO_MIGRATE` is off in the chart, so more than one replica is safe. |
| Replicas | Two by default. The API holds no in-memory state; stale and overdue are computed on read (D7). |
| Probes | Liveness on `/health`. A new readiness endpoint checks the database. |
| Security | Non-root user, read-only root filesystem, no added capabilities, resource requests and limits, a NetworkPolicy that admits the ingress controller, the monitoring scraper and in-cluster clients. |
| Secrets | Database credentials, the metrics token and the GitHub sync token come from Kubernetes Secrets. None is in the chart or the repo. |
| Monitoring | An optional `ServiceMonitor` for `/api/v1/metrics`, and the Grafana dashboard and alert rules shipped as chart resources. |
| GitHub sync | An optional `CronJob` (R1c), off by default. |
| Backups | With `postgres.mode: cnpg`, scheduled backups to S3-compatible storage, with a documented and tested restore. |

**Image.**

- CI builds the image from a commit on `main` only, tags it with the commit SHA, and the chart
  references it by digest.
- The binary reports its version and commit at `GET /api/v1/version` and in `/health`.
- The image runs as a non-root user.

**Current cluster.** The settings of the owner's cluster (hostname, ingress class, storage
class, database and certificate issuer) are deployment-specific and are held outside this
repository.

**Moving from the Compose instance (owner, 2026-12-26).** There is no single cutover.

- The k3s instance starts empty and takes all **new** work: new projects and new lanes are
  created there and never on the Compose instance.
- The Compose instance keeps running so existing work can finish. It is not frozen, upgraded
  or proxied.
- **Only the `hadron` project moves now.** It moves as part of the phase 0 gate, which proves
  the move commands on real data and puts Hadron's own development on the new instance.
- Every other project stays on the Compose
  instance. Their moves are on hold: no order or date is planned, and the owner will call
  each one. When they happen they are done one project at a time with the commands below.
- Retiring the Compose instance is out of scope until those moves are scheduled.

**Project move (owner, 2026-12-26).** Two commands in the `hadron` binary:

- `hadron project export <slug>` runs against the source database and writes one file holding
  everything the project owns: the project and its settings, sub-projects, specs, tickets,
  execution logs, links, dependencies, memories and API keys. Every id, display id, ticket
  counter and timestamp is kept. API keys are exported as stored (hashed), so existing keys
  keep working.
- `hadron project import <file>` loads the file into the target instance and upgrades the data
  to the target's schema, so a project can move in any later phase. It refuses a project whose
  slug or code already exists, runs in one transaction, and prints counts per table to compare
  with the export.
- The export format carries the source schema version. The importer supports the v0.1.0 schema
  (migration 009) and every later one.
- After a project is moved, its agents change only the address they call.

### 3.2 Foundations

| # | Requirement |
|---|---|
| F1 | CI on every pull request: `go vet`, unit tests, the integration suite, web lint and build, chart lint and a template render. `main` is protected; changes arrive by pull request. |
| F2 | Claim is atomic: the `UPDATE` carries the expected status, and a lost race returns 409 naming the current holder. |
| F3 | Access per R10. |
| F4 | Lifecycle per R12. |
| F5 | The web UI can approve a spec: it sends `approved_by`. |
| F6 | Deletes of tickets and specs are soft. A deleted record keeps its display id, is hidden from lists and can still be fetched by id. Approved 2026-12-26. |
| F7 | Remove `review_status`, `tests_passed` and `git_issue_url` from the schema, the API and the CSV export. The `review` milestone event carries review verdicts. Approved 2026-12-26; listed in the phase 1 release notes as an API change. |
| F8 | Creating a project requires a `code`. The importer can assign a code to a project that has none and number its tickets in creation order; this is used when a project that has no code is eventually moved. |
| F9 | The lanes spec's text is replaced in `Specs/` by this spec. The repo is public, so the repo copy leaves out the "Current cluster" table and any other deployment-specific value. |

### 3.3 Agent API clarity and queries (H-2, H-3, H-8, HDN-1)

| # | Requirement |
|---|---|
| A1 | Validation errors name the field, the expected shape and the allowed values, for example `acceptance_criteria[0]: expected {id, description}`. Every enum error lists the valid values. Unknown query parameters and unknown body fields are rejected, not ignored. |
| A2 | `POST /tickets` also accepts `status` (`backlog` or `ready`), `links`, `blocks`, `blocked_by`, `parent_ticket_id` and wave placement, so a fully set up ticket is one call. |
| A3 | `GET /tickets` filters: `label`, `assigned_to`, `stage`, `wave`, `lane`, `created_after`, `created_before`, `closed_after`, `closed_before`, `updated_after`, and free-text `q`. Sort by any timestamp. The documented filter names match the code (`type` and `ticket_type` are both accepted). |
| A4 | `GET /tickets/count` with the same filters, and `GET /tickets/summary` returning counts by status, label, lane and wave. |
| A5 | Bulk endpoints for transition, label, link and close, each taking a list of tickets and returning a per-ticket result. |
| A6 | `POST /tickets/{id}/log` accepts a `kind` (`info`, `warning`, `decision`, `queue_drop`, `flake`) and the log can be filtered by it. |
| A7 | Ticket references such as `KOBE-1053` in descriptions, logs and notes resolve to links in the API response and the web UI. |
| A9 | `PATCH /tickets/{id}` accepts `spec_id`, so a ticket can be moved to another spec. Today it cannot, which is why the kept lanes tickets are still linked to the superseded lanes spec. |
| A8 | An OpenAPI document is generated from the code and served at `/api/v1/openapi.json`. `/api/v1/agent-api` is checked against it in CI and shows one complete create body with every optional field. |

### 3.4 Lanes, waves, runs and events (D1 to D4, D7, D10)

**Data model.** Migrations are additive and reversible.

| Table | Fields |
|---|---|
| `lanes` | `id`, `project_id`, `number` (display id `<CODE>-L<n>`), `name`, `goal`, `spec_id`, `status` (`planned` → `active` → `at_gate` → `closed`, or `abandoned`), `agent_cap` (default 2), `next`, `next_updated_at`, `coordinator`, `last_heartbeat_at`, `requires_gate_id`, `started_at`, `closed_at`, timestamps |
| `waves` | `id`, `lane_id`, `seq` (display id `<CODE>-L<n>-W<m>`), `name`, `status` (`planned` → `active` → `merged` → `deployed` → `closed`, or `cancelled`), `started_at`, `merged_at`, `deployed_at`, `closed_at` |
| `wave_tickets` | `wave_id`, `ticket_id`, `position`, `added_at`. A ticket is in at most one open wave. Moving it writes a `plan_change` log entry. |
| `lane_log` | `id`, `lane_id`, `wave_id`, `at`, `kind` (`note`, `plan_change`, `next`, `status`, `decision`, `cap_exceeded`), `message`, `reason`, `decision_id`, `metadata` |
| `agent_runs` | `id`, `project_id`, `lane_id`, `wave_id`, `ticket_id` (nullable), `role` (`implementer`, `reviewer`, `chore`, `other`), `model`, `label`, `parent_run_id`, `worktree`, `branch`, `status` (`running`, `succeeded`, `failed`, `abandoned`), `outcome`, `resumed_from`, `started_at`, `ended_at`, `tokens_in`, `tokens_out`, `dollars`, `estimated` |
| `ticket_events` | `id`, `ticket_id`, `lane_id`, `wave_id`, `run_id`, `type`, `occurred_at`, `source` (`coordinator` or `github_sync`), `data` validated per type |

`parent_run_id`, `worktree` and `branch` on a run carry H-6's request for sub-agent and
worktree identity.

**Event types.**

| Type | Data |
|---|---|
| `pr_opened` | `pr_number`, `pr_url`, `branch` |
| `ci` | `result` (`pass` or `fail`), `minutes`, `attempt` |
| `review` | reviewer `run_id`, `verdict`, counts of `fix_now`, `follow_up`, `dropped` |
| `fix_round` | `round`, `reason` |
| `merge_queued` | `pr_number` |
| `merge_dropped` | `reason` (`conflict`, `flaky`, `failure`) |
| `merged` | `pr_number`, `commit_sha` |
| `flaky_test` | `test`, follow-up `ticket` |
| `deployed` | `deploy_id` |

Each event is also written to the execution log so the activity feed shows it. An event that
duplicates an existing one for the same ticket, type and pull request is ignored, so the
coordinator and the GitHub sync can both report without double counting.

**Rules.**

- Any authenticated write that touches a lane sets its heartbeat. `POST /lanes/{id}/heartbeat`
  exists for idle waits.
- Stale and overdue are computed on read. A lane is stale when `active` with a heartbeat older
  than `lane_stale_minutes`; a run is overdue when `running` past its role's threshold.
- Starting a run at the agent cap succeeds with a warning in the response and a `cap_exceeded`
  log entry. Changing the cap needs an owner key.
- Ticket cost is recomputed as the sum of its runs when a run ends.
- Ignite gains a Lanes section: each active lane's current wave, running runs, `next`, stale
  and overdue flags, open decisions and gates awaiting the owner.

### 3.5 Closing on merge (R1)

- `hadron close <ticket> [--pr <n>]` reads the pull request, completes the ticket with the
  merge commit and URL as evidence, moves it to `done` and logs it. It refuses if the pull
  request is not merged.
- With `merged_means_done` on, a `merged` event moves the ticket to `done` and fills the
  completion evidence, and `pr_opened` moves `in_progress` to `in_review`. With it off, events
  never change status.
- The GitHub sync CronJob, when enabled, maps pull requests to tickets by a ticket key in the
  title, body or branch name. A pull request that names a ticket as partial is only logged.
- A ticket closed this way records `closed_by` as the key or `github_sync`.

### 3.6 Deploys, gates and key roles (D5, D12, R6, R8)

| Table | Fields |
|---|---|
| `deploys` | `id`, `wave_id`, `environment`, `version`, `commit_sha`, `status` (`running`, `succeeded`, `failed`, `rolled_back`), `browser_passed`, `browser_failed`, `notes`, `started_at`, `finished_at` |
| `gates` | `id`, `lane_id`, `title`, `status` (`open`, `submitted`, `approved`, `rejected`), `evidence` (Markdown), `submitted_at`, `decided_by`, `decided_at`, `decision_notes` |
| `gate_items` | `id`, `gate_id`, `text`, `source_ticket_id`, `kind` (`check`, `decision`, `deploy_step`), `state` (`open`, `done`, `waived`), `waive_note` |
| `project_api_keys` (changed) | adds `role` (`agent` or `owner`; existing keys become `agent`), `agent_id`, `expires_at` |

- A succeeded deploy moves its wave to `deployed` and writes `deployed` events for the wave's
  merged tickets.
- Approving a gate closes its lane; rejecting returns it to `active`. A lane with
  `requires_gate_id` cannot start until that gate is approved.
- Only an owner key can decide a gate, change an agent cap or create another owner key. The
  first owner key is created on the server: `kubectl -n hadron exec deploy/hadron -- hadron keys
  create --project <slug> --name owner --role owner`.
- An expired key is rejected with a message that says it expired.
- The coordinator never holds an owner key.

### 3.7 Decisions (R7)

`decisions`: `id`, `project_id`, `key` (for example `CR-4`), `question`, `options`, `chosen`,
`note`, `decided_by`, `decided_at`, `supersedes_id`, and a target that is one of a ticket, a
spec or a lane. An undecided record is an open question for the owner.

- Created and answered through the API with any key; the record keeps who entered it
  (`recorded_by`) as well as who decided. Superseding keeps history.
- Listed on the target's page, in ignite, and in a ticket brief for every decision that names
  the ticket, its spec or its lane.
- Searchable at `GET /decisions?q=`.

### 3.8 Telemetry and views (D6)

- **Aggregations** behind `GET /telemetry?days=` and `GET /lanes/{id}/telemetry`: progress and
  burn-up; planned versus added mid-lane; stage durations at p50 and p90 (build, pull request
  to first CI pass, review, merge queue, merged to deployed, lead time); rework (fix rounds, CI
  fail rate, queue drops by reason, flaky tests); cost by lane, wave, role and model;
  concurrency against the cap; health.
- **Web UI:** a Lanes page and a lane detail page with the wave board, the log with `next`
  pinned, running runs, deploy history, the gate panel with items and approve or reject, open
  decisions, and a telemetry tab. The activity page shows milestone events and runs.
- **`/api/v1/metrics`** in Prometheus text format, computed per scrape, with bounded labels:
  `hadron_lanes`, `hadron_lane_stale`, `hadron_agent_runs_running`, `hadron_agent_runs_overdue`,
  `hadron_lane_agent_cap`, `hadron_gates_awaiting_owner`, `hadron_decisions_open`,
  `hadron_agent_run_tokens_total`, `hadron_agent_run_dollars_total`,
  `hadron_ticket_events_total`, `hadron_stage_seconds`. Open unless `HADRON_METRICS_TOKEN` is
  set.

### 3.9 REST additions (under `/api/v1/projects/{slug}`)

| Endpoint | Notes |
|---|---|
| `POST`, `GET /lanes`; `GET`, `PATCH /lanes/{id}`; `POST /lanes/{id}/transition`, `/next`, `/log`, `/heartbeat`; `GET /lanes/{id}/log` | `agent_cap` changes need an owner key |
| `POST /lanes/{id}/waves`; `PATCH /waves/{id}`; `POST /waves/{id}/transition`; `PUT /waves/{id}/tickets` | Membership replace takes a reason and logs the diff |
| `POST /runs`; `PATCH /runs/{id}`; `POST /runs/{id}/end`; `GET /runs` | |
| `POST`, `GET /tickets/{id}/events` | |
| `POST`, `DELETE /tickets/{id}/dependencies` | R5 |
| `GET /tickets/count`, `/tickets/summary`; `POST /tickets/bulk/{transition,label,link,close}` | A4, A5 |
| `POST /waves/{id}/deploys`; `POST /deploys/{id}/finish` | |
| `POST /lanes/{id}/gates`; `POST /gates/{id}/items`; `PATCH /gate-items/{id}`; `POST /gates/{id}/submit`; `POST /gates/{id}/decide` | Decide is owner-only |
| `POST`, `GET /decisions`; `POST /decisions/{id}/answer` | |
| `GET /telemetry`; `GET /lanes/{id}/telemetry` | |

Lane, wave and ticket display ids work wherever a UUID does.

### 3.10 CLI

One-line output, same environment variables as today: `hadron close`, `hadron lane
new|ls|show|start|next|log|close`, `hadron wave plan|set|start|merged`, `hadron run
start|end|ls`, `hadron event <ticket> <type> k=v ...`, `hadron deploy start|finish`, `hadron
gate new|item|submit`, `hadron decision ask|answer|ls`, `hadron hb <lane>`, `hadron keys create`.

## 4. Constraints

- The API process has no background workers. Scheduled work runs as a Kubernetes CronJob.
- No new MCP tools (D8). Existing tickets, statuses and endpoints keep working for projects
  that do not use lanes.
- Sub-agents are never required to call Hadron.
- No secrets in logs, events, metrics, the chart or the repo. Metric labels never carry ticket
  ids or free text.
- Migrations are additive and reversible, and every one is tested against a copy of the
  production database before it is applied.
- Every image running in the cluster is built by CI from a commit on `main`.

## 5. Phases

Each phase ends with a gate the owner approves. Every gate is proven on the `hadron` project's
own development on the k3s instance (owner, 2026-12-26). The original proof on a Kaiju lane
is deferred until `kobe` is moved, and each gate note says so.

| Phase | Contents | Gate |
|---|---|---|
| **P0 Platform** | F1 CI; the chart, image and readiness endpoint (3.1); project export and import; F2 atomic claim; F3 access; F9. | Hadron runs on k3s at `hadron.<cluster domain>` from a CI-built image and takes new work; the `hadron` project has been moved to it with matching counts and its display ids intact; a restore from backup demonstrated. No other project is moved. |
| **P1 Agent API** | F4 to F8; A1 to A8; R5 dependencies; `hadron close`; key roles, agent label and expiry (R8) with the owner-key bootstrap; owner-only reopen. | A fully set up ticket is one call; "closed today" is one call; HDN tickets are closed with `hadron close`; an owner key exists and an agent key is refused a reopen. |
| **P2 Record** | Lanes, waves, runs, events (3.4); ignite section; CLI; docs; decisions (3.7). | One Hadron lane with two waves recorded end to end, with at least two agents running at once in a wave, and a fresh coordinator session resumes it from ignite alone. |
| **P3 Deploys and gates** | 3.6 except key roles; `merged_means_done`; agent cap; the GitHub sync CronJob. | A Hadron wave through a deploy and a lane through a gate approved with an owner key; an agent key is refused. |
| **P4 Views and telemetry** | 3.8; monitoring resources in the chart. | The Lanes page, telemetry and Grafana checked against a live Hadron lane. Spec moves to complete. |

**Owner amendment, 2026-12-27.** The P3 gate was removed: phases P3 and P4 ran as one stretch, and the proof the P3 gate asked for (a real wave through a deploy record, and a lane gate approved by the owner with an owner key while an agent key is refused) is part of the final gate.

P0 comes first so that every later phase deploys through the chart, and so the scheduled sync
in P3 has somewhere to run. The owner approved this order on 2026-12-26.

## 6. Tickets

How the 33 open tickets map onto this spec. The owner approved this mapping on 2026-12-26.
Nothing is deleted: a replaced ticket gets a pointer note and stays in the backlog until
`cancelled` exists, the two old specs stay as drafts with "[Superseded by v0.2]" in their
titles, and this spec is filed as a new spec in the `hadron` project. The API cannot change a
ticket's spec today, so the 25 kept tickets stay linked to the old lanes spec with a note
pointing here, and are re-linked once A9 ships. New tickets are linked to this spec.

| Existing | Disposition |
|---|---|
| HDN-1 OpenAPI | Keep, becomes A8 in P1. |
| HDN-11 to HDN-18 (Lanes P1) | Keep, now P2. The gate tickets HDN-18, HDN-26 and HDN-34 are reworded to prove on a Hadron lane. HDN-11 adds `parent_run_id`, `worktree`, `branch`, `estimated`, `source` and the `decision_id` reference. HDN-18's gate deploys by Helm. |
| HDN-19 to HDN-26 (Lanes P2) | Keep, now P3, except key roles: the `project_api_keys` change (role, `agent_id`, `expires_at`) leaves HDN-19 for its own migration in P1, and HDN-20 moves to P1 with its bootstrap command run through `kubectl exec`, not Compose. HDN-19 adds `gate_items`. HDN-22 adds gate items. |
| HDN-27 to HDN-34 (Lanes P3) | Keep, now P4. HDN-33 ships its dashboard and rules in the chart and tests against the cluster's Prometheus, not a local Docker one. |
| HDN-35 H-1 | Replace with three tickets: `hadron close` (P1), `merged_means_done` (already HDN-23), GitHub sync CronJob (P3). |
| HDN-36 H-2 | Split: lifecycle fields (F4), filters (A3), count and summary (A4). |
| HDN-37 H-3 | Split: validation errors (A1), complete create call (A2), reference (A8). |
| HDN-38 H-4 | Replace with the dependency routes (R5). Order is covered by HDN-12. |
| HDN-39 H-5 | Keep as the decisions work (3.7), split into schema and API, briefing, and UI. |
| HDN-40 H-6 | Close as covered by HDN-13 (run identity), HDN-14 (stage) and HDN-12 (heartbeat). |
| HDN-41 H-7 | Close as covered by gate items on HDN-19 and HDN-22. |
| HDN-42 H-8 | Split: bulk endpoints (A5), log kinds (A6), reference links (A7), key expiry (with HDN-19 and HDN-20). Estimated cost goes to HDN-13. |

New tickets needed: CI (F1); Helm chart; image hardening and version endpoint; readiness
endpoint; CloudNativePG and backups; project export; project import with schema upgrade; a move
runbook; P0 gate; atomic claim (F2);
access (F3); `cancelled` and close fields (F4); spec approval fix (F5); soft delete (F6);
dead-field removal (F7); project code backfill (F8); P1 gate.

### Filed in Hadron (2026-12-26)

The spec is filed in the `hadron` project as "Hadron v0.2: k3s deployment, agent API and
lanes" (`a689dc0f`). The two old specs are retitled "[Superseded by v0.2]". 63 open tickets
carry the label `v0.2` and a phase label.

| Phase | Label | Tickets |
|---|---|---|
| P0 Platform | `p0` | HDN-43 to HDN-55 (13). Gate: HDN-55. |
| P1 Agent API | `p1` | HDN-1, HDN-20, HDN-56 to HDN-74 (21). Gate: HDN-74. |
| P2 Record | `p2` | HDN-11 to HDN-18, HDN-39, HDN-75 to HDN-78 (13). Gate: HDN-18. |
| P3 Deploys and gates | `p3` | HDN-19, HDN-21 to HDN-26, HDN-79 (8). Gate: HDN-26. |
| P4 Views and telemetry | `p4` | HDN-27 to HDN-34 (8). Gate: HDN-34. |

Each kept ticket has a "v0.2 amendment" section appended to its description, and the three old
gate tickets have reworded criteria. Seven tickets are superseded or replaced and carry a
pointer note: HDN-35, 36, 37, 38, 40, 41 and 42. They stay in the backlog until `cancelled`
exists (HDN-56). The old lanes tickets keep "P1", "P2" and "P3" in their titles; those are the
lanes spec's phase numbers, one lower than the phase label.

## 7. Acceptance criteria

| # | Criterion |
|---|---|
| ac-1 | `helm install` on a clean k3s cluster yields a working Hadron at `hadron.<domain>` over HTTPS, with migrations applied by the chart's Job and two replicas ready. |
| ac-2 | Hadron serves from the `hadron` namespace at `hadron.<cluster domain>` and new projects are created only there; a restore from backup has been demonstrated. Each existing project, once moved, matches its source in ticket, spec, log and memory counts and keeps its display ids. |
| ac-3 | The running image's reported commit is on `main`, and CI is the only path that publishes an image. |
| ac-4 | Two simultaneous claims of one ticket yield one success and one 409. |
| ac-5 | A mutating request with no key and no same-origin browser context gets 401; a request with an unrecognised auth header gets 401. |
| ac-6 | A ticket can be cancelled with a reason; `closed_at` and `closed_by` are set on done and cancelled and are unchanged by later edits. An owner key can reopen a done or cancelled ticket with a reason; an agent key is refused. |
| ac-7 | A wrongly shaped create body is refused with the field, expected shape and allowed values; an unknown filter is refused. |
| ac-8 | A ticket with labels, criteria, status, links, dependencies and wave placement is created in one call. "Closed today" and "open by wave" are one call each. |
| ac-9 | `hadron close` on a merged pull request closes the ticket with evidence; on an unmerged one it refuses. |
| ac-10 | A coordinator can create a lane, plan waves, assign and reorder tickets, and every reorder is in the lane log with its reason. Setting `next` keeps its history, and ignite shows each active lane's wave, runs and `next`. |
| ac-11 | Agent runs record role, model, ticket, wave, parent, times, tokens and dollars; a ticket's cost equals the sum of its runs. |
| ac-12 | Milestone events are validated per type, deduplicated across sources, and visible in the ticket log and activity feed. A ticket's `stage` follows its latest event. |
| ac-13 | With `merged_means_done` on, `pr_opened` and `merged` move status and fill evidence; with it off, status never changes. |
| ac-14 | A gate with an unresolved item cannot be submitted; a gate is decided only with an owner key; a lane requiring a gate cannot start before it is approved. |
| ac-15 | Starting a run over the cap warns and is flagged; only an owner key changes the cap; an expired key is refused. |
| ac-16 | A decision can be asked, answered and superseded, and appears in ignite and in the brief of every ticket it names. |
| ac-17 | A stale lane and an overdue run show in the UI, ignite and `/metrics`. `/metrics` is valid Prometheus text with bounded labels and honours its token. |
| ac-18 | The Lanes page shows progress, stage durations, rework, cost by role and model, and concurrency against the cap. |
| ac-19 | The CLI covers every write in P1 to P3 with one-line output, and the OpenAPI document and `/api/v1/agent-api` describe every endpoint with exact bodies. |
| ac-20 | Every new endpoint has integration tests in the API suite, new Go and web code meets 80% coverage, and CI enforces both. |

## 8. Out of scope

- Backfilling past lanes (D11).
- Notifications to the owner by chat or email. Alert rules cover alerts.
- A cross-project read key (R8).
- User accounts, sign-in and per-user roles.
- A webhook receiver for GitHub.
- Running Hadron for parties outside the trusted network.
- Moving any project other than `hadron`, and retiring the Compose instance.

## 9. Open questions

All resolved on 2026-12-26; see section 10.

1. ~~R1c: is a polling CronJob with a GitHub token acceptable?~~ Resolved 2026-12-26: build
   it in phase 3, off by default, with a fine-grained read-only token held as a Secret in the
   `hadron` namespace.
2. ~~R10: should reads also require a key on the cluster ingress?~~ Resolved 2026-12-26: reads
   stay open on the trusted network. Requiring a key for everything, including the web UI, is
   a later option.
3. ~~R11: remove Compose entirely?~~ Resolved 2026-12-26: keep it for local development only;
   Helm is the only supported deployment and the README says so.
4. ~~TLS: cert-manager or the existing wildcard secret?~~ Resolved 2026-12-26: a dedicated
   certificate from the cluster's ACME issuer.
5. ~~Database: CloudNativePG or an external Postgres?~~ Resolved 2026-12-26: CloudNativePG in
   the `hadron` namespace.
6. ~~Who approves closing HDN-40 and HDN-41 as covered?~~ Resolved 2026-12-26: the owner
   approved the mapping. Both tickets carry a pointer note and stay in the backlog until the
   `cancelled` status exists.
7. ~~How is one project moved, and in what order?~~ Resolved 2026-12-26: export and import
   commands in the `hadron` binary. Only `hadron` moves, in phase 0. All other moves wait for
   the owner.

## 10. Decisions

Resolved with the owner on 2026-12-26, one question at a time.

| # | Question | Decision | Rationale |
|---|---|---|---|
| Q1 | What "the `hadron.*` namespace" means | A single namespace, `hadron`; `hadron-<purpose>` reserved | One small service and one database |
| Q2 | Database | CloudNativePG in the `hadron` namespace, backed up to S3-compatible storage | Hadron is the only record of the tickets and has no backups today |
| Q3 | Reads without a key | Stay open on the trusted network | The host resolves only internally; the risk is unauthenticated writes |
| Q4 | GitHub sync | Polling CronJob, built in phase 3, off by default, read-only token | Closes tickets for projects without a disciplined coordinator; keeps the API free of workers |
| Q5 | TLS | Its own certificate from the cluster's ACME issuer | Renews itself; no dependency on Catalyst |
| Q6 | Docker Compose | Kept for local development only | A one-command local run is worth keeping |
| Q7 | HDN-40 and HDN-41 | Superseded, with pointer notes, left in the backlog | Covered by the lanes design; deleting loses the record |
| Q8 | Writes without a key | Key or same-origin browser request, from phase 0, no grace period | Known clients already send keys; roles build on it |
| Q9 | Pipeline state | A derived, read-only `stage` | A hand-set state drifts from reality |
| Q10 | Lifecycle | `cancelled`, `closed_at`, `closed_by`, and an owner-only reopen | Automatic closing needs a way back |
| Q11 | API keys | Role, agent label and expiry, moved to phase 1; cross-project key deferred | Owner keys should exist before automatic closing |
| Q12 | Gates | Lane gates with checklist items | Gives Hadron something to block on |
| Q13 | Decisions | First-class records; any key may record an answer; phase 2 | The owner answers in conversation, not in Hadron |
| Q14 | Order and dependencies | Wave position is the rank; keep `blocks` and `blocked_by` and add routes and docs | No second ordering mechanism |
| Q15 | Cost | Sum of runs; additive otherwise; `estimated` flag; existing figures marked estimated | Existing figures are agents' round guesses |
| Q16 | Phase order | k3s first | CI-built images before feature work |
| Q17 | Cutover | No single cutover. k3s starts empty and takes new work; the Compose instance finishes existing work | Existing work should not be disrupted |
| Q18 | Moving a project | Export and import commands in the `hadron` binary | Preserves ids, display ids, history and keys |
| Q19 | Order of moves | Only `hadron` moves, in phase 0. All other moves wait for the owner | Migrations are on hold |
| Q20 | Phase gates | Proven on Hadron's own development; the Kaiju proof is deferred | Needs no move that is on hold |
| Q21 | Deletes and unused fields | Soft delete; remove `review_status`, `tests_passed`, `git_issue_url` | `cancelled` covers won't-do; the `review` event carries verdicts |
| Q22 | Tickets and old specs | Mapping approved; pointer notes; old specs retitled; nothing deleted | Deletes are permanent on the current instance |

**Consequences to plan for.**

- Two Hadron instances run side by side for an open-ended period. The `hadron` project is on
  k3s; every other project stays on the Compose instance at v0.1.0.
- None of the new features reach Kaiju, Catalyst or Foundry until their projects move. In
  particular the Catalyst review-queue problem is not fixed by this release.
- Client configuration becomes per project: the address is no longer one value for all
  projects. Client configuration that holds one address for all projects needs an address per project.
- The importer must keep supporting the v0.1.0 schema for as long as any project remains on
  the Compose instance.
