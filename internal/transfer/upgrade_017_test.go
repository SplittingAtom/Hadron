package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

const migration017 = "017_deploys_gates"

var tablesOf017 = []string{"gates", "gate_items", "deploys"}

// TestMigration017 reverses the migration on a database that holds deploys,
// a gate with items and a lane that requires the gate, and applies it again.
// After the reversal the schema is, object by object, that of a database only
// ever migrated as far as 016, the lanes, waves and tickets are all there,
// and the migration goes up again over them.
func TestMigration017(t *testing.T) {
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

	// The reference: every migration before 017, and no more.
	before := newDatabase(t, false)
	ups, err := filepath.Glob(filepath.Join("migrations", "*.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(ups)
	for _, path := range ups {
		if name := filepath.Base(path); name < migration017 {
			exec(before, file(name))
		}
	}
	want := schemaSnapshot(t, before)

	pool := newDatabase(t, true)
	project := seed(t, newInstance(t, pool), "m017", "MSV")
	counts := rowCounts(t, pool)
	// Decisions about a benchmark go with benchmarks, when 037 is reversed.
	counts["decisions"] = count(pool, `SELECT count(*) FROM decisions WHERE benchmark_id IS NULL`)
	for _, name := range tablesOf017 {
		if counts[name] == 0 {
			t.Fatalf("the seeded project has no rows in %s", name)
		}
	}
	if count(pool, `SELECT count(*) FROM lanes WHERE requires_gate_id IS NOT NULL`) == 0 {
		t.Fatal("the seeded project has no lane that requires a gate")
	}

	// Later migrations are reversed first, as the runner would.
	downs, err := filepath.Glob(filepath.Join("migrations", "*.down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(downs)))
	for _, path := range downs {
		if version := strings.TrimSuffix(filepath.Base(path), ".down.sql"); version >= migration017 {
			exec(pool, file(filepath.Base(path)))
			exec(pool, `DELETE FROM schema_migrations WHERE version = $1`, version)
		}
	}

	got := schemaSnapshot(t, pool)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the schema after down differs from the schema before 017:\n%s", diffLines(want, got))
	}
	for _, name := range []string{"tickets", "lanes", "waves", "wave_tickets", "lane_log", "decisions", "agent_runs", "ticket_events", "project_api_keys"} {
		if n := count(pool, `SELECT count(*) FROM `+name); n != counts[name] {
			t.Errorf("down left %d rows in %s, there were %d", n, name, counts[name])
		}
	}
	if n := count(pool, `SELECT count(*) FROM lanes WHERE requires_gate_id IS NOT NULL`); n != 0 {
		t.Errorf("%d lanes still require a gate that is gone", n)
	}

	// A value written to the column while there is no gates table names
	// nothing; going up clears it instead of failing on it.
	exec(pool, `UPDATE lanes SET requires_gate_id = gen_random_uuid() WHERE status = 'planned'`)

	stdout := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull)
	err = database.Migrate(ctx, pool, "up")
	os.Stdout = stdout
	if err != nil {
		t.Fatalf("migrate up again: %v", err)
	}
	if n := count(pool, `SELECT count(*) FROM lanes WHERE requires_gate_id IS NOT NULL`); n != 0 {
		t.Errorf("%d lanes require a gate after the second up", n)
	}

	// The tables are usable again: the first lane takes a gate, and its
	// existing keys still work.
	var projectID, laneID uuid.UUID
	if err := pool.QueryRow(ctx,
		`SELECT l.project_id, l.id FROM lanes l JOIN projects p ON p.id = l.project_id WHERE p.slug = $1 AND l.number = 1`,
		project.Slug).Scan(&projectID, &laneID); err != nil {
		t.Fatal(err)
	}
	gate := &models.Gate{Title: "After the second up"}
	if err := repository.NewGateRepo(pool).Create(ctx, projectID, laneID, gate); err != nil {
		t.Fatalf("open a gate after the second up: %v", err)
	}
	if gate.DisplayID != "MSV-L1-G1" {
		t.Errorf("the gate is %s, want MSV-L1-G1", gate.DisplayID)
	}
	if status, _ := newInstance(t, pool).call("GET", "/api/v1/projects/"+project.Slug+"/tickets", project.Key, nil); status != 200 {
		t.Errorf("the project's key no longer authenticates: status %d", status)
	}
}

// olderExport turns a fresh export into what an instance on schema 016 would
// have written: no gates, items or deploys, and a lane whose requires_gate_id
// names a gate that no table holds, which that schema allowed.
func olderExport(t *testing.T) *Document {
	t.Helper()
	doc, _ := sharedExport(t, true)
	kept := doc.Tables[:0]
	for _, table := range doc.Tables {
		switch table.Name {
		case "gates", "gate_items", "deploys", "gate_acceptance_items", "gate_acceptance_marks": // the last two hang off the gates
			delete(doc.Counts, table.Name)
		default:
			kept = append(kept, table)
		}
	}
	doc.Tables = kept
	doc.SchemaVersion = "016_decisions"

	required := 0
	for _, row := range doc.Table("lanes").Rows {
		if present(row["requires_gate_id"]) {
			required++
		}
	}
	if required == 0 {
		t.Fatal("the shared project has no lane that requires a gate")
	}
	return doc
}

// TestImportFromBeforeGates imports an export from schema 016 in which a lane
// names a required gate. Migration 017 clears such a value, and so does the
// importer: the project arrives, with its lanes and no gate.
func TestImportFromBeforeGates(t *testing.T) {
	ctx := context.Background()
	doc := olderExport(t)
	target := newDatabase(t, true)
	result, err := Import(ctx, target, doc, Options{})
	if err != nil {
		t.Fatalf("import an export from schema 016: %v", err)
	}
	if result.FromSchema != "016_decisions" || result.ToSchema != newestMigration(t) {
		t.Errorf("schema %s -> %s", result.FromSchema, result.ToSchema)
	}
	var lanes, requiring int
	if err := target.QueryRow(ctx,
		`SELECT count(*), count(requires_gate_id) FROM lanes`).Scan(&lanes, &requiring); err != nil {
		t.Fatal(err)
	}
	if lanes != doc.Counts["lanes"] || requiring != 0 {
		t.Errorf("%d lanes arrived (%d exported), %d of them requiring a gate", lanes, doc.Counts["lanes"], requiring)
	}
	for _, name := range tablesOf017 {
		if result.Counts[name] != 0 {
			t.Errorf("imported %d rows into %s from an export that has no such table", result.Counts[name], name)
		}
	}
}

func TestClearRequiredGates(t *testing.T) {
	doc := docAt("016_decisions")
	if err := clearRequiredGates(doc); err != nil {
		t.Fatalf("an export without lanes: %v", err)
	}
	doc.Tables = append(doc.Tables, TableData{Name: "lanes", Rows: []Row{
		{"id": json.RawMessage(`"a"`), "requires_gate_id": json.RawMessage(`"0b5c3f0e-6f0a-4a39-9d55-5a1f6f0f4a11"`)},
		{"id": json.RawMessage(`"b"`), "requires_gate_id": json.RawMessage(`null`)},
		{"id": json.RawMessage(`"c"`)},
	}})
	if err := clearRequiredGates(doc); err != nil {
		t.Fatal(err)
	}
	rows := doc.Table("lanes").Rows
	if present(rows[0]["requires_gate_id"]) || present(rows[1]["requires_gate_id"]) {
		t.Errorf("a required gate survived: %s", rows[0]["requires_gate_id"])
	}
	if _, ok := rows[2]["requires_gate_id"]; ok {
		t.Error("the column was added to a row that did not carry it")
	}
}

// TestImportKeepsTheLaneGateCycle moves a project in which a lane requires
// the gate of another lane, and checks the pair on the target: the reference
// arrived, it is still enforced, and an export that names a gate it does not
// hold is refused whole.
func TestImportKeepsTheLaneGateCycle(t *testing.T) {
	ctx := context.Background()
	doc, project := sharedExport(t, true)
	target := newDatabase(t, true)
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatalf("import: %v", err)
	}

	var projectID, requiringLane, gateID, gateLane uuid.UUID
	var gateStatus string
	var round, items int
	if err := target.QueryRow(ctx,
		`SELECT l.project_id, l.id, g.id, g.lane_id, g.status, g.round,
		        (SELECT count(*) FROM gate_items i WHERE i.gate_id = g.id)
		   FROM lanes l JOIN gates g ON g.id = l.requires_gate_id
		   JOIN projects p ON p.id = l.project_id WHERE p.slug = $1`,
		project.Slug).Scan(&projectID, &requiringLane, &gateID, &gateLane, &gateStatus, &round, &items); err != nil {
		t.Fatalf("no lane requires a gate on the target: %v", err)
	}
	if requiringLane == gateLane || gateStatus != "rejected" || round != 1 || items != 2 {
		t.Errorf("the gate arrived as %s round %d with %d items, required by its own lane: %v", gateStatus, round, items, requiringLane == gateLane)
	}

	// The moved gate works. Its lane arrived with a wave that is open and a
	// deploy that is running, so the gate is not submitted until both are
	// finished; then it is submitted again, approved, and its lane closes.
	gates := repository.NewGateRepo(target)
	var unfinished *repository.UnfinishedError
	if _, err := gates.Submit(ctx, projectID, gateID, "again", "", "coordinator-1"); !errors.As(err, &unfinished) ||
		len(unfinished.Waves) != 1 || len(unfinished.Deploys) != 1 {
		t.Fatalf("the moved gate submitted over an open wave and a running deploy: %v", err)
	}
	// The deploy that was running when the project moved can be finished.
	var deployID uuid.UUID
	if err := target.QueryRow(ctx, `SELECT id FROM deploys WHERE status = 'running'`).Scan(&deployID); err != nil {
		t.Fatalf("no running deploy on the target: %v", err)
	}
	if _, _, err := repository.NewDeployRepo(target).Finish(ctx, projectID, deployID,
		repository.DeployFinish{Status: models.DeployStatusSucceeded}); err != nil {
		t.Fatalf("finish the moved deploy: %v", err)
	}
	if _, err := target.Exec(ctx, `UPDATE waves SET status = 'cancelled' WHERE lane_id = $1 AND status = 'planned'`, gateLane); err != nil {
		t.Fatalf("cancel the moved wave: %v", err)
	}
	if _, err := gates.Submit(ctx, projectID, gateID, "again", "", "coordinator-1"); err != nil {
		t.Fatalf("submit the moved gate: %v", err)
	}
	// The user acceptance list came with it, with what was found before.
	lists, err := gates.ListAcceptanceByGates(ctx, []uuid.UUID{gateID})
	if err != nil || len(lists[gateID]) != 1 || lists[gateID][0].Previous == nil || lists[gateID][0].Previous.Note != "Blank page" {
		t.Fatalf("the moved user acceptance list = %+v, %v", lists[gateID], err)
	}
	if _, err := gates.MarkAcceptance(ctx, projectID, &lists[gateID][0], 2, &models.AcceptanceMark{Result: models.AcceptancePassed, MarkedBy: "Ada"}); err != nil {
		t.Fatalf("mark the moved list: %v", err)
	}
	approved, err := gates.Decide(ctx, projectID, gateID, true, "owner", "")
	if err != nil || approved.Status != models.GateStatusApproved || approved.Round != 2 {
		t.Fatalf("approve the moved gate: %+v, %v", approved, err)
	}
	// The foreign key is back in force once the import has committed.
	if _, err := repository.NewLaneRepo(target).SetRequiredGate(ctx, projectID, requiringLane, ptr(uuid.New())); !errors.Is(err, repository.ErrRequiredGateInvalid) {
		t.Errorf("a lane was told to require a gate that does not exist: %v", err)
	}

	t.Run("a lane that names a gate the export does not hold", func(t *testing.T) {
		doc, _ := sharedExport(t, true)
		for _, row := range doc.Table("lanes").Rows {
			if present(row["requires_gate_id"]) {
				row["requires_gate_id"] = json.RawMessage(`"` + uuid.NewString() + `"`)
			}
		}
		empty := newDatabase(t, true)
		_, err := Import(ctx, empty, doc, Options{})
		if err == nil || !strings.Contains(err.Error(), "lanes_requires_gate_id_fkey") || !strings.Contains(err.Error(), "nothing was imported") {
			t.Fatalf("err = %v", err)
		}
		for name, n := range rowCounts(t, empty) {
			if n != 0 {
				t.Errorf("%d rows were left in %s", n, name)
			}
		}
	})
}

func ptr[T any](v T) *T { return &v }
