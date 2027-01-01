package models

import (
	"fmt"

	"github.com/google/uuid"
)

// StartRunRequest is the body of POST /runs: one launch of a sub-agent. The
// run starts as running.
type StartRunRequest struct {
	// Role is one of RunRoles; a run that names none is an implementer.
	Role  RunRole `json:"role,omitempty"`
	Model string  `json:"model,omitempty" max:"100"`
	Label string  `json:"label,omitempty" max:"255"`
	// Lane, Wave and Ticket name records of the project by display id
	// (HDN-L3, HDN-L3-W2, HDN-12) or by UUID. A run that names a wave and no
	// lane is in the wave's lane.
	Lane   string `json:"lane,omitempty"`
	Wave   string `json:"wave,omitempty"`
	Ticket string `json:"ticket,omitempty"`
	// ResumedFrom is the earlier run this one continues, and ParentRunID the
	// run that launched it. Both are runs of the project.
	ResumedFrom *uuid.UUID `json:"resumed_from,omitempty" ref:"run"`
	ParentRunID *uuid.UUID `json:"parent_run_id,omitempty" ref:"run"`
	Worktree    string     `json:"worktree,omitempty"`
	Branch      string     `json:"branch,omitempty" max:"255"`
	// Estimated says whether the run's figures will be an estimate. As with
	// a cost report, they count as measured only when this is false.
	Estimated *bool `json:"estimated,omitempty"`
}

// RunUsageFields are the figures a run carries. They are the run's totals so
// far, not an amount to add: sending one replaces what the run held.
type RunUsageFields struct {
	TokensIn  *int64   `json:"tokens_in,omitempty"`
	TokensOut *int64   `json:"tokens_out,omitempty"`
	Dollars   *float64 `json:"dollars,omitempty"`
	Estimated *bool    `json:"estimated,omitempty"`
}

// MaxRunDollars is the most a run's dollars can be: what the column holds.
const MaxRunDollars = 99_999_999

// Validate refuses a negative figure, and dollars beyond what a run can hold.
func (u RunUsageFields) Validate() error {
	const want = "expected a number that is zero or more"
	switch {
	case u.TokensIn != nil && *u.TokensIn < 0:
		return &InvalidUsageError{Field: "tokens_in", Message: want}
	case u.TokensOut != nil && *u.TokensOut < 0:
		return &InvalidUsageError{Field: "tokens_out", Message: want}
	case u.Dollars != nil && *u.Dollars < 0:
		return &InvalidUsageError{Field: "dollars", Message: want}
	case u.Dollars != nil && *u.Dollars > MaxRunDollars:
		return &InvalidUsageError{Field: "dollars", Message: fmt.Sprintf("expected at most %d", MaxRunDollars)}
	}
	return nil
}

// InvalidUsageError is the refusal of a run's figures.
type InvalidUsageError struct {
	Field   string
	Message string
}

func (e *InvalidUsageError) Error() string {
	return e.Field + ": " + e.Message
}

// UpdateRunRequest is the body of PATCH /runs/{id}. Only the fields sent
// change.
type UpdateRunRequest struct {
	Model    *string `json:"model,omitempty" max:"100"`
	Label    *string `json:"label,omitempty" max:"255"`
	Worktree *string `json:"worktree,omitempty"`
	Branch   *string `json:"branch,omitempty" max:"255"`
	RunUsageFields
}

// EndRunRequest is the body of POST /runs/{id}/end.
type EndRunRequest struct {
	// Status is how the run ended: succeeded, failed or abandoned.
	Status  RunStatus `json:"status" openapi:"required"`
	Outcome string    `json:"outcome,omitempty"`
	Model   *string   `json:"model,omitempty" max:"100"`
	RunUsageFields
}

// AgentRunView is a run as the API returns it.
type AgentRunView struct {
	AgentRun
	// LaneDisplayID, WaveDisplayID and TicketDisplayID name the run's lane,
	// wave and ticket the way a person does (HDN-L3, HDN-L3-W2, HDN-12).
	// Each is left out when the run has no such record, and the ticket's when
	// the ticket has no display id.
	LaneDisplayID   string `json:"lane_display_id,omitempty"`
	WaveDisplayID   string `json:"wave_display_id,omitempty"`
	TicketDisplayID string `json:"ticket_display_id,omitempty"`
	// DurationSeconds is how long the run has been running, or how long it
	// ran when it has ended.
	DurationSeconds int64 `json:"duration_seconds"`
	// Overdue and OverdueAfterSeconds are computed each time the run is read
	// and never stored (see SetHealth).
	Overdue             bool  `json:"overdue" doc:"True for a running run that has been running for more than its role's run_overdue_minutes in the project's settings. Always false for a run that has ended. Computed when the run is read."`
	OverdueAfterSeconds int64 `json:"overdue_after_seconds,omitempty" doc:"The threshold of the run's role, in seconds: the run is overdue once duration_seconds is past it. Left out when the run has ended."`
	// Warning is set on the answer to POST /runs when the run was started
	// with the lane already at its agent cap: "over agent cap 3/2 in lane
	// HDN-L1", the runs now running over the cap. The same text is in
	// meta.warnings.
	Warning string `json:"warning,omitempty" doc:"Set on the answer to POST /runs when the run was started with its lane already at its agent cap: over agent cap 3/2 in lane HDN-L1 (3 running, a cap of 2). The same text is in meta.warnings."`
}
