package transfer

import (
	"fmt"
	"sort"
)

// A dataUpgrade changes an export written before a migration so that it holds
// what that migration would have left in the database.
//
// Most migrations need none. A column they add is filled by its default when
// the rows are inserted, and a column they drop is left out. A migration needs
// an upgrade only when it rewrites existing data: backfills a value that is
// not the column default, renames a column, or moves data between tables.
type dataUpgrade func(*Document) error

// dataUpgrades says, for every migration after OldestSchema, how an older
// export is brought past it. nil means the migration needs no change to the
// data.
//
// Every migration must have an entry. The importer refuses to cross a
// migration that is missing here, and a test fails when a migration file has
// no entry, so a schema change cannot quietly break moving a project from an
// instance that is still on an older schema.
var dataUpgrades = map[string]dataUpgrade{
	"010_cancelled_and_close_fields": backfillClosedAt,
	"011_api_key_role_label_expiry":  nil, // new columns; an older key takes the default role, agent
	"012_soft_delete":                nil,
	"013_execution_log_kind":         nil, // new column; an older log entry takes the default kind, info
	"014_cost_measured_estimated":    markCostsEstimated,
	"015_lanes_waves_runs_events":    nil, // new tables and a counter; an older project has no lanes and starts numbering them at 1
	"016_decisions":                  nil, // new table; an older export has no decisions
	"017_deploys_gates":              clearRequiredGates,
	"018_spec_run_references":        numberSpecsAndRuns,
	"019_ticket_evidence":            nil,               // new column; an older ticket takes the default, no items
	"021_entry_order":                nil,               // new columns; the import numbers the entries of an older export as it writes them
	"020_key_tool_set":               nil,               // new column; an older key takes the default, core
	"022_sign_in":                    nil,               // new tables, none of them a project's
	"023_admin_recoveries":           nil,               // the same
	"024_project_members":            nil,               // new table, whose rows do not move with a project
	"025_admin_visits":               nil,               // the same
	"026_archived_projects":          nil,               // new column; an older project is not archived
	"027_gate_acceptance":            numberSubmissions, // and two new tables
	"028_key_owners":                 nil,               // new columns; an older key is the project's and may contribute
	"030_record_people":              nil,               // new columns; an older record names nobody by id
	"031_provisioning_keys":          nil,               // a table of the instance, and a column that stays behind
	"032_unsigned_callers":           nil,               // a table of the instance
	"033_audit_log_at":               nil,               // an index
	"034_coordinators_notes":         numberNotes,       // and a new table; the database titles a note that has no title
	"035_indexes":                    nil,               // indexes
	"036_benchmarks":                 nil,               // new tables and a counter; an older project has no benchmarks and numbers its first 1
	"037_benchmark_flags":            nil,               // a new table and columns that are empty; an older project has no flags
	"029_reader_tool_set":            nil,               // one more value; a read-only key sees the reader tools whatever it has
}

// applyUpgrades brings doc from its schema version up to target, which is the
// newest of the applied migrations.
func applyUpgrades(doc *Document, applied []string, upgrades map[string]dataUpgrade) error {
	if len(applied) == 0 {
		return fmt.Errorf("the target database has no migrations applied; run `hadron migrate up` first")
	}
	sort.Strings(applied)
	target := applied[len(applied)-1]
	if doc.SchemaVersion > target {
		return fmt.Errorf("export is from schema %s, which is newer than this database (%s); upgrade the target first", doc.SchemaVersion, target)
	}
	for _, version := range applied {
		if version <= doc.SchemaVersion {
			continue
		}
		upgrade, known := upgrades[version]
		if !known {
			return fmt.Errorf("migration %s has no entry in the importer's upgrade table, so an export from schema %s cannot be brought past it", version, doc.SchemaVersion)
		}
		if upgrade != nil {
			if err := upgrade(doc); err != nil {
				return fmt.Errorf("upgrade export past %s: %w", version, err)
			}
		}
		doc.SchemaVersion = version
	}
	return nil
}
