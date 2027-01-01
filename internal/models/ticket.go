package models

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

type TicketStatus string

const (
	TicketStatusBacklog          TicketStatus = "backlog"
	TicketStatusReady            TicketStatus = "ready"
	TicketStatusAssigned         TicketStatus = "assigned"
	TicketStatusInProgress       TicketStatus = "in_progress"
	TicketStatusInReview         TicketStatus = "in_review"
	TicketStatusDone             TicketStatus = "done"
	TicketStatusBlocked          TicketStatus = "blocked"
	TicketStatusChangesRequested TicketStatus = "changes_requested"
	TicketStatusCancelled        TicketStatus = "cancelled"
)

// IsClosed reports whether the status ends a ticket's life: the work was
// accepted (done) or will not be done (cancelled). Every other status is open.
func (s TicketStatus) IsClosed() bool {
	return s == TicketStatusDone || s == TicketStatusCancelled
}

// ValidTicketTransitions lists where a ticket may go from each status. A
// closed status has no entry: done and cancelled are final, except for a
// reopen (TicketService.Reopen), which is not a transition and takes an owner
// key. Every open status may be cancelled, which needs a reason (see
// TicketService.Transition).
var ValidTicketTransitions = map[TicketStatus][]TicketStatus{
	TicketStatusBacklog:          {TicketStatusReady, TicketStatusCancelled},
	TicketStatusReady:            {TicketStatusAssigned, TicketStatusCancelled},
	TicketStatusAssigned:         {TicketStatusInProgress, TicketStatusReady, TicketStatusCancelled},
	TicketStatusInProgress:       {TicketStatusInReview, TicketStatusBlocked, TicketStatusCancelled},
	TicketStatusInReview:         {TicketStatusDone, TicketStatusChangesRequested, TicketStatusCancelled},
	TicketStatusBlocked:          {TicketStatusInProgress, TicketStatusReady, TicketStatusCancelled},
	TicketStatusChangesRequested: {TicketStatusInProgress, TicketStatusReady, TicketStatusCancelled},
}

type TicketType string

const (
	TicketTypeFeature      TicketType = "feature"
	TicketTypeEnhancement  TicketType = "enhancement"
	TicketTypeOptimization TicketType = "optimization"
	TicketTypeBug          TicketType = "bug"
)

type Priority string

const (
	PriorityCritical Priority = "critical"
	PriorityHigh     Priority = "high"
	PriorityMedium   Priority = "medium"
	PriorityLow      Priority = "low"
)

type Effort string

const (
	EffortTrivial Effort = "trivial"
	EffortSmall   Effort = "small"
	EffortMedium  Effort = "medium"
	EffortLarge   Effort = "large"
	EffortEpic    Effort = "epic"
)

type Ticket struct {
	ID           uuid.UUID  `json:"id"`
	DisplayID    string     `json:"display_id,omitempty"`
	ProjectID    uuid.UUID  `json:"project_id"`
	SubProjectID *uuid.UUID `json:"sub_project_id,omitempty"`
	SpecID       *uuid.UUID `json:"spec_id,omitempty"`
	ParentID     *uuid.UUID `json:"parent_ticket_id,omitempty"`

	Title              string                `json:"title"`
	Description        string                `json:"description"`
	AcceptanceCriteria []AcceptanceCriterion `json:"acceptance_criteria"`
	TicketType         TicketType            `json:"ticket_type"`
	Priority           Priority              `json:"priority"`
	Effort             Effort                `json:"effort,omitempty"`
	Labels             []string              `json:"labels,omitempty"`

	Branch         string `json:"branch,omitempty"`
	PullRequestURL string `json:"pull_request_url,omitempty"`
	TargetBranch   string `json:"target_branch,omitempty"`
	Repository     string `json:"repository,omitempty"`

	Status        TicketStatus `json:"status"`
	AssignedTo    string       `json:"assigned_to,omitempty"`
	AgentProvider string       `json:"agent_provider,omitempty"`
	StartedAt     *time.Time   `json:"started_at,omitempty"`
	CompletedAt   *time.Time   `json:"completed_at,omitempty"`
	// ClosedAt and ClosedBy are set when the ticket enters done or cancelled,
	// and no later edit changes them.
	ClosedAt   *time.Time `json:"closed_at,omitempty"`
	ClosedBy   string     `json:"closed_by,omitempty"`
	AgentNotes string     `json:"agent_notes,omitempty"`
	Attempts   int        `json:"attempts"`
	Cost       *AgentCost `json:"cost,omitempty"`

	// Stage is where the ticket stands in the pipeline. It is derived when
	// the ticket is read and cannot be set; see DeriveStage.
	Stage Stage `json:"stage,omitempty" doc:"Where the ticket stands in the pipeline, read off its latest milestone event: building, in_ci, in_review, in_merge_queue, merged or deployed; waiting_on_owner while it has an open decision. Read-only. Absent for a ticket that is not in progress and has no milestone events."`

	CriteriaResults []CriterionResult `json:"criteria_results,omitempty"`
	Reviewer        string            `json:"reviewer,omitempty"`
	ReviewNotes     string            `json:"review_notes,omitempty"`

	// Completion evidence: the agent's explicit claim of what was done
	// and how it was verified.
	CompletionSummary string `json:"completion_summary,omitempty"`
	CommitSHA         string `json:"commit_sha,omitempty"`
	Verification      string `json:"verification,omitempty"`
	// Evidence is what else shows the work was done.
	Evidence []string `json:"evidence,omitempty" doc:"What else shows that the work was done, each item a URL or Markdown: a table of figures, a statement of what was checked."`

	Blocks    []uuid.UUID `json:"blocks,omitempty"`
	BlockedBy []uuid.UUID `json:"blocked_by,omitempty"`
	// Dependencies describes the tickets in Blocks and BlockedBy: both
	// directions, with display id, title and status.
	Dependencies []TicketDependency `json:"dependencies,omitempty"`
	Links        []TicketLink       `json:"links,omitempty"`
	// References are the tickets named by display id in the ticket's text.
	// Only GET /tickets/{id} fills them in.
	References []TicketReference `json:"references,omitempty"`
	// Decisions are the current decisions, open and decided, that bear on the
	// ticket: those about the ticket, about its spec, and about a lane it is
	// in. Only GET /tickets/{id} fills them in.
	Decisions []TicketDecision `json:"decisions,omitempty"`

	IdempotencyKey string `json:"idempotency_key,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// DeletedAt is set when the ticket has been deleted. A deleted ticket keeps
	// its display id, is left out of lists and search, and can still be read by
	// id; it cannot be changed.
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	DeletedBy string     `json:"deleted_by,omitempty"`
}

// CreateTicketRequest is the body of POST /tickets. Everything it describes
// is written together or not at all.
//
// ParentID, Blocks, BlockedBy and the links name tickets of the same project,
// each by UUID or by display id such as HDN-12.
type CreateTicketRequest struct {
	SubProjectID       *uuid.UUID            `json:"sub_project_id,omitempty"`
	SpecID             *uuid.UUID            `json:"spec_id,omitempty" ref:"spec"`
	ParentID           string                `json:"parent_ticket_id,omitempty"`
	Title              string                `json:"title" max:"500" openapi:"required"`
	Description        string                `json:"description" openapi:"required"`
	AcceptanceCriteria []AcceptanceCriterion `json:"acceptance_criteria,omitempty"`
	TicketType         TicketType            `json:"ticket_type"`
	Priority           Priority              `json:"priority"`
	Effort             Effort                `json:"effort,omitempty"`
	Labels             []string              `json:"labels,omitempty"`
	TargetBranch       string                `json:"target_branch,omitempty" max:"100"`
	Repository         string                `json:"repository,omitempty" max:"500"`
	// Status is backlog (the default) or ready. Every later status is
	// reached by a claim or a transition. The service refuses any other
	// value and names those two, so the decoder's check of the whole enum
	// is switched off.
	Status         TicketStatus        `json:"status,omitempty" enum:"-" doc:"backlog (when left out) or ready. Every later status is reached by a claim or a transition."`
	Blocks         []string            `json:"blocks,omitempty"`
	BlockedBy      []string            `json:"blocked_by,omitempty"`
	Links          []LinkTicketRequest `json:"links,omitempty"`
	IdempotencyKey string              `json:"idempotency_key,omitempty" max:"255"`
	// Wave places the new ticket in a wave that is not closed, and
	// WavePosition says where: 1 is first. Left out, the ticket goes last.
	Wave         string `json:"wave,omitempty" doc:"A wave of this project to place the ticket in: its display id, such as HDN-L3-W2, or its UUID. The wave must not be closed or cancelled."`
	WavePosition *int   `json:"wave_position,omitempty" doc:"The ticket's rank in the wave, from 1; the tickets at and after it move down. Last when left out. It needs wave."`
}

type UpdateTicketRequest struct {
	// SubProjectID moves the ticket to another sub-project.
	SubProjectID *uuid.UUID `json:"sub_project_id,omitempty" openapi:"nullable" expect:"the UUID of a sub-project, or null to take the ticket out of its sub-project" doc:"A sub-project to move the ticket to, or null to take it out of its sub-project."`
	// DetachSubProject takes the ticket out of its sub-project. The handler
	// sets it when the body carries "sub_project_id": null; leaving
	// sub_project_id out changes nothing.
	DetachSubProject bool `json:"-"`
	// SpecID moves the ticket to another spec of the same project.
	SpecID *uuid.UUID `json:"spec_id,omitempty" ref:"spec" openapi:"nullable" expect:"the display id (HDN-S3) or UUID of a spec, or null to take the ticket out of its spec" doc:"A spec of this project to move the ticket to, or null to take it out of its spec."`
	// DetachSpec takes the ticket out of its spec. The handler sets it when
	// the body carries "spec_id": null; leaving spec_id out changes nothing.
	DetachSpec         bool                  `json:"-"`
	Title              *string               `json:"title,omitempty" max:"500"`
	Description        *string               `json:"description,omitempty"`
	AcceptanceCriteria []AcceptanceCriterion `json:"acceptance_criteria,omitempty"`
	TicketType         *TicketType           `json:"ticket_type,omitempty"`
	Priority           *Priority             `json:"priority,omitempty"`
	Effort             *Effort               `json:"effort,omitempty"`
	Labels             []string              `json:"labels,omitempty"`
	TargetBranch       *string               `json:"target_branch,omitempty" max:"100"`
	Repository         *string               `json:"repository,omitempty" max:"500"`
	Reviewer           *string               `json:"reviewer,omitempty" max:"255"`
	ReviewNotes        *string               `json:"review_notes,omitempty"`
}

type TransitionTicketRequest struct {
	Status TicketStatus `json:"status" openapi:"required"`
	// Reason says why. It is required to cancel a ticket.
	Reason string `json:"reason,omitempty"`
	// AgentID names who is making the change, as in a claim. When the move
	// closes the ticket it is recorded as closed_by.
	AgentID string `json:"agent_id,omitempty" max:"255"`
}

// ReopenTicketRequest returns a done or cancelled ticket to ready. Only an
// owner key may send it.
type ReopenTicketRequest struct {
	// Reason says why the ticket is open again. It is required and logged.
	Reason string `json:"reason" openapi:"required"`
	// AgentID names who is reopening it; otherwise the owner key is named.
	AgentID string `json:"agent_id,omitempty" max:"255"`
}

type ClaimTicketRequest struct {
	AgentID       string `json:"agent_id" max:"255"`
	AgentProvider string `json:"agent_provider" max:"100"`
}

type CompleteTicketRequest struct {
	Summary        string `json:"summary" openapi:"required"`
	Branch         string `json:"branch,omitempty" max:"255"`
	PullRequestURL string `json:"pr_url,omitempty" max:"500"`
	CommitSHA      string `json:"commit_sha,omitempty" max:"64"`
	Verification   string `json:"verification,omitempty"`
	// Evidence replaces the stored items when it is sent.
	Evidence []string `json:"evidence,omitempty" doc:"What else shows that the work was done, each item a URL or Markdown: a table of figures, a statement of what was checked. At most 20 items of 20,000 characters."`
}

// Limits of a completion's evidence.
const (
	MaxEvidenceItems = 20
	MaxEvidenceItem  = 20_000
)

// IsEmpty reports whether the request carries nothing.
func (r CompleteTicketRequest) IsEmpty() bool {
	return r.Summary == "" && r.Branch == "" && r.PullRequestURL == "" && r.CommitSHA == "" && r.Verification == "" && len(r.Evidence) == 0
}

// CheckEvidence refuses an evidence item that says nothing or is too long,
// and too many items.
func (r CompleteTicketRequest) CheckEvidence() error {
	if len(r.Evidence) > MaxEvidenceItems {
		return fmt.Errorf("evidence: at most %d items, got %d", MaxEvidenceItems, len(r.Evidence))
	}
	for i, item := range r.Evidence {
		switch {
		case strings.TrimSpace(item) == "":
			return fmt.Errorf("evidence[%d]: is empty; each item is a URL or Markdown", i)
		case len(item) > MaxEvidenceItem:
			return fmt.Errorf("evidence[%d]: must be %d characters or fewer, got %d", i, MaxEvidenceItem, len(item))
		}
	}
	return nil
}

// ReportCostRequest is one cost report. It holds what was spent since the
// last report, not a running total: reports add up.
type ReportCostRequest struct {
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Dollars   float64 `json:"dollars"`
	Model     string  `json:"model,omitempty"`
	// Estimated says whether the figures are an estimate. A report counts as
	// measured only when it says so with "estimated": false; one that does
	// not send the field counts as estimated, because measured is the
	// stronger claim.
	Estimated *bool `json:"estimated,omitempty"`
}

// IsEstimated reports which side of the total the report adds to.
func (r ReportCostRequest) IsEstimated() bool {
	return r.Estimated == nil || *r.Estimated
}

type ReportCriterionRequest struct {
	Passed bool   `json:"passed"`
	Notes  string `json:"notes,omitempty"`
}

type PostNotesRequest struct {
	Notes string `json:"notes"`
}

type AppendLogRequest struct {
	EventType string `json:"event_type" max:"50"`
	// Kind is one of models.LogKinds; an entry that sends none is info.
	Kind     string `json:"kind,omitempty"`
	Message  string `json:"message"`
	Metadata any    `json:"metadata,omitempty"`
}

// TicketSortMatch puts the tickets that match TicketFilter.Query best first.
// It is not a column, and the REST list does not take it.
const TicketSortMatch = "match"

// TicketFilter narrows a ticket query. Every field that is set must match, so
// filters combine with AND; a field holding several values matches any of
// them, except Labels, where a ticket must carry all of them. It is shared by
// the list, the count and the summary, so they agree on what a filter means.
type TicketFilter struct {
	Status       []TicketStatus
	TicketType   []TicketType
	Priority     []Priority
	SpecID       *uuid.UUID
	SubProjectID *uuid.UUID
	AssignedTo   *string
	Labels       []string
	// Search is a plain substring match on title, display id and description.
	Search string
	// Query is free text matched the way GET /tickets/search matches it.
	Query string
	// The *After bounds are inclusive and the *Before bounds exclusive, so a
	// pair of them describes a half-open range such as one day.
	CreatedAfter  *time.Time
	CreatedBefore *time.Time
	ClosedAfter   *time.Time
	ClosedBefore  *time.Time
	UpdatedAfter  *time.Time
	Sort          string
	Order         string
	// Stage selects tickets whose derived stage is any of these.
	Stage []Stage
	// Lane selects the tickets held by any wave of a lane, and Wave the
	// tickets held by one wave, whatever the wave's status. A lane or wave
	// that does not exist selects nothing.
	Lane *LaneRef
	Wave *WaveRef
}

// TicketSummary counts the tickets a filter selects, grouped four ways.
type TicketSummary struct {
	Total int `json:"total"`
	// ByStatus has an entry for every status, zero included.
	ByStatus map[TicketStatus]int `json:"by_status"`
	// ByLabel has an entry for each label in use. A ticket with several
	// labels is counted under each, so the entries do not add up to Total.
	ByLabel map[string]int `json:"by_label"`
	// ByLane and ByWave are keyed by display id (HDN-L3, HDN-L3-W2) and have
	// an entry for each lane and wave that holds one of the tickets. A ticket
	// is counted under every wave that holds it, closed waves included, and
	// once under each of their lanes; a ticket in no wave is in neither. Both
	// are empty for a project without lanes.
	ByLane map[string]int `json:"by_lane"`
	ByWave map[string]int `json:"by_wave"`
}

// TicketCount is the answer of GET /tickets/count.
type TicketCount struct {
	Count int `json:"count"`
}

// TicketSortColumns are the columns GET /tickets can sort by. The value says
// whether the column can be NULL; those sort after the tickets that have one.
var TicketSortColumns = map[string]bool{
	"created_at":   false,
	"updated_at":   false,
	"closed_at":    true,
	"started_at":   true,
	"completed_at": true,
	"priority":     false,
	"status":       false,
	"ticket_type":  false,
	"display_id":   true,
	"title":        false,
}

// TicketStatuses, TicketTypes and Priorities list every value of their enum,
// in the order an error message should show them.
var (
	TicketStatuses = []TicketStatus{
		TicketStatusBacklog, TicketStatusReady, TicketStatusAssigned, TicketStatusInProgress,
		TicketStatusInReview, TicketStatusDone, TicketStatusBlocked, TicketStatusChangesRequested,
		TicketStatusCancelled,
	}
	TicketTypes = []TicketType{TicketTypeFeature, TicketTypeEnhancement, TicketTypeOptimization, TicketTypeBug}
	Priorities  = []Priority{PriorityCritical, PriorityHigh, PriorityMedium, PriorityLow}
)

// TicketLinkType is a typed, non-blocking relationship between tickets.
type TicketLinkType string

const (
	LinkTypeDuplicates TicketLinkType = "duplicates"
	LinkTypeSupersedes TicketLinkType = "supersedes"
	LinkTypeRelated    TicketLinkType = "related"
)

// Valid reports whether t is one of LinkTypes.
func (t TicketLinkType) Valid() bool {
	return slices.Contains(LinkTypes, t)
}

// TicketLink describes a typed link from the perspective of the ticket it is
// attached to. Direction "out" means this ticket duplicates/supersedes/relates
// to the linked ticket; "in" means the linked ticket points here.
type TicketLink struct {
	Type      TicketLinkType `json:"type"`
	Direction string         `json:"direction"`
	TicketID  uuid.UUID      `json:"ticket_id"`
	DisplayID string         `json:"display_id,omitempty"`
	Title     string         `json:"title"`
	Status    TicketStatus   `json:"status"`
	// Deleted is true when the ticket at the other end has been deleted.
	Deleted bool `json:"deleted,omitempty"`
}

// Dependency directions, from the perspective of the ticket they are shown on.
const (
	DependencyBlocks    = "blocks"
	DependencyBlockedBy = "blocked_by"
)

// TicketDependency describes one dependency from the perspective of the ticket
// it is attached to. Direction "blocked_by" means the other ticket must be
// finished before this one can start; "blocks" means this ticket must be
// finished before the other can start.
type TicketDependency struct {
	Direction string       `json:"direction"`
	TicketID  uuid.UUID    `json:"ticket_id"`
	DisplayID string       `json:"display_id,omitempty"`
	Title     string       `json:"title"`
	Status    TicketStatus `json:"status"`
	// Blocking is true while the dependency holds the blocked ticket up: its
	// blocker is neither done, cancelled nor deleted.
	Blocking bool `json:"blocking"`
	// Deleted is true when the ticket at the other end has been deleted.
	Deleted bool `json:"deleted,omitempty"`
}

// DependencyRequest names dependencies to add to or remove from a ticket. Each
// entry is a UUID or a display id (HDN-12) of a ticket in the same project.
// BlockedBy lists tickets that must be finished before this one can start;
// Blocks lists tickets that cannot start until this one is finished.
type DependencyRequest struct {
	BlockedBy []string `json:"blocked_by,omitempty"`
	Blocks    []string `json:"blocks,omitempty"`
}

// LinkTicketRequest creates a typed link. TicketID accepts a UUID or display ID.
type LinkTicketRequest struct {
	TicketID string         `json:"ticket_id" openapi:"required"`
	LinkType TicketLinkType `json:"link_type" openapi:"required"`
}

// TicketSearchResult is a ticket with a similarity score (0..1) from
// trigram-based duplicate search.
type TicketSearchResult struct {
	Ticket
	Score float64 `json:"score"`
}

type TicketSearchResponse struct {
	Query   string               `json:"query"`
	Results []TicketSearchResult `json:"results"`
}
