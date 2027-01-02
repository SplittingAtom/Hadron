package models

import (
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// GateStatus is where a gate stands. A gate is open while its lane is worked,
// submitted when the owner is asked to decide, and then approved or rejected.
type GateStatus string

const (
	GateStatusOpen      GateStatus = "open"
	GateStatusSubmitted GateStatus = "submitted"
	GateStatusApproved  GateStatus = "approved"
	GateStatusRejected  GateStatus = "rejected"
)

// GateStatuses lists every gate status. The check constraint on gates.status
// holds the same list.
var GateStatuses = []GateStatus{GateStatusOpen, GateStatusSubmitted, GateStatusApproved, GateStatusRejected}

func (GateStatus) EnumName() string     { return "gate status" }
func (GateStatus) EnumValues() []string { return enumStrings(GateStatuses) }

// AwaitsOwner reports whether the gate is waiting for the owner's decision.
func (s GateStatus) AwaitsOwner() bool { return s == GateStatusSubmitted }

// Editable reports whether the gate's checklist may change and the gate may
// be submitted: it is open, or was rejected and is being reworked.
func (s GateStatus) Editable() bool { return s == GateStatusOpen || s == GateStatusRejected }

// ValidGateTransitions lists where a gate may go from each status. Approved
// has no entry: it is final, and it closes the gate's lane. A rejected gate is
// the same record submitted again, not a new one. A submitted gate that is
// withdrawn before the owner decides returns to where it was submitted from:
// open, or rejected.
var ValidGateTransitions = map[GateStatus][]GateStatus{
	GateStatusOpen:      {GateStatusSubmitted},
	GateStatusSubmitted: {GateStatusApproved, GateStatusRejected, GateStatusOpen},
	GateStatusRejected:  {GateStatusSubmitted},
}

// GateItemKind says what a checklist item asks for.
type GateItemKind string

const (
	GateItemKindCheck      GateItemKind = "check"
	GateItemKindDecision   GateItemKind = "decision"
	GateItemKindDeployStep GateItemKind = "deploy_step"
)

// GateItemKinds lists every item kind. The check constraint on
// gate_items.kind holds the same list.
var GateItemKinds = []GateItemKind{GateItemKindCheck, GateItemKindDecision, GateItemKindDeployStep}

func (GateItemKind) EnumName() string     { return "gate item kind" }
func (GateItemKind) EnumValues() []string { return enumStrings(GateItemKinds) }

// GateItemState is where a checklist item stands. An item that is not open is
// resolved: done, or waived with a note.
type GateItemState string

const (
	GateItemStateOpen   GateItemState = "open"
	GateItemStateDone   GateItemState = "done"
	GateItemStateWaived GateItemState = "waived"
)

// GateItemStates lists every item state. The check constraint on
// gate_items.state holds the same list.
var GateItemStates = []GateItemState{GateItemStateOpen, GateItemStateDone, GateItemStateWaived}

func (GateItemState) EnumName() string     { return "gate item state" }
func (GateItemState) EnumValues() []string { return enumStrings(GateItemStates) }

// DeployStatus is where a deploy stands.
type DeployStatus string

const (
	DeployStatusRunning    DeployStatus = "running"
	DeployStatusSucceeded  DeployStatus = "succeeded"
	DeployStatusFailed     DeployStatus = "failed"
	DeployStatusRolledBack DeployStatus = "rolled_back"
)

// DeployStatuses lists every deploy status. The check constraint on
// deploys.status holds the same list.
var DeployStatuses = []DeployStatus{DeployStatusRunning, DeployStatusSucceeded, DeployStatusFailed, DeployStatusRolledBack}

func (DeployStatus) EnumName() string     { return "deploy status" }
func (DeployStatus) EnumValues() []string { return enumStrings(DeployStatuses) }

// IsFinished reports whether the deploy has ended, whatever the result.
func (s DeployStatus) IsFinished() bool { return s != DeployStatusRunning }

// ValidDeployTransitions lists where a deploy may go from each status. A
// running deploy is finished with one of the three results; one that
// succeeded may be rolled back afterwards. Failed and rolled_back are final.
var ValidDeployTransitions = map[DeployStatus][]DeployStatus{
	DeployStatusRunning:   {DeployStatusSucceeded, DeployStatusFailed, DeployStatusRolledBack},
	DeployStatusSucceeded: {DeployStatusRolledBack},
}

// Gate is where a lane ends: the owner approves it, which closes the lane, or
// rejects it, which returns the lane to active. A lane has one gate at a time.
type Gate struct {
	ID        uuid.UUID `json:"id"`
	ProjectID uuid.UUID `json:"project_id"`
	LaneID    uuid.UUID `json:"lane_id"`
	// Seq is the gate's number within its lane, from 1. DisplayID is built
	// from it and the lane's display id: HDN-L2-G1.
	Seq           int        `json:"seq"`
	DisplayID     string     `json:"display_id"`
	LaneDisplayID string     `json:"lane_display_id"`
	Title         string     `json:"title"`
	Status        GateStatus `json:"status"`
	// Evidence is Markdown: what the owner is asked to look at. It is given
	// when the gate is submitted and replaced when it is submitted again.
	Evidence string `json:"evidence,omitempty"`
	// Round counts the submissions: 0 before the first, 2 for a gate that was
	// rejected once and submitted again.
	Round int `json:"round"`
	// Submission counts the submissions too, those that were withdrawn
	// included, so it never goes down. A user acceptance mark is for one.
	Submission  int        `json:"submission"`
	CreatedBy   string     `json:"created_by,omitempty"`
	SubmittedBy string     `json:"submitted_by,omitempty"`
	SubmittedAt *time.Time `json:"submitted_at,omitempty"`
	// DecidedBy, DecidedAt and DecisionNotes are the most recent decision. On
	// a gate submitted again after a rejection they still describe that
	// rejection, until the next decision replaces them; the lane log holds
	// every round.
	DecidedBy     string     `json:"decided_by,omitempty"`
	DecidedAt     *time.Time `json:"decided_at,omitempty"`
	DecisionNotes string     `json:"decision_notes,omitempty"`
	// Version and ApprovedWithoutResults are of a gate in a project with active
	// benchmarks.
	Version                string `json:"version,omitempty" doc:"The version that was given at the submission, or that was approved."`
	ApprovedWithoutResults string `json:"approved_without_results,omitempty" doc:"Why decided_by approved the gate while benchmarks had no result for its version."`
	// OpenItems is how many of the gate's checklist items are neither done
	// nor waived. A gate with any cannot be submitted.
	OpenItems int       `json:"open_items"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// GateItem is one checklist item on a gate.
type GateItem struct {
	ID     uuid.UUID `json:"id"`
	GateID uuid.UUID `json:"gate_id"`
	Text   string    `json:"text"`
	// SourceTicketID is the ticket the item came from, if any, and
	// SourceTicketDisplayID that ticket's display id.
	SourceTicketID        *uuid.UUID    `json:"source_ticket_id,omitempty"`
	SourceTicketDisplayID string        `json:"source_ticket_display_id,omitempty"`
	Kind                  GateItemKind  `json:"kind"`
	State                 GateItemState `json:"state"`
	// WaiveNote says why a waived item was waived. Only a waived item has one.
	WaiveNote string `json:"waive_note,omitempty"`
	CreatedBy string `json:"created_by,omitempty"`
	// ResolvedBy and ResolvedAt say who marked the item done or waived, and
	// when. An open item has neither.
	ResolvedBy string     `json:"resolved_by,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Deploy is one deploy of a wave to an environment.
type Deploy struct {
	ID        uuid.UUID `json:"id"`
	ProjectID uuid.UUID `json:"project_id"`
	WaveID    uuid.UUID `json:"wave_id"`
	// WaveDisplayID and LaneID are read from the wave: HDN-L2-W1 and its lane.
	WaveDisplayID string       `json:"wave_display_id"`
	LaneID        uuid.UUID    `json:"lane_id"`
	Environment   string       `json:"environment,omitempty"`
	Version       string       `json:"version,omitempty"`
	CommitSHA     string       `json:"commit_sha,omitempty"`
	Status        DeployStatus `json:"status"`
	// BrowserPassed and BrowserFailed count the browser checks run against
	// the deploy.
	BrowserPassed int        `json:"browser_passed"`
	BrowserFailed int        `json:"browser_failed"`
	Notes         string     `json:"notes,omitempty"`
	StartedBy     string     `json:"started_by,omitempty"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	// RunningSeconds is how long a running deploy has been running, by the
	// database's clock when it was read. A finished deploy has none.
	RunningSeconds *int64    `json:"running_seconds,omitempty" doc:"Only while the deploy is running: the seconds since started_at when it was read. A deploy left running keeps its wave from being deployed to that environment again; finish it as failed if it is gone."`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// GateDisplayID builds a gate's display id: HDN-L2-G1.
func GateDisplayID(code string, laneNumber, seq int) string {
	return fmt.Sprintf("%s-L%d-G%d", code, laneNumber, seq)
}

var gateDisplayIDPattern = regexp.MustCompile(`^([A-Z][A-Z0-9]{1,9})-L([1-9][0-9]{0,8})-G([1-9][0-9]{0,8})$`)

// ParseGateDisplayID reads a gate display id such as HDN-L2-G1 into the
// project code, the lane's number and the gate's seq. ok is false when s is
// not one.
func ParseGateDisplayID(s string) (code string, laneNumber, seq int, ok bool) {
	m := gateDisplayIDPattern.FindStringSubmatch(s)
	if m == nil {
		return "", 0, 0, false
	}
	laneNumber, _ = strconv.Atoi(m[2])
	seq, _ = strconv.Atoi(m[3])
	return m[1], laneNumber, seq, true
}
