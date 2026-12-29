package transfer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const migration027 = "027_gate_acceptance"

// TestMigration027 takes the migration back and forth over a gate that was
// submitted: its submission counter starts at its round, and the gate does
// not look changed.
func TestMigration027(t *testing.T) {
	ctx := context.Background()
	pool := newDatabase(t, true)
	seed(t, newInstance(t, pool), "counted", "CNT")
	read := func() (gate string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT string_agg(round || ' ' || updated_at, ',') FROM gates WHERE round > 0`).Scan(&gate); err != nil {
			t.Fatal(err)
		}
		return gate
	}
	before := read()
	for _, name := range []string{migration027 + ".down.sql", migration027 + ".up.sql"} {
		sql, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := read(); got == "" || got != before {
			t.Errorf("after %s the gates read %q, want %q", name, got, before)
		}
	}
	var off int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM gates WHERE submission <> round`).Scan(&off); err != nil || off != 0 {
		t.Errorf("%d gates whose submission is not their round (%v)", off, err)
	}
}

func TestNumberSubmissions(t *testing.T) {
	if err := numberSubmissions(&Document{}); err != nil {
		t.Errorf("an export without gates: %v", err)
	}
	rows := []Row{{"round": json.RawMessage("2")}, {}}
	doc := &Document{Tables: []TableData{{Name: "gates", Rows: rows}}}
	if err := numberSubmissions(doc); err != nil || string(rows[0]["submission"]) != "2" || string(rows[1]["submission"]) != "0" {
		t.Errorf("rows = %s (%v)", rows, err)
	}
}
