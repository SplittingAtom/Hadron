package transfer

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func docAt(schema string) *Document {
	return &Document{Format: Format, FormatVersion: FormatVersion, SchemaVersion: schema,
		Counts: map[string]int{"projects": 1},
		Tables: []TableData{{Name: "projects", Rows: []Row{{"id": json.RawMessage(`"p"`)}}}}}
}

func TestApplyUpgrades(t *testing.T) {
	applied := []string{"011_c", "009_project_api_keys", "010_b", "008_project_memories"}

	t.Run("runs each later migration's upgrade in order and advances the version", func(t *testing.T) {
		var order []string
		upgrades := map[string]dataUpgrade{
			"010_b": func(d *Document) error { order = append(order, "010"); return nil },
			"011_c": func(d *Document) error { order = append(order, "011"); return nil },
		}
		doc := docAt("009_project_api_keys")
		if err := applyUpgrades(doc, applied, upgrades); err != nil {
			t.Fatal(err)
		}
		if strings.Join(order, ",") != "010,011" {
			t.Errorf("order = %v", order)
		}
		if doc.SchemaVersion != "011_c" {
			t.Errorf("schema version = %s, want 011_c", doc.SchemaVersion)
		}
	})

	t.Run("an export already at the target needs nothing", func(t *testing.T) {
		doc := docAt("011_c")
		if err := applyUpgrades(doc, applied, map[string]dataUpgrade{}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("nil means the migration changes no data", func(t *testing.T) {
		doc := docAt("009_project_api_keys")
		if err := applyUpgrades(doc, applied, map[string]dataUpgrade{"010_b": nil, "011_c": nil}); err != nil {
			t.Fatal(err)
		}
		if doc.SchemaVersion != "011_c" {
			t.Errorf("schema version = %s", doc.SchemaVersion)
		}
	})

	t.Run("a migration with no entry is refused", func(t *testing.T) {
		err := applyUpgrades(docAt("009_project_api_keys"), applied, map[string]dataUpgrade{"010_b": nil})
		if err == nil || !strings.Contains(err.Error(), "011_c has no entry") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a failing upgrade stops the import", func(t *testing.T) {
		err := applyUpgrades(docAt("009_project_api_keys"), applied,
			map[string]dataUpgrade{"010_b": func(*Document) error { return errors.New("boom") }, "011_c": nil})
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("an export newer than the target is refused", func(t *testing.T) {
		if err := applyUpgrades(docAt("012_d"), applied, nil); err == nil {
			t.Fatal("accepted")
		}
	})

	t.Run("a target with no migrations is refused", func(t *testing.T) {
		if err := applyUpgrades(docAt("009_project_api_keys"), nil, nil); err == nil {
			t.Fatal("accepted")
		}
	})
}

// TestEveryMigrationHasAnUpgradeEntry fails when a migration is added without
// saying how an older export is brought past it. Add the migration's version
// to dataUpgrades in upgrade.go: nil if it only adds or drops columns, or a
// function if it rewrites data.
func TestEveryMigrationHasAnUpgradeEntry(t *testing.T) {
	dir := "migrations"
	if _, err := os.Stat(dir); err != nil {
		dir = filepath.Join("..", "..", "migrations") // run without the test database
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found in %s: %v", dir, err)
	}
	sawOldest := false
	for _, f := range files {
		version := strings.TrimSuffix(filepath.Base(f), ".up.sql")
		if version == OldestSchema {
			sawOldest = true
		}
		if version <= OldestSchema {
			continue
		}
		if _, ok := dataUpgrades[version]; !ok {
			t.Errorf("migration %s has no entry in dataUpgrades (internal/transfer/upgrade.go)", version)
		}
	}
	if !sawOldest {
		t.Errorf("migration %s, the oldest schema the importer supports, is missing", OldestSchema)
	}
}

func TestEqualReportsDifferences(t *testing.T) {
	a, b := docAt("009_project_api_keys"), docAt("009_project_api_keys")
	if same, _ := Equal(a, b); !same {
		t.Fatal("identical documents compare unequal")
	}
	b.Tables[0].Rows[0]["id"] = json.RawMessage(`"q"`)
	if same, diff := Equal(a, b); same || !strings.Contains(diff, "projects row 0") {
		t.Fatalf("a changed value was not reported: %q", diff)
	}
	b = docAt("010_b")
	if same, _ := Equal(a, b); same {
		t.Fatal("different schema versions compare equal")
	}
	b = docAt("009_project_api_keys")
	b.Tables[0].Rows = append(b.Tables[0].Rows, Row{})
	if same, _ := Equal(a, b); same {
		t.Fatal("different row counts compare equal")
	}
	b = docAt("009_project_api_keys")
	b.Tables[0].Name = "other"
	if same, _ := Equal(a, b); same {
		t.Fatal("different tables compare equal")
	}
	b.Tables = nil
	if same, _ := Equal(a, b); same {
		t.Fatal("different table counts compare equal")
	}
}

func TestValidate(t *testing.T) {
	if err := docAt(OldestSchema).Validate(); err != nil {
		t.Fatalf("a well-formed document is refused: %v", err)
	}
	wrongVersion := docAt(OldestSchema)
	wrongVersion.FormatVersion = 99
	if err := wrongVersion.Validate(); err == nil || !strings.Contains(err.Error(), "format version 99") {
		t.Errorf("format version: err = %v", err)
	}
	noProject := docAt(OldestSchema)
	noProject.Tables = nil
	if err := noProject.Validate(); err == nil || !strings.Contains(err.Error(), "exactly one project") {
		t.Errorf("no project: err = %v", err)
	}
	if noProject.Table("tickets") != nil {
		t.Error("Table returned data for a table the document does not hold")
	}
}

func TestAssignCodeRefusesDamagedTickets(t *testing.T) {
	for name, ticket := range map[string]Row{
		"created_at": {"id": json.RawMessage(`"a"`), "created_at": json.RawMessage(`"not a time"`)},
		"id":         {"id": json.RawMessage(`17`), "created_at": json.RawMessage(`"2026-01-01T00:00:00+00:00"`)},
	} {
		doc := docAt(OldestSchema)
		doc.Tables[0].Rows[0]["code"] = json.RawMessage(`null`)
		doc.Tables = append(doc.Tables, TableData{Name: "tickets", Rows: []Row{ticket}})
		if err := assignCode(doc, "ABC"); err == nil || !strings.Contains(err.Error(), "export is damaged") {
			t.Errorf("damaged %s: err = %v", name, err)
		}
	}
}
