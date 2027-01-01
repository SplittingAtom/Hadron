# Moving a project between instances

This moves **one project**, with its whole history, from one Hadron instance (the source) to
another (the target). Nothing else on either instance changes. Other projects on the source
stay there and keep working.

The move copies the project; it does not remove it from the source. Until the last step the
source is untouched, so stopping at any earlier step leaves you where you started.

In the examples the project's slug is `my-project`, the source is `https://old.example.com`
and the target is `https://hadron.example.com`, installed with the chart as release `hadron`
in namespace `hadron`.

## Before you start

- **The `hadron` binary, v0.2 or later**, on the machine you run the export from. The source
  instance itself may be older: the export reads its database directly and supports schemas
  from v0.1.0 (migration `009`) onward.
- **A connection URL for the source database.** A role that can only read is enough, and is
  the safer choice: the export runs in a read-only transaction either way.
- **The target is installed and current.** `curl -fsS https://hadron.example.com/ready` returns
  `{"status":"ready"}`.
- **The target has no project with the same slug or code.** The import refuses if it does.
- **`jq`** for the checks below, and `kubectl` access to the target's namespace.
- **A list of everything that uses the project**: agents, scripts, CI jobs, MCP server
  configurations and people. Each holds the instance's address, and each must be repointed.

## 1. Stop work on the project

Tell everyone and stop every agent that writes to the project. A write that reaches the
source after the export is not in the file and will be lost.

Check that nothing is mid-flight, and note the answer to compare later:

```bash
SRC=https://old.example.com/api/v1/projects/my-project
curl -fsS "$SRC/tickets?per_page=1" | jq '.data.pagination.total'                      # all tickets
curl -fsS "$SRC/tickets?per_page=1&status=in_progress" | jq '.data.pagination.total'   # being worked on
```

Tickets may stay `in_progress` across the move; their holder and state move with them. What
matters is that nobody writes during it.

## 2. Export from the source

```bash
DATABASE_URL='postgres://<read-only role>:<password>@<source database host>:5432/hadron' \
  hadron project export my-project
```

This writes `my-project.hadron-export.json` and prints a row count per table:

```text
exported project my-project (schema 009_project_api_keys) to my-project.hadron-export.json
  projects             1
  sub_projects         2
  specs                4
  tickets              55
  ...
```

Keep this output. If it prints a `warning:` line, a dependency or link joins this project to
a ticket in another project; that row cannot move and is left out.

The file holds the project's API keys as stored, which is hashed. It contains no usable key,
but treat it as you would a database dump: it is written readable by you alone, and it should
not be committed or shared.

## 3. Import into the target

The import runs inside the target's pod, which already has the database connection, reading
the file from standard input:

```bash
kubectl -n hadron exec -i deploy/hadron -- hadron project import - \
  < my-project.hadron-export.json
```

```text
imported project my-project (schema 009_project_api_keys -> 012_example)
  projects             1
  sub_projects         2
  specs                4
  tickets              55
  ...
counts match the export
```

The import is one transaction. If it prints an error, nothing was imported; fix the cause
and run it again.

If the project has no code (its tickets have no ids such as `ABC-12`), give it one now. Tickets
are numbered in the order they were created:

```bash
kubectl -n hadron exec -i deploy/hadron -- hadron project import - --code ABC \
  < my-project.hadron-export.json
```

## 4. Verify

All of these must hold before any agent is repointed.

1. **Counts.** The import printed `counts match the export`, and its per-table lines are the
   same as the export's.
2. **The API agrees with the source.** The totals match what you noted in step 1:

   ```bash
   DST=https://hadron.example.com/api/v1/projects/my-project
   curl -fsS "$DST/tickets?per_page=1" | jq '.data.pagination.total'
   curl -fsS "$DST/tickets?per_page=1&status=in_progress" | jq '.data.pagination.total'
   ```

3. **Display ids are intact.** Pick a ticket you know and compare it on both sides:

   ```bash
   for base in "$SRC" "$DST"; do
     curl -fsS "$base/tickets/ABC-12" | jq -c '.data | {id, display_id, title, status, assigned_to}'
   done
   ```

4. **A round trip is identical** (optional, strongest check). Export the project from the
   target and compare it with the file from step 2:

   ```bash
   kubectl -n hadron exec deploy/hadron -- hadron project export my-project --out - \
     > roundtrip.json
   diff <(jq -S '.tables' my-project.hadron-export.json) <(jq -S '.tables' roundtrip.json) \
     && echo identical
   ```

   Do this before anything uses a key against the target: using a key updates its
   `last_used_at` (once a minute at most), which then shows as the one difference. The two files are identical only
   when source and target are on the same schema version. After an upgrade across versions,
   compare the counts instead: `jq .counts` of each file.

5. **An existing key works.** With a key the project already had, a request that needs the
   key succeeds against the target:

   ```bash
   curl -fsS -H "X-API-Key: $HADRON_API_KEY" "$DST/keys" | jq '.data | length'
   ```

## 5. Repoint the project's agents

Change the address, and only the address, everywhere the project is used. The project's slug
and its API keys are unchanged.

```bash
export HADRON_API_URL=https://hadron.example.com     # was https://old.example.com
export HADRON_PROJECT=my-project                     # unchanged
export HADRON_API_KEY=...                            # unchanged
hadron ignite                                        # the briefing now comes from the target
```

When some projects have moved and others have not, the address is a per-project setting.
Keep it next to each project's key, not in one shared variable.

Then create one ticket on the target and check its number follows the last one from the
source. That shows the ticket counter moved.

## 6. Mark the project as moved on the source

The project still exists on the source, and anything not yet repointed would go on writing to
it without an error. Close that door:

1. Say so where a person will see it:

   ```bash
   curl -fsS -X PATCH "$SRC" -H "X-API-Key: $HADRON_API_KEY" -H 'Content-Type: application/json' \
     -d '{"description":"MOVED on 2027-01-15 to https://hadron.example.com. This copy is read-only history; do not write here."}'
   ```

2. Revoke the project's keys on the source, so that a missed agent fails loudly with `401`
   in place of writing to the wrong instance. A project always keeps at least one key, so
   keys are revoked by rotating them and throwing the new values away:

   ```bash
   for id in $(curl -fsS -H "X-API-Key: $HADRON_API_KEY" "$SRC/keys" \
       | jq -r --arg k "$HADRON_API_KEY" '.data | sort_by(.key_prefix as $p | $k | startswith($p)) | .[].id'); do
     curl -fsS -o /dev/null -X POST -H "X-API-Key: $HADRON_API_KEY" "$SRC/keys/$id/rotate"
   done
   ```

   The key you are calling with stops working the moment it is rotated, so the loop rotates
   it last. The keys on the target are separate rows and keep working. Reading the source
   stays possible without a key.

Do not delete the project from the source until you are sure you will not go back. It costs
nothing to leave it, and it is your rollback.

## Rolling back

**Before step 5** nothing has changed on the source. If the import or a check failed:

- An import that printed an error left nothing on the target. There is nothing to undo.
- An import that succeeded but failed a check in step 4: remove the copy from the target and
  carry on using the source.

  ```bash
  curl -fsS -X DELETE -H "X-API-Key: $HADRON_API_KEY" "$DST"
  ```

  Then restart the agents you stopped in step 1. They still point at the source.

**After step 5**, work has been written to the target that the source does not have. Going
back means moving the project the other way, and that is possible only if the source runs a
version that can import (v0.2 or later). If the source is older, do not go back: fix the
problem on the target, restoring it from a backup if you must
(see [backup-restore.md](backup-restore.md)).

For that reason, take your time over step 4, and do step 6.2 only when step 5 has been
running cleanly for as long as you need to be confident.
