package transfer

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// seedBenchmarks gives a project two benchmarks, four runs of them of which one
// is voided, a baseline that was replaced, and changes with and without an
// approval. It fills every column of the tables.
func seedBenchmarks(in *instance, base, key string) {
	in.t.Helper()
	for _, b := range []map[string]any{{"key": "read", "kind": "timed"}, {"key": "size", "kind": "exact"}} {
		b["name"], b["area"], b["unit"], b["better"], b["how"] = "Name", "API", "ms", "lower", "bench.sh"
		b["target"], b["reason"], b["approved_by"] = 20, "quick enough", "Ada"
		in.must("POST", base+"/benchmarks", key, b)
	}
	var run map[string]any
	for day := 1; day <= 4; day++ {
		measured := map[string]any{"value": 30 - day, "samples": 20, "low": 10, "high": 61.25}
		run = in.must("POST", base+"/benchmark-runs", key, map[string]any{
			"run_key": fmt.Sprint("job-", day), "environment": "production", "version": "abc1234", "note": "after a deployment",
			"measured_at": fmt.Sprintf("2026-01-%02dT09:00:00Z", day),
			"results": []map[string]any{
				{"key": "read", "method": 1, "first": measured, "second": measured, "data_size": map[string]any{"count": 1151, "of": "tickets"}},
				{"key": "size", "method": 1, "error": "no build"}}})
	}
	in.must("PATCH", base+"/benchmarks/read", key, map[string]any{"target": 15, "reason": "we can do better"})
	in.must("POST", base+"/benchmarks/read/baseline", key, map[string]any{"run_id": run["id"], "reason": "faster"})
	in.must("POST", base+"/benchmark-runs/"+run["id"].(string)+"/void", key, map[string]any{"reason": "another test ran", "approved_by": "Ada"})
}

var benchmarkTables = []string{"benchmarks", "benchmark_runs", "benchmark_results", "benchmark_baselines", "benchmark_changes"}

// benchmarkRows is everything in a table, to the last column.
func benchmarkRows(table string) string {
	return `SELECT string_agg(to_jsonb(b)::text, E'\n' ORDER BY to_jsonb(b)::text) FROM ` + table + ` b`
}

// The migration can be reversed and run again over benchmarks in use. Down
// leaves the schema as 035 had it.
func TestMigration036(t *testing.T) {
	ctx := context.Background()
	pool := newDatabase(t, true)
	in := newInstance(t, pool)
	project := seed(t, in, "measured", "MSR")
	run := func(direction string) {
		t.Helper()
		sql, err := os.ReadFile(filepath.Join("migrations", "036_benchmarks"+direction))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", direction, err)
		}
	}
	schema := strings.Join(schemaSnapshot(t, pool), "\n")
	run(".down.sql")
	if got := strings.Join(schemaSnapshot(t, pool), "\n"); strings.Contains(got, "benchmark") {
		t.Error("down left something of benchmarks")
	}
	in.must("GET", "/api/v1/projects/measured", project.Key, nil)
	run(".up.sql")
	if got := strings.Join(schemaSnapshot(t, pool), "\n"); got != schema {
		t.Error("the schema after down and up is not what it was")
	}
	seedBenchmarks(in, "/api/v1/projects/measured", project.Key)
}

// Benchmarks move with their runs, results, baselines and changes, and the
// target goes on numbering them.
func TestBenchmarksMove(t *testing.T) {
	ctx := context.Background()
	source, target := newDatabase(t, true), newDatabase(t, true)
	project := seed(t, newInstance(t, source), "measured", "MSR")
	doc, err := Export(ctx, source, "measured")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	for _, table := range benchmarkTables {
		if was, is := text(t, source, benchmarkRows(table)), text(t, target, benchmarkRows(table)); was != is || was == "" {
			t.Errorf("%s:\n%s\nbecame:\n%s", table, was, is)
		}
	}
	in := newInstance(t, target)
	got := in.must(http.MethodGet, "/api/v1/projects/measured/benchmarks/MSR-B1", project.Key, nil)
	if got["state"] != "steady" || got["compared_runs"] != 3.0 || got["baseline"].(map[string]any)["value"] != 26.0 {
		t.Errorf("on the target it is %v", got)
	}
	next := in.must("POST", "/api/v1/projects/measured/benchmarks", project.Key, map[string]any{"key": "next", "name": "N", "area": "A",
		"unit": "ms", "better": "lower", "kind": "timed", "how": "h"})
	if next["display_id"] != "MSR-B3" {
		t.Errorf("the next one is %v", next["display_id"])
	}
}

// An export from before benchmarks is imported without any.
func TestImportFromBeforeBenchmarks(t *testing.T) {
	ctx := context.Background()
	source, target := newDatabase(t, true), newDatabase(t, true)
	seed(t, newInstance(t, source), "older", "OLD")
	doc, err := Export(ctx, source, "older")
	if err != nil {
		t.Fatal(err)
	}
	delete(doc.Table("projects").Rows[0], "benchmark_seq")
	tables := doc.Tables[:0]
	for _, table := range doc.Tables {
		if strings.HasPrefix(table.Name, "benchmark") {
			delete(doc.Counts, table.Name)
			continue
		}
		tables = append(tables, table)
	}
	doc.Tables, doc.SchemaVersion = tables, "035_indexes"
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	if got := text(t, target, `SELECT concat(benchmark_seq, ':', (SELECT count(*) FROM benchmarks)) FROM projects`); got != "0:0" {
		t.Errorf("counter and benchmarks: %s", got)
	}
}
