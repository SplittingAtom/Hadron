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

type splitCost struct {
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Dollars   float64 `json:"dollars"`
	Model     string  `json:"model"`
	Measured  *struct {
		TokensIn  int64   `json:"tokens_in"`
		TokensOut int64   `json:"tokens_out"`
		Dollars   float64 `json:"dollars"`
	} `json:"measured"`
	Estimated *struct {
		TokensIn  int64   `json:"tokens_in"`
		TokensOut int64   `json:"tokens_out"`
		Dollars   float64 `json:"dollars"`
	} `json:"estimated"`
}

// wholly reports whether the cost is marked estimated in full: the estimated
// side equals the totals and the measured side is zero.
func (c splitCost) whollyEstimated() bool {
	return c.Measured != nil && c.Estimated != nil &&
		c.Measured.TokensIn == 0 && c.Measured.TokensOut == 0 && c.Measured.Dollars == 0 &&
		c.Estimated.TokensIn == c.TokensIn && c.Estimated.TokensOut == c.TokensOut && c.Estimated.Dollars == c.Dollars
}

func TestMarkCostsEstimated(t *testing.T) {
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	doc := docAt(OldestSchema)
	doc.Tables = append(doc.Tables, TableData{Name: "tickets", Rows: []Row{
		{"id": raw(`"full"`), "cost": raw(`{"model":"m","dollars":1.5,"tokens_in":12345,"tokens_out":678}`)},
		{"id": raw(`"partial"`), "cost": raw(`{"dollars":0.25}`)},
		{"id": raw(`"null"`), "cost": raw(`null`)},
		{"id": raw(`"absent"`)},
		{"id": raw(`"odd"`), "cost": raw(`"not an object"`)},
	}})
	if err := markCostsEstimated(doc); err != nil {
		t.Fatal(err)
	}

	rows := map[string]Row{}
	for _, row := range doc.Table("tickets").Rows {
		rows[string(row["id"])] = row
	}
	var full splitCost
	if err := json.Unmarshal(rows[`"full"`]["cost"], &full); err != nil {
		t.Fatal(err)
	}
	if full.Dollars != 1.5 || full.TokensIn != 12345 || full.TokensOut != 678 || full.Model != "m" || !full.whollyEstimated() {
		t.Errorf("full = %s", rows[`"full"`]["cost"])
	}
	var partial splitCost
	if err := json.Unmarshal(rows[`"partial"`]["cost"], &partial); err != nil {
		t.Fatal(err)
	}
	if partial.Dollars != 0.25 || !partial.whollyEstimated() {
		t.Errorf("partial = %s", rows[`"partial"`]["cost"])
	}
	if got := string(rows[`"null"`]["cost"]); got != "null" {
		t.Errorf("a null cost became %s", got)
	}
	if _, has := rows[`"absent"`]["cost"]; has {
		t.Error("a cost was invented for a ticket that has none")
	}
	if got := string(rows[`"odd"`]["cost"]); got != `"not an object"` {
		t.Errorf("a cost that is not an object became %s", got)
	}

	// An export with no tickets table is left alone.
	if err := markCostsEstimated(docAt(OldestSchema)); err != nil {
		t.Fatal(err)
	}
	if dataUpgrades["014_cost_measured_estimated"] == nil {
		t.Error("migration 014 rewrites data, so it needs an upgrade function")
	}
}

// The v0.1.0 fixture holds a ticket with a cost. Imported, it is estimated.
func TestImportedOldCostIsEstimated(t *testing.T) {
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
		t.Fatal(err)
	}
	target := newDatabase(t, true)
	if _, err := Import(context.Background(), target, doc, Options{}); err != nil {
		t.Fatalf("import: %v", err)
	}

	rows, err := target.Query(context.Background(), `SELECT cost FROM tickets WHERE jsonb_typeof(cost) = 'object'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var c splitCost
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		if c.Dollars == 0 || !c.whollyEstimated() {
			t.Errorf("imported cost = %s, want it estimated in full", raw)
		}
		n++
	}
	if n == 0 {
		t.Fatal("the fixture holds no ticket with a cost")
	}
}

// TestMigration014 runs the migration over a database that already holds
// tickets with costs, and then reverses it.
func TestMigration014(t *testing.T) {
	ctx := context.Background()
	pool := newDatabase(t, true)
	const version = "014_cost_measured_estimated"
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

	// Back to before 014, holding costs the way they were stored then.
	run("down")
	exec(`DELETE FROM schema_migrations WHERE version = $1`, version)
	var projectID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO projects (name, slug) VALUES ('M', 'm014') RETURNING id`).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	updated := time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)
	exec(`INSERT INTO tickets (project_id, title, description, cost, updated_at) VALUES
	        ($1, 'Full',    'd', '{"tokens_in": 1200, "tokens_out": 300, "dollars": 0.45, "model": "m"}', $2),
	        ($1, 'Partial', 'd', '{"dollars": 2}', $2),
	        ($1, 'Null',    'd', 'null', $2),
	        ($1, 'None',    'd', NULL, $2)`,
		projectID, updated)

	if err := database.Migrate(ctx, pool, "up"); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	read := func(title string) (cost []byte, updatedAt time.Time) {
		t.Helper()
		if err := pool.QueryRow(ctx,
			`SELECT cost, updated_at FROM tickets WHERE project_id = $1 AND title = $2`,
			projectID, title).Scan(&cost, &updatedAt); err != nil {
			t.Fatal(err)
		}
		return cost, updatedAt
	}
	decode := func(raw []byte) splitCost {
		t.Helper()
		var c splitCost
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		return c
	}

	raw, at := read("Full")
	if c := decode(raw); c.TokensIn != 1200 || c.TokensOut != 300 || c.Dollars != 0.45 || c.Model != "m" || !c.whollyEstimated() {
		t.Errorf("Full = %s, want the same totals, all estimated", raw)
	}
	if !at.Equal(updated) {
		t.Errorf("the migration changed updated_at to %v", at)
	}
	raw, _ = read("Partial")
	if c := decode(raw); c.Dollars != 2 || !c.whollyEstimated() {
		t.Errorf("Partial = %s", raw)
	}
	if raw, _ = read("Null"); string(raw) != "null" {
		t.Errorf("a JSON null cost became %s", raw)
	}
	if raw, _ = read("None"); raw != nil {
		t.Errorf("a ticket with no cost got %s", raw)
	}

	// Analytics count the old figure as estimated.
	var measured, estimated float64
	if err := pool.QueryRow(ctx,
		`SELECT COALESCE(SUM((cost->'measured'->>'dollars')::numeric), 0),
		        COALESCE(SUM((cost->'estimated'->>'dollars')::numeric), 0)
		   FROM tickets WHERE project_id = $1`, projectID).Scan(&measured, &estimated); err != nil {
		t.Fatal(err)
	}
	if measured != 0 || estimated != 2.45 {
		t.Errorf("measured %v, estimated %v; want 0 and 2.45", measured, estimated)
	}

	// The updated_at trigger is back on.
	exec(`UPDATE tickets SET title = 'Full' WHERE project_id = $1 AND title = 'Full'`, projectID)
	if _, after := read("Full"); !after.After(updated) {
		t.Error("the updated_at trigger was left switched off")
	}

	// Down: the totals stay and the split goes.
	exec(`UPDATE tickets SET updated_at = $2 WHERE project_id = $1`, projectID, updated)
	run("down")
	raw, _ = read("Full")
	if c := decode(raw); c.Dollars != 0.45 || c.TokensIn != 1200 || c.Measured != nil || c.Estimated != nil {
		t.Errorf("after down, Full = %s", raw)
	}
	exec(`UPDATE tickets SET title = 'Partial' WHERE project_id = $1 AND title = 'Partial'`, projectID)
	if _, after := read("Partial"); !after.After(updated) {
		t.Error("the down migration left the updated_at trigger switched off")
	}
}
