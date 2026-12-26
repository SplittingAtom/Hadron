// Package transfer moves one project between Hadron instances.
//
// Export reads everything a project owns from a database and writes it as one
// JSON document. Import loads such a document into another database, in one
// transaction, upgrading the data to that database's schema.
//
// Both work on rows as Postgres renders them (to_jsonb), not on Go structs.
// That keeps every id, display id, counter, timestamp and hashed key exactly
// as stored, and means a column added by a later migration is carried without
// a change here. What does need a change when the schema moves is listed in
// tables.go (a new table) and upgrade.go (a migration that alters data).
package transfer

import (
	"encoding/json"
	"fmt"
	"time"
)

const (
	// Format identifies a Hadron project export file.
	Format = "hadron-project-export"
	// FormatVersion is the version of the file layout, not of the schema.
	FormatVersion = 1
	// OldestSchema is the oldest source schema the importer accepts: v0.1.0.
	OldestSchema = "009_project_api_keys"
)

// Row is one database row: column name to the value as JSON.
type Row map[string]json.RawMessage

// TableData is one table's rows, in a stable order.
type TableData struct {
	Name string `json:"name"`
	Rows []Row  `json:"rows"`
}

// ProjectRef identifies the exported project.
type ProjectRef struct {
	ID   string  `json:"id"`
	Slug string  `json:"slug"`
	Code *string `json:"code"`
}

// Build records which binary wrote the file.
type Build struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// Document is a project export.
type Document struct {
	Format        string    `json:"format"`
	FormatVersion int       `json:"format_version"`
	ExportedAt    time.Time `json:"exported_at"`
	ExportedBy    Build     `json:"exported_by"`
	// SchemaVersion is the newest migration applied to the source database.
	SchemaVersion string     `json:"schema_version"`
	Project       ProjectRef `json:"project"`
	// Counts is the number of rows per table, for comparing with the import.
	Counts   map[string]int `json:"counts"`
	Warnings []string       `json:"warnings,omitempty"`
	Tables   []TableData    `json:"tables"`
}

// Table returns the named table's data, or nil.
func (d *Document) Table(name string) *TableData {
	for i := range d.Tables {
		if d.Tables[i].Name == name {
			return &d.Tables[i]
		}
	}
	return nil
}

// Validate checks that the document is an export this binary can read.
func (d *Document) Validate() error {
	if d.Format != Format {
		return fmt.Errorf("not a Hadron project export (format %q)", d.Format)
	}
	if d.FormatVersion != FormatVersion {
		return fmt.Errorf("export format version %d is not supported (this binary reads version %d)", d.FormatVersion, FormatVersion)
	}
	if d.SchemaVersion < OldestSchema {
		return fmt.Errorf("export is from schema %q; the oldest supported is %s", d.SchemaVersion, OldestSchema)
	}
	projects := d.Table("projects")
	if projects == nil || len(projects.Rows) != 1 {
		return fmt.Errorf("export must hold exactly one project")
	}
	for _, t := range d.Tables {
		if d.Counts[t.Name] != len(t.Rows) {
			return fmt.Errorf("export is damaged: table %s holds %d rows but its recorded count is %d", t.Name, len(t.Rows), d.Counts[t.Name])
		}
	}
	return nil
}

// Equal reports whether two exports hold the same data: the same schema
// version, project and rows. When and by which build they were written is not
// data. It returns a description of the first difference.
func Equal(a, b *Document) (bool, string) {
	if a.SchemaVersion != b.SchemaVersion {
		return false, fmt.Sprintf("schema version: %s vs %s", a.SchemaVersion, b.SchemaVersion)
	}
	if len(a.Tables) != len(b.Tables) {
		return false, fmt.Sprintf("table count: %d vs %d", len(a.Tables), len(b.Tables))
	}
	for i := range a.Tables {
		ta, tb := a.Tables[i], b.Tables[i]
		if ta.Name != tb.Name {
			return false, fmt.Sprintf("table %d: %s vs %s", i, ta.Name, tb.Name)
		}
		if len(ta.Rows) != len(tb.Rows) {
			return false, fmt.Sprintf("%s: %d rows vs %d", ta.Name, len(ta.Rows), len(tb.Rows))
		}
		for r := range ta.Rows {
			ja, _ := json.Marshal(ta.Rows[r])
			jb, _ := json.Marshal(tb.Rows[r])
			if string(ja) != string(jb) {
				return false, fmt.Sprintf("%s row %d:\n  %s\n  %s", ta.Name, r, ja, jb)
			}
		}
	}
	return true, ""
}
