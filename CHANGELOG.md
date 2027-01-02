# Changelog

API changes and other things an operator or a client author has to act on. The full list of
changes in a release is its merged pull requests.

## Unreleased

Migrations 028 to 037 are additive. Reversing 037 drops the flags of benchmarks and every decision about a benchmark, and the version and override of gates. Reversing 036 drops all benchmark data. 035 changes indexes only, and blocks writes to tickets and their log while it builds them. Reversing 034 keeps the text, author and date of every memory, brings deleted ones back and drops the rest of coordinator's notes. 033 is an index on the audit log. Reversing 032 forgets the count of unsigned callers. Reversing 031 ends provisioning keys and keeps what they made. Reversing 028 revokes personal and read-only keys, which the older schema
cannot hold to their limits.

### Added

- **Benchmarks** (HDN-198): numbers a project watches. A job measures them and sends a run to
  `POST /benchmark-runs`; Hadron compares it with a baseline, the median of the first 3 runs, and says whether
  each benchmark is steady, better, worse or failed, and whether it misses its target. New: `/benchmarks`, with
  `/{ref}`, `/{ref}/history` and `/{ref}/baseline`; `/benchmark-runs`, with `/{id}` and `/{id}/void`; and `hadron bench`.
  A benchmark is named `HDN-B3`, by its key or by its UUID. What makes one looser, and voiding a run that shows one worse, needs `approved_by`, or gets
  403 `APPROVAL_REQUIRED`. A project export carries all of it.
- **Benchmarks in the web UI, the briefing and MCP** (HDN-200). The web UI has a Benchmarks page, and the dashboard a
  line when results are due, something waits for the owner or there are no benchmarks. `GET /ignite`, `hadron ignite` and
  `hadron_brief` have one line when results are due or a benchmark is flagged, and `hadron_read` reads a benchmark by its reference. New:
  `GET /benchmark-summary`, whose `waiting` is what needs the owner, and `?trend=` on `GET /benchmarks`. **A target that is proposed without an approval now opens a decision**, key
  `HDN-B3-T1`, answered `Approve 40 ms` or `Reject`; approving the target another way answers it. Targets proposed before this release get one when they are proposed again.
  Switching a benchmark off answers every open proposal about it, and proposing a number for one that is off is 400.
- **Hadron's own benchmarks** (HDN-201): `test/bench` measures a running Hadron without writing to it, and the
  chart's `bench.enabled` creates a CronJob that does so once a week and keeps each run as a ConfigMap. Off by default.
  CI keeps the tokens of one ticket over MCP as the build artifact `bench-mcp-tokens`.
- **Flags on benchmarks, and benchmarks at gates** (HDN-199). When a run leaves a benchmark worse or over target,
  Hadron asks with a decision, key `HDN-B3-F1`, and carries out the answer to `POST /decisions/{id}/answer`: `File a ticket`,
  `Accept 31 ms` (for 90 days, `for N days` or `until YYYY-MM-DD`), `Change the baseline to N`, `Change the target to N` or `End the acceptance`.
  Those and the answers to a proposal are the only decisions with a fixed set of answers. New: `benchmark_id`, `benchmark_environment` and `benchmark_proposal` on
  a decision, `benchmark_id` on `GET /decisions`, `flags` on a benchmark, and 409 `DECISION_SETTLED`. Accepting, and approving a
  proposal (`Approve 40 ms`), name the number that was read; when it is another by then, 409 `ANSWER_OUT_OF_DATE`.
  An acceptance covers what was wrong when it was given: it ends when a later result misses a target that the accepted one met, or is worse than the baseline when that one was not.
  **In a project with active benchmarks, approving a gate can now be refused** with 409 `BENCHMARK_FLAGGED` or
  `BENCHMARK_RESULTS_MISSING`; `without_results` on `decide` goes past the second. `version` on `submit` says what the gate is for, and `GET /gates/{id}` has `benchmarks`.
  Other projects' gates are as before. New settings: `benchmark_environment` (owner key) and `benchmarks_not_needed`.
  Raising the method of a benchmark that has compared results and no baseline, and voiding the last result of an earlier method, now need `approved_by`.
  `POST /benchmarks` takes `method`, which can only be 1. A NUL character in an answer to a decision, or in a gate's texts, is 400 and no longer 500.
- **Coordinator's notes** (HDN-168): with the new setting `coordinator_notes` on, a project's memories have a
  reference (`HDN-N12`), a title, a type, a status, a pin, a review date and a history. New under `/memories`:
  `GET /counts`, `GET` and `PATCH /{id}`, `GET /{id}/history`, and `POST /{id}/accept`, `/pin`, `/unpin`,
  `/restore` and `/erase`. The list takes `status`, `out_of_date` and `page`, and a create `title`, `type` and
  `review_on`. An agent says that it coordinates with `"as_coordinator": true`. Off by default, and a project
  without it gets the memories it got. In the CLI, `hadron memory` and flags on `remember`, `memories` and `forget`.
- **Coordinator's notes in the briefing, over MCP and in the web UI** (HDN-169), with `coordinator_notes` on.
  `GET /ignite`, `hadron ignite` and `hadron_brief` show the pinned notes that are not past their review date, with
  the start of each, and how many notes are unreviewed or past review; until one is pinned, the newest. They ask
  agents to name in the ticket's work log each note they used and each that was wrong. `hadron_find` gives each
  note's reference, status and whether it may be out of date, and takes `status` for notes; `hadron_read` reads a
  note by its reference; `hadron_remember` answers with it. The web UI has a Notes page, and the setting is in
  Project settings. With the setting off, nothing of this changes.
- **Personal API keys** (HDN-147): with sign-in on, somebody signed in makes keys of their own with
  `POST /keys` and `"personal": true`. Such a key never does more than its person may at that moment, and
  never a Project Admin's work. It is suspended while they have no access (403 `KEY_SUSPENDED`) and expires
  after 90 days, or up to 365. Keys gain `owner_id`, `owner_name` and `access`.
- **Read-only keys** (HDN-147): `"access": "viewer"` on `POST /keys`, and `hadron keys create --access viewer`.
- **The `reader` MCP tool set** (HDN-149): `hadron_brief`, `hadron_read` and `hadron_find`. Every read-only key
  has it and takes no other; so does a personal key while its owner is a Viewer. A key that may write can
  have it too. `core`, `planner` and `coordinator` keep their tools.
- **`HADRON_PERSONAL_KEY_LIMIT` and `HADRON_PROJECT_KEY_LIMIT`** (HDN-147), `apiKeys` in the chart.
- **Keys in the web UI** (HDN-148): somebody signed in finds their keys, and the agent setup text, under the
  key button in a project's header; a Project Admin also finds the project's keys and everybody else's.
  With nobody signed in, the project's keys stay in Project Settings, which no longer stops at 10.

- **Provisioning keys** (HDN-151): with sign-in on, a Hadron Admin makes a key (`hdn_prov_...`) for a script that
  sets up projects, on the home page or with `POST /provisioning-keys`. It creates projects and revokes the
  keys it made (`DELETE /provisioned-keys/{id}`), and is refused everywhere else with 403
  `PROVISIONING_KEY_REFUSED`. It must have an expiry, 365 days away at most, can be revoked, and its uses are in the audit log. The README has a script.
- **`key_id`** in the answer of `POST /projects` (HDN-151): the id of the project's first key.
- **The person behind a record** (HDN-150): records keep the user id of the person who was signed in, or
  whose personal key was used, beside the name. It is in the database and in a project export, not in API
  answers. A ticket's log entry says who wrote it in the web UI and over MCP.

- **`HADRON_AUTH_MODE=required`** (HDN-152), `signIn.mode: required` in the chart: every request needs a session
  or a valid API key, reads included. An `Origin` header lets no write through, project keys and owner keys
  no longer do a Project Admin's work, and `GET /projects`, `/activity` and `/suggestions` answer a key for
  its own project. The metrics need `HADRON_METRICS_TOKEN`. Set it back to undo it. `off` stays the default,
  and `off` and `optional` serve everybody they did. See "Requiring sign-in" in the README.
- **A report of unsigned callers** (HDN-152): while sign-in is `optional`, a Hadron Admin sees which requests
  come with neither a session nor a key, by route and client, on the home page or at
  `GET /unsigned-callers`.
- **Reading the audit log** (HDN-153): a signed-in Project Admin reads their project's entries, in Project
  Settings or at `GET /projects/{slug}/audit`, and a Hadron Admin all of them, on the home page or at
  `GET /audit`, those of deleted projects included. Both filter by `person`, `action`, `after` and
  `before`, and have an `/export` as CSV. No API key reads them.
- **Audit entries are removed after 365 days** (HDN-153): the chart now has a CronJob, on by default, that runs
  `hadron admin prune-audit` once a day. `auditLog.retentionDays` sets the days, 30 at least, and
  `auditLog.prune: false` keeps entries for ever. See "The audit log" in the README.
- `x-hadron-access` in the OpenAPI document can be `open` (HDN-152): served without a key unless sign-in is
  required. `GET /projects`, `/activity` and `/suggestions` were `public`.

### Changed

- **Large answers and the web UI's files are sent gzip-encoded** (HDN-178) to a client that sends
  `Accept-Encoding: gzip`; any other gets what it got. The web UI's script goes from about 1,150 kB to 350 kB,
  and a page of 200 tickets to about a third. An HTTP client that sets that header itself has to decode the
  answer; with curl, use `--compressed`. Never compressed: `/mcp`, sign-in, the metrics, the CSV exports, errors,
  answers to writes, `/tickets/search`, `/ignite`, and the routes about keys, members and the audit log. `size` in
  the request log is the bytes sent. Take out an ingress middleware that compresses, if you added one.
- **The web UI is loaded page by page** (HDN-184): most pages need about half the script they did when first
  opened, and one that shows Markdown about a fifth less. Each page, and the Markdown renderer, comes when it is
  first shown. Once the first page has its data the browser fetches the others while it is idle, unless it is set
  to save data. A proxy in front of Hadron sees some fifty small requests under `/assets/` per new browser and
  build, where it saw two.
- The web UI reads the project's telemetry every 60 seconds, where it was 15 (HDN-185), and the pages of a list
  longer than 200 up to four at a time, where it was one after another.
- **A deleted memory is kept** (HDN-168), in every project. `DELETE /memories/{id}` answers as it did and the
  memory is gone from lists, search and briefings, but `GET /memories?status=removed` lists it and
  `POST /memories/{id}/restore` brings it back. To remove a text for good, such as a secret, a Project Admin
  or an owner key sends `POST /memories/{id}/erase`.
- A blank ticket title is refused with 400 (HDN-132): `PATCH /tickets/{id}` took an empty one, and
  `POST /tickets` one of spaces only.
- A blank spec title is refused with 400 (HDN-167): `PATCH /specs/{id}` took an empty one, and `POST /specs`
  one of spaces only.
- **A project slug that makes an address that does not open is refused with 400** (HDN-195): `POST /projects` took
  spaces and `/`, `\`, `?`, `#` and `%`. Projects that exist, and imports, are not checked.
- The Live page reads the feed every 15 seconds unless another interval is chosen, where it was 5 (HDN-194).
- **A text that is too long is refused with 400, the field and the limit** (HDN-191), on every route, in bulk and
  over MCP: `title: must be 500 characters or fewer, got 600`. A `PATCH` of a ticket, and a claim, a work log
  entry or a spec change, answered 500, and creating a ticket or a run did not name the field. The refusals of
  projects, sub-projects, lanes, waves, gates, deploys, labels and keys have this wording too. All limits count
  characters, where some counted bytes. A milestone event's `pr_url` (500), `branch` (255) and `commit_sha` (64)
  are checked when it is posted. `openapi.json` gives the limits as `maxLength`.
- **Work done with a personal key is recorded as `agent for Ada`** (HDN-150) wherever a record names the
  agent: assignee, author, coordinator, who asked, closed or submitted. `?assigned_to=agent` and
  `ignite?agent=agent` still find it. Keys of the project record what they did before.
- **Somebody signed in is always named as themselves** (HDN-150): the `author` of a spec, note or suggestion,
  and `decided_by` of an answer, are theirs whatever the request sends.
- A project may have 50 API keys of its own, where the limit was 10 (HDN-147).
- With sign-in on, `GET /keys` answers every member with their own keys, where it was 403 below Project
  Admin (HDN-147). Existing keys belong to the project and work as before.

### Fixed

- **A project made in the web UI has an address that opens** (HDN-187). "A/B testing" got the slug `a/b-testing`,
  whose page was blank; it is `a-b-testing` now, and the form shows the address first. The project's key is gone
  once the dialog is closed. `POST /projects` takes the slugs it took.
- **Labels can be read in Light** (HDN-166). Status, type and priority labels, warnings and highlighted code have
  text of at least 4.5:1 against what is behind them, in every theme. Swatches and charts keep their colours.
- **Pages and dialogs fit the window** (HDN-186). On a phone the project tabs scroll on their own and the header
  wraps; a long title, name or link breaks instead of widening the page; a dialog scrolls with its close button in
  view. Date pickers and other browser controls follow the dark themes. CI opens the pages in Chrome at three
  widths (`test/web/fits.mjs`).
- A page of the web UI that cannot be loaded or shown no longer blanks the whole app (HDN-184). A message with a
  Reload button takes its place, and the header and the "Hadron was updated" notice stay.
- The web UI no longer reports an error after a deletion that worked: it read an answer without a body as one.
- Adding a link a ticket already has no longer writes a second line in its log (HDN-131). The request succeeds
  as before.
- Changes that arrive at the same moment (HDN-171): `PATCH`es of different fields of a ticket are all kept, two
  requests cannot make tickets wait on each other, and a claim, a completion, a move, an event or a lane's
  next that arrives after another change, or after the ticket was deleted, is refused with what it is now.
- **A database fault is a 500** (HDN-172). Some reads answered 200 with a ticket without its dependencies or links,
  or with a short or empty list; they now fail. Retry a 500 or a 503; a 404 means there is no such ticket.
- The activity feed no longer reads the whole log and every milestone event for its newest entries (HDN-173).
- `GET /ignite` lists the agent's own tickets first under In progress, and marks with `(you)` those it works on for
  a person too (HDN-174). Before, it showed the five newest, whoever had them. A search of over 500 bytes no
  longer fails when the limit falls inside a character, and a summary is not cut inside one.
- **A request body may be 2 MiB at most, with 50,000 JSON values, nested 100 levels deep** (HDN-175). One over a
  limit is refused with 413 and the new code `REQUEST_TOO_LARGE`, where there was no limit. `/mcp` has the same
  limits. Large requests are worked on one at a time, and the chart tells the server its memory limit
  (`HADRON_MEMORY_LIMIT`), so that it collects garbage in time.
- **A key that is in use is checked quickly** (HDN-176). The slow hash is worked out once for each key and process
  and no longer for every request, and `last_used_at` is written once a minute at most. A key's row is still read on
  every request: a revoked, rotated or expired key, other rights and a disabled owner count on the next one.
- **A fault of the database is no longer told as a wrong key or a missing record** (HDN-177). A request whose key,
  project or ticket cannot be looked up gets 503 with the new code `UNAVAILABLE`, over MCP too, where it was 401 or
  404. A write that fails because the database does not answer is 500 `INTERNAL_ERROR`, where it was 400, and so
  is its result in a bulk request; neither carries the database's own text. Every 500 has its cause in the log.
- The GitHub sync goes on to the next pull request after one that fails, and reports every error at the end
  (HDN-179). It used to leave out the rest of the project. A long title is no longer cut inside a character.
- `HADRON_API_URL` may end in a slash (HDN-179).

## v0.5.0 (2026-12-29)

A lane's gate can carry a list of things for people to try in the running application, and is approved
only when every item passed or was skipped with a reason. A gate without a list works as before.
Migration 027 is additive.

### Added

- **User acceptance on lane gates** (HDN-160): a list of things for a person to try, written by agents
  before the submission (`POST /gates/{id}/acceptance`, `/gate-acceptance/{id}`, `hadron gate accept`)
  and marked by people while the gate is submitted (`PUT /gate-acceptance/{id}/mark`: somebody signed
  in as a Contributor, or an owner key; skipping takes a Project Admin or an owner key). A gate with a
  list is approved only when every item passed or was skipped: 409 `ACCEPTANCE_INCOMPLETE` otherwise.
  Gates gain `submission` and `acceptance`; a gate without a list works as before. Migration 027 is
  additive.
- **The user acceptance list on the gate page** (HDN-161): Pass, Fail and Skip on each item, what was
  found last time beside it, and Approve held back until the list is complete. A rejection's comment
  starts with what failed.
- **`hadron_gate` writes the user acceptance list** (HDN-162): `try` adds items and `untry` takes them off
  before the submission. It marks none. Reading a gate shows what people found.

## v0.4.0 (2026-12-29)

People can sign in to the web UI with their Catalyst account, and have a role in each project.
**Sign-in is off by default, and with it off nothing changes** for the web UI, API keys, agents or MCP.
To turn it on, set `signIn` in the chart (README, "Sign-in") with the mode `optional`: a request with
neither a session nor a key is then still treated as before, so this release does not close an open
instance. Migrations 022 to 026 are additive.

### Added

- **Settings for signing in to the web UI** (HDN-136): `HADRON_AUTH_MODE` and, when it is not
  `off`, the settings listed under "Sign-in" in the README; `signIn` in the chart. `off` is the
  default and changes nothing.
- **Signing in and out through Catalyst** (HDN-137, HDN-138), with the mode on: `/auth/sign-in`,
  `/auth/callback` and `/auth/sign-out`. Migration 022 is additive. `GET /api/v1/me` answers in every
  mode. A request with a session can get the new error codes `SESSION_ENDED`, `CROSS_SITE_REQUEST`
  and `SIGN_IN_UNAVAILABLE`; one with an API key never does.
- **Hadron Admin and Hadron User** (HDN-139), from the two groups named in the settings, and
  `hadron admin recover <email>`, which makes one person an Admin for an hour. Migration 023 is
  additive.
- **Sign-in in the web UI** (HDN-140), with the mode on: a sign-in page, which also says why a
  person was refused and who to ask, the person's name and role in the header with a way to sign
  out, and signing in again in a new tab when a session ends, without losing an open form.
- **Roles in a project** (HDN-141), for people who are signed in: Viewer, Contributor and Project
  Admin. A project somebody has no role in answers 404, and an action beyond their role 403 with
  the new code `ROLE_REQUIRED`. API keys, and requests with neither a key nor a session, are not
  affected. Migration 024 is additive.
- **Members of a project** (HDN-142): `/projects/{slug}/members` gives a person or a Catalyst group a
  role. It takes a signed-in Project Admin and no key (403 `SIGN_IN_REQUIRED`). Looking somebody up
  needs `HADRON_CATALYST_DIRECTORY_KEY`, `signIn.directoryKey` in the chart. An export leaves members
  out and says how many. `GET /projects` tells a Hadron Admin, in `no_admin`, which projects have no
  Admin. Migration 025 is additive.
- **Gates, reopening and agent caps by a signed-in Project Admin** (HDN-145), without an owner key and
  under their own name. The web UI asks a signed-in person for no key. Owner keys work as before.
  What somebody signed in writes carries their name whatever `agent_id` or `approved_by` says.
  `GET /projects/{slug}` tells them their role in `your_role`.
- **Lists that span projects show a signed-in person their own** (HDN-144): `GET /projects`, with
  `your_role` on each, `GET /activity` and `GET /suggestions`, counts and paging included. Making or
  changing a suggestion takes the role Contributor in its project. Metrics will need
  `HADRON_METRICS_TOKEN` on a server that requires sign-in. Requests without a session get what they
  got.
- **Members in Project Settings, and a web UI that fits the role** (HDN-143). A Project Admin searches
  Catalyst's people and groups, gives them a role, changes it and takes it away. No page offers
  somebody signed in what their role does not allow. Without sign-in the UI is as it was.
- **Archived projects** (HDN-146): `POST /projects/{slug}/archive` and `/restore`, and
  `GET /projects?archived=true`. An archived project is read-only over REST and MCP (409
  `PROJECT_ARCHIVED`) and out of the lists, the feed, the GitHub sync and the metrics. Where people
  sign in, a Hadron Admin archives, restores, creates and deletes projects, and deletes only an
  archived one, naming it in `confirm`. Without a session, deleting works as before. Creating,
  archiving, restoring and deleting are in the audit log. Migration 026 is additive.

## v0.3.0 (2026-12-28)

The MCP server: 15 tools at `/mcp` for working, planning and coordinating, in place of the
one over stdio. **Before upgrading**, route `/mcp` to Hadron where a proxy routes only
`/api`. **After it**, connect agents by URL (see "Removed") and give a planner's or coordinator's key
its tool set. Migrations 018 to 021 are additive.

### Added

- **An MCP server at `/mcp`** (HDN-112), inside `hadron serve`: MCP revision 2026-07-28 over
  Streamable HTTP, and older revisions beside it. It holds no session. Every request needs a
  project API key, as `Authorization: Bearer <key>` or `X-API-Key`; REST goes on refusing the
  `Authorization` header. A reverse proxy that routes only `/api` to Hadron must route `/mcp` too.
- **Specs and agent runs have short references** (HDN-114): `HDN-S3` and `HDN-R12`, in
  `display_id` on both and `spec_display_id` on a decision. REST takes them wherever it takes the
  UUID: in `/specs/{id}` and `/runs/{id}`, in `spec_id`, `resumed_from`, `parent_run_id` and an
  event's `run_id`, and in the `spec_id` filters. Existing specs and runs are numbered in the order they were created
  (migration 018); export and import carry the numbers, and an older export is numbered on import.
- **MCP tools `hadron_brief`, `hadron_take`, `hadron_read` and `hadron_remember`** (HDN-115). Results
  are compact text of at most 2,000 tokens, with a cursor when there is more. `hadron_take` picks and
  claims in one transaction.
- **MCP tools `hadron_report` and `hadron_complete`** (HDN-116). One report carries a message, results
  of criteria, cost, one milestone event and a blocked or resumed state, stored together or not at all.
- **MCP tools `hadron_find` and `hadron_decision`** (HDN-117). Free text and filters combine, over
  tasks, decisions, lanes, specs or notes; tasks that match a text come best match first.
- **Tool sets on API keys** (HDN-120). A key sees the MCP tools of its set: `core`, `planner` or
  `coordinator`, in `tool_set` on the key. `POST /keys` takes it, `PATCH /keys/{id}` changes it, and so
  do Project Settings, `hadron keys ls`, `hadron keys set` and `hadron keys create --tools`. **Every
  key there is, and a key created without one, has `core`** (migration 020): give a coordinator's key
  `coordinator`. REST is not affected.
- **MCP tool `hadron_lane`** (HDN-121), for coordinators: a lane and all its waves are planned in one
  call. `hadron_brief` takes a `lane` and gives what it takes to resume it, in 800 tokens or less.
- **MCP tools `hadron_wave` and `hadron_run`** (HDN-122), for coordinators: a wave's moves and its
  deploys, and the runs of sub-agents. A tool's refusal names the tool that puts a thing right.
- **MCP tool `hadron_gate`** (HDN-123), for coordinators: opens a lane's gate, works its checklist by
  item number, submits and withdraws it. No MCP tool does what takes an owner key, whatever the key.
- **Entries written together keep their order** (HDN-129, migration 021): the lane log, a ticket's log
  and a gate's checklist read back what one call wrote in the order it was written.
- **MCP tools `hadron_file` and `hadron_update`** (HDN-125), for planners: a task is filed unless one
  with nearly its title exists, and the same filing sent again returns the first task. One call changes
  a task or several, or closes merged ones with their evidence, with one line of answer a task.
- **MCP tool `hadron_spec`** (HDN-126), for planners: creates a spec, revises it whole or one section of
  it, and moves it between statuses. Agents that revise different sections at once do not undo each
  other. The server's instructions tell a planner's key how to use its tools.
- **Evidence items on a completion** (HDN-116): `evidence` on `POST /tickets/{id}/complete` and
  `/tickets/bulk/close`, and on the ticket: up to 20 texts, each a URL or Markdown (migration 019).

### Fixed

- **Criteria results reported at the same moment are all kept** (HDN-128). `POST
  /tickets/{id}/criteria/{ac-id}` read the list, changed it and wrote it back, so of two results that
  arrived together one could be lost, although both were answered with 200.
- **Overlapping changes of a spec are all kept** (HDN-133). `PATCH /specs/{id}` read the spec and wrote
  every field back, so of two changes at the same moment the later one could undo the other.

### Changed

- **The briefing's workflow reminders name REST and the CLI only** (HDN-119), with or without an
  active lane. They named the tools of the MCP server that is gone.

### Removed

- **Breaking. The `mcp-server` command** (HDN-119), the MCP server over stdio with 16 tools, and its
  `HADRON_MCP_TOOLSET` variable. The MCP server at `/mcp` replaces it. In an agent's configuration,
  remove the entry that starts it and connect with a URL and a project key:

  ```bash
  claude mcp remove hadron
  claude mcp add --transport http hadron https://hadron.example.com/mcp \
    --header "Authorization: Bearer $HADRON_API_KEY"
  ```

  | Old tool | Now |
  |---|---|
  | `hadron_ignite` | `hadron_brief` |
  | `hadron_next_ticket`, `hadron_claim_ticket` | `hadron_take` |
  | `hadron_get_ticket`, `hadron_get_spec` | `hadron_read` |
  | `hadron_list_tickets`, `hadron_search_tickets` | `hadron_find` |
  | `hadron_log`, `hadron_post_notes`, `hadron_report_criterion`, `hadron_report_cost` | `hadron_report` |
  | `hadron_complete_ticket` | `hadron_complete` |
  | `hadron_remember` | `hadron_remember`, with `note` |
  | `hadron_create_ticket` | `hadron_file` |
  | `hadron_link_tickets`, `hadron_update_status` | `hadron_update` |

## v0.2.0 (2026-12-28)

v0.2 moves Hadron to Kubernetes, makes the API stricter and more complete for agents, and adds
what a coordinating agent needs to run a larger stretch of work: lanes of waves, agent runs,
milestone events, deploy records, gates that only the project's owner approves, decisions,
telemetry and metrics.

How to read this: **Upgrading from v0.1** is the list of things to do or check before and after
the upgrade. **Added**, **Changed**, **Fixed** and **Removed** follow, each grouped by subject.
Entries marked **Breaking** can stop a client that worked against v0.1. The last group of
**Changed** matters only to a client written against a build of `main` from before this
release: it changes things that v0.1 did not have.

### Upgrading from v0.1

Each line is an entry below, under the heading named.

For an operator:

- `hadron migrate down` reverses one migration, not all of them; a script that emptied a
  database with it must say `migrate down --all` (Changed).
- `hadron migrate` holds a session lock: it must reach PostgreSQL directly or through a pooler
  in session mode (Fixed).
- A proxy in front of Hadron must not cache `/build.json` or `index.html`, and a path under
  `/assets/` that names no file is now a 404 (Added, Web UI).
- A release that backs up with CloudNativePG's built-in method must move to the Barman Cloud
  plugin before the operator is upgraded past 1.31 (Added, Operating).
- Timestamps are returned in UTC whatever the server's time zone (Changed).
- Nothing else is needed for lanes, gates, settings or metrics: every one is off or empty until
  used, and existing projects, tickets and keys work as before. Existing keys are agent keys.
  Create each project's first owner key on the server (Added, API keys) when its owner is to
  approve gates, reopen tickets or change agent caps.

For the author of an API client:

- Unknown body fields and query parameters are refused with 400, and values out of range no
  longer fall back to a default.
- A cost report adds to the ticket's total; it used to replace it.
- `POST /projects` requires `code`.
- A sub-project needs a name and a well-formed slug.
- A ticket log entry needs a message or metadata.
- `review_status` is gone from ticket responses and from the CSV export, whose later columns
  move one place to the left (Removed).
- A ticket with an unfinished blocker is refused `in_progress` by `transition` too, and the
  refusal's code is `BLOCKED`; a duplicate project slug or code, and a duplicate sub-project
  slug, are 409 where they were 400.

### Added

#### Tickets

- **Status `cancelled`, and `closed_at` / `closed_by` on every ticket** (HDN-56). `transition`
  to `cancelled` needs a `reason`. Entering `done` or `cancelled` sets `closed_at` and
  `closed_by`; tickets already done get `closed_at` from their last update. A cancelled
  blocker no longer blocks.
- **Deleting a ticket or a spec hides it instead of destroying it** (HDN-60). It leaves lists,
  search, `next` and `ignite`, can still be read by id with `deleted_at` and `deleted_by`, and
  any change to it is 409 `DELETED`. Its display id is never reused.
- **A done or cancelled ticket can be reopened, with an owner key only** (HDN-57, requirement
  R12). `POST /projects/{slug}/tickets/{id}/reopen` with `{"reason": "..."}` returns it to
  `ready`; the reason is required. An agent key and a request with no key get 403
  `OWNER_KEY_REQUIRED`; the web UI asks the owner for the key first (see Web UI). `transition` and `PATCH` still do not reopen.
  - The reopen clears `closed_at`, `closed_by`, `completed_at`, `assigned_to` and
    `agent_provider`, and writes a `reopened` log entry holding the reason and the values it
    cleared. Completion evidence, criteria results, cost and notes are kept.
  - `hadron reopen <id> --reason="..."` does the same; `HADRON_API_KEY` must be an owner key.
- **Dependencies can be added and removed after a ticket is created** (HDN-70, requirement R5).
  `POST` and `DELETE /projects/{slug}/tickets/{id}/dependencies` take
  `{"blocked_by": [...], "blocks": [...]}`, display ids or UUIDs; `DELETE` also takes them as
  query parameters. A ticket read by id carries `dependencies`, which describes both
  directions with display id, title, status and whether the dependency still blocks.
  `blocks` and `blocked_by` are unchanged. `hadron block` and `hadron unblock` do the same.
- **`POST /tickets` sets up a whole ticket in one call** (HDN-64): `status` (`backlog` or
  `ready`), `blocked_by`, `blocks`, `links` and a parent, by display id or UUID, all or
  nothing. An error names the field and its index.
- **`PATCH /tickets/{id}` moves a ticket to another spec** with `spec_id`; `null` takes it out
  of its spec (HDN-71).
- **Ticket list filters and sorting** (HDN-65): `label`, `q`, `created_after`,
  `created_before`, `closed_after`, `closed_before`, `updated_after`, `sort` and `order`.
- **`GET /tickets/count` and `GET /tickets/summary`** (HDN-66) take the list's filters and
  return a count, or `total`, `by_status` and `by_label`, in one call.
- **Bulk operations** (HDN-67): `POST /tickets/bulk/transition`, `label`, `link` and `close`,
  up to 100 tickets, with a result per ticket. One refused ticket does not stop the others.
- **Log entries have a `kind`** (HDN-68): `info` (default), `warning`, `decision`,
  `queue_drop` or `flake`; `GET /tickets/{id}/log?kind=` filters by it.
- **Ticket references** (HDN-69): a display id written in a ticket's text or a log message is
  returned in a `references` list and shown as a link in the web UI.
- **`hadron close <ticket>... [--pr <n>]`** (HDN-72) closes tickets against a merged pull
  request, reading the merge commit with `gh`. The pull request must name the ticket.
  `POST /tickets/{id}/complete` on a ticket already `in_review` updates its evidence. On a
  ticket that is already done the command prints `HDN-7 already done, closed by coord-1
  (ec639f9a1b2c): nothing to do` and writes nothing (HDN-23).

#### API keys and the owner

- **API keys have a role, an agent label and an expiry** (HDN-58, HDN-20). `POST /keys` takes
  `role` (`agent`, the default, or `owner`), `agent_id` and `expires_at`. An expired key is 401
  `KEY_EXPIRED`. Creating, rotating or revoking an owner key takes an owner key; a project's first one is
  created on the server with `hadron keys create --project <slug> --name <name> --role owner`. Changes
  made with a key are recorded under its agent label, or its name.
- **What only an owner key does**, in one place: decide a gate (`POST /gates/{id}/decide`),
  reopen a done or cancelled ticket (`POST /tickets/{id}/reopen`), set an agent cap
  (`agent_cap` on `POST /lanes` and `PATCH /lanes/{id}`, `settings.default_agent_cap` on
  `PATCH /projects/{slug}`), and create, rotate or revoke an owner key. Each is 403
  `OWNER_KEY_REQUIRED` without one. Every other write takes any key of the project, or the web
  UI. The entries below have the detail; the README's "Owner keys" and the reference's "Keys
  and who may do what" hold the list, and a test holds the reference's list to the router.

#### Decisions

- **Decision records** (HDN-76, requirement R7): a question for the owner and its answer, as a
  record about one ticket, spec or lane instead of a log line. `POST /decisions` asks, or
  records a decision already made; `POST /decisions/{id}/answer` answers; `GET /decisions`
  lists and searches (`?q=` matches the key and the text; `?status=`, `?key=`, `?ticket_id=`,
  `?spec_id=`, `?lane_id=`); `GET /decisions/{id}` returns one with its history. `{id}` is the
  UUID or the key, such as `CR-4`. Any key may ask and answer; `asked_by`, `recorded_by` and
  `decided_by` are kept apart. Records are never edited or deleted: a second answer is 409
  `DECISION_ANSWERED` unless it says `"supersede": true`, which writes a new record and keeps
  the old one. Project export and import carry decisions.
- **Decisions in a ticket's brief and in `ignite`** (HDN-77, R7). `GET /tickets/{id}` carries
  `decisions`: every current decision, open and decided, about the ticket, its spec, or a lane
  that has the ticket in a wave, each with `about` (`ticket`, `spec` or `lane`). `ignite` gains
  an "Open decisions" section listing the unanswered ones with their target, options and how
  long they have waited; it is left out when there are none. A decision about a spec carries
  `spec_title`.

#### Lanes, waves, runs and milestone events

- **Lanes and waves** (HDN-12, requirements D1, D4, D7, R4). A lane is a planned stretch of
  work made of waves; a wave is a batch of tickets in rank order. `POST`, `GET /lanes`;
  `GET`, `PATCH /lanes/{id}`; `POST /lanes/{id}/transition`, `/next`, `/heartbeat`, `/log`,
  `/waves`; `GET /lanes/{id}/log`; `PATCH /waves/{id}`; `POST /waves/{id}/transition`;
  `PUT /waves/{id}/tickets`. A lane or a wave is named by its UUID or its display id
  (`HDN-L3`, `HDN-L3-W2`). A transition the status flow does not allow is 400 and names the
  statuses that are allowed. `PUT /waves/{id}/tickets` replaces a wave's tickets and order,
  needs a `reason`, and writes a `plan_change` entry to the lane log listing what was added,
  removed and moved; a ticket in another open wave moves, and is never in two.
  `POST /lanes/{id}/next` keeps its history in the lane log. Every write on a lane or its
  waves sets `last_heartbeat_at`. Any key, and the web UI, may call these, except that
  only an owner key sets an `agent_cap` (below). Since HDN-98 a lane's and a wave's moves are
  also tied to the work: a wave starts only in an active lane, is marked `merged` only when
  each ticket that is not cancelled is done or has a `merged` event, and closes only when each
  ticket is done or cancelled and no deploy of it runs; a lane closes only when its waves are
  closed or cancelled, no run or deploy of it is running and no decision about it is open.
  Cancelling a wave and abandoning a lane need a `reason`. The last group of Changed has every
  rule.
- **Wave order in `next` and the ready queue** (HDN-12, R4). `GET /tickets/next` and the
  ready list in `ignite` offer the tickets of an active wave first, in the wave's order, then
  the rest by priority and age. A project without lanes is offered tickets by priority and
  age, as before.
- **`wave` and `lane` on the ticket queries, and `wave` on `POST /tickets`** (HDN-12).
  `GET /tickets`, `/tickets/count` and `/tickets/summary` take `?lane=` and `?wave=`, by
  display id or UUID; the summary gains `by_lane` and `by_wave`, keyed by display id and
  empty for a project without lanes. `POST /tickets` takes `wave` and `wave_position` and
  places the new ticket in the same transaction.
- **Agent runs, and ticket cost from runs** (HDN-13, requirement R9). A run is one launch of a
  sub-agent: `POST /runs` starts it (`role`, `model`, `label`, `lane`, `wave`, `ticket`,
  `resumed_from`, `parent_run_id`, `worktree`, `branch`, `estimated`), `PATCH /runs/{id}` changes
  its label, model, worktree, branch or figures, `POST /runs/{id}/end` ends it with a `status`
  (`succeeded`, `failed`, `abandoned`), an `outcome` and its final `tokens_in`, `tokens_out` and
  `dollars`, and `GET /runs?status=&lane=&wave=&ticket=` lists runs with `duration_seconds`.
  Ending a run twice is 409 `RUN_ENDED`. Lanes, waves and tickets are named by display id or
  UUID. A run's figures are its totals and count as estimated unless `estimated` is `false`.
  - When a run with a ticket ends, the ticket's cost is recomputed. `cost.runs` is the sum of
    the ticket's ended runs, with the figures of each model in `cost.runs.by_model`;
    `cost.reported` is what `POST /tickets/{id}/cost` added. Both count and neither overwrites
    the other: `tokens_in`, `tokens_out`, `dollars`, `measured` and `estimated` are the sum of
    the two, so a client that reads those reads the whole cost. A ticket without ended runs has
    neither `reported` nor `runs`, and its cost reports work as before.
  - Starting, changing or ending a run in a lane is a heartbeat of the lane. A run started in
    a lane already at its agent cap still starts: the answer has a `warning`, also in
    `meta.warnings` (HDN-24), and the lane's log gets a `cap_exceeded` entry.
- **Run answers name their lane, wave and ticket by display id** (HDN-16):
  `lane_display_id`, `wave_display_id` and `ticket_display_id`, beside the UUIDs, on every
  answer of `POST /runs`, `PATCH /runs/{id}`, `POST /runs/{id}/end` and `GET /runs`.
- **Milestone events on tickets** (HDN-14, requirement R3). `POST /tickets/{id}/events` records
  a pipeline stage: `pr_opened`, `ci`, `review`, `fix_round`, `merge_queued`, `merge_dropped`,
  `merged`, `flaky_test` or `deployed`, each with its own `data` fields, checked. An event takes
  its lane and wave from the ticket's wave, shows in the ticket's log and the activity feed as a
  `milestone` entry, counts as a heartbeat for the lane, and does not change the ticket's status unless the
  project sets `merged_means_done` (below).
  The same event reported twice is stored once: the second report answers 200 with the first
  event. Two `deployed` events of a ticket with the same `deploy_id` are one event, and a
  `deployed` event's data also takes `environment`, `version` and `commit_sha` (HDN-21). `GET /tickets/{id}/events` lists them.
- **A read-only `stage` on every ticket** (HDN-75, requirement R3): where it stands in the
  pipeline, derived each time the ticket is read from its latest milestone event: `building`,
  `in_ci`, `in_review`, `in_merge_queue`, `merged` or `deployed`, and `waiting_on_owner` while
  the ticket has an open decision. A `flaky_test` event does not move it. A ticket with no
  events is `building` while `in_progress` and otherwise has no stage. Nobody sets it: `stage`
  in a create or a `PATCH` is refused as an unknown field. `GET /tickets`, `/tickets/count`
  and `/tickets/summary` take `stage=` (comma-separated), and the board cards and the ticket
  page show it.
- **The agent cap is the owner's: `default_agent_cap`, and `hadron settings set
  default-agent-cap N`** (HDN-24, decisions D10 and D12; owner decision of 2026-12-27). The project setting `default_agent_cap` is the agent cap a lane gets when it is
  created: a whole number from 1 to 100, 3 unless the owner set another. Anyone reads it with
  the project (`GET /projects/{slug}`, in `settings`); only an owner key changes it, with
  `PATCH /projects/{slug}` `{"settings":{"default_agent_cap":4}}` or
  `hadron settings set default-agent-cap 4`. An agent key and a request with no key get 403
  `OWNER_KEY_REQUIRED` and nothing in the request is stored, unless the number they send is the
  one in effect, which changes nothing. Changing it changes the lanes created afterwards and no
  lane that exists. Project Settings in the web UI shows it, and changes it once the owner has entered an owner
  key (HDN-30). A lane's own cap follows the same rule: `agent_cap` on `POST /lanes` other than
  the default, and on `PATCH /lanes/{id}` other than the lane's own, takes an owner key, and an
  `agent_cap` is 1 to 100. An owner's change to a lane's cap is written to the lane log: a
  `plan_change` entry, "Agent cap of lane HDN-L3 changed from 3 to 4", with `event`
  (`agent_cap_changed`), `from`, `to` and `actor` in its metadata, in the same transaction as
  the change.
  `hadron settings set` also sets the settings any key may change: `merged-means-done on|off`,
  `lane-stale-minutes N` and `run-overdue-minutes <role> N`.
- **Project settings for closing on merge and for the lane and run thresholds** (HDN-23).
  A project's `settings` has `merged_means_done` (false by default), `lane_stale_minutes` (30)
  and `run_overdue_minutes` by run role (implementer 120, reviewer 45, chore 30, other 60).
  They are read with the project (`GET /projects/{slug}`, which now returns every setting with
  the value in effect) and set with `PATCH /projects/{slug}`:
  `{"settings":{"merged_means_done":true,"lane_stale_minutes":30,"run_overdue_minutes":{"reviewer":45}}}`.
  A threshold is a whole number of minutes from 1 to 10080; anything else is 400 and names the
  setting. An agent key and the web UI may set these. The web UI edits them in Project
  Settings, under Workflow. `default_agent_cap` is stored there too and takes an owner key
  (403 `OWNER_KEY_REQUIRED` otherwise); a new lane takes its cap from it (HDN-24, below).
  - **With `merged_means_done` on, events move tickets.** A `pr_opened` event moves a ticket
    that is `in_progress` to `in_review` and records the pull request's URL and branch. A
    `merged` event moves a ticket in any open status to `done`, also one that is blocked by an
    unfinished ticket (the log names the blockers) or has criteria without a result, and fills
    the completion evidence: the merge commit, the URL and branch of the pull request's
    `pr_opened` event, and the summary "Merged in pull request #63 (ec639f9a1b2c)" when the
    ticket has none. `closed_at` is set and `closed_by` is the key that reported the event, or
    `github_sync`. A ticket that is done or cancelled is left alone, and so is every ticket
    when the event is a repeat of one it has.
  - The event, the move and their log entries are one transaction. Each move writes a
    `completed` log entry, as a manual completion does, with `event_id`, `from_status` and
    `to_status` in its metadata, and the answer to `POST /tickets/{id}/events` carries
    `transition` (`{"from":"in_review","to":"done"}`). `hadron event` prints it.
  - With the setting off, which is the default, no event changes a ticket's status. A wrong
    close is undone with the owner-only reopen.
- **Stale lanes and overdue runs** (HDN-27), computed when read and never stored. Every lane
  answer carries `stale` (an active lane whose last heartbeat is older than the project's
  `lane_stale_minutes`, or that has none) and `heartbeat_age_seconds`. Every run answer carries
  `overdue` (running for longer than its role's `run_overdue_minutes`) and, while it runs,
  `overdue_after_seconds`.
- **A change of a lane's coordinator is written to the lane log** (HDN-32), as a `status` entry
  with `metadata.event` `coordinator_changed`, `from` and `to`. `PATCH /lanes/{id}` with the
  coordinator it already has writes nothing.
- **CLI commands for lanes, waves, runs, events and decisions** (HDN-16, requirement D8).
  `hadron lane new|ls|show|edit|start|next|log|close|telemetry`, `hadron wave
  plan|set|rename|start|merged|close|cancel`, `hadron run start|end|update|ls`, `hadron event
  <ticket> <type> key=value ...`, `hadron hb <lane>` and `hadron decision ask|answer|ls`, with
  the same `HADRON_*` variables as the other client commands. Each prints one line, such as
  `run 7f3a... started (HDN-12, implementer, fable): lane HDN-L3 3/3 agents`; the agent-cap
  warning ends the same line (HDN-24); an API error prints its message and exits non-zero.
  - `hadron event` types each value by the event type's fields: `commit_sha=1234567` is a
    string and `pr_number=41` a number. `hadron event <ticket>` and `hadron lane log <lane>`
    with nothing to write list what is there.
  - `wave merged` is the transition to `merged`. `wave close` and `wave cancel` are there
    because `lane close` is refused while a wave is open; `wave cancel` and `lane close
    --abandon` take `--reason`. `wave set` sends the whole wave and
    needs `--reason`; `--empty` empties it.

#### Deploy records and gates

- **Deploy records for waves** (HDN-21). `POST /waves/{id}/deploys` records that a deploy of a
  wave has begun (environment, version, commit, notes), and `POST /deploys/{id}/finish` ends it
  as `succeeded`, `failed` or `rolled_back` with the browser checks that passed and failed.
  `GET /deploys/{id}`, `GET /waves/{id}/deploys` and `GET /lanes/{id}/deploys` read them, and
  `GET /lanes/{id}` carries the lane's deploy history as `deploys`. For a coordinator:
  - A deploy is started on a wave that is `merged`, or `deployed` already (409
    `WAVE_NOT_MERGED` otherwise), and a wave has one running deploy for each environment (409
    `DEPLOY_RUNNING`).
  - A succeeded deploy moves a merged wave to `deployed` and writes a `deployed` event on each
    merged ticket of the wave (done, or with a `merged` event), with the deploy's id,
    environment, version and commit. This replaces posting those events and moving the wave by
    hand; both still work.
  - A failed deploy leaves the wave merged. It shows in the lane's deploys, in the lane log
    and in the ignite briefing, whose Lanes section gains one line, `Last deploys:`, with the
    last deploy of each open wave.
  - A finish sent again with the same status is 200 and writes nothing. A succeeded deploy can
    still be marked `rolled_back`: the record and the lane log say so; the wave stays deployed
    and the tickets keep their events.
  - CLI: `hadron deploy start <wave> --env=E [--version=V] [--commit=SHA]`, `hadron deploy
    finish <deploy|wave> succeeded|failed|rolled_back [--browser-passed=N] [--browser-failed=N]
    [--notes=N]`, `hadron deploy ls <lane|wave>` and `hadron deploy show <deploy>`. A deploy
    has no display id: `start` prints its UUID, and `finish` also takes the wave. This is the
    CLI's way to a `deployed` wave, which it did not have.
- **Lane gates with a checklist, and approval by the owner only** (HDN-22). A gate is where a
  lane ends when the owner has to approve it. Its display id is the lane's with `-G1`
  (`HDN-L2-G1`), and it works wherever the gate's UUID does.
  - **Endpoints.** `POST /lanes/{id}/gates` opens a lane's gate (one per lane at a time: 409
    `LANE_HAS_GATE`); `GET /lanes/{id}/gates` and `GET /gates/{id}` read it with its items, and
    `GET /lanes/{id}` now carries `gates` and `requires_gate`. `POST /gates/{id}/items` adds a
    checklist item (`text`, `kind` check, decision or deploy_step, optional `source_ticket`),
    and `PATCH /gate-items/{id}` marks one done, waives it with a required `waive_note`,
    reopens or rewords it. `POST /gates/{id}/submit` takes the evidence as Markdown and moves
    the lane to `at_gate`; `POST /gates/{id}/withdraw` takes a submission back before the owner
    has decided. `POST /gates/{id}/decide` approves or rejects.
  - **Only an owner key decides.** An agent key and a request with no key get 403
    `OWNER_KEY_REQUIRED`; in the web UI the owner enters the key to decide (see Web UI).
    `decided_by` is the key and cannot be named in the body. Approving closes the lane and is
    final. Rejecting needs notes and returns the lane to `active`; the same gate is changed and
    submitted again, and `round` counts the submissions. Of two decisions sent at once the
    second gets 409 `GATE_NOT_SUBMITTED`. The CLI has no command to decide.
  - **What a submission is refused for** (400, naming each): an item that is neither done nor
    waived; a wave of the lane that is neither closed nor cancelled; an agent run of the lane
    that has not ended; a deploy of the lane that is still running; an open decision about the
    lane or one of its tickets (HDN-98); a lane that is not active. An approval is refused the
    same way if such work started, or such a question was asked, after the submission: the
    check is made in the transaction that closes the lane. A lane whose gate is submitted
    takes no new wave (400) and no new agent run (409 `GATE_SUBMITTED`). A submitted or approved gate takes no item and no item
    change (409 `GATE_NOT_EDITABLE`).
  - **A lane can wait on a gate.** `requires_gate_id` on `POST /lanes` and `PATCH /lanes/{id}`
    (a gate's display id or UUID; `null` lifts it; planned lanes only) names a gate of another
    lane of the project. Starting the lane is 400 naming the gate until the owner has approved
    it. A lane's own gate, the gate of an abandoned lane and a gate whose lane waits on this
    one are refused.
  - **`POST /lanes/{id}/transition` refuses to move a lane by hand while its gate is
    submitted**, naming the gate: the owner's decision or a withdrawal moves it. A lane that
    has a gate is not closed by hand at all: it closes when the owner approves the gate
    (HDN-98). A lane without a gate is closed by its coordinator.
  - **`ignite`** has a `Gates awaiting the owner` section for submitted gates, longest wait
    first, with the lane and how long each has waited, and under an active lane the lane's
    gate: the owner's notes when it was rejected, or how many items are open.
  - **CLI:** `hadron gate new|show|submit|withdraw`, `hadron gate item add|done|waive|reopen`
    (an item is its number in `gate show`, or its UUID), and `--requires=<gate>` on
    `hadron lane new` and `lane edit`.
  - **The lane log** gets a `note` for a gate opened and an item added, waived (the note is
    the reason) or reopened, and a `status` entry for each submission, withdrawal and decision.
    Every gate write is a heartbeat of the lane. An item of kind `decision` is free text: it
    is not tied to a decision record.
- **The schema behind deploy records and gates** (HDN-19, migration 017): three tables,
  `deploys`, `gates` and `gate_items`, and the foreign key behind `lanes.requires_gate_id`.
  For an operator:
  - A lane has one gate at a time, named `<lane>-G<n>`, for example `HDN-L2-G1`. A rejected
    gate is the same record submitted again; the lane's log keeps every round.
  - A lane requires a gate of another lane of its own project, and a gate a lane waits on
    cannot be deleted from under it.
  - The migration clears any value already in `lanes.requires_gate_id`: no gate existed, so
    the value named nothing. `hadron project import` does the same for an export from an older
    schema, and now moves a project whose lanes and gates refer to each other.
  - `migrate down` drops the three tables with their rows, and clears `lanes.requires_gate_id`.

#### The briefing (`ignite`)

- **A Lanes section in `ignite`** (HDN-15, HDN-101, HDN-32; decision D4), written so that a
  session given only the briefing can resume a lane without guessing. It covers every active
  lane and every lane at its gate; the briefing of a project with neither has no such section.
  "The briefing" in `GET /api/v1/agent-api` describes each line, and a client that reads the
  section must follow it there.
  - **Heading:** `## Lanes (1 active)`, `## Lanes (1 active, 1 at the gate)` or, with something
    to look at, `## Lanes (2 active; 1 STALE, 2 runs OVERDUE)`.
  - **Goal and `Next:`** are printed whole up to 2000 characters; a longer one is cut at the
    end of a sentence and says so.
  - **`Coordinator:`** says, from the lane's coordinator, the lane's last write and `?agent=`,
    whether the lane is the asker's, whether another coordinator appears to be live (confirm
    with the owner before writing), or nobody is. It says what the last write was: `last write
    to the lane 4 min ago (it set Next)`, `(a status entry in the lane log)`, or `(a heartbeat
    call, or a run or ticket-event write)`. Any write is the heartbeat, so within the project's
    `lane_stale_minutes` (30 unless set) the line says a coordinator was here and may be gone;
    past it the lane says `STALE` in the section's heading, in its own heading and on this
    line, with what to do: confirm with the owner, then take it over, with the call that does.
    A heartbeat names nobody and never changes the coordinator.
  - **Waves.** No wave is "current". Every active wave, and the earliest open wave that holds
    an unfinished ticket (one neither done nor cancelled) whatever its status, is shown ticket
    by ticket, headed by its status and what it waits for: `Wave HDN-L2-W1 "Ignite briefing",
    merged, awaiting close (1 ticket not done yet). 1 ticket, in order:`. Every other
    unfinished ticket of the lane is under `Unfinished in other waves:`. `Waves:` counts each
    wave's tickets done (`0/1 done`, cancelled ones apart; `closed, 3/3 done` for a closed
    wave), and a wave that is finished and still open gets a line with the call that moves it
    on.
  - **A ticket's line** has `[status in_progress, stage in_review]`, its latest milestone, its
    pull request from its `pr_opened` event (`; PR #61` when the latest milestone does not
    name it), `blocked by ...` when it is, and a running run: `running: implementer (impl-2),
    21 min`, or `running, ticket not claimed (a run does not claim): implementer (impl-b), 12
    min`, since a run does not claim and a ticket can be `ready`, or blocked, with one.
  - **Running runs.** Each carries its id, its ticket's pull request number and its last sign
    of life: `last sign 3 min ago: ci pass`, from the newest of an event that carries the
    run's id, an entry in its ticket's log since the run started, and an update of the run;
    `no sign since it started` otherwise. An overdue run says by how much, before its last
    sign (`running 2h, OVERDUE by 1h (a run of role reviewer is due within 45 min), last sign
    ...`), and `Running:` and the section's heading count them.
  - **Deployed or not**, read from `deployed` events: on every wave line, `N of M merged
    tickets carry a deployed event` with the last deploy and its age (`not deployed` for merged
    work), and `1 not merged yet` where only part of a wave is merged. When the last deploy on
    record is not the one the events came from, the line says which the count reflects: `(by
    an earlier deploy, last deployed v2 to production, 2h ago; the last deploy FAILED and is
    not what this counts: see Last deploys)`. A wave with no deploy record says so. `Last
    deploys (open waves, and waves closed in the last 24h):` has the last deploy of each, a
    failed one included. A `deployed` event written for a deploy record reads `deployed v1.4.0
    to production`.
  - **The gate.** A rejected gate is at the head of its lane, after `Coordinator:`, as `GATE
    REJECTED: <gate>, by <who> <age> ago (round N). The owner asks: <notes>`, and the lane's
    heading says `(active, gate REJECTED)`; an open gate says how many items are open. A lane
    that is `at_gate` is in the section in six lines: goal, `Next:`, what its gate waits for
    (who submitted, since when, round, open items) and that nothing is to be done but wait or
    withdraw, with the calls. A `Gates awaiting the owner` section lists the submitted gates,
    longest wait first, with the lane and how long each has waited (HDN-22).
  - **`Decided since Next: was said`** lists the decisions about the lane or a ticket of its
    waves whose answer was recorded after `next` was last set, newest first, at most 5.
  - **Addresses work as printed**: `/api/v1/projects/<slug>/lanes/<display id>` and the like,
    in the Lanes and Open decisions sections, each with its CLI command where there is one;
    and the read addresses of the lane's running runs and of a ticket, its log, its events and
    the decisions about it, with the project filled in and `{id}` for the ticket.
  - **Write calls, once for the section**: a line for each thing a coordinator does, the REST
    call and its body beside the CLI command. A milestone event (every type with its data
    fields, required ones marked `*`), a run started and ended with `tokens_in`, `tokens_out`
    and `dollars`, a wave moved to `active`, `merged`, `closed` or `cancelled`, a deploy
    started and finished, a ticket closed (`POST /tickets/bulk/close`, or `hadron close` and
    what it does), a ticket log entry, and planning (add a wave to a lane, set a wave's
    tickets; `{lane}` is a placeholder). Tests send every printed call and run every printed
    command. The section ends by naming the reference's "Coordinating a lane".
- **The lists around the Lanes section know about lanes** (HDN-101, HDN-24, HDN-32), when a
  lane is active:
  - Lane tickets are marked `(lane HDN-L2, wave HDN-L2-W1)` in In progress, Ready now, Blocked,
    Recently closed and In review.
  - **Ready now** says the lane's `Next:` line is what to do, lists the lanes' ready tickets
    first (those of every open wave, in the order of the plan) and the rest under `Not yet
    planned into a wave (a lane's goal may name them):`, and tickets labelled `gate` as the
    owner's to approve. A ticket with a running run is not offered. It says when a lane is at
    or over its agent cap, ending "The cap is the owner's to change, with an owner key."
    `GET /tickets/next` is unchanged.
  - **In progress** says `claimed 43 min ago`, or for a ticket with a running run that run's
    clock (`running: implementer (impl-c), 44 min`), so one ticket has one age.
  - **In review** is headed `In review (n)` and says `in review (lane HDN-L2, wave HDN-L2-W1):
    the lane's coordinator closes it` or `awaiting human`.
  - **Blocked** drops nothing without saying so: the lanes' blocked tickets first, up to 12,
    then five others, then `(and N more blocked: GET ...)`.
  - Titles are whole up to 160 characters (70 in v0.1), and every age is in one style (`21
    min`, `3h`, `2d`), heartbeats, deploys and gates included. Counts of one are singular
    (`Running: 1 run`).
  - **Workflow reminders** give each call as REST, CLI and MCP tool, and say lanes have none.
- **`GET /ignite?format=text`** (or `markdown`) answers with the briefing alone, as
  `text/markdown` (HDN-101). Any other value gets the JSON envelope, as without the parameter.

#### Telemetry, metrics and the activity feed

- **Telemetry for a lane and for the project** (HDN-27). `GET /lanes/{id}/telemetry` covers a
  lane's whole life and `GET /telemetry?days=` the project over a window (30 days by default,
  365 at most). Both return the same groups, each always present:
  - **progress** with a burn-up of scope, merged and done tickets; **plan**: tickets planned
    against added and removed after the lane started, from wave membership and the lane log's
    plan changes.
  - **stages**: p50 and p90 of build, pull request to first CI pass, review, merge queue, merged
    to deployed and lead time, from milestone events and the claim or first implementer run.
    Each interval runs to the first event of its kind at or after its start, one sample per
    ticket at most; the reference says what a missing, repeated or out-of-order event does.
  - **rework**: fix rounds, CI fail rate, queue drops by reason, flaky tests and review
    findings. **cost** of agent runs by lane, wave, role and model and per done ticket, split
    into measured and estimated. **concurrency**: the most runs at once per bucket against the
    agent cap. **health**: stale lanes, overdue runs, gates awaiting the owner, open decisions.
  - The two series have at most 60 buckets, from one minute wide, so a lane a few hours old
    shows a curve. Every figure is aggregated in SQL; a lane of 50 tickets with 650 events and
    150 runs is computed in about 20 ms.
  - `hadron lane telemetry <lane>` prints progress, median lead time, cost, running agents
    against the cap and whether the lane is stale, on one line.
- **Prometheus metrics at `GET /api/v1/metrics`** (HDN-28), in the text exposition format
  (`text/plain; version=0.0.4`): the one success of the API that is not JSON and has no
  `{data, meta}` envelope. Every project of the instance in one answer:
  `hadron_lanes{project,status}`, `hadron_lane_stale{project,lane}`,
  `hadron_lane_agent_cap{project,lane}`, `hadron_agent_runs_running` and
  `hadron_agent_runs_overdue{project,lane,role}`, `hadron_gates_awaiting_owner{project}`,
  `hadron_decisions_open{project}` (gauges); `hadron_agent_run_tokens_total` and
  `hadron_agent_run_dollars_total{project,role,model}`,
  `hadron_ticket_events_total{project,type,result}` (counters); and
  `hadron_stage_seconds{project,stage,quantile}`, a summary of the stage durations over the
  last 7 days with quantiles 0.5 and 0.9 and `_count`. Each has a `HELP` line that defines it,
  and the reference (`GET /api/v1/agent-api`, "Prometheus metrics") has the table.
  - **What it exposes:** project slugs, the display ids of open lanes, counts, and token and
    dollar totals by role and model. No ticket id, title, agent name or log text is in a
    label. `model` is whatever clients reported as a run's model.
  - **Open by default**, as the other reads are. Set `HADRON_METRICS_TOKEN` and a scrape must
    send `Authorization: Bearer <token>`; anything else is 401. A project API key is not a
    metrics token. Without a token configured the `Authorization` header is still refused
    there, as everywhere.
  - **Series are bounded by what is open.** A lane has series of its own while it is planned,
    active or at its gate (the two run gauges for every role, also at 0); a closed lane is
    counted in `hadron_lanes` only. Every project has every event type and result from 0.
  - The two cost counters are sums over the runs on record, running ones included: correcting
    a run's figures or model can lower one, which Prometheus reads as a counter reset.
    `hadron_stage_seconds_count` is the tickets in the 7-day window, so it falls as well as
    rises, and there is no `_sum`.
  - **Cost of a scrape.** One read of the database answers every scrape for 10 seconds, and
    scrapes that arrive during a read share it; nothing runs between scrapes. A read that
    takes more than 5 seconds is given up and the scrape gets 503 `METRICS_UNAVAILABLE`.
    Scrape every 15 seconds or slower. Each replica answers for the whole instance, so
    aggregate with `max by (...)`, not `sum`, when every pod is scraped.
  - **Chart:** `metrics.serviceMonitor.enabled` (off by default) adds a `ServiceMonitor` for
    the Prometheus Operator, with `interval`, `scrapeTimeout` and `labels`.
    `metrics.token.existingSecret` and `metrics.token.key` name a Secret holding the token:
    the pods require it and the `ServiceMonitor` sends it. The token is never a value.
- **A Grafana dashboard and Prometheus alert rules in the chart** (HDN-33), over the metrics
  of `/api/v1/metrics`. Both are off by default and each is switched on by itself, so nothing
  changes for a cluster without Grafana or the Prometheus Operator.
  - `metrics.dashboard.enabled` creates a ConfigMap holding the dashboard "Hadron lanes"
    (`charts/hadron/dashboards/hadron-lanes.json`) with the label `grafana_dashboard: "1"`,
    for a Grafana sidecar; `metrics.dashboard.labels` and `metrics.dashboard.annotations`
    change the label and add a folder annotation. The dashboard asks for its Prometheus data
    source and needs no plugin.
  - `metrics.prometheusRule.enabled` creates a `PrometheusRule`
    (`charts/hadron/rules/hadron-alerts.yaml`, also loadable as a plain rule file) with
    `metrics.prometheusRule.labels` for a Prometheus that selects rules by label. The alerts:
    `HadronLaneStale`, `HadronAgentRunOverdue`, `HadronAgentsOverCap`,
    `HadronGateAwaitingOwner` (a day), `HadronDecisionsOpen` (a day), `HadronMetricsDown` and
    `HadronMetricsScrapeFailing`, each with a `severity` label. The two scrape alerts select
    the job the chart's `ServiceMonitor` gives the scrape, so enable that as well.
  - The README's "Dashboard and alerts" says what the cluster's Prometheus and Grafana must
    select and which namespace the NetworkPolicy must admit.
- **The activity feed has a timeline** (HDN-32). `GET /api/v1/activity` keeps `events`,
  `active_tickets` and `agents` as they were and adds two fields:
  - `timeline`: log entries, milestone events, agent runs starting and ending (with role, model
    and label), and the lane-log entries worth a person's attention (a gate submitted, approved,
    rejected or withdrawn; a deploy succeeded, failed or rolled back; the coordinator changed;
    the agent cap exceeded). Each row has a `kind`, an `event`, a one-line `summary`, and the
    ticket or the lane it links to. A log entry that mirrors a milestone event is not repeated.
  - Entries about one ticket (or one run with no ticket) that follow each other by no more than
    two minutes are one row, the newest, with the rest in its `earlier`. Lane rows are never
    folded. `limit` counts rows.
  - `attention`: the stale lanes and the overdue runs as they stand, by each project's
    thresholds, and `attention: true` on a row that somebody should look at.

#### Web UI

- **The web UI tells an open page that Hadron was updated, and shows release notes after the
  reload** (HDN-99). The web build gives itself an id, a digest of the files it emits, written
  to a meta tag in `index.html` and to `build.json`, which the server hands out at
  `GET /build.json` with `Cache-Control: no-store`. An open page asks for it when its tab becomes
  visible or focused, every ten minutes, and when one of its scripts or stylesheets fails to
  load; when the id differs, a notice offers a reload. It never reloads by itself. After the
  reload a **What's new** dialog lists the release notes that browser has not seen, kept in its
  `localStorage`; the gift button in the header reopens it. Notes are files in
  `web/release-notes/`, checked when the UI is built. For an operator:
  - `index.html` is now served with `Cache-Control: no-cache` and an `ETag`, files under
    `/assets/` with `public, max-age=31536000, immutable`, and a path under `/assets/` that
    names no file is a 404; it used to answer with `index.html`. A proxy in front of Hadron
    must not cache `/build.json` or `index.html`.
  - During a rolling upgrade a page may reach a pod of the other build. Any id that differs
    from the page's own shows the notice, and a reload made before the rollout finishes can
    land on the old build, which shows the notice again once a new pod answers.
- **Decisions in the web UI** (HDN-78, requirement R7). A project has a **Decisions** tab: every
  open question, the one that has waited longest first, with a count on the tab, and a
  searchable list of the decisions made. A ticket's page and a spec's page have a Decisions
  section with the decisions about them and their history; a ticket's page also lists the
  decisions about its spec. A question is answered in the page with one of its options or
  other text, a note and who decided, which is always asked for; an answer can be replaced,
  which keeps the old record; and a question can be asked from a ticket's or a spec's page.
- **The web UI has a Lanes page and a page for each lane** (HDN-29). Both ask
  again every 15 seconds while their tab is visible. They plan and record nothing: the only
  writes they make are the owner's (next entry).
  - **Lanes** (a tab of the project) lists the lanes, active first, then at a gate, then
    planned; closed and abandoned lanes are behind a button that counts them. Each lane shows
    its status, goal, coordinator and heartbeat age, tickets done, running agents against the
    cap, its gate's state, its open decisions, its waves as a strip and its `next`. The stale
    flag of a lane and the overdue flag of a run are shown when the server sends them.
  - **A lane's page** (`/projects/{slug}/lanes/{id}`, by display id) has tabs, named in the
    address (`?tab=runs`): Plan (waves in order with their tickets and deploy records), Runs
    (running first, then ended with outcome and cost), Log (paged, under the pinned `next`),
    Gate (checklist, round, submission, the owner's decision), Decisions and Telemetry.
  - `GET /lanes/{id}` now gives each ticket of a wave its `stage`, its `last_event` (`type`,
    `occurred_at`, `data`: the latest milestone event, the one the stage is read from) and its
    `pull_request` (`number`, `url`, from the latest `pr_opened` event), each left out when
    there is none. The answers that carry one wave do not have them.
  - The in-app docs have a Lanes page that says what a lane, wave, run, gate and deploy record
    are, and a decision about a lane on the Decisions page links to the lane.
- **The owner approves or rejects a gate in the web UI, with an owner key** (HDN-30). No
  endpoint changed: the UI now sends `X-API-Key` on the owner-only requests, and the server
  remains the control (an agent key and a request with no key still get 403
  `OWNER_KEY_REQUIRED`).
  - **Gate tab of a lane's page:** a submitted gate has Approve and Reject. Either asks for the
    owner key first, then for confirmation in a dialog that restates the lane, the gate, the
    round and the checklist (open and waived items by name). A rejection needs a comment; an
    approval may carry one. A refusal from the server, such as an approval while a wave, run,
    deploy or decision is still open, is shown in full. The result is shown without a reload.
  - **How the browser holds the key:** in the tab's memory only, per project. It is never
    written to `localStorage`, `sessionStorage`, a cookie or the address, never shown after
    entry and never logged. It is forgotten on a reload, when the tab is closed or the page is
    left, after 30 minutes without use, when the owner chooses **Forget the key** (the header
    shows "Owner key held" with the key's name while one is held), and when the server answers
    an owner-only request with 401 or `OWNER_KEY_REQUIRED`. It is sent in `X-API-Key` on the
    owner-only requests below and on no other request; the UI's reads and ordinary writes still
    carry no key.
  - **The key is checked when it is entered,** with one read, `GET /keys`, sent with the key:
    the server refuses a key it does not know, an expired one and another project's, and its
    list says whether the key's role is `owner`. A key that is not an owner key is refused at
    entry with the reason and is not kept. Text that does not have the shape of a key is not
    sent at all.
  - **Awaiting the owner:** the Lanes page starts with the gates that wait for a decision, the
    longest wait first, and the Lanes tab shows their count.
  - **The other owner-only actions** use the same key: a Reopen button on a done or cancelled
    ticket (`POST /tickets/{id}/reopen`, with the required reason), the agent cap on a lane's
    page (`PATCH /lanes/{id}`) and the default agent cap in Project Settings
    (`PATCH /projects/{slug}`).
  - The in-app Lanes docs say how to approve a gate and how the key is held.
- **Telemetry in the web UI** (HDN-31). A lane's page has a **Telemetry** tab that draws
  `GET /lanes/{id}/telemetry`: health with the overdue runs, progress with a burn-up, planned
  against added, stage durations (median and 90th percentile, the median alone below five
  samples), rework, cost by wave, role and model with measured and estimated apart, and agents
  running at once against the cap. The Lanes page shows the same for the project from
  `GET /telemetry?days=`, over 7 days to a year. Each chart has its figures as a table and an
  empty state. Nothing changes for an API client: no endpoint, field or parameter was added.
  The charts are drawn by the UI itself, so the build has no new dependency, and they are in
  a part of the build fetched when telemetry is first shown.

#### The reference and the documents

- **`GET /api/v1/openapi.json`: an OpenAPI 3.0.3 document of every endpoint** (HDN-1, requirement
  A8). It is generated from the running build: paths and methods from the router, schemas from
  the Go structs the handlers decode and encode, enum values from the enum types, and query
  parameters from the table the strict-input check (HDN-63) enforces. It needs no
  key and is not wrapped in the `{data, meta}` envelope. `info.version` and `info.x-commit` are
  the build's version and commit.
  - Each operation carries `x-hadron-access`: `public`, `read` (keyless unless
    `REQUIRE_API_KEY=true`), `write` (a key, or the web UI) or `owner`.
  - `error.code` lists every error code the API answers with.
  - A request schema marks a field required only where the server refuses a request without
    it. `GET /api/v1/agent-api` now follows the same rule: `*` is off `notes`, `message`,
    `passed`, `tokens_in`, `tokens_out` and `dollars`, which the server has never insisted on.
  - `GET /api/v1/agent-api` names every endpoint (a new "Everything else" table lists the ones
    outside the agent work loop), and CI checks its endpoints, body fields and query
    parameters against the OpenAPI document.
- **"Coordinating a lane" in the agent API reference** (HDN-17): one lane from planning to
  closed, call by call, with curl and with the CLI, which CI runs against the server. The
  onboarding guide, the README and the in-app docs describe lanes, waves, runs, events, stage
  and decisions, and say that `next` ranks an active wave first, then priority, then age.
- **The documents say what the code does about deploys, gates, key roles and settings**
  (HDN-25). No endpoint, field or command changed, except that `hadron` with no arguments now
  lists `project export|import` and `version`.
  - `GET /api/v1/agent-api` gains "What a refusal means, and the way out" (each refusal of a
    lane, wave, gate or deploy call, with the call that deals with it), "Keys and who may do
    what" (an agent key, an owner key and the keyless web UI; the complete list of owner-only
    actions; how an owner key is made and how the web UI holds one) and a table of every
    error code with its status. Its gate walkthrough now runs from opening the gate to the
    lane closing, and CI runs it against the server.
  - Corrected there: `default_agent_cap` is 3 by default, not unset; a wave's and a lane's
    moves are checked against the work (the reference said they were not); `event_type` of a
    log entry is any word; reads need no key unless `REQUIRE_API_KEY=true`.
  - The README gains "How a lane runs", a table of the project settings and the complete list
    of owner-only actions, and its CLI, API, web UI, data model and export sections cover
    deploys, gates, settings and telemetry. Corrected there: the server never read `ENV` (only
    `LOG_LEVEL=debug` changes the log level), `CORS_ORIGINS` defaults to
    `http://localhost:18882`, and `hadron lane close --abandon` needs `--reason`.
  - The in-app docs' Lanes page tells a person how a lane runs from plan to closed, what each
    refusal means and what gets the lane moving, who may do what, and what the owner key is
    for. The Analytics page describes the cards, columns and figures the page has.
  - The onboarding guide (`GET /api/v1/onboarding`) covers deploys, gates and owner keys, and
    no longer describes a "Set API Key" button or a Docker deployment, neither of which exists.
  - New tests hold these to the code: the reference's settings defaults, error codes and
    owner-only list, the onboarding guide's endpoint table against the router, and every
    `hadron` command named in a document against the CLI's dispatch and usage text.

#### Operating

- **Graceful shutdown** (HDN-87): on a stop signal the server fails readiness, waits
  `SHUTDOWN_DRAIN`, then finishes open requests within `SHUTDOWN_TIMEOUT`. The chart sets the
  drain with `config.shutdownDrainSeconds` (default 5), so a rolling upgrade drops no request.
- **The chart can back up and restore through the Barman Cloud plugin** (HDN-83).
  `postgres.cnpg.backup.method` is `barmanObjectStore` (the default: CloudNativePG's built-in
  support, as before) or `plugin`. With `plugin` the chart creates the plugin's `ObjectStore`
  with the bucket, the same Secret reference and the retention policy, names the plugin in
  the Cluster for WAL archiving, sets the `ScheduledBackup` to the plugin method, and a
  restore (`postgres.cnpg.recovery`) reads through the plugin too. For an operator:
  - Nothing changes for a release that does not set the value. CloudNativePG removes the
    built-in method in 1.32, so a release that backs up must be moved to `plugin` before the
    operator is upgraded past 1.31.
  - The plugin is installed once per cluster, beside the operator, and needs CloudNativePG
    1.30 or later and cert-manager. With `method: plugin` the chart refuses to install on a
    cluster that has CloudNativePG but not the plugin.
  - Both methods use the same archive, so moving a release is one value and one
    `helm upgrade`, with one restart of the database. An on-demand `Backup` then needs
    `method: plugin`. [docs/backup-restore.md](docs/backup-restore.md) has the steps, how to
    verify and how to go back.

- **The GitHub sync** (HDN-79, spec R1c). `hadron github-sync` makes one pass over the pull
  requests of every project that has the new `github_sync` setting on, and records
  `pr_opened`, `ci`, `merge_queued`, `merge_dropped` and `merged` events on the tickets they
  name, with source `github_sync` and GitHub's times. The chart runs it as a CronJob
  (`githubSync.enabled`, off by default, every five minutes, `concurrencyPolicy: Forbid`); the
  API process still runs no background work. README, "GitHub sync", has the rules, the token's
  permissions and the values.
  - A pull request names a ticket by its key in the title or the branch, or in the body after
    one of GitHub's closing words ("Closes HDN-12"). A key the body only mentions is partial
    (HDN-106: the first run on a real repository recorded 56 of its 89 events on tickets that
    pull requests had only talked about). A ticket named as
    partial ("part of HDN-12", "refs HDN-12"; the words are listed in the README) gets a line
    in its log and no event, and never moves. A pull request closed without merging records no
    event.
  - With `merged_means_done` on, the sync's `merged` closes the ticket with the merge as
    evidence and `closed_by` `github_sync`. With it off nothing moves.
  - `settings.github_sync` is off by default and only an owner key changes it (403
    `OWNER_KEY_REQUIRED` otherwise): `hadron settings set github-sync on`. Project Settings
    shows it under Workflow.
  - The job works on the database directly, as `hadron migrate` does, through the service
    layer the API uses. It needs no Hadron API key. It keeps no cursor and adds no migration:
    each run reads the open pull requests and the closed ones updated within
    `githubSync.lookBack` (24 hours), and a ticket's own events say what is recorded.
  - The token is a fine-grained, read-only personal access token (Pull requests, Actions,
    Commit statuses, Metadata) read from a Secret the chart is given the name of
    (`githubSync.token.existingSecret`). It is sent only to the API host named, never over
    plain http, and never printed. A run stops cleanly, exit 0, when GitHub's rate limit is
    reached or nearly so (`X-RateLimit-Remaining`, `Retry-After`) or after
    `githubSync.maxRequestsPerRun` requests, and the next run carries on; it exits 1 for a real
    failure.
  - `hadron github-sync --dry-run` records nothing and prints what it would record;
    `--project <slug>` limits a run to one project.

### Changed

- **Behaviour change (CLI): `hadron migrate down` reverses one migration, not all of them**
  (HDN-93). It used to reverse every migration and leave an empty database. Now it reverses
  the newest applied migration and prints it first. For more, give a count
  (`hadron migrate down 3`) or a target that stays applied
  (`hadron migrate down --to 012_soft_delete`). Reversing everything needs `--all`, which
  lists the tables and row counts that are lost; `--dry-run` prints the plan and changes
  nothing. A script that relied on `migrate down` to empty a database must say
  `migrate down --all`. `hadron migrate status` lists applied and pending migrations.
  `migrate up` is unchanged.
- **Breaking: a cost report adds to the ticket's total** (HDN-73). It used to replace it, so a
  client that resends its running total now counts it twice: send what was spent since the
  last report. The total is split into `measured` and `estimated`; a report counts as
  estimated unless it says `"estimated": false` (`hadron cost --measured`). Costs recorded
  before v0.2 are marked estimated.
- **Breaking: `POST /projects` requires `code`** (HDN-62), two to ten capitals and digits
  starting with a letter. A project update can no longer remove the code, and cannot change
  it once the project has tickets (409 `PROJECT_CODE_IN_USE`) (HDN-85).
- **A duplicate project slug or code is 409** `DUPLICATE_PROJECT_SLUG` or
  `DUPLICATE_PROJECT_CODE`, with a fixed message (HDN-85). It was a 400 carrying
  database text.
- **Unknown body fields and unknown query parameters are refused with 400, not ignored**
  (HDN-63, requirement A1 of `Specs/Hadron-v0.2.md`). This can break a client that sends more
  than an endpoint takes; the message names the field or parameter and lists the accepted ones.
  - Body field names are case-sensitive: `Title` is not `title`.
  - `per_page` must be 1 to 200 and `page` at least 1. A value outside the range used to fall
    back to the default (`per_page=500` returned 50 items); it is now 400. The same holds for
    `limit` on `/activity` and `/memories` (1 to 200), `limit` on `/tickets/search` (1 to 50,
    which used to be capped) and `days` on `/analytics` (1 to 365).
  - A value that is not in an enum is 400 with the valid values listed, in bodies and in the
    query string: `type` and `priority` on `/tickets/next`, `status` on `/specs` and
    `/suggestions`. These used to return an empty list or a 500.
  - A field of the wrong JSON type, a malformed, empty or repeated JSON body is 400 with a
    message that names the field and what it expects (`acceptance_criteria[0]: expected
    {id, description, passed?}, got a string`) in place of `invalid request body`.
  - 500 responses carry a fixed message. The cause, which could include database text, is in
    the server log with the request id.
- **Breaking: a sub-project needs a name and a well-formed slug** (HDN-92). `POST /sub-projects`
  answers 400 naming the field when `name` is missing or blank, when `slug` is missing, and
  when the slug is not lower-case letters and digits in words joined by single hyphens, 100
  characters at most (`backend-api`). A slug the project already has is 409
  `DUPLICATE_SUB_PROJECT_SLUG`; it was a 400. `PATCH /sub-projects/{slug}` answers 400 for an
  empty name. Names are stored without surrounding spaces. Sub-projects that already exist are
  not touched, whatever their slug: they still read, change and delete.
- **Breaking: a ticket log entry needs a message or metadata** (HDN-92). `POST
  /tickets/{id}/log` with neither (or with a blank message and empty metadata) is 400; it used
  to store an empty entry. The CLI and the MCP tool always send a message.
- **A ticket with an unfinished blocker cannot be moved to `in_progress`** (HDN-70).
  `POST /tickets/{id}/transition` now refuses it, as `claim` already did, so the board does
  too. Moves between `backlog`, `ready` and `assigned` are not affected.
- **The refusal for a blocked ticket has the error code `BLOCKED`**, from `claim` and from
  `transition`. `claim` answered `BAD_REQUEST` before; the status (400) and the message, which
  names the blockers, are the same.
- **`POST /tickets` refuses a new ticket that would close a dependency cycle** through
  existing tickets (400, naming `blocks[i]`).
- **A claim without `agent_id` is recorded under the key** (HDN-92): its agent label, or else
  its name, as other writes are. It used to leave the ticket assigned to nobody, which showed
  as a nameless agent in analytics. A client that sends `agent_id` sees no change, except that
  spaces around it are dropped and one longer than 255 characters is a 400.
- **A ticket moved to `done` with `POST /tickets/{id}/transition` gets a `completed` log
  entry** (HDN-98), "Marked done by coord-1: the reason", as `complete` and a closing `merged`
  event write one. A bulk close still writes its own single entry.
- **`PATCH /projects/{slug}` merges `settings` instead of replacing them** (HDN-23). A
  setting the request leaves out is kept, `run_overdue_minutes` is merged role by role, and a
  key in the stored JSON that this build does not know is kept. It used to replace the whole
  object, so sending one setting dropped the others. An empty `labels` list still removes the
  labels.
- **Timestamps of every record are returned in UTC** (HDN-98), ending in `Z`. They used to
  carry the offset of the server process's time zone when that was not UTC.
- **Approving a spec records who approved it**: the web UI asks for a name and sends
  `approved_by` (HDN-59). The New Spec form requires a description, as the API does (HDN-84).

#### For a client written against a build of `main` from before this release

Lanes, waves, runs, events, deploys, gates and the Lanes section of `ignite` are new in v0.2,
so nothing here changes anything v0.1 had. A client that already used them has to follow
these.

- **Breaking: a lane's and a wave's transitions are tied to the work** (HDN-98). A move that
  the work does not bear out is refused with 400, and the message names what is in the way by
  the id to act on it with and says what to do. Nothing is forced: the way past a refusal is
  the call that deals with what it names. Each check is made in the transaction of the move,
  under the lane's row lock, so a request that arrives at the same moment is either seen by
  the check or refused itself.
  - A wave starts only in an active lane: start the lane first.
  - A wave is marked `merged`, or `deployed` by hand, only when each of its tickets that is
    not cancelled is done or has a `merged` event. `deployed` by hand is also refused while a
    deploy of the wave runs and when the wave has deploy records of which none succeeded.
  - A wave is `closed` only when each of its tickets is done or cancelled and no deploy of it
    runs. A ticket that will not finish in the wave is moved out with `PUT /waves/{id}/tickets`.
  - A wave is `cancelled` only with a `reason`, and not while an agent run of it is running.
  - A lane is `closed` only when, besides its waves being closed or cancelled, no agent run
    and no deploy of it is running and no decision about it or one of its tickets is open.
  - A lane that has a gate is not closed by hand: it closes when the owner approves the gate.
    A lane with no gate closes by hand as before.
  - A lane is `abandoned` only with a `reason`, once each of its waves is closed or
    cancelled, and not while a run or a deploy of it is running. An open or rejected gate and open decisions do not stop it; the lane log entry
    names them. It is refused while a planned lane requires the lane's gate, which would then
    never be approved: lift or change that requirement first.
  - A gate is submitted, and approved, only when no deploy of the lane is running and no
    decision about the lane or its tickets is open, as well as the waves and runs checked
    before. The approval's check is now made in the transaction that closes the lane.
  - A lane whose gate is submitted takes no new wave (400) and no new agent run (409
    `GATE_SUBMITTED`): the owner decides on the lane as it stands. Withdraw the gate first.
  - A deploy is started only on a wave that is merged or deployed when the start is written,
    not when it was read.
  - Two lanes told at the same moment to require each other's gates: one is refused. It used
    to be possible for both to be stored, and neither lane could then start.
  - A lane or a wave that reached its status under the earlier rules is read as before, and
    the same calls get it on: end the run, finish the deploy, answer the decision, finish the
    ticket or move it out of the wave.
  - `hadron wave cancel` and `hadron lane close --abandon` take `--reason`; the usage text and
    the lane walkthrough in the agent API reference follow the rules.
- **Breaking: only an owner key sets an agent cap** (HDN-24, decisions D10 and D12; owner
  decision of 2026-12-27). A client that set a cap with an agent key, or the web UI, is now
  refused with 403 `OWNER_KEY_REQUIRED`:
  - `POST /lanes` with an `agent_cap` other than the project's `default_agent_cap`. Leave
    `agent_cap` out: the lane gets the default, **which is 3; a lane created without a cap
    used to get 2**. The refusal names the default. With an owner key `agent_cap` is taken as
    given.
  - `PATCH /lanes/{id}` with an `agent_cap` other than the lane's own. Nothing in the request
    is stored. The lane's other fields still take any key, and a request that carries the
    unchanged cap beside them is not refused.
  - An `agent_cap` is now 1 to 100; a larger one is 400.
  - `hadron lane new --cap=N` and `hadron lane edit --cap=N` therefore need an owner key in
    `HADRON_API_KEY`; without `--cap`, `lane new` gives the project's default.
- **`meta.warnings` on a run started over its lane's agent cap** (HDN-24):
  `"meta":{"warnings":["over agent cap 3/2 in lane HDN-L3"]}`, the runs now running over the
  cap. The answer is still 201, the same text is in the run's `warning`, and the lane log gets
  its `cap_exceeded` entry. `meta.warnings` is left out of every other answer.
- **The agent-cap warning of `POST /runs` reads `over agent cap 3/2 in lane HDN-L3`** (HDN-24):
  running over cap. It read "lane HDN-L3 already had 2 running of its agent cap of 2; this run
  makes 3". `hadron run start` prints it at the end of its one line,
  `...: lane HDN-L3 3/2 agents; warning: over agent cap 3/2 in lane HDN-L3`, and no longer on a
  second line.
- **Two `deployed` events of a ticket with the same `deploy_id` are one event** (HDN-21). The
  second `POST /tickets/{id}/events` answers 200 with the event stored first, as a repeated
  `merged` or `ci` event does; it used to store a second row. `deploy_id` is still any text.
  The event's data also takes `environment`, `version` and `commit_sha`. Events stored before
  this change are not merged.
- **`hadron close` on a ticket that is already done succeeds** (HDN-23). It prints
  `HDN-7 already done, closed by coord-1 (ec639f9a1b2c): nothing to do` and writes nothing; it
  used to fail with "is already done". The same line is printed when a `merged` event closes
  the ticket while the command is at work, in a project with `merged_means_done` on.
- **`ignite`'s Lanes section was reworded** (HDN-101, HDN-32, HDN-23, HDN-24) after three
  tests in which a fresh session resumed a lane from the briefing alone. The section as it now
  stands is under Added; a client that matched its earlier lines by text needs the new ones.
  What each replaced:
  - The goal and `Next:` stopped at 300 characters with `...`.
  - One wave was "current", which could be a merged wave while the open work sat in a planned
    one. `Waves:` said `finished` where it says `done`, and `N of M merged tickets deployed`
    where it says `carry a deployed event`, so a deploy of part of a wave read as a deploy of
    all of it.
  - The lane's heading carried the coordinator and the heartbeat; the `Coordinator:` line said
    `last heartbeat`, and a coordinator counted as live for a fixed 15 minutes. One threshold,
    `lane_stale_minutes`, now says both that a coordinator is no longer live and that the lane
    is stale.
  - A wave's ticket had `[in_progress, in_review]`; In progress said `started`, which read as
    the run's start.
  - A line gave the call that ended a run; it is among the write calls. Addresses were written
    as `GET /lanes/{id}`.
  - Ready now headed the tickets outside the lanes `In no wave of an active lane:`.
  - `Last deploys:` covered open waves only, so a wave deployed and closed a moment ago was
    missing, and a `deployed` event written for a deploy record showed the record's UUID.
  - A lane that is `at_gate` was not in the briefing.
  - A count of one read "1 runs" and "1 tickets"; `hadron run start` printed `1/1 agents`.
  - `GET /ignite?format=text` was 400.

- **A coordinator's event and the GitHub sync's are one event for every type the sync writes**
  (HDN-79). What changed in how events are told apart:
  - `ci` takes an optional `head_sha`, the commit the run was on (7 to 40 hexadecimal
    characters, stored in lower case, compared by its first twelve). A `ci` event with a pull
    request and a commit and no attempt is the same event as another with the same commit and
    result. A report by attempt and a report by commit of one pull request are the same run
    when the results agree and the report by attempt is not older than the start of the run;
    the stored event then takes the field it lacked (and `minutes` or the run id when it had
    none), so it is matched once. A `ci` event with neither `attempt` nor `head_sha` is always
    stored, as before.
  - `merge_dropped` takes an optional `pr_number`; left out, the server fills it with that of
    the ticket's newest `merge_queued` event at or before the drop. Queueings and drops are
    now counted for each pull request, not over the ticket: `merge_queued` is the same event
    when no drop of that pull request came in between, and `merge_dropped` when no queueing of
    it did. For a ticket with one pull request nothing changes. A drop stored before this is
    still found by a repeat of it.
  - Once the sync has recorded a queueing (or a drop) of a pull request, a coordinator's
    `merge_queued` (or `merge_dropped`) for that pull request is answered 200 with the newest
    one the sync recorded: GitHub's history is the record.
  - An event with source `github_sync` no longer counts as a heartbeat for the ticket's lane:
    the sync is not the lane's coordinator.
  - The CLI takes `hadron event T ci result=pass head_sha=<commit>` and
    `hadron event T merge_dropped reason=flaky pr_number=65`. No migration.

### Fixed

- **`hadron project import` takes a v0.1 export that has both closed and open tickets** (HDN-109).
  The upgrade gave `closed_at` to the done tickets only, and the import then refused the file as
  damaged ("tickets row 3 has 37 columns, the first row has 38"). Nothing was imported.

- **Releases are built by CI from a tag** (HDN-102). A tag `vX.Y.Z` on a commit of `main` publishes
  the image as `ghcr.io/splittingatom/hadron:vX.Y.Z`, reporting that version instead of `dev`, and
  creates the GitHub release with the CLI binaries. Until now every image reported `dev`.

- **CI gives the Go tests 20 minutes** (HDN-108). The API suite had grown to about ten minutes,
  `go test`'s default limit for a package, and a slow run failed with no failing test.

- **The web UI has a tab icon** (HDN-107). The page linked `/vite.svg`, which was never shipped,
  so the server answered the request with the app page. It now ships and links `/favicon.svg`.

- **The Analytics week by day uses UTC days** (HDN-105). `weekly_cost_by_day` built its seven days
  in the server process's local zone while the database's days are UTC, so on a server not
  running in UTC today's cost could fall outside the series. The days are now UTC days.

- **Runs, events and decisions stay attached to their lane** (HDN-97).
  - `POST /runs` with a `ticket` and no `wave` puts the run in the ticket's open wave and
    that wave's lane, as an event on the ticket is. Such a run now counts against the agent
    cap and is listed by `GET /runs?lane=`; before, it belonged to no lane.
  - A run's lane, wave and ticket must agree. A `wave` the ticket is not in, or a `lane`
    that is not the lane of the ticket's open wave, is 400 naming the field; both were
    accepted. A closed wave still takes a run for one of its tickets (a review after the
    merge) when the wave is named. A ticket in no open wave leaves the run in the lane
    named, or in none.
  - An event reported after the ticket's wave closed carries that wave and lane instead of
    none: the closed wave the ticket was put in last (by `added_at`), not a cancelled one.
    A late `fix_round` or `deployed` therefore reaches lane telemetry. The stage and the
    briefing read the event as before.
  - Asking, answering and superseding a decision about a lane each write a `decision`
    entry to that lane's log with `decision_id`, in the same transaction as the decision,
    and count as a heartbeat of the lane. `POST /lanes/{id}/log` still takes a client's
    own `decision` entry.
  - The briefing writes a count of one in the singular: `Running: 1 run`, `1 ticket in
    order` and `0/1 ticket done`. `hadron run start` prints `1/1 agent` for a lane capped at
    one.
- **The agent API reference's search example read `data.items`** (HDN-17); `GET /tickets/search`
  answers `data.results`.
- **The web UI no longer stops at the first 50 of a list** (HDN-91). The board shows every
  ticket in a status it has a column for, the project activity page shows the 50 tickets
  changed most recently out of all of them (it chose among the 50 created last), and the spec and
  sub-project pickers and lists hold every spec and sub-project. The board now says how many
  blocked and changes-requested tickets it leaves out, as it did for cancelled ones.
- **The board has Blocked and Changes requested columns, and Done shows the last 14 days**
  (HDN-95). Blocked stands after In Progress and Changes requested after Review, so the board
  is eight columns wide and scrolls sideways instead of squeezing them. A drop the status flow
  does not allow is refused by the server and shown above the board with the statuses the
  ticket can move to. Done lists the tickets closed in the last 14 days, newest first, counts
  the older ones with one `GET /tickets/count` call and links to the dashboard's table, which
  a link can now open on one status (`/projects/<slug>?status=done`). Only cancelled tickets
  are still counted above the board.
- **A ticket can be taken out of its sub-project** (HDN-91). `PATCH /tickets/{id}` with
  `"sub_project_id": null` clears it, as `"spec_id": null` clears the spec; leaving the field
  out changes nothing. Before, there was no way to clear it, and choosing "No sub-project" in
  the web UI saved without changing anything.
- A save the server refuses is now shown on the ticket's edit form (HDN-91).
- **A sub-project could be created with no name and no slug** (HDN-92): `POST /sub-projects`
  with `{}` answered 201. See "Changed" for the rule. The web form no longer sends a blank name
  or a slug the server would refuse, shows the server's answer when a create, a save or a
  delete is refused, and its edit and delete buttons now have names a screen reader can say.
- **A cost reported as tokens only no longer reads as `$0.00`** (HDN-94). The web UI shows tokens
  beside dollars wherever it shows a cost (`$4.10 · 302k tokens`), and tokens alone when the
  dollars are zero. `GET /projects/{slug}/analytics` adds token totals (tokens in plus out) next
  to every dollar figure, split into measured and estimated: `total_tokens`, `total_tokens_split`,
  `weekly_tokens` and `weekly_tokens_split` in `overview`; `tokens`, `measured_tokens` and
  `estimated_tokens` on each cost breakdown row; `total_tokens` and `total_tokens_split` on each
  agent; `tokens` on each day of `weekly_cost_by_day`. No field is removed or renamed.
- **Reversing migration 009 with a project that has no API key** (HDN-96) failed on a
  constraint, with a message that named nothing. The schema before 009 keeps exactly one key on
  every project, so such a project cannot be stored there and Hadron does not invent a
  credential: `hadron migrate down` now refuses before it reverses anything, names the
  projects, and says to create a key for each or delete them. A project with several keys
  keeps its oldest, and `down` (and `down --dry-run`) lists which keys are lost.
- **Two `hadron migrate` commands can no longer run at once** (HDN-96). `migrate up` and
  `migrate down` hold a PostgreSQL advisory lock; a second command waits for the first
  (`MIGRATE_LOCK_TIMEOUT`, default `5m`; `0` refuses at once) and then carries on from what it
  left. `migrate status` and `--dry-run` take no lock. Each migration is now applied and
  recorded in one transaction. **`migrate` must reach PostgreSQL directly or through a pooler
  in session mode**: the lock is a session lock and does not work through transaction pooling.
- **The ticket page offers the moves the server allows** (HDN-100). The web UI's table of
  status moves was written by hand and had three wrong: it offered ready to backlog, which
  the server refuses, and left out blocked to ready and changes_requested to ready, which it
  allows. The table is now `web/src/lib/ticket-transitions.json`, written from
  `models.ValidTicketTransitions`, and a Go test fails when the two differ. No endpoint,
  status or transition changed.
  - For a contributor: the web tests' stand-in server (`web/src/test/strict-server.ts`) now
    reads the routes, query parameters and body fields the server accepts from
    `web/src/test/server-routes.json`, generated from the OpenAPI document and held to it by a
    Go test. It had not known the `stage`, `lane` and `wave` ticket filters, `wave` and
    `wave_position` on `POST /tickets`, or the lane, wave, run, event, memory and bulk routes.
    After a change to a route, a query parameter, a request struct or the transitions,
    `HADRON_UPDATE_WEB=1 go test ./internal/models ./internal/api -run TestWeb` writes both
    files again.
- **A ticket's second pull request records its own CI runs** (HDN-103). A `ci` event was the
  same event as another with the same `attempt`, so `ci result=pass minutes=7 attempt=1` on a
  ticket's second pull request was answered "already recorded" and nothing was stored. `ci` and
  `fix_round` now take an optional `pr_number`, and a `ci` event is the same event only for the
  same attempt of the same pull request. A client that does not send it changes nothing: the
  server fills `pr_number` from the ticket's newest `pr_opened` event at or before the event's
  time, and the answer shows it. A ticket with no `pr_opened` event keeps events without one,
  told apart by attempt as before, and so do `ci` events already stored: such an older event
  counts for the pull request that was the ticket's latest when it occurred, so a repeat of it
  still stores nothing. `fix_round` is never a duplicate, as before. The CLI takes
  `hadron event T ci result=pass minutes=7 attempt=1 pr_number=65`. No migration.
- **A deploy left running is flagged** (HDN-103). A deploy record carries `running_seconds`
  while it is running, and ignite's `Last deploys` line marks one that has been running for an
  hour or more with the call that finishes it as failed. Nothing ends a deploy but that call,
  and until then its wave cannot be deployed to that environment again.

### Removed

- **Ticket fields `review_status`, `tests_passed` and `git_issue_url`** (HDN-61, requirement F7
  of `Specs/Hadron-v0.2.md`). Nothing in Hadron ever wrote them: `review_status` was always
  `pending`, and the other two were always empty.
  - Ticket responses no longer carry `review_status`. (`tests_passed` and `git_issue_url` were
    left out of responses when empty, so they never appeared.)
  - The CSV export (`GET /projects/{slug}/analytics/export`) no longer has the
    `review_status` column. It was between `pull_request_url` and `created_at`; the columns
    after it move one place to the left. Read the export by column name, not by position.
  - A request that still sends one of the fields is refused with 400, as any unknown field is
    (see Changed). Stop sending them.
  - The web UI no longer has the "Git Issue URL" input, which was never saved.
  - The three columns stay in the database through v0.2, empty and unread, and are dropped
    in the release after it (HDN-90). Dropping them now would fail requests during a rolling
    upgrade, while pods of the previous version are still serving.
  - A review's verdict is recorded by the `review` milestone event (see Added).
