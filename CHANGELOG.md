# Changelog

API changes and other things an operator or a client author has to act on. The full list of
changes in a release is its merged pull requests.

## Unreleased (v0.2)

Earlier v0.2 changes are described in the merged pull requests; this section starts with the
change below.

### Added

- **`GET /api/v1/openapi.json`: an OpenAPI 3.0.3 document of every endpoint** (HDN-1, requirement
  A8). It is generated from the running build: paths and methods from the router, schemas from
  the Go structs the handlers decode and encode, enum values from the enum types. It needs no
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

### Removed

- **Ticket fields `review_status`, `tests_passed` and `git_issue_url`** (HDN-61, requirement F7
  of `Specs/Hadron-v0.2.md`). Nothing in Hadron ever wrote them: `review_status` was always
  `pending`, and the other two were always empty.
  - Ticket responses no longer carry `review_status`. (`tests_passed` and `git_issue_url` were
    left out of responses when empty, so they never appeared.)
  - The CSV export (`GET /projects/{slug}/analytics/export`) no longer has the
    `review_status` column. It was between `pull_request_url` and `created_at`; the columns
    after it move one place to the left. Read the export by column name, not by position.
  - A request that still sends one of the fields is served as before: the field is ignored.
  - The web UI no longer has the "Git Issue URL" input, which was never saved.
  - Migration `015_drop_unused_ticket_fields` drops the three columns and the `review_status`
    type. Rolling it back puts them back empty. `hadron project import` still accepts an
    export from an older schema and reports the three columns as not imported.
  - A review's verdict is to be recorded by the `review` event, which arrives later in v0.2.
