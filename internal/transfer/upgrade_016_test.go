package transfer

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/database"
)

const migration016 = "016_decisions"

// TestMigration016 reverses the migration on a database that holds decisions,
// one of them named by a lane log entry, and applies it again. After the
// reversal the schema is, object by object, that of a database only ever
// migrated as far as 015, the lane log has kept its entries, and the
// migration goes up again over them.
func TestMigration016(t *testing.T) {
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
	count := func(pool *pgxpool.Pool, query string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, query).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}

	// The reference: every migration before 016, and no more.
	before := newDatabase(t, false)
	ups, err := filepath.Glob(filepath.Join("migrations", "*.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(ups)
	for _, path := range ups {
		if name := filepath.Base(path); name < migration016 {
			exec(before, file(name))
		}
	}
	want := schemaSnapshot(t, before)

	pool := newDatabase(t, true)
	project := seed(t, newInstance(t, pool), "m016", "MSX")
	counts := rowCounts(t, pool)
	if counts["decisions"] == 0 || count(pool, `SELECT count(*) FROM lane_log WHERE decision_id IS NOT NULL`) == 0 {
		t.Fatalf("the seeded project has no decision, or no lane log entry that names one")
	}

	// Later migrations are reversed first, as the runner would.
	downs, err := filepath.Glob(filepath.Join("migrations", "*.down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(downs)))
	for _, path := range downs {
		if version := strings.TrimSuffix(filepath.Base(path), ".down.sql"); version >= migration016 {
			exec(pool, file(filepath.Base(path)))
			exec(pool, `DELETE FROM schema_migrations WHERE version = $1`, version)
		}
	}

	got := schemaSnapshot(t, pool)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the schema after down differs from the schema before 016:\n%s", diffLines(want, got))
	}
	// The lane log is whole, and no entry names a decision that is gone.
	if n := count(pool, `SELECT count(*) FROM lane_log`); n != counts["lane_log"] {
		t.Errorf("down left %d lane log entries, there were %d", n, counts["lane_log"])
	}
	if n := count(pool, `SELECT count(*) FROM lane_log WHERE decision_id IS NOT NULL`); n != 0 {
		t.Errorf("%d lane log entries still name a decision", n)
	}
	for _, name := range []string{"tickets", "specs", "lanes", "execution_log"} {
		if n := count(pool, `SELECT count(*) FROM `+name); n != counts[name] {
			t.Errorf("down left %d rows in %s, there were %d", n, name, counts[name])
		}
	}

	// A value written to the column while there is no decisions table names
	// nothing; going up clears it instead of failing on it.
	exec(pool, `UPDATE lane_log SET decision_id = gen_random_uuid() WHERE kind = 'decision'`)

	stdout := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull)
	err = database.Migrate(ctx, pool, "up")
	os.Stdout = stdout
	if err != nil {
		t.Fatalf("migrate up again: %v", err)
	}
	if n := count(pool, `SELECT count(*) FROM lane_log WHERE decision_id IS NOT NULL`); n != 0 {
		t.Errorf("%d lane log entries name a decision after the second up", n)
	}
	in := newInstance(t, pool)
	in.must("POST", "/api/v1/projects/"+project.Slug+"/decisions", project.Key,
		map[string]any{"key": "UP-1", "question": "Asked after the second up?", "lane_id": "MSX-L1"})
}
