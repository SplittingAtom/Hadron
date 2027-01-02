package transfer

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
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

var benchmarkTables = []string{"benchmarks", "benchmark_runs", "benchmark_results", "benchmark_baselines", "benchmark_changes", "benchmark_flags"}

// seedFlags answers the question about the flag that seedBenchmarks leaves
// open, twice, proposes a number, and has a gate name a version.
func seedFlags(in *instance, pool *pgxpool.Pool, base, key string) {
	in.t.Helper()
	answer := base + "/decisions/MSR-B1-F1/answer"
	in.must("POST", answer, key, map[string]any{"chosen": "File a ticket", "decided_by": "Ada"})
	in.must("POST", answer, key, map[string]any{"chosen": "Accept 27", "decided_by": "Ada", "supersede": true})
	in.must("POST", base+"/decisions", key, map[string]any{"key": "P-1", "question": "why", "benchmark_id": "read",
		"benchmark_environment": "production", "benchmark_proposal": map[string]any{"field": "baseline", "value": 40}})
	if _, err := pool.Exec(context.Background(), `UPDATE gates SET version = 'abc1234', approved_without_results = 'documents only'`); err != nil {
		in.t.Fatal(err)
	}
}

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
	seedFlags(in, pool, "/api/v1/projects/measured", project.Key)
	run := func(name string) {
		t.Helper()
		sql, err := os.ReadFile(filepath.Join("migrations", name+".sql"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// Questions about a ticket that decisions about a benchmark replaced: C-1 by
	// two in a row, C-2 by one that another about the ticket replaced, and C-3 by
	// one after which its key was used again.
	ask := func(key, supersedes, about string) {
		t.Helper()
		in.must("POST", "/api/v1/projects/measured/decisions", project.Key, map[string]any{"key": key, "question": "q", "supersedes": supersedes, about: map[string]string{
			"ticket_id": text(t, pool, `SELECT min(display_id) FROM tickets`), "benchmark_id": "read"}[about]})
	}
	for _, c := range [][3]string{{"C-1", "", "ticket_id"}, {"C-1", "C-1", "benchmark_id"}, {"C-1", "C-1", "benchmark_id"},
		{"C-2", "", "ticket_id"}, {"C-2", "C-2", "benchmark_id"}, {"C-2", "C-2", "ticket_id"},
		{"C-3", "", "ticket_id"}, {"C-4", "C-3", "benchmark_id"}, {"C-3", "", "ticket_id"}} {
		ask(c[0], c[1], c[2])
	}
	schema := strings.Join(schemaSnapshot(t, pool), "\n")
	run("037_benchmark_flags.down")
	if got := text(t, pool, `SELECT string_agg(d.key || ' ' || CASE WHEN d.superseded_at IS NULL THEN 'counts' ELSE 'replaced' END
		|| CASE WHEN o.id IS NULL THEN '' ELSE ' after ' || o.key END, ', ' ORDER BY d.key, d.created_at)
		FROM decisions d LEFT JOIN decisions o ON o.id = d.supersedes_id WHERE d.key LIKE 'C-%'`); got != "C-1 counts, C-2 replaced, C-2 counts after C-2, C-3 replaced, C-3 counts" {
		t.Errorf("the questions about a ticket: %s", got)
	}
	in.must("GET", "/api/v1/projects/measured", project.Key, nil)
	if got := text(t, pool, `SELECT count(*)::text FROM decisions WHERE key LIKE 'MSR-B%' OR key = 'P-1'`); got != "0" {
		t.Errorf("down left %s decisions about a benchmark", got)
	}
	run("036_benchmarks.down")
	if got := strings.Join(schemaSnapshot(t, pool), "\n"); strings.Contains(got, "benchmark") {
		t.Error("down left something of benchmarks")
	}
	in.must("GET", "/api/v1/projects/measured", project.Key, nil)
	run("036_benchmarks.up")
	run("037_benchmark_flags.up")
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
	before := newInstance(t, source)
	project := seed(t, before, "measured", "MSR")
	seedFlags(before, source, "/api/v1/projects/measured", project.Key)
	doc, err := Export(ctx, source, "measured")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	for _, table := range append(benchmarkTables, "decisions", "gates") {
		if was, is := text(t, source, benchmarkRows(table)), text(t, target, benchmarkRows(table)); was != is || was == "" {
			t.Errorf("%s:\n%s\nbecame:\n%s", table, was, is)
		}
	}
	in := newInstance(t, target)
	got := in.must(http.MethodGet, "/api/v1/projects/measured/benchmarks/MSR-B1", project.Key, nil)
	if got["state"] != "steady" || got["compared_runs"] != 3.0 || got["baseline"].(map[string]any)["value"] != 26.0 {
		t.Errorf("on the target it is %v", got)
	}
	if flags := got["flags"].([]any); len(flags) != 1 || flags[0].(map[string]any)["accepted"] != true || flags[0].(map[string]any)["ticket_display_id"] == nil {
		t.Errorf("its flags are %v", flags)
	}
	in.must("POST", "/api/v1/projects/measured/decisions/P-1/answer", project.Key, map[string]any{"chosen": "Approve 40 ms", "decided_by": "Ada"})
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
	decisions := doc.Table("decisions")
	rows := decisions.Rows[:0]
	for _, row := range decisions.Rows {
		if string(row["benchmark_id"]) == "null" {
			for _, column := range []string{"benchmark_id", "benchmark_environment", "benchmark_flag_id", "benchmark_proposal"} {
				delete(row, column)
			}
			rows = append(rows, row)
		}
	}
	decisions.Rows, doc.Counts["decisions"] = rows, len(rows)
	for _, gate := range doc.Table("gates").Rows {
		delete(gate, "version")
		delete(gate, "approved_without_results")
	}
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
