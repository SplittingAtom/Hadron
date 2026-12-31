package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestImportedProjectWorks checks the moved project through the API of the
// target instance: its keys authenticate, its tickets keep their display ids
// and the ticket counter continues where it left off.
func TestImportedProjectWorks(t *testing.T) {
	doc, project := sharedExport(t, true)
	target := newDatabase(t, true)
	if _, err := Import(context.Background(), target, doc, Options{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	in := newInstance(t, target)
	base := "/api/v1/projects/" + project.Slug

	t.Run("each key keeps its MCP tools", func(t *testing.T) {
		var set string
		if err := target.QueryRow(context.Background(), `SELECT tool_set FROM project_api_keys WHERE name = 'second-key'`).Scan(&set); err != nil || set != "coordinator" {
			t.Errorf("tool_set = %q (%v), want coordinator", set, err)
		}
	})

	t.Run("the original API key authenticates", func(t *testing.T) {
		if status, _ := in.call("GET", base+"/tickets", project.Key, nil); status != 200 {
			t.Fatalf("status = %d, want 200", status)
		}
		if status, _ := in.call("GET", base+"/tickets", project.Key+"x", nil); status != 401 {
			t.Errorf("a wrong key: status = %d, want 401", status)
		}
	})

	t.Run("tickets keep their display ids, evidence and relations", func(t *testing.T) {
		ticket := in.must("GET", base+"/tickets/SHR-1", project.Key, nil)
		if ticket["title"] != "Parent" || ticket["status"] != "in_review" || ticket["assigned_to"] != "agent-1" {
			t.Errorf("SHR-1 = %v %v %v, want Parent in_review held by agent-1", ticket["title"], ticket["status"], ticket["assigned_to"])
		}
		if ticket["commit_sha"] != "0123456789abcdef0123456789abcdef01234567" {
			t.Errorf("commit_sha = %v", ticket["commit_sha"])
		}
		// The dependency moved with it: the blocked ticket still cannot be claimed.
		in.must("POST", base+"/tickets/SHR-3/transition", project.Key, map[string]any{"status": "ready"})
		if status, _ := in.call("POST", base+"/tickets/SHR-3/claim", project.Key, map[string]any{"agent_id": "a"}); status != 400 {
			t.Errorf("claim of a blocked ticket: status = %d, want 400", status)
		}
	})

	t.Run("the ticket counter continues", func(t *testing.T) {
		created := in.must("POST", base+"/tickets", project.Key, map[string]any{"title": "After the move", "description": "d"})
		if created["display_id"] != "SHR-5" {
			t.Errorf("display_id = %v, want SHR-5", created["display_id"])
		}
	})
}

// TestExportHoldsHashedKeysOnly checks the file never carries a usable key.
func TestExportHoldsHashedKeysOnly(t *testing.T) {
	doc, project := sharedExport(t, true)
	var file bytes.Buffer
	if err := Write(&file, doc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(file.String(), project.Key) {
		t.Fatal("the export contains an API key in clear")
	}
	keys := doc.Table("project_api_keys")
	if len(keys.Rows) != 2 {
		t.Fatalf("exported %d keys, want 2", len(keys.Rows))
	}
	for _, row := range keys.Rows {
		var hash string
		json.Unmarshal(row["key_hash"], &hash)
		if !strings.HasPrefix(hash, "$2") {
			t.Errorf("key_hash %q is not a bcrypt hash", hash)
		}
	}
}

func TestExportUnknownProject(t *testing.T) {
	_, err := Export(context.Background(), newDatabase(t, true), "no-such-project")
	if err == nil || !strings.Contains(err.Error(), `no project with slug "no-such-project"`) {
		t.Fatalf("err = %v, want it to name the missing slug", err)
	}
}

// TestExportIsScopedToTheProject checks that a second project on the same
// instance contributes nothing to the export.
func TestExportIsScopedToTheProject(t *testing.T) {
	ctx := context.Background()
	source := newDatabase(t, true)
	in := newInstance(t, source)
	seed(t, in, "wanted", "WNT")
	alone, err := Export(ctx, source, "wanted")
	if err != nil {
		t.Fatal(err)
	}
	seed(t, in, "other", "OTH")
	beside, err := Export(ctx, source, "wanted")
	if err != nil {
		t.Fatal(err)
	}
	if same, diff := Equal(alone, beside); !same {
		t.Fatalf("another project changed the export: %s", diff)
	}
}

// TestExportWarnsAboutCrossProjectRows covers a dependency whose other end is
// in another project: it cannot move, and the export says so.
func TestExportWarnsAboutCrossProjectRows(t *testing.T) {
	ctx := context.Background()
	source := newDatabase(t, true)
	in := newInstance(t, source)
	seed(t, in, "left", "LFT")
	seed(t, in, "right", "RGT")
	if _, err := source.Exec(ctx,
		`INSERT INTO ticket_dependencies (blocker_id, blocked_id)
		 SELECT a.id, b.id FROM tickets a, tickets b WHERE a.display_id = 'LFT-1' AND b.display_id = 'RGT-1'`); err != nil {
		t.Fatal(err)
	}
	doc, err := Export(ctx, source, "left")
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Warnings) != 1 || !strings.Contains(doc.Warnings[0], "ticket_dependencies") {
		t.Fatalf("warnings = %v, want one about ticket_dependencies", doc.Warnings)
	}
	// And the export still imports: the cross-project row was left out.
	if _, err := Import(ctx, newDatabase(t, true), doc, Options{}); err != nil {
		t.Fatalf("import: %v", err)
	}
}

// TestImportRefusals covers every way an import is refused, and that a refused
// or failed import leaves the target exactly as it was.
func TestImportRefusals(t *testing.T) {
	ctx := context.Background()

	unchanged := func(t *testing.T, target *pgxpool.Pool, doc *Document, opts Options, want string) {
		t.Helper()
		before := rowCounts(t, target)
		_, err := Import(ctx, target, doc, opts)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want it to contain %q", err, want)
		}
		after := rowCounts(t, target)
		for name, n := range before {
			if after[name] != n {
				t.Errorf("%s has %d rows after the refused import, had %d", name, after[name], n)
			}
		}
	}

	t.Run("a slug that already exists", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		target := newDatabase(t, true)
		in := newInstance(t, target)
		in.must("POST", "/api/v1/projects", "", map[string]any{"name": "Already here", "slug": sharedSlug, "code": "OTHER"})
		unchanged(t, target, doc, Options{}, `already has a project with slug "shared"`)
	})

	t.Run("a code that already exists", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		target := newDatabase(t, true)
		in := newInstance(t, target)
		in.must("POST", "/api/v1/projects", "", map[string]any{"name": "Has the code", "slug": "holder", "code": sharedCode})
		unchanged(t, target, doc, Options{}, `already has a project with code "SHR"`)
	})

	t.Run("the same project twice", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		target := newDatabase(t, true)
		if _, err := Import(ctx, target, doc, Options{}); err != nil {
			t.Fatal(err)
		}
		unchanged(t, target, doc, Options{}, "already has a project")
	})

	t.Run("a failure in the last table leaves nothing behind", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		// The last table to be inserted; by then every other table is written.
		last := doc.Table(tables[len(tables)-1].Name)
		last.Rows[0]["id"] = json.RawMessage(`null`) // violates NOT NULL
		target := newDatabase(t, true)
		unchanged(t, target, doc, Options{}, "nothing was imported")
		var n int
		target.QueryRow(ctx, `SELECT count(*) FROM projects`).Scan(&n)
		if n != 0 {
			t.Errorf("%d projects remain after the failed import", n)
		}
	})

	t.Run("a target with pending migrations", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		unchanged(t, emptySchema(t), doc, Options{}, "pending migrations")
	})

	t.Run("an export from a newer schema than the target", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		doc.SchemaVersion = "999_from_the_future"
		unchanged(t, newDatabase(t, true), doc, Options{}, "newer than this database")
	})

	t.Run("an export older than v0.1.0", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		doc.SchemaVersion = "005_completion_evidence"
		unchanged(t, newDatabase(t, true), doc, Options{}, "oldest supported")
	})

	t.Run("a table this version does not know", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		doc.Tables = append(doc.Tables, TableData{Name: "from_the_future", Rows: []Row{{"id": json.RawMessage(`"x"`)}}})
		doc.Counts["from_the_future"] = 1
		unchanged(t, newDatabase(t, true), doc, Options{}, `table "from_the_future"`)
	})

	t.Run("a file that is not an export", func(t *testing.T) {
		if _, err := Read(strings.NewReader(`{"format":"something-else"}`)); err == nil {
			t.Fatal("Read accepted a file that is not an export")
		}
		if _, err := Read(strings.NewReader(`not json`)); err == nil {
			t.Fatal("Read accepted a file that is not JSON")
		}
	})

	t.Run("a file whose counts do not match its rows", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		tickets := doc.Table("tickets")
		tickets.Rows = tickets.Rows[:1]
		unchanged(t, newDatabase(t, true), doc, Options{}, "export is damaged")
	})

	t.Run("rows with different columns", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		delete(doc.Table("tickets").Rows[1], "title")
		unchanged(t, newDatabase(t, true), doc, Options{}, "export is damaged")
	})
}

// emptySchema returns a database with the tables created but the newest
// migration marked as not applied.
func emptySchema(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := newDatabase(t, true)
	if _, err := pool.Exec(context.Background(),
		`DELETE FROM schema_migrations WHERE version = (SELECT max(version) FROM schema_migrations)`); err != nil {
		t.Fatal(err)
	}
	return pool
}

// TestSchemaDifferences covers the two ways a target schema can differ from
// the export without a data upgrade: a column the target has added, and a
// column the target has dropped.
func TestSchemaDifferences(t *testing.T) {
	ctx := context.Background()
	doc, project := sharedExport(t, true)

	// As if the export predates the attempts column: its default applies.
	// As if the target had dropped a column the export still carries.
	for _, row := range doc.Table("tickets").Rows {
		delete(row, "attempts")
		row["removed_long_ago"] = json.RawMessage(`"value"`)
	}
	target := newDatabase(t, true)
	result, err := Import(ctx, target, doc, Options{})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if len(result.Dropped) != 1 || result.Dropped[0] != "tickets.removed_long_ago" {
		t.Errorf("dropped = %v, want [tickets.removed_long_ago]", result.Dropped)
	}
	var nulls int
	target.QueryRow(ctx, `SELECT count(*) FROM tickets WHERE attempts IS DISTINCT FROM 0`).Scan(&nulls)
	if nulls != 0 {
		t.Errorf("%d tickets did not get the default for a column missing from the export", nulls)
	}
	if status, _ := newInstance(t, target).call("GET", "/api/v1/projects/"+project.Slug+"/tickets/SHR-1", project.Key, nil); status != 200 {
		t.Errorf("imported ticket is not readable: status %d", status)
	}
}

// TestAssignCode covers F8: a project created without a code has tickets with
// no display ids; the importer can give it a code and number them.
func TestAssignCode(t *testing.T) {
	ctx := context.Background()

	t.Run("numbers tickets in creation order and sets the counter", func(t *testing.T) {
		doc, project := sharedExport(t, false)
		if doc.Project.Code != nil {
			t.Fatalf("seed has code %q, want none", *doc.Project.Code)
		}
		target := newDatabase(t, true)
		result, err := Import(ctx, target, doc, Options{Code: "NCD"})
		if err != nil {
			t.Fatalf("import: %v", err)
		}
		if result.Project.Code == nil || *result.Project.Code != "NCD" {
			t.Errorf("project code = %v, want NCD", result.Project.Code)
		}

		rows, err := target.Query(ctx, `SELECT title, display_id FROM tickets ORDER BY created_at, id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		want := []string{"Parent", "Child", "Blocked by the child", "Related"}
		for i := 0; rows.Next(); i++ {
			var title, display string
			if err := rows.Scan(&title, &display); err != nil {
				t.Fatal(err)
			}
			if title != want[i] || display != "NCD-"+string(rune('1'+i)) {
				t.Errorf("ticket %d = %q %q, want %q NCD-%d", i, title, display, want[i], i+1)
			}
		}

		in := newInstance(t, target)
		created := in.must("POST", "/api/v1/projects/"+project.Slug+"/tickets", project.Key,
			map[string]any{"title": "Next", "description": "d"})
		if created["display_id"] != "NCD-5" {
			t.Errorf("next ticket = %v, want NCD-5", created["display_id"])
		}
	})

	t.Run("is refused for a project that has a code", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		_, err := Import(ctx, newDatabase(t, true), doc, Options{Code: "NEW"})
		if err == nil || !strings.Contains(err.Error(), "already has code") {
			t.Fatalf("err = %v, want a refusal", err)
		}
	})

	t.Run("refuses a malformed code", func(t *testing.T) {
		doc, _ := sharedExport(t, false)
		target := newDatabase(t, true)
		for _, code := range []string{"lower", "1ABC", "A", "WAYTOOLONGCODE", "A-B"} {
			if _, err := Import(ctx, target, doc, Options{Code: code}); err == nil {
				t.Errorf("code %q was accepted", code)
			}
		}
	})
}

var update = flag.Bool("update", false, "rewrite the fixtures in testdata/")

// TestImportV010Fixture imports an export written by v0.1.0 (schema 009). The
// file is fixed: it is never regenerated when the schema moves, so this test
// keeps proving that a project still on a v0.1.0 instance can be moved to the
// current schema, for as long as any project remains there.
func TestImportV010Fixture(t *testing.T) {
	path := filepath.Join("internal", "transfer", "testdata", "export-v0.1.0-schema-009.json")

	if *update {
		source := newDatabase(t, true)
		seed(t, newInstance(t, source), "fixture", "FIX")
		doc, err := Export(context.Background(), source, "fixture")
		if err != nil {
			t.Fatal(err)
		}
		if doc.SchemaVersion != OldestSchema {
			t.Fatalf("refusing to rewrite the v0.1.0 fixture from schema %s", doc.SchemaVersion)
		}
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := Write(file, doc); err != nil {
			t.Fatal(err)
		}
	}

	file, err := os.Open(path)
	if err != nil {
		if adminDSN == "" {
			t.Skip("HADRON_TEST_DATABASE_URL not set")
		}
		t.Fatalf("open fixture: %v", err)
	}
	defer file.Close()
	doc, err := Read(file)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if doc.SchemaVersion != OldestSchema {
		t.Fatalf("fixture is from schema %s, want %s", doc.SchemaVersion, OldestSchema)
	}
	want := map[string]int{}
	for name, n := range doc.Counts {
		want[name] = n
	}

	target := newDatabase(t, true)
	result, err := Import(context.Background(), target, doc, Options{})
	if err != nil {
		t.Fatalf("import the v0.1.0 fixture: %v", err)
	}
	for name, n := range want {
		if result.Counts[name] != n {
			t.Errorf("%s: imported %d rows, the fixture holds %d", name, result.Counts[name], n)
		}
	}
	if result.FromSchema != OldestSchema {
		t.Errorf("FromSchema = %s", result.FromSchema)
	}

	// The moved project is usable: a ticket is readable by display id.
	var title string
	if err := target.QueryRow(context.Background(),
		`SELECT title FROM tickets WHERE display_id = 'FIX-1'`).Scan(&title); err != nil || title != "Parent" {
		t.Errorf("FIX-1 = %q, %v", title, err)
	}

	// Every column the fixture carries still exists, the three unused ticket
	// columns included: they are no longer read, and are dropped only in the
	// release after v0.2. Nothing is left out.
	if len(result.Dropped) != 0 {
		t.Errorf("dropped = %v, want none", result.Dropped)
	}

	// The fixture's keys predate key roles (migration 011). They arrive as
	// agent keys with no label and no expiry, and the core MCP tools.
	var keys, plain int
	if err := target.QueryRow(context.Background(),
		`SELECT COUNT(*), COUNT(*) FILTER (WHERE role = 'agent' AND agent_id IS NULL AND expires_at IS NULL AND tool_set = 'core')
		   FROM project_api_keys`).Scan(&keys, &plain); err != nil {
		t.Fatal(err)
	}
	if keys == 0 || plain != keys {
		t.Errorf("%d of %d imported keys are plain agent keys, want all", plain, keys)
	}
}

// TestDatabaseFailures covers a database that cannot be used at all.
func TestDatabaseFailures(t *testing.T) {
	ctx := context.Background()
	doc, _ := sharedExport(t, true)

	t.Run("export from a database that was never migrated", func(t *testing.T) {
		if _, err := Export(ctx, newDatabase(t, false), sharedSlug); err == nil ||
			!strings.Contains(err.Error(), "read schema version") {
			t.Fatalf("err = %v", err)
		}
	})

	closed := newDatabase(t, true)
	closed.Close()
	t.Run("export from an unreachable database", func(t *testing.T) {
		if _, err := Export(ctx, closed, sharedSlug); err == nil {
			t.Fatal("no error")
		}
	})
	t.Run("import into an unreachable database", func(t *testing.T) {
		if _, err := Import(ctx, closed, doc, Options{}); err == nil ||
			!strings.Contains(err.Error(), "check the target schema") {
			t.Fatalf("err = %v", err)
		}
	})
}

// An export from schema 009 with both closed and open tickets imports: the
// closed_at the upgrade gives a done ticket must not leave the other rows a
// column short. (The fixture has no done ticket, and the first two projects
// moved with one failed here: "tickets row 3 has 37 columns, the first row
// has 38".)
func TestImportV010WithClosedAndOpenTickets(t *testing.T) {
	file, err := os.Open(filepath.Join("internal", "transfer", "testdata", "export-v0.1.0-schema-009.json"))
	if err != nil {
		if adminDSN == "" {
			t.Skip("HADRON_TEST_DATABASE_URL not set")
		}
		t.Fatalf("open fixture: %v", err)
	}
	defer file.Close()
	doc, err := Read(file)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	rows := doc.Table("tickets").Rows
	if len(rows) < 2 {
		t.Fatalf("the fixture has %d tickets, want at least 2", len(rows))
	}
	rows[1]["status"] = json.RawMessage(`"done"`)

	target := newDatabase(t, true)
	if _, err := Import(context.Background(), target, doc, Options{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	var closed, open int
	if err := target.QueryRow(context.Background(),
		`SELECT COUNT(*) FILTER (WHERE closed_at IS NOT NULL), COUNT(*) FILTER (WHERE closed_at IS NULL) FROM tickets`).Scan(&closed, &open); err != nil {
		t.Fatal(err)
	}
	if closed != 1 || open != len(rows)-1 {
		t.Errorf("closed_at set on %d tickets and null on %d, want 1 and %d", closed, open, len(rows)-1)
	}
}

// A member's id belongs to one Catalyst, so members stay behind, and the export
// says so.
func TestExportLeavesMembersOutAndSaysSo(t *testing.T) {
	ctx := context.Background()
	source, target := newDatabase(t, true), newDatabase(t, true)
	seed(t, newInstance(t, source), "left", "LFT")
	if _, err := source.Exec(ctx, `INSERT INTO project_members (project_id, kind, principal_id, role)
		SELECT id, 'person', gen_random_uuid(), 'admin' FROM projects WHERE slug = 'left'`); err != nil {
		t.Fatal(err)
	}
	doc, err := Export(ctx, source, "left")
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Warnings) != 1 || !strings.Contains(doc.Warnings[0], "1 member(s) are not exported") {
		t.Fatalf("warnings = %v, want one about members", doc.Warnings)
	}
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := target.QueryRow(ctx, `SELECT count(*) FROM project_members`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d members arrived, %v", n, err)
	}
}

// A personal key belongs to somebody in one Catalyst, so it stays behind too.
func TestExportLeavesPersonalKeysOutAndSaysSo(t *testing.T) {
	ctx := context.Background()
	source, target := newDatabase(t, true), newDatabase(t, true)
	seed(t, newInstance(t, source), "mine", "MNE")
	if _, err := source.Exec(ctx, `WITH u AS (INSERT INTO users (id, email) VALUES (gen_random_uuid(), 'ada@example.com') RETURNING id)
		INSERT INTO project_api_keys (project_id, name, key_prefix, key_hash, owner_id, expires_at)
		SELECT p.id, 'laptop', 'hdn_proj_personal', 'x', u.id, NOW() + INTERVAL '1 day' FROM projects p, u WHERE p.slug = 'mine'`); err != nil {
		t.Fatal(err)
	}
	doc, err := Export(ctx, source, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Warnings) != 1 || !strings.Contains(doc.Warnings[0], "1 personal API key(s) are not exported") {
		t.Fatalf("warnings = %v, want one about personal keys", doc.Warnings)
	}
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	var own, personal int
	if err := target.QueryRow(ctx, `SELECT count(*) FILTER (WHERE owner_id IS NULL), count(owner_id) FROM project_api_keys`).Scan(&own, &personal); err != nil || own != doc.Counts["project_api_keys"] || personal != 0 {
		t.Errorf("%d of the project's keys and %d personal ones arrived, %v", own, personal, err)
	}
}

// ac-4 of HDN-150: a project that moves keeps the names in its records, and the
// target need not know the people.
func TestMovedRecordsKeepTheirPeople(t *testing.T) {
	ctx := context.Background()
	source, target := newDatabase(t, true), newDatabase(t, true)
	seed(t, newInstance(t, source), "mine", "MNE")
	if _, err := source.Exec(ctx, `INSERT INTO project_memories (project_id, body, author, author_id)
		SELECT id, 'named', 'scout for Ada', '11111111-2222-4333-8444-555555555555' FROM projects WHERE slug = 'mine'`); err != nil {
		t.Fatal(err)
	}
	doc, err := Export(ctx, source, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	var author, id string
	if err := target.QueryRow(ctx, `SELECT author, author_id::text FROM project_memories WHERE body = 'named'`).Scan(&author, &id); err != nil {
		t.Fatal(err)
	}
	if author != "scout for Ada" || !strings.HasPrefix(id, "11111111") {
		t.Errorf("arrived as %q, %s", author, id)
	}
}

// A key that a provisioning key made moves with its project, as the project's
// own: the provisioning key is the instance's and stays.
func TestAProvisionedKeyMovesWithoutItsMaker(t *testing.T) {
	ctx := context.Background()
	source, target := newDatabase(t, true), newDatabase(t, true)
	seed(t, newInstance(t, source), "mine", "MNE")
	if _, err := source.Exec(ctx, `WITH v AS (INSERT INTO provisioning_keys (name, key_prefix, key_hash, expires_at) VALUES ('workspaces', 'hdn_prov_a', 'x', NOW() + INTERVAL '1 day') RETURNING id)
		INSERT INTO project_api_keys (project_id, name, key_prefix, key_hash, provisioned_by)
		SELECT p.id, 'provisioned', 'hdn_proj_made', 'x', v.id FROM projects p, v WHERE p.slug = 'mine'`); err != nil {
		t.Fatal(err)
	}
	doc, err := Export(ctx, source, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	var arrived int
	if err := target.QueryRow(ctx, `SELECT COUNT(*) FROM project_api_keys WHERE key_prefix = 'hdn_proj_made' AND provisioned_by IS NULL`).Scan(&arrived); err != nil || arrived != 1 {
		t.Errorf("%d arrived, %v", arrived, err)
	}
}
