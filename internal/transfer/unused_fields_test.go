package transfer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/splittingatom/hadron/internal/database"
)

// TestMigration015 reverses the migration that drops review_status,
// tests_passed and git_issue_url over a database that holds a ticket, and
// applies it again.
func TestMigration015(t *testing.T) {
	ctx := context.Background()
	pool := newDatabase(t, true)
	const version = "015_drop_unused_ticket_fields"
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	// columns describes the three columns as "name type default", in name order.
	columns := func() (found []string) {
		t.Helper()
		rows, err := pool.Query(ctx,
			`SELECT column_name || ' ' || udt_name || ' ' || COALESCE(character_maximum_length::text, '-') || ' ' || COALESCE(column_default, '-')
			   FROM information_schema.columns
			  WHERE table_name = 'tickets' AND column_name IN ('review_status', 'tests_passed', 'git_issue_url')
			  ORDER BY column_name`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				t.Fatal(err)
			}
			found = append(found, c)
		}
		return found
	}
	enumExists := func() (exists bool) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'review_status')`).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		return exists
	}

	if got := columns(); len(got) != 0 || enumExists() {
		t.Fatalf("up left columns %v, enum type present = %v", got, enumExists())
	}

	var projectID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO projects (name, slug) VALUES ('M', 'm015') RETURNING id`).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO tickets (project_id, title, description) VALUES ($1, 'Kept', 'd')`, projectID)

	// Down: the columns return with the types and defaults of the first
	// migration, and the existing ticket takes the defaults.
	down, err := os.ReadFile(filepath.Join("migrations", version+".down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	exec(string(down))
	exec(`DELETE FROM schema_migrations WHERE version = $1`, version)
	want := []string{
		"git_issue_url varchar 500 -",
		"review_status review_status - 'pending'::review_status",
		"tests_passed bool - -",
	}
	got := columns()
	if len(got) != len(want) {
		t.Fatalf("down restored %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("down restored %q, want %q", got[i], want[i])
		}
	}
	var status string
	var testsPassed *bool
	var issueURL *string
	if err := pool.QueryRow(ctx,
		`SELECT review_status::text, tests_passed, git_issue_url FROM tickets WHERE title = 'Kept'`).Scan(&status, &testsPassed, &issueURL); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || testsPassed != nil || issueURL != nil {
		t.Errorf("the ticket holds %q, %v, %v after down; want pending, nil, nil", status, testsPassed, issueURL)
	}
	// Down is safe to run twice.
	exec(string(down))

	// Up again, through the migration runner: the columns and the type go and
	// the ticket stays.
	if err := database.Migrate(ctx, pool, "up"); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	if got := columns(); len(got) != 0 || enumExists() {
		t.Errorf("up left columns %v, enum type present = %v", got, enumExists())
	}
	var tickets int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM tickets`).Scan(&tickets); err != nil {
		t.Fatal(err)
	}
	if tickets != 1 {
		t.Errorf("%d tickets after down and up, want 1", tickets)
	}
}
