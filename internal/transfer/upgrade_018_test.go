package transfer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/database"
)

const migration018 = "018_spec_run_references"

// numbers lists the specs and runs of a database as table:title-or-label:number.
func numbers(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT 'spec:' || id || ':' || number FROM specs UNION ALL SELECT 'run:' || id || ':' || number FROM agent_runs
		 UNION ALL SELECT 'seq:' || spec_seq || ':' || run_seq FROM projects`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	sort.Strings(out)
	return out
}

// TestMigration018 reverses the migration on a database in use and applies it
// again: the reversal leaves the schema of a database that only ever went as
// far as 017, and going up numbers what is there in the order it was created,
// without stamping it as updated. An insert that names no number, as the
// version before this one makes, gets the next one.
func TestMigration018(t *testing.T) {
	ctx := context.Background()
	exec := func(pool *pgxpool.Pool, sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%.80s: %v", sql, err)
		}
	}
	file := func(path string) string {
		t.Helper()
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(sql)
	}

	before := newDatabase(t, false)
	ups, _ := filepath.Glob(filepath.Join("migrations", "*.up.sql"))
	sort.Strings(ups)
	for _, path := range ups {
		if filepath.Base(path) < migration018 {
			exec(before, file(path))
		}
	}

	pool := newDatabase(t, true)
	project := seed(t, newInstance(t, pool), "m018", "MSU")
	exec(pool, `INSERT INTO specs (project_id, title, description, author) SELECT id, 'Second', 'x', 'seed' FROM projects`)
	want := numbers(t, pool)
	stamps := func() (s string) {
		if err := pool.QueryRow(ctx, `SELECT string_agg(updated_at::text, ',' ORDER BY id) FROM (
			SELECT id, updated_at FROM specs UNION ALL SELECT id, updated_at FROM agent_runs UNION ALL SELECT id, updated_at FROM projects) x`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	updated := stamps()

	downs, _ := filepath.Glob(filepath.Join("migrations", "*.down.sql"))
	sort.Sort(sort.Reverse(sort.StringSlice(downs)))
	for _, path := range downs {
		if version := strings.TrimSuffix(filepath.Base(path), ".down.sql"); version >= migration018 {
			exec(pool, file(path))
			exec(pool, `DELETE FROM schema_migrations WHERE version = $1`, version)
		}
	}
	if was, is := schemaSnapshot(t, before), schemaSnapshot(t, pool); strings.Join(was, "\n") != strings.Join(is, "\n") {
		t.Errorf("the schema after down differs from the schema before 018:\n%s", diffLines(was, is))
	}

	stdout := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull)
	err := database.Migrate(ctx, pool, "up")
	os.Stdout = stdout
	if err != nil {
		t.Fatalf("migrate up again: %v", err)
	}
	if got := numbers(t, pool); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("numbers after the second up:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := stamps(); got != updated {
		t.Error("numbering stamped rows as updated")
	}
	spec := newInstance(t, pool).must("POST", "/api/v1/projects/"+project.Slug+"/specs", project.Key,
		map[string]any{"title": "Third", "description": "x", "author": "seed"})
	if spec["display_id"] != "MSU-S3" {
		t.Errorf("the next spec is %v, want MSU-S3", spec["display_id"])
	}
}

// An export from before the numbers is numbered on import as the migration
// would have done it in place.
func TestImportNumbersSpecsAndRuns(t *testing.T) {
	doc, _ := sharedExport(t, true)
	want := numbers(t, sharedSource(t, true))
	for _, name := range []string{"specs", "agent_runs"} {
		for _, row := range doc.Table(name).Rows {
			delete(row, "number")
		}
	}
	delete(doc.Table("projects").Rows[0], "spec_seq")
	delete(doc.Table("projects").Rows[0], "run_seq")
	doc.SchemaVersion = migration017

	target := newDatabase(t, true)
	if _, err := Import(context.Background(), target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	if got := numbers(t, target); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("numbers on the target:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestNumberSpecsAndRuns(t *testing.T) {
	if err := numberSpecsAndRuns(&Document{}); err != nil {
		t.Fatalf("a document without a project: %v", err)
	}
	row := func(id, at string) Row {
		return Row{"id": json.RawMessage(`"` + id + `"`), "created_at": json.RawMessage(`"` + at + `"`)}
	}
	doc := &Document{Tables: []TableData{
		{Name: "projects", Rows: []Row{{}}},
		{Name: "specs", Rows: []Row{
			row("c", "2026-01-02T00:00:00Z"), row("b", "2026-01-01T00:00:00Z"), row("a", "2026-01-01T00:00:00Z")}},
	}}
	if err := numberSpecsAndRuns(doc); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range doc.Table("specs").Rows {
		got = append(got, string(r["number"]))
	}
	project := doc.Table("projects").Rows[0]
	if fmt.Sprint(got) != "[3 2 1]" || string(project["spec_seq"]) != "3" || string(project["run_seq"]) != "0" {
		t.Errorf("numbers %v, project %s", got, project)
	}
	for _, broken := range []Row{{"id": json.RawMessage(`"a"`)}, {"created_at": json.RawMessage(`"2026-01-01T00:00:00Z"`)}} {
		doc.Tables[1].Rows = []Row{broken}
		if err := numberSpecsAndRuns(doc); err == nil {
			t.Errorf("a damaged row was numbered: %v", broken)
		}
	}
}

// newestMigration is the schema this build runs on.
func newestMigration(t *testing.T) string {
	t.Helper()
	ups, err := filepath.Glob(filepath.Join("migrations", "*.up.sql"))
	if err != nil || len(ups) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	return strings.TrimSuffix(filepath.Base(slices.Max(ups)), ".up.sql")
}
