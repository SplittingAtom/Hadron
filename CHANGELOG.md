# Changelog

API changes and other things an operator or a client author has to act on. The full list of
changes in a release is its merged pull requests.

## Unreleased (v0.2)

Earlier v0.2 changes are described in the merged pull requests; this section starts with the
change below.

### Changed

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
  - Migration `015_drop_unused_ticket_fields` drops the three columns and the `review_status`
    type. Rolling it back puts them back empty. `hadron project import` still accepts an
    export from an older schema and reports the three columns as not imported.
  - A review's verdict is to be recorded by the `review` event, which arrives later in v0.2.
