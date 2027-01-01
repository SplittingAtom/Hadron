package transfer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

const migration034 = "034_coordinators_notes"

// text runs a statement that returns one text.
func text(t *testing.T, pool *pgxpool.Pool, sql string) string {
	t.Helper()
	var out *string
	if err := pool.QueryRow(context.Background(), sql).Scan(&out); err != nil {
		t.Fatalf("%.100s: %v", sql, err)
	}
	if out == nil {
		return ""
	}
	return *out
}

const (
	plainMemories = `SELECT string_agg(concat_ws('|', id, body, author, author_id, created_at), E'\n' ORDER BY id) FROM project_memories`
	noteRows      = `SELECT string_agg(to_jsonb(m)::text, E'\n' ORDER BY id) FROM project_memories m`
	versionRows   = `SELECT string_agg(to_jsonb(v)::text, E'\n' ORDER BY memory_id, version) FROM project_memory_versions v`
	noteCounters  = `SELECT string_agg(slug || ':' || note_seq || ':' || (settings->>'coordinator_notes'), ',' ORDER BY slug) FROM projects`
)

// notesInUse is a project with three notes: one edited, accepted and pinned,
// one removed, and one as it was suggested.
func notesInUse(t *testing.T, pool *pgxpool.Pool) (in *instance, project seeded) {
	t.Helper()
	in = newInstance(t, pool)
	project = seed(t, in, "noted", "NTD") // has one memory
	base := "/api/v1/projects/noted"
	in.must("PATCH", base, project.Key, map[string]any{"settings": map[string]any{"coordinator_notes": true}})
	claim := map[string]any{"as_coordinator": true, "agent_id": "lead"}
	in.must("PATCH", base+"/memories/NTD-N1", project.Key, map[string]any{"version": 3, "body": "Edited", "type": "plan", "as_coordinator": true})
	in.must("POST", base+"/memories/NTD-N1/pin", project.Key, claim)
	in.must("POST", base+"/memories", project.Key, map[string]any{"body": "Gone soon", "author": "seed"})
	if status, _ := in.call("DELETE", base+"/memories/NTD-N2?reason=wrong", project.Key, nil); status != 204 {
		t.Fatalf("delete: %d", status)
	}
	in.must("POST", base+"/memories", project.Key, map[string]any{"body": "\n Third line\nand more", "author": "seed"})
	return in, project
}

// TestMigration034 takes the migration back and forth over notes in use. Down
// leaves every memory's text, author and date, the removed one's too, and up
// numbers and titles them in the order they were made, without stamping the
// project as updated.
func TestMigration034(t *testing.T) {
	ctx := context.Background()
	pool := newDatabase(t, true)
	in, project := notesInUse(t, pool)
	run := func(direction string) {
		t.Helper()
		sql, err := os.ReadFile(filepath.Join("migrations", migration034+direction))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", direction, err)
		}
	}
	const stamp = `SELECT string_agg(updated_at::text, ',' ORDER BY slug) FROM projects`
	before, stamped := text(t, pool, plainMemories), text(t, pool, stamp)
	schema := strings.Join(schemaSnapshot(t, pool), "\n")

	run(".down.sql")
	if got := text(t, pool, plainMemories); got != before || strings.Count(got, "\n") < 2 || !strings.Contains(got, "Gone soon") {
		t.Errorf("after down the memories are:\n%s\nwant:\n%s", got, before)
	}
	run(".up.sql")
	if got := text(t, pool, plainMemories); got != before {
		t.Errorf("after up the memories are:\n%s\nwant:\n%s", got, before)
	}
	if got := text(t, pool, stamp); got != stamped {
		t.Error("numbering stamped the project as updated")
	}
	if got := strings.Join(schemaSnapshot(t, pool), "\n"); got != schema {
		t.Error("the schema after down and up is not what it was")
	}
	const summary = `SELECT string_agg(concat_ws('|', number, title, type, status, pinned, version), E'\n' ORDER BY number) FROM project_memories`
	want := "1|Edited|fact|unreviewed|f|1\n2|Gone soon|fact|unreviewed|f|1\n3|Third line|fact|unreviewed|f|1"
	if got := text(t, pool, summary); got != want {
		t.Errorf("after up the notes are:\n%s\nwant:\n%s", got, want)
	}
	// The version before this one names neither number nor title.
	if _, err := pool.Exec(ctx, `INSERT INTO project_memories (project_id, body) SELECT id, 'From an old pod' FROM projects`); err != nil {
		t.Fatal(err)
	}
	if got := in.must("GET", "/api/v1/projects/noted/memories/NTD-N4", project.Key, nil); got["title"] != "From an old pod" {
		t.Errorf("the next note is %v", got)
	}
}

// Notes move with their history and the project's setting.
func TestNotesMove(t *testing.T) {
	ctx := context.Background()
	source, target := newDatabase(t, true), newDatabase(t, true)
	notesInUse(t, source)
	doc, err := Export(ctx, source, "noted")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{noteRows, versionRows, noteCounters} {
		if was, is := text(t, source, sql), text(t, target, sql); was != is || was == "" {
			t.Errorf("%.60s:\n%s\nbecame:\n%s", sql, was, is)
		}
	}
	if got := text(t, target, noteCounters); got != "noted:3:true" {
		t.Errorf("counter and setting: %s", got)
	}
}

// An export from before notes is given on import what the migration gives a
// database.
func TestImportNumbersNotes(t *testing.T) {
	ctx := context.Background()
	source, target := newDatabase(t, true), newDatabase(t, true)
	in := newInstance(t, source)
	project := seed(t, in, "older", "OLD")
	in.must("POST", "/api/v1/projects/older/memories", project.Key, map[string]any{"body": "Second"})
	// There was no history before notes.
	if _, err := source.Exec(ctx, `UPDATE project_memories SET version = 1, change = 'created', changed_by = NULL, changed_at = NULL, as_coordinator = FALSE`); err != nil {
		t.Fatal(err)
	}
	doc, err := Export(ctx, source, "older")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range doc.Table("project_memories").Rows {
		for name := range row {
			switch name {
			case "id", "project_id", "body", "author", "author_id", "created_at":
			default:
				delete(row, name)
			}
		}
	}
	delete(doc.Table("projects").Rows[0], "note_seq")
	tables := doc.Tables[:0]
	for _, table := range doc.Tables {
		if table.Name != "project_memory_versions" {
			tables = append(tables, table)
		}
	}
	doc.Tables = tables
	delete(doc.Counts, "project_memory_versions")
	doc.SchemaVersion = "033_audit_log_at"
	if _, err := Import(ctx, target, doc, Options{}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{noteRows, noteCounters} {
		if was, is := text(t, source, sql), text(t, target, sql); was != is {
			t.Errorf("%.60s:\n%s\nwant:\n%s", sql, is, was)
		}
	}
}

func TestNumberNotes(t *testing.T) {
	if err := numberNotes(&Document{}); err != nil {
		t.Errorf("an export without a project: %v", err)
	}
	doc := &Document{Tables: []TableData{{Name: "projects", Rows: []Row{{}}},
		{Name: "project_memories", Rows: []Row{{"id": json.RawMessage(`"a"`)}}}}}
	if err := numberNotes(doc); err == nil {
		t.Error("a memory without a date was numbered")
	}
}
