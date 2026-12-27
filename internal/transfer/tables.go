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
}

const projectTickets = `(SELECT id FROM tickets WHERE project_id = $1)`

// tables lists everything a project owns, in the order it must be inserted:
// a table comes after every table it references.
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
	// A decision points at a ticket, a spec or a lane, and supersedes_id points
	// back into this table. A lane log entry names a decision, so lane_log
	// comes after this.
	{Name: "decisions", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "project_api_keys", Where: `t.project_id = $1`, OrderBy: `t.id`},
	{Name: "suggestions", Where: `t.project_id = $1`, OrderBy: `t.id`},
}
