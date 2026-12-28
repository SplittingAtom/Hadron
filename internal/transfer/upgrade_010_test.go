package transfer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/database"
)

func TestBackfillClosedAt(t *testing.T) {
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	doc := docAt(OldestSchema)
	doc.Tables = append(doc.Tables, TableData{Name: "tickets", Rows: []Row{
		{"id": raw(`"done"`), "status": raw(`"done"`), "updated_at": raw(`"2026-03-02T10:00:00+00:00"`),
			"completed_at": raw(`"2026-03-01T10:00:00+00:00"`), "created_at": raw(`"2026-02-01T10:00:00+00:00"`)},
		{"id": raw(`"open"`), "status": raw(`"in_review"`), "updated_at": raw(`"2026-03-02T10:00:00+00:00"`)},
		{"id": raw(`"no-updated"`), "status": raw(`"done"`), "updated_at": raw(`null`),
			"completed_at": raw(`"2026-03-01T10:00:00+00:00"`)},
		{"id": raw(`"created-only"`), "status": raw(`"done"`), "created_at": raw(`"2026-02-01T10:00:00+00:00"`)},
		{"id": raw(`"already"`), "status": raw(`"done"`), "updated_at": raw(`"2026-03-02T10:00:00+00:00"`),
			"closed_at": raw(`"2026-01-01T00:00:00+00:00"`)},
		{"id": raw(`"nothing"`), "status": raw(`"done"`)},
	}})

	if err := backfillClosedAt(doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		`"done"`:         `"2026-03-02T10:00:00+00:00"`, // updated_at
		`"open"`:         `null`,                        // not closed
		`"no-updated"`:   `"2026-03-01T10:00:00+00:00"`, // completed_at
		`"created-only"`: `"2026-02-01T10:00:00+00:00"`, // created_at
		`"already"`:      `"2026-01-01T00:00:00+00:00"`, // left alone
		`"nothing"`:      `null`,
	}
	for _, row := range doc.Table("tickets").Rows {
		if got := string(row["closed_at"]); got != want[string(row["id"])] {
			t.Errorf("ticket %s: closed_at = %s, want %s", row["id"], got, want[string(row["id"])])
		}
		if _, has := row["closed_by"]; has {
			t.Errorf("ticket %s: closed_by was invented", row["id"])
		}
	}

	// An export with no tickets table is left alone.
	if err := backfillClosedAt(docAt(OldestSchema)); err != nil {
		t.Fatal(err)
	}
	if dataUpgrades["010_cancelled_and_close_fields"] == nil {
		t.Error("migration 010 backfills data, so it needs an upgrade function")
	}
}

// TestMigration010 runs the migration over a database that already holds
// tickets, and then reverses it.
func TestMigration010(t *testing.T) {
	ctx := context.Background()
	pool := newDatabase(t, true)
	const version = "010_cancelled_and_close_fields"
	run := func(direction string) {
		t.Helper()
		sql, err := os.ReadFile(filepath.Join("migrations", version+"."+direction+".sql"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", direction, err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	// Back to the schema before 010, holding one done and one open ticket.
	run("down")
	exec(`DELETE FROM schema_migrations WHERE version = $1`, version)
	var projectID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO projects (name, slug) VALUES ('M', 'm010') RETURNING id`).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	completed := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	updated := time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)
	exec(`INSERT INTO tickets (project_id, title, description, status, completed_at, updated_at)
	      VALUES ($1, 'Done', 'd', 'done', $2, $3), ($1, 'Open', 'd', 'in_review', $2, $3)`,
		projectID, completed, updated)

	if err := database.Migrate(ctx, pool, "up"); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	type row struct {
		closedAt, updatedAt *time.Time
		closedBy            *string
	}
	read := func(title string) row {
		t.Helper()
		var r row
		if err := pool.QueryRow(ctx,
			`SELECT closed_at, closed_by, updated_at FROM tickets WHERE project_id = $1 AND title = $2`,
			projectID, title).Scan(&r.closedAt, &r.closedBy, &r.updatedAt); err != nil {
			t.Fatal(err)
		}
		return r
	}
	done := read("Done")
	if done.closedAt == nil || !done.closedAt.Equal(updated) {
		t.Errorf("done ticket: closed_at = %v, want its updated_at %v", done.closedAt, updated)
	}
	if done.closedBy != nil {
		t.Errorf("done ticket: closed_by = %q, want it empty", *done.closedBy)
	}
	if !done.updatedAt.Equal(updated) {
		t.Errorf("the backfill changed updated_at to %v", done.updatedAt)
	}
	if open := read("Open"); open.closedAt != nil {
		t.Errorf("open ticket: closed_at = %v, want none", open.closedAt)
	}

	// The updated_at trigger is back on after the backfill.
	exec(`UPDATE tickets SET title = 'Done' WHERE project_id = $1 AND title = 'Done'`, projectID)
	if after := read("Done"); !after.updatedAt.After(updated) {
		t.Error("the updated_at trigger was left switched off")
	}

	// Down: a cancelled ticket returns to the backlog, and the status no
	// longer exists.
	exec(`UPDATE tickets SET status = 'cancelled', closed_at = NOW() WHERE project_id = $1 AND title = 'Open'`, projectID)
	run("down")
	var status string
	if err := pool.QueryRow(ctx,
		`SELECT status::text FROM tickets WHERE project_id = $1 AND title = 'Open'`, projectID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "backlog" {
		t.Errorf("after down a cancelled ticket is %s, want backlog", status)
	}
	if _, err := pool.Exec(ctx,
		`UPDATE tickets SET status = 'cancelled' WHERE project_id = $1`, projectID); err == nil {
		t.Error("the cancelled status survived the down migration")
	}
	var columns int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'tickets' AND column_name IN ('closed_at', 'closed_by')`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if columns != 0 {
		t.Errorf("%d close columns survived the down migration", columns)
	}

	// And up again, from the reversed schema.
	run("up")
	exec(`UPDATE tickets SET status = 'cancelled' WHERE project_id = $1 AND title = 'Open'`, projectID)
}
