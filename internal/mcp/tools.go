package mcp

func defineTools() []Tool {
	return []Tool{
		{
			Name:        "hadron_list_tickets",
			Description: "List tickets with optional filters. Returns tickets for the current project.",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"status":   {Type: "string", Description: "Comma-separated statuses: backlog,ready,assigned,in_progress,in_review,done,blocked,changes_requested"},
					"type":     {Type: "string", Description: "Comma-separated types: feature,enhancement,optimization,bug"},
					"priority": {Type: "string", Description: "Comma-separated: critical,high,medium,low"},
					"spec_id":  {Type: "string", Description: "Filter by spec UUID"},
				},
			},
		},
		{
			Name: "hadron_search_tickets",
			Description: "Search existing tickets by text similarity across title, description, and display ID. " +
				"ALWAYS call this BEFORE creating a new ticket: if a result with a high score (>= 0.5) describes " +
				"the same work — even in different wording — do not file a duplicate; reference or update the " +
				"existing ticket instead (or mark the relationship with hadron_link_tickets). " +
				"Returns up to 'limit' tickets ranked by similarity score (0-1).",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"query": {Type: "string", Description: "Free-text search: a draft ticket title or short description of the work"},
					"limit": {Type: "string", Description: "Max results (default 10, max 50)"},
				},
				Required: []string{"query"},
			},
		},
		{
			Name:        "hadron_next_ticket",
			Description: "Get the next ready ticket, ordered by priority. Returns the highest-priority ticket in 'ready' status.",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"type":     {Type: "string", Description: "Filter by ticket type: feature, enhancement, optimization, bug"},
					"priority": {Type: "string", Description: "Filter by priority: critical, high, medium, low"},
				},
			},
		},
		{
			Name:        "hadron_get_ticket",
			Description: "Get full ticket details including acceptance criteria, agent notes, cost, and execution log.",
			InputSchema: ToolSchema{
				Type:     "object",
				Properties: map[string]Property{
					"ticket_id": {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
				},
				Required: []string{"ticket_id"},
			},
		},
		{
			Name:        "hadron_get_spec",
			Description: "Get a specification with full content including goals, architecture, constraints, and acceptance criteria.",
			InputSchema: ToolSchema{
				Type:     "object",
				Properties: map[string]Property{
					"spec_id": {Type: "string", Description: "Spec UUID"},
				},
				Required: []string{"spec_id"},
			},
		},
		{
			Name:        "hadron_claim_ticket",
			Description: "Claim a ticket and set status to in_progress. Increments attempt counter and logs the claim.",
			InputSchema: ToolSchema{
				Type:     "object",
				Properties: map[string]Property{
					"ticket_id": {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
				},
				Required: []string{"ticket_id"},
			},
		},
		{
			Name:        "hadron_update_status",
			Description: "Update a ticket's status. Valid transitions: backlog->ready, ready->assigned, assigned->in_progress, in_progress->in_review/blocked, in_review->done/changes_requested, blocked->in_progress/ready, changes_requested->in_progress/ready.",
			InputSchema: ToolSchema{
				Type:     "object",
				Properties: map[string]Property{
					"ticket_id": {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"status":    {Type: "string", Description: "New status", Enum: []string{"backlog", "ready", "assigned", "in_progress", "in_review", "done", "blocked", "changes_requested"}},
				},
				Required: []string{"ticket_id", "status"},
			},
		},
		{
			Name:        "hadron_post_notes",
			Description: "Post agent notes to a ticket. Records approach taken, files modified, and decisions made.",
			InputSchema: ToolSchema{
				Type:     "object",
				Properties: map[string]Property{
					"ticket_id": {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"notes":     {Type: "string", Description: "Markdown notes from the agent"},
				},
				Required: []string{"ticket_id", "notes"},
			},
		},
		{
			Name:        "hadron_report_cost",
			Description: "Report token usage and cost for a ticket.",
			InputSchema: ToolSchema{
				Type:     "object",
				Properties: map[string]Property{
					"ticket_id":  {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"tokens_in":  {Type: "string", Description: "Input tokens (as string number)"},
					"tokens_out": {Type: "string", Description: "Output tokens (as string number)"},
					"dollars":    {Type: "string", Description: "Cost in USD (as string number)"},
					"model":      {Type: "string", Description: "Model used (e.g. claude-sonnet-4)"},
				},
				Required: []string{"ticket_id", "tokens_in", "tokens_out", "dollars"},
			},
		},
		{
			Name:        "hadron_report_criterion",
			Description: "Report pass/fail on a specific acceptance criterion for a ticket.",
			InputSchema: ToolSchema{
				Type:     "object",
				Properties: map[string]Property{
					"ticket_id":    {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"criterion_id": {Type: "string", Description: "Acceptance criterion ID (e.g. ac-1)"},
					"passed":       {Type: "string", Description: "true or false"},
					"notes":        {Type: "string", Description: "Optional notes about the criterion result"},
				},
				Required: []string{"ticket_id", "criterion_id", "passed"},
			},
		},
		{
			Name:        "hadron_complete_ticket",
			Description: "Mark a ticket as complete (moves to in_review). Completion is an explicit claim: a summary of what was done is required, and evidence (commit SHA, verification statement) should be included.",
			InputSchema: ToolSchema{
				Type:     "object",
				Properties: map[string]Property{
					"ticket_id":    {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"summary":      {Type: "string", Description: "Required. What was done: approach taken, files changed, decisions made"},
					"branch":       {Type: "string", Description: "Git branch name"},
					"pr_url":       {Type: "string", Description: "Pull request URL"},
					"commit_sha":   {Type: "string", Description: "Commit SHA of the completed work"},
					"verification": {Type: "string", Description: "How the work was verified, e.g. 'go test ./... — 42/42 passed'"},
				},
				Required: []string{"ticket_id", "summary"},
			},
		},
		{
			Name: "hadron_link_tickets",
			Description: "Create a typed link between two tickets: 'duplicates' (source is a duplicate of target), " +
				"'supersedes' (source replaces target), or 'related'. Use after hadron_search_tickets finds " +
				"overlapping work. Links are informational and do not change ticket status.",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"ticket_id": {Type: "string", Description: "Source ticket ID (display ID like CAT-19 or UUID)"},
					"target_id": {Type: "string", Description: "Target ticket ID (display ID like CAT-19 or UUID)"},
					"link_type": {Type: "string", Description: "Relationship type", Enum: []string{"duplicates", "supersedes", "related"}},
				},
				Required: []string{"ticket_id", "target_id", "link_type"},
			},
		},
		{
			Name:        "hadron_log",
			Description: "Append an execution log entry for a ticket. Used to record progress, thoughts, and events.",
			InputSchema: ToolSchema{
				Type:     "object",
				Properties: map[string]Property{
					"ticket_id":  {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"event_type": {Type: "string", Description: "Event type: started, progress, thought, error, completed", Enum: []string{"started", "progress", "thought", "error", "completed"}},
					"message":    {Type: "string", Description: "Log message"},
				},
				Required: []string{"ticket_id", "message"},
			},
		},
	}
}
