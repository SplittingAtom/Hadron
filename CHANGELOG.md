# Changelog

API changes and other things an operator or a client author has to act on. The full list of
changes in a release is its merged pull requests.

## Unreleased (v0.2)

Earlier v0.2 changes are described in the merged pull requests; this section starts with the
change below.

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

### Added: owner-only reopen

- **A done or cancelled ticket can be reopened, with an owner key only** (HDN-57, requirement
  R12). `POST /projects/{slug}/tickets/{id}/reopen` with `{"reason": "..."}` returns it to
  `ready`; the reason is required. An agent key and a request with no key, the web UI
  included, get 403 `OWNER_KEY_REQUIRED`. `transition` and `PATCH` still do not reopen.
  - The reopen clears `closed_at`, `closed_by`, `completed_at`, `assigned_to` and
    `agent_provider`, and writes a `reopened` log entry holding the reason and the values it
    cleared. Completion evidence, criteria results, cost and notes are kept.
  - `hadron reopen <id> --reason="..."` does the same; `HADRON_API_KEY` must be an owner key.
