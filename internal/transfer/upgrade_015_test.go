package transfer

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

const migration015 = "015_lanes_waves_runs_events"

// schemaSnapshot lists everything in the public schema that a migration can
// add: columns, indexes, constraints, triggers and functions, one line each.
func schemaSnapshot(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, _ := pool.Query(context.Background(), `
		SELECT 'column ' || table_name || '.' || column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '')
		  FROM information_schema.columns WHERE table_schema = 'public' AND table_name <> 'schema_migrations'
		UNION ALL
		SELECT 'index ' || indexdef FROM pg_indexes WHERE schemaname = 'public' AND tablename <> 'schema_migrations'
		UNION ALL
		SELECT 'constraint ' || conrelid::regclass || ' ' || conname || ' ' || pg_get_constraintdef(oid)
		  FROM pg_constraint WHERE connamespace = 'public'::regnamespace AND conrelid::regclass::text <> 'schema_migrations'
		UNION ALL
		SELECT 'trigger ' || tgrelid::regclass || ' ' || tgname FROM pg_trigger WHERE NOT tgisinternal
		UNION ALL
		SELECT 'function ' || proname FROM pg_proc WHERE pronamespace = 'public'::regnamespace`)
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	sort.Strings(lines)
	return lines
}

// TestMigration015 applies the migration to a database that holds a project
// in use, fills the new tables, reverses it and applies it again. The schema
// after the reversal is compared, object by object, with a database that was
// only ever migrated as far as 014: the down migration drops everything the
// up created and nothing else.
func TestMigration015(t *testing.T) {
	ctx := context.Background()
	exec := func(pool *pgxpool.Pool, sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%.80s: %v", sql, err)
		}
	}
	file := func(name string) string {
		t.Helper()
		sql, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(sql)
	}

	// The reference: every migration before 015, and no more.
	before := newDatabase(t, false)
	ups, err := filepath.Glob(filepath.Join("migrations", "*.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(ups)
	for _, path := range ups {
		if name := filepath.Base(path); name < migration015 {
			exec(before, file(name))
		}
	}
	want := schemaSnapshot(t, before)

	// A database in use, with rows in every new table.
	pool := newDatabase(t, true)
	project := seed(t, newInstance(t, pool), "m015", "MIG")
	counts, content := rowCounts(t, pool), ticketContent(t, pool)
	for _, name := range []string{"lanes", "waves", "wave_tickets", "lane_log", "agent_runs", "ticket_events"} {
		if counts[name] == 0 {
			t.Fatalf("the seeded project has no rows in %s", name)
		}
	}
	// Later migrations are reversed first, as the runner would.
	downs, err := filepath.Glob(filepath.Join("migrations", "*.down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(downs)))
	for _, path := range downs {
		if version := strings.TrimSuffix(filepath.Base(path), ".down.sql"); version >= migration015 {
			exec(pool, file(filepath.Base(path)))
			exec(pool, `DELETE FROM schema_migrations WHERE version = $1`, version)
		}
	}

	got := schemaSnapshot(t, pool)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the schema after down differs from the schema before 015:\n%s", diffLines(want, got))
	}
	// What was there before is all still there.
	for _, name := range []string{"projects", "specs", "tickets", "execution_log", "ticket_dependencies", "project_api_keys"} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != counts[name] {
			t.Errorf("down left %d rows in %s, there were %d", n, name, counts[name])
		}
	}
	// The content of the tickets too. Not through the API: this build reads
	// columns that later migrations add, and the build that belongs to the
	// older schema is not here to ask.
	if got := ticketContent(t, pool); got != content {
		t.Errorf("the tickets changed on the way down:\n%s\nthey were\n%s", got, content)
	}

	// Up again, through the migration runner, on the database that still
	// holds its tickets.
	stdout := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull)
	err = database.Migrate(ctx, pool, "up")
	os.Stdout = stdout
	if err != nil {
		t.Fatalf("migrate up again: %v", err)
	}
	if status, _ := newInstance(t, pool).call("GET", "/api/v1/projects/"+project.Slug+"/tickets/MIG-1", project.Key, nil); status != 200 {
		t.Errorf("after down and up a ticket is not readable: status %d", status)
	}
	var projectID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM projects WHERE slug = $1`, project.Slug).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	lane := &models.Lane{Name: "After the second up"}
	if err := repository.NewLaneRepo(pool).Create(ctx, projectID, lane); err != nil {
		t.Fatalf("create a lane after the second up: %v", err)
	}
	if lane.DisplayID != "MIG-L1" {
		t.Errorf("the first lane after the second up is %s, want MIG-L1", lane.DisplayID)
	}
}

// ticketContent is what the tickets say, in the columns every schema has.
func ticketContent(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var content string
	if err := pool.QueryRow(context.Background(), `SELECT string_agg(concat_ws('|', id, display_id, title, description, status,
		acceptance_criteria, criteria_results, cost, completion_summary), E'\n' ORDER BY id) FROM tickets`).Scan(&content); err != nil {
		t.Fatal(err)
	}
	return content
}

// diffLines lists the lines only one of the two sorted lists holds.
func diffLines(want, got []string) string {
	in := func(list []string) map[string]bool {
		m := map[string]bool{}
		for _, l := range list {
			m[l] = true
		}
		return m
	}
	wantSet, gotSet := in(want), in(got)
	var out []string
	for _, l := range want {
		if !gotSet[l] {
			out = append(out, "- "+l)
		}
	}
	for _, l := range got {
		if !wantSet[l] {
			out = append(out, "+ "+l)
		}
	}
	return strings.Join(out, "\n")
}

// TestImportedOldProjectCanUseLanes imports the v0.1.0 fixture, which was
// written before lanes existed: the project arrives with none and numbers its
// first lane 1.
func TestImportedOldProjectCanUseLanes(t *testing.T) {
	ctx := context.Background()
	if adminDSN == "" {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping project move test")
	}
	file, err := os.Open(filepath.Join("internal", "transfer", "testdata", "export-v0.1.0-schema-009.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	doc, err := Read(file)
	if err != nil {
		t.Fatal(err)
	}
	target := newDatabase(t, true)
	result, err := Import(ctx, target, doc, Options{})
	if err != nil {
		t.Fatalf("import the v0.1.0 fixture: %v", err)
	}
	for _, name := range []string{"lanes", "waves", "wave_tickets", "lane_log", "agent_runs", "ticket_events"} {
		if result.Counts[name] != 0 {
			t.Errorf("imported %d rows into %s from an export that has no such table", result.Counts[name], name)
		}
	}

	projectID := uuid.MustParse(result.Project.ID)
	lane := &models.Lane{Name: "First lane of a moved project"}
	if err := repository.NewLaneRepo(target).Create(ctx, projectID, lane); err != nil {
		t.Fatalf("create a lane in the imported project: %v", err)
	}
	if lane.Number != 1 || lane.DisplayID != *result.Project.Code+"-L1" {
		t.Errorf("the first lane is %d %q", lane.Number, lane.DisplayID)
	}
}
