package models

import (
	"time"

	"github.com/google/uuid"
)

// RunRole says what a sub-agent was launched to do.
type RunRole string

const (
	RunRoleImplementer RunRole = "implementer"
	RunRoleReviewer    RunRole = "reviewer"
	RunRoleChore       RunRole = "chore"
	RunRoleOther       RunRole = "other"
)

// RunRoles lists every run role. The check constraint on agent_runs.role
// holds the same list.
var RunRoles = []RunRole{RunRoleImplementer, RunRoleReviewer, RunRoleChore, RunRoleOther}

// RunStatus is where an agent run stands.
type RunStatus string

const (
	RunStatusRunning   RunStatus = "running"
	RunStatusSucceeded RunStatus = "succeeded"
	RunStatusFailed    RunStatus = "failed"
	RunStatusAbandoned RunStatus = "abandoned"
)

// RunStatuses lists every run status. The check constraint on
// agent_runs.status holds the same list.
var RunStatuses = []RunStatus{RunStatusRunning, RunStatusSucceeded, RunStatusFailed, RunStatusAbandoned}

// IsEnded reports whether the run is over. Running is the only status that is
// not, and a run never returns to it.
func (s RunStatus) IsEnded() bool {
	return s != RunStatusRunning
}

// AgentRun is one launch of a sub-agent. A ticket's cost is the sum of its
// runs.
type AgentRun struct {
	ID uuid.UUID `json:"id"`
	// DisplayID is the run's short reference, HDN-R12. It is accepted
	// wherever the UUID is.
	DisplayID string     `json:"display_id"`
	ProjectID uuid.UUID  `json:"project_id"`
	LaneID    *uuid.UUID `json:"lane_id,omitempty"`
	WaveID    *uuid.UUID `json:"wave_id,omitempty"`
	TicketID  *uuid.UUID `json:"ticket_id,omitempty"`
	Role      RunRole    `json:"role"`
	Model     string     `json:"model,omitempty"`
	Label     string     `json:"label,omitempty"`
	// ParentRunID is the run that launched this one, for a sub-agent of a
	// sub-agent.
	ParentRunID *uuid.UUID `json:"parent_run_id,omitempty"`
	Worktree    string     `json:"worktree,omitempty"`
	Branch      string     `json:"branch,omitempty"`
	Status      RunStatus  `json:"status"`
	Outcome     string     `json:"outcome,omitempty"`
	// ResumedFrom is the earlier run this one continues.
	ResumedFrom *uuid.UUID `json:"resumed_from,omitempty"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	TokensIn    int64      `json:"tokens_in"`
	TokensOut   int64      `json:"tokens_out"`
	Dollars     float64    `json:"dollars"`
	// Estimated says which side of a total the run's figures count on: true
	// for estimated, false for measured.
	Estimated bool      `json:"estimated"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
