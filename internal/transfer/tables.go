package transfer

// table describes how one table's rows belong to a project.
type table struct {
	Name string
	// Where selects the project's rows. The table is aliased t and $1 is the
	// project id.
	Where string
	// OrderBy makes the export order stable; it is the primary key.
	OrderBy string
	// CrossProject, when set, counts rows that touch this project but cannot
	// be moved with it because their other end is in another project.
	CrossProject string
	// Leave names columns that stay behind, because what they point to does.
	Leave []string
}

const projectTickets = `(SELECT id FROM tickets WHERE project_id = $1)`

const projectLanes = `(SELECT id FROM lanes WHERE project_id = $1)`

const projectWaves = `(SELECT w.id FROM waves w JOIN lanes l ON l.id = w.lane_id WHERE l.project_id = $1)`

const projectBenchmarks = `(SELECT id FROM benchmarks WHERE project_id = $1)`

// tables lists everything a project owns, in the order it must be inserted:
// a table comes after every table it references. The one exception is a
// reference whose foreign key is deferrable, which the import checks at
// commit: lanes.requires_gate_id.
//
// A migration that adds a project-owned table must add it here. Export skips
// a table the source database does not have, so a binary newer than the source
// schema still works.
var tables = []table{
	{Name: "projects", Where: `t.id = $1`, OrderBy: `t.id`},
	{Name: "sub_projects", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "specs", Where: `t.project_id = $1`, OrderBy: `t.id`},
	// parent_ticket_id points back into this table. The import inserts a
	// table in one statement, and Postgres checks foreign keys when the
	// statement ends, so the order of the rows does not matter.
	{Name: "tickets", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "execution_log", Where: `t.ticket_id IN ` + projectTickets, OrderBy: `t.id`},
	{
		Name:         "ticket_dependencies",
		Where:        `t.blocker_id IN ` + projectTickets + ` AND t.blocked_id IN ` + projectTickets,
		OrderBy:      `t.blocker_id, t.blocked_id`,
		CrossProject: `(t.blocker_id IN ` + projectTickets + `) <> (t.blocked_id IN ` + projectTickets + `)`,
	},
	{
		Name:         "ticket_links",
		Where:        `t.source_id IN ` + projectTickets + ` AND t.target_id IN ` + projectTickets,
		OrderBy:      `t.source_id, t.target_id, t.link_type`,
		CrossProject: `(t.source_id IN ` + projectTickets + `) <> (t.target_id IN ` + projectTickets + `)`,
	},
	{Name: "project_memories", Where: `t.project_id = $1`, OrderBy: `t.id`},
	// The earlier versions of notes (migration 034).
	{
		Name:    "project_memory_versions",
		Where:   `t.memory_id IN (SELECT id FROM project_memories WHERE project_id = $1)`,
		OrderBy: `t.memory_id, t.version`,
	},
	// A personal key stays behind with its person. Read through jsonb, because a
	// source before migration 028 has no such column.
	{Name: "project_api_keys", Where: `t.project_id = $1 AND to_jsonb(t)->>'owner_id' IS NULL`, OrderBy: `t.id`,
		// Provisioning keys are the instance's.
		Leave: []string{"provisioned_by"}},
	{Name: "suggestions", Where: `t.project_id = $1`, OrderBy: `t.id`},
	// Lanes and what hangs off them (migration 015). An export from a schema
	// before 015 has none of these tables, and the project arrives with no
	// lanes.
	{Name: "lanes", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "waves", Where: `t.lane_id IN ` + projectLanes, OrderBy: `t.id`},
	{
		Name:         "wave_tickets",
		Where:        `t.wave_id IN ` + projectWaves + ` AND t.ticket_id IN ` + projectTickets,
		OrderBy:      `t.wave_id, t.ticket_id`,
		CrossProject: `(t.wave_id IN ` + projectWaves + `) <> (t.ticket_id IN ` + projectTickets + `)`,
	},
	// Gates, their checklist items and deploy records (migration 017). A lane
	// may require a gate of another lane, so lanes and gates point at each
	// other: lanes go first, and the import defers the check of
	// lanes.requires_gate_id until the gates are in (see Import).
	{Name: "gates", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "gate_items", Where: `t.gate_id IN (SELECT id FROM gates WHERE project_id = $1)`, OrderBy: `t.id`},
	// The user acceptance lists of the gates, and their marks (migration 027).
	{Name: "gate_acceptance_items", Where: `t.gate_id IN (SELECT id FROM gates WHERE project_id = $1)`, OrderBy: `t.id`},
	{
		Name:    "gate_acceptance_marks",
		Where:   `t.item_id IN (SELECT i.id FROM gate_acceptance_items i JOIN gates g ON g.id = i.gate_id WHERE g.project_id = $1)`,
		OrderBy: `t.item_id, t.submission`,
	},
	{Name: "deploys", Where: `t.project_id = $1`, OrderBy: `t.id`},
	// Benchmarks, their runs and results, and what they are compared with
	// (migration 036).
	{Name: "benchmarks", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "benchmark_runs", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "benchmark_results", Where: `t.benchmark_id IN ` + projectBenchmarks, OrderBy: `t.run_id, t.benchmark_id`},
	{Name: "benchmark_baselines", Where: `t.benchmark_id IN ` + projectBenchmarks, OrderBy: `t.id`},
	{Name: "benchmark_changes", Where: `t.benchmark_id IN ` + projectBenchmarks, OrderBy: `t.id`},
	// The flags name the tickets they were filed as, and decisions name the
	// flags (migration 037).
	{Name: "benchmark_flags", Where: `t.benchmark_id IN ` + projectBenchmarks, OrderBy: `t.id`},
	// A decision is about a ticket, a spec, a lane or a benchmark, so it comes
	// after those, and a lane log entry names a decision, so lane_log comes after it.
	// supersedes_id points back into this table; see tickets.
	{Name: "decisions", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "lane_log", Where: `t.lane_id IN ` + projectLanes, OrderBy: `t.id`},
	// parent_run_id and resumed_from point back into this table; see tickets.
	{Name: "agent_runs", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "ticket_events", Where: `t.ticket_id IN ` + projectTickets, OrderBy: `t.id`},
}
