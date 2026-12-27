# Changelog

API changes and other things an operator or a client author has to act on. The full list of
changes in a release is its merged pull requests.

## Unreleased (v0.2)

Earlier v0.2 changes are described in the merged pull requests; this section starts with the
change below.

### Added

- **Dependencies can be added and removed after a ticket is created** (HDN-70, requirement R5).
  `POST` and `DELETE /projects/{slug}/tickets/{id}/dependencies` take
  `{"blocked_by": [...], "blocks": [...]}`, display ids or UUIDs; `DELETE` also takes them as
  query parameters. A ticket read by id carries `dependencies`, which describes both
  directions with display id, title, status and whether the dependency still blocks.
  `blocks` and `blocked_by` are unchanged. `hadron block` and `hadron unblock` do the same.
- **A done or cancelled ticket can be reopened, with an owner key only** (HDN-57, requirement
  R12). `POST /projects/{slug}/tickets/{id}/reopen` with `{"reason": "..."}` returns it to
  `ready`; the reason is required. An agent key and a request with no key, the web UI
  included, get 403 `OWNER_KEY_REQUIRED`. `transition` and `PATCH` still do not reopen.
  - The reopen clears `closed_at`, `closed_by`, `completed_at`, `assigned_to` and
    `agent_provider`, and writes a `reopened` log entry holding the reason and the values it
    cleared. Completion evidence, criteria results, cost and notes are kept.
  - `hadron reopen <id> --reason="..."` does the same; `HADRON_API_KEY` must be an owner key.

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

### Changed

- **A ticket with an unfinished blocker cannot be moved to `in_progress`** (HDN-70).
  `POST /tickets/{id}/transition` now refuses it, as `claim` already did, so the board does
  too. Moves between `backlog`, `ready` and `assigned` are not affected.
- **The refusal for a blocked ticket has the error code `BLOCKED`**, from `claim` and from
  `transition`. `claim` answered `BAD_REQUEST` before; the status (400) and the message, which
  names the blockers, are the same.
- **`POST /tickets` refuses a new ticket that would close a dependency cycle** through
  existing tickets (400, naming `blocks[i]`).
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

### Fixed

- **The web UI no longer stops at the first 50 of a list** (HDN-91). The board shows every
  ticket in a status it has a column for, the project activity page shows the 50 tickets
  changed most recently out of all of them (it chose among the 50 created last), and the spec and
  sub-project pickers and lists hold every spec and sub-project. The board now says how many
  blocked and changes-requested tickets it leaves out, as it did for cancelled ones.
- **A ticket can be taken out of its sub-project** (HDN-91). `PATCH /tickets/{id}` with
  `"sub_project_id": null` clears it, as `"spec_id": null` clears the spec; leaving the field
  out changes nothing. Before, there was no way to clear it, and choosing "No sub-project" in
  the web UI saved without changing anything.
- A save the server refuses is now shown on the ticket's edit form (HDN-91).
- **A cost reported as tokens only no longer reads as `$0.00`** (HDN-94). The web UI shows tokens
  beside dollars wherever it shows a cost (`$4.10 · 302k tokens`), and tokens alone when the
  dollars are zero. `GET /projects/{slug}/analytics` adds token totals (tokens in plus out) next
  to every dollar figure, split into measured and estimated: `total_tokens`, `total_tokens_split`,
  `weekly_tokens` and `weekly_tokens_split` in `overview`; `tokens`, `measured_tokens` and
  `estimated_tokens` on each cost breakdown row; `total_tokens` and `total_tokens_split` on each
  agent; `tokens` on each day of `weekly_cost_by_day`. No field is removed or renamed.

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
    (see "Changed" below). Stop sending them.
  - The web UI no longer has the "Git Issue URL" input, which was never saved.
  - The three columns stay in the database through v0.2, empty and unread, and are dropped
    in the release after it (HDN-90). Dropping them now would fail requests during a rolling
    upgrade, while pods of the previous version are still serving.
  - A review's verdict is to be recorded by the `review` event, which arrives later in v0.2.
