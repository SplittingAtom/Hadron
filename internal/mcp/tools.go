package mcp

import (
	"fmt"
	"sort"
	"strings"
)

// Toolset profiles keep an agent's context lean by exposing only the tools
// its role needs. Selected via HADRON_MCP_TOOLSET (default "full").
//
//   - worker: the execution loop — orient, pick up work, do it, report it.
//   - planner: triage and planning — survey, search, file, and link work,
//     without the tools to execute it.
var toolProfiles = map[string][]string{
	"worker": {
		"hadron_ignite",
		"hadron_next_ticket",
		"hadron_get_ticket",
		"hadron_get_spec",
		"hadron_claim_ticket",
		"hadron_update_status",
		"hadron_post_notes",
		"hadron_report_cost",
		"hadron_report_criterion",
		"hadron_complete_ticket",
		"hadron_log",
		"hadron_remember",
	},
	"planner": {
		"hadron_ignite",
		"hadron_list_tickets",
		"hadron_search_tickets",
		"hadron_create_ticket",
		"hadron_link_tickets",
		"hadron_get_ticket",
		"hadron_get_spec",
		"hadron_update_status",
		"hadron_remember",
	},
}

// toolsForProfile returns the tool definitions for a profile name.
// "" and "full" expose every tool.
func toolsForProfile(profile string) ([]Tool, error) {
	all := defineTools()
	if profile == "" || profile == "full" {
		return all, nil
	}

	names, ok := toolProfiles[profile]
	if !ok {
		valid := make([]string, 0, len(toolProfiles)+1)
		for p := range toolProfiles {
			valid = append(valid, p)
		}
		valid = append(valid, "full")
		sort.Strings(valid)
		return nil, fmt.Errorf("unknown HADRON_MCP_TOOLSET %q: must be one of %s", profile, strings.Join(valid, ", "))
	}

	include := make(map[string]bool, len(names))
	for _, n := range names {
		include[n] = true
	}

	var tools []Tool
	for _, t := range all {
		if include[t.Name] {
			tools = append(tools, t)
		}
	}
	return tools, nil
}

func defineTools() []Tool {
	return []Tool{
		{
			Name: "hadron_ignite",
			Description: "Call this FIRST at the start of every session. Returns a compact briefing: your " +
				"in-progress work, the ready (unblocked) queue by priority, blocked tickets, recent completions " +
				"with their evidence, work awaiting review, and active spec progress. One call replaces several " +
				"list queries and orients you before picking up work.",
			InputSchema: ToolSchema{
				Type:       "object",
				Properties: map[string]Property{},
			},
		},
		{
			Name:        "hadron_list_tickets",
			Description: "List tickets with optional filters, which combine with AND. Returns tickets for the current project.",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"status":         {Type: "string", Description: "Comma-separated statuses: backlog,ready,assigned,in_progress,in_review,done,blocked,changes_requested,cancelled"},
					"type":           {Type: "string", Description: "Comma-separated types: feature,enhancement,optimization,bug"},
					"priority":       {Type: "string", Description: "Comma-separated: critical,high,medium,low"},
					"spec_id":        {Type: "string", Description: "Filter by spec UUID"},
					"label":          {Type: "string", Description: "Comma-separated labels; a ticket must carry all of them"},
					"assigned_to":    {Type: "string", Description: "Agent the ticket is assigned to"},
					"q":              {Type: "string", Description: "Free text, matched like hadron_search_tickets"},
					"created_after":  {Type: "string", Description: "RFC 3339 timestamp or YYYY-MM-DD (midnight UTC), inclusive"},
					"created_before": {Type: "string", Description: "RFC 3339 timestamp or YYYY-MM-DD, exclusive"},
					"closed_after":   {Type: "string", Description: "Closed (done or cancelled) at or after this time; today's date lists what was closed today"},
					"closed_before":  {Type: "string", Description: "Closed before this time, exclusive"},
					"updated_after":  {Type: "string", Description: "Changed at or after this time"},
					"sort":           {Type: "string", Description: "created_at (default), updated_at, closed_at, started_at, completed_at, priority, status, ticket_type, display_id or title"},
					"order":          {Type: "string", Description: "desc (default) or asc"},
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
			Name: "hadron_create_ticket",
			Description: "Create a new ticket. ALWAYS run hadron_search_tickets first — if similar work exists, " +
				"update or link to it instead of filing a duplicate. idempotency_key is required so retries never " +
				"create duplicates: use a stable slug derived from the work (e.g. 'fix-login-redirect-loop'). " +
				"New tickets start in backlog; a human promotes them to ready.",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"title":           {Type: "string", Description: "Short imperative title"},
					"description":     {Type: "string", Description: "What needs doing and why; include context a fresh agent would need"},
					"idempotency_key": {Type: "string", Description: "Stable unique key for this logical ticket (max 255 chars); retries with the same key return the original ticket"},
					"type":            {Type: "string", Description: "Ticket type", Enum: []string{"feature", "enhancement", "optimization", "bug"}},
					"priority":        {Type: "string", Description: "Priority", Enum: []string{"critical", "high", "medium", "low"}},
					"spec_id":         {Type: "string", Description: "Spec UUID to attach the ticket to"},
					"effort":          {Type: "string", Description: "Effort estimate", Enum: []string{"trivial", "small", "medium", "large", "epic"}},
				},
				Required: []string{"title", "description", "idempotency_key"},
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
				Type: "object",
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
				Type: "object",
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
				Type: "object",
				Properties: map[string]Property{
					"ticket_id": {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
				},
				Required: []string{"ticket_id"},
			},
		},
		{
			Name:        "hadron_update_status",
			Description: "Update a ticket's status. Valid transitions: backlog->ready, ready->assigned, assigned->in_progress, in_progress->in_review/blocked, in_review->done/changes_requested, blocked->in_progress/ready, changes_requested->in_progress/ready. Any open status->cancelled, which needs a reason. done and cancelled are final.",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"ticket_id": {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"status":    {Type: "string", Description: "New status", Enum: []string{"backlog", "ready", "assigned", "in_progress", "in_review", "done", "blocked", "changes_requested", "cancelled"}},
					"reason":    {Type: "string", Description: "Why. Required when the new status is cancelled"},
				},
				Required: []string{"ticket_id", "status"},
			},
		},
		{
			Name:        "hadron_post_notes",
			Description: "Post agent notes to a ticket. Records approach taken, files modified, and decisions made.",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"ticket_id": {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"notes":     {Type: "string", Description: "Markdown notes from the agent"},
				},
				Required: []string{"ticket_id", "notes"},
			},
		},
		{
			Name:        "hadron_report_cost",
			Description: "Report token usage and cost for a ticket. Each report adds to the ticket's total, so report what was spent since your last report, not a running total, and do not repeat a report that succeeded.",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"ticket_id":  {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"tokens_in":  {Type: "string", Description: "Input tokens (as string number)"},
					"tokens_out": {Type: "string", Description: "Output tokens (as string number)"},
					"dollars":    {Type: "string", Description: "Cost in USD (as string number)"},
					"model":      {Type: "string", Description: "Model used (e.g. claude-sonnet-4)"},
					"estimated":  {Type: "string", Description: "Set to false when the figures are measured usage; counted as an estimate when omitted or true", Enum: []string{"true", "false"}},
				},
				Required: []string{"ticket_id", "tokens_in", "tokens_out", "dollars"},
			},
		},
		{
			Name:        "hadron_report_criterion",
			Description: "Report pass/fail on a specific acceptance criterion for a ticket.",
			InputSchema: ToolSchema{
				Type: "object",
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
				Type: "object",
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
			Name: "hadron_remember",
			Description: "Store a durable project memory: a convention, gotcha, architectural decision, or " +
				"insight that future sessions need. Memories are shown at the top of every hadron_ignite " +
				"briefing. Keep them concise and self-contained (one fact each); do not store ticket-specific " +
				"detail that belongs in ticket notes.",
			InputSchema: ToolSchema{
				Type: "object",
				Properties: map[string]Property{
					"body": {Type: "string", Description: "The insight to remember, max 4000 chars (e.g. 'Migrations run via docker compose exec api hadron migrate up — no Go on host')"},
				},
				Required: []string{"body"},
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
				Type: "object",
				Properties: map[string]Property{
					"ticket_id":  {Type: "string", Description: "Ticket ID (display ID like CAT-19 or UUID)"},
					"event_type": {Type: "string", Description: "Event type: started, progress, thought, error, completed", Enum: []string{"started", "progress", "thought", "error", "completed"}},
					"kind":       {Type: "string", Description: "What sort of note this is; info when omitted", Enum: []string{"info", "warning", "decision", "queue_drop", "flake"}},
					"message":    {Type: "string", Description: "Log message"},
				},
				Required: []string{"ticket_id", "message"},
			},
		},
	}
}
