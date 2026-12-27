package transfer

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/database"
)

// TestDeletedRowsMove: a soft-deleted ticket and spec are exported and
// imported like any other row, and are still deleted on the other side.
func TestDeletedRowsMove(t *testing.T) {
	ctx := context.Background()
	source := newDatabase(t, true)
	target := newDatabase(t, true)
	in := newInstance(t, source)
	project := seed(t, in, "softdel", "SDL")
	base := "/api/v1/projects/" + project.Slug

	spec := in.must("POST", base+"/specs", project.Key, map[string]any{"title": "Dropped spec", "description": "d", "author": "seed"})
	specID := spec["id"].(string)
	in.must("DELETE", base+"/tickets/SDL-4?agent_id=mover", project.Key, nil)
	in.must("DELETE", base+"/specs/"+specID, project.Key, nil)

	first, err := Export(ctx, source, project.Slug)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if got := first.Counts["tickets"]; got != project.Tickets {
		t.Fatalf("the export holds %d tickets, want all %d with the deleted one", got, project.Tickets)
	}
	if got := first.Counts["specs"]; got != 2 {
		t.Fatalf("the export holds %d specs, want 2 with the deleted one", got)
	}
	if _, err := Import(ctx, target, first, Options{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	second, err := Export(ctx, target, project.Slug)
	if err != nil {
		t.Fatalf("export from target: %v", err)
	}
	if same, diff := Equal(first, second); !same {
		t.Fatalf("the export of the imported project differs from the original: %s", diff)
	}

	// The marker is the same on both sides, to the microsecond.
	read := func(sql string, arg any) (at *time.Time, by *string) {
		t.Helper()
		var sourceAt *time.Time
		var sourceBy *string
		if err := source.QueryRow(ctx, sql, arg).Scan(&sourceAt, &sourceBy); err != nil {
			t.Fatal(err)
		}
		if err := target.QueryRow(ctx, sql, arg).Scan(&at, &by); err != nil {
			t.Fatal(err)
		}
		if at == nil || sourceAt == nil || !at.Equal(*sourceAt) {
			t.Errorf("%s: deleted_at is %v on the target and %v on the source", sql, at, sourceAt)
		}
		return at, by
	}
	if _, by := read(`SELECT deleted_at, deleted_by FROM tickets WHERE display_id = $1`, "SDL-4"); by == nil || *by != "mover" {
		t.Errorf("the ticket's deleted_by = %v, want mover", by)
	}
	if _, by := read(`SELECT deleted_at, deleted_by FROM specs WHERE id = $1`, specID); by == nil || *by != "default" {
		t.Errorf("the spec's deleted_by = %v, want default, the name of the key", by)
	}

	// The target's API treats them as deleted, and does not reuse the number.
	moved := newInstance(t, target)
	if ticket := moved.must("GET", base+"/tickets/SDL-4", project.Key, nil); ticket["deleted_at"] == nil {
		t.Error("SDL-4 is not deleted on the target")
	}
	list := moved.must("GET", base+"/tickets", project.Key, nil)
	if n := len(list["items"].([]any)); n != project.Tickets-1 {
		t.Errorf("the target lists %d tickets, want %d", n, project.Tickets-1)
	}
	if status, _ := moved.call("PATCH", base+"/specs/"+specID, project.Key, map[string]any{"title": "x"}); status != 409 {
		t.Errorf("patch of the deleted spec on the target: status %d, want 409", status)
	}
	created := moved.must("POST", base+"/tickets", project.Key, map[string]any{"title": "After the move", "description": "d"})
	if created["display_id"] != "SDL-5" {
		t.Errorf("display_id = %v, want SDL-5", created["display_id"])
	}
}

// TestMigration012 reverses the migration over a database that holds a
// soft-deleted ticket and spec, and applies it again.
func TestMigration012(t *testing.T) {
	ctx := context.Background()
	pool := newDatabase(t, true)
	const version = "012_soft_delete"
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	columns := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx,
			`SELECT COUNT(*) FROM information_schema.columns
			  WHERE table_name IN ('tickets', 'specs') AND column_name IN ('deleted_at', 'deleted_by')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	rows := func() (tickets, specs int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM tickets), (SELECT COUNT(*) FROM specs)`).Scan(&tickets, &specs); err != nil {
			t.Fatal(err)
		}
		return tickets, specs
	}

	var projectID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO projects (name, slug) VALUES ('M', 'm012') RETURNING id`).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO tickets (project_id, title, description, deleted_at, deleted_by)
	      VALUES ($1, 'Deleted', 'd', NOW(), 'someone'), ($1, 'Live', 'd', NULL, NULL)`, projectID)
	exec(`INSERT INTO specs (project_id, title, description, author, deleted_at)
	      VALUES ($1, 'Deleted spec', 'd', 'a', NOW())`, projectID)
	if n := columns(); n != 4 {
		t.Fatalf("up left %d of the 4 soft-delete columns", n)
	}

	// Down: the columns go and every row stays.
	down, err := os.ReadFile(filepath.Join("migrations", version+".down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	exec(string(down))
	exec(`DELETE FROM schema_migrations WHERE version = $1`, version)
	if n := columns(); n != 0 {
		t.Errorf("down left %d soft-delete columns", n)
	}
	if tickets, specs := rows(); tickets != 2 || specs != 1 {
		t.Errorf("down left %d tickets and %d specs, want 2 and 1", tickets, specs)
	}

	// Up again, through the migration runner: the columns return and nothing
	// is marked as deleted.
	if err := database.Migrate(ctx, pool, "up"); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	if n := columns(); n != 4 {
		t.Errorf("up restored %d of the 4 soft-delete columns", n)
	}
	var marked int
	if err := pool.QueryRow(ctx,
		`SELECT (SELECT COUNT(*) FROM tickets WHERE deleted_at IS NOT NULL) + (SELECT COUNT(*) FROM specs WHERE deleted_at IS NOT NULL)`).Scan(&marked); err != nil {
		t.Fatal(err)
	}
	if marked != 0 {
		t.Errorf("%d rows are marked deleted after down and up, want 0", marked)
	}
}
