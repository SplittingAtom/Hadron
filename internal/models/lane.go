package models

import (
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// LaneStatus is where a lane stands. A lane is planned, runs, and ends at a
// gate or a deploy; one that will not be finished is abandoned.
type LaneStatus string

const (
	LaneStatusPlanned   LaneStatus = "planned"
	LaneStatusActive    LaneStatus = "active"
	LaneStatusAtGate    LaneStatus = "at_gate"
	LaneStatusClosed    LaneStatus = "closed"
	LaneStatusAbandoned LaneStatus = "abandoned"
)

// LaneStatuses lists every lane status. The check constraint on lanes.status
// holds the same list.
var LaneStatuses = []LaneStatus{LaneStatusPlanned, LaneStatusActive, LaneStatusAtGate, LaneStatusClosed, LaneStatusAbandoned}

// IsClosed reports whether the status ends a lane's life.
func (s LaneStatus) IsClosed() bool {
	return s == LaneStatusClosed || s == LaneStatusAbandoned
}

// ValidLaneTransitions lists where a lane may go from each status. A closed
// status has no entry: closed and abandoned are final. A lane at its gate
// closes when the gate is approved and returns to active when it is rejected;
// a lane that ends in a deploy, with no gate, closes from active.
var ValidLaneTransitions = map[LaneStatus][]LaneStatus{
	LaneStatusPlanned: {LaneStatusActive, LaneStatusAbandoned},
	LaneStatusActive:  {LaneStatusAtGate, LaneStatusClosed, LaneStatusAbandoned},
	LaneStatusAtGate:  {LaneStatusClosed, LaneStatusActive, LaneStatusAbandoned},
}

// WaveStatus is where a wave stands. A wave is planned, runs, is merged,
// deployed and closed; one that will not run is cancelled.
type WaveStatus string

const (
	WaveStatusPlanned   WaveStatus = "planned"
	WaveStatusActive    WaveStatus = "active"
	WaveStatusMerged    WaveStatus = "merged"
	WaveStatusDeployed  WaveStatus = "deployed"
	WaveStatusClosed    WaveStatus = "closed"
	WaveStatusCancelled WaveStatus = "cancelled"
)

// WaveStatuses lists every wave status. The check constraint on waves.status
// holds the same list.
var WaveStatuses = []WaveStatus{WaveStatusPlanned, WaveStatusActive, WaveStatusMerged, WaveStatusDeployed, WaveStatusClosed, WaveStatusCancelled}

// IsClosed reports whether the status ends a wave's life. A ticket may be in
// one wave that is not closed, and in any number that are.
func (s WaveStatus) IsClosed() bool {
	return s == WaveStatusClosed || s == WaveStatusCancelled
}

// ValidWaveTransitions lists where a wave may go from each status. A closed
// status has no entry: closed and cancelled are final. A merged wave is
// closed without a deploy when its lane ends at a gate instead.
var ValidWaveTransitions = map[WaveStatus][]WaveStatus{
	WaveStatusPlanned:  {WaveStatusActive, WaveStatusCancelled},
	WaveStatusActive:   {WaveStatusMerged, WaveStatusCancelled},
	WaveStatusMerged:   {WaveStatusDeployed, WaveStatusClosed},
	WaveStatusDeployed: {WaveStatusClosed},
}

// LaneLogKind says what sort of entry a lane log entry is.
type LaneLogKind string

const (
	LaneLogKindNote        LaneLogKind = "note"
	LaneLogKindPlanChange  LaneLogKind = "plan_change"
	LaneLogKindNext        LaneLogKind = "next"
	LaneLogKindStatus      LaneLogKind = "status"
	LaneLogKindDecision    LaneLogKind = "decision"
	LaneLogKindCapExceeded LaneLogKind = "cap_exceeded"
)

// LaneLogKinds lists every lane log kind. The check constraint on
// lane_log.kind holds the same list.
var LaneLogKinds = []LaneLogKind{LaneLogKindNote, LaneLogKindPlanChange, LaneLogKindNext, LaneLogKindStatus, LaneLogKindDecision, LaneLogKindCapExceeded}

// DefaultAgentCap is the agent cap of a new lane in a project whose owner has
// not set default_agent_cap (ProjectSettings.NewLaneAgentCap).
const DefaultAgentCap = 3

// Lane is a planned stretch of work made of waves, ending at a gate or a
// deploy.
type Lane struct {
	ID        uuid.UUID `json:"id"`
	ProjectID uuid.UUID `json:"project_id"`
	// Number is the lane's number within its project, from 1. DisplayID is
	// built from it and the project's code: HDN-L3.
	Number    int        `json:"number"`
	DisplayID string     `json:"display_id"`
	Name      string     `json:"name"`
	Goal      string     `json:"goal,omitempty"`
	SpecID    *uuid.UUID `json:"spec_id,omitempty"`
	Status    LaneStatus `json:"status"`
	AgentCap  int        `json:"agent_cap"`
	// Next is what the coordinator will do next, and NextUpdatedAt when that
	// was last said. Earlier values are `next` entries in the lane's log.
	Next            string     `json:"next,omitempty"`
	NextUpdatedAt   *time.Time `json:"next_updated_at,omitempty"`
	Coordinator     string     `json:"coordinator,omitempty"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty"`
	// Stale and HeartbeatAgeSeconds are computed each time the lane is read
	// and never stored (see SetHealth). Stale is true for an active lane
	// whose last heartbeat is more than the project's lane_stale_minutes ago,
	// or that has none; a lane in any other status is never stale.
	Stale               bool   `json:"stale" doc:"True for an active lane whose last heartbeat is more than the project's lane_stale_minutes ago, or that has none: its coordinator no longer counts as live. Always false for a lane in any other status. Computed when the lane is read."`
	HeartbeatAgeSeconds *int64 `json:"heartbeat_age_seconds,omitempty" doc:"Seconds since the lane's last heartbeat, in any status. Left out when it has none."`
	// RequiresGateID is the gate that must be approved before this lane may
	// start.
	RequiresGateID *uuid.UUID `json:"requires_gate_id,omitempty"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	// ClosedAt is set when the lane enters closed or abandoned.
	ClosedAt  *time.Time `json:"closed_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Wave is a batch of tickets in a lane that runs in parallel and deploys
// together.
type Wave struct {
	ID     uuid.UUID `json:"id"`
	LaneID uuid.UUID `json:"lane_id"`
	// Seq is the wave's number within its lane, from 1. DisplayID is built
	// from it and the lane's display id: HDN-L3-W2.
	Seq        int        `json:"seq"`
	DisplayID  string     `json:"display_id"`
	Name       string     `json:"name,omitempty"`
	Status     WaveStatus `json:"status"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	MergedAt   *time.Time `json:"merged_at,omitempty"`
	DeployedAt *time.Time `json:"deployed_at,omitempty"`
	// ClosedAt is set when the wave enters closed or cancelled.
	ClosedAt  *time.Time `json:"closed_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// WaveTicket places a ticket in a wave. Position is its rank in the wave:
// lower runs first.
type WaveTicket struct {
	WaveID   uuid.UUID `json:"wave_id"`
	TicketID uuid.UUID `json:"ticket_id"`
	Position int       `json:"position"`
	AddedAt  time.Time `json:"added_at"`
}

// LaneLogEntry is one entry in a lane's log.
type LaneLogEntry struct {
	ID      uuid.UUID   `json:"id"`
	LaneID  uuid.UUID   `json:"lane_id"`
	WaveID  *uuid.UUID  `json:"wave_id,omitempty"`
	At      time.Time   `json:"at"`
	Kind    LaneLogKind `json:"kind"`
	Message string      `json:"message"`
	// Reason is why a plan changed. A plan_change entry always has one.
	Reason string `json:"reason,omitempty"`
	// DecisionID is the decision record a `decision` entry is about.
	DecisionID *uuid.UUID `json:"decision_id,omitempty"`
	Metadata   any        `json:"metadata,omitempty"`
}

// LaneDisplayID builds a lane's display id: HDN-L3.
func LaneDisplayID(code string, number int) string {
	return fmt.Sprintf("%s-L%d", code, number)
}

// WaveDisplayID builds a wave's display id: HDN-L3-W2.
func WaveDisplayID(code string, laneNumber, seq int) string {
	return fmt.Sprintf("%s-L%d-W%d", code, laneNumber, seq)
}

var (
	laneDisplayIDPattern = regexp.MustCompile(`^([A-Z][A-Z0-9]{1,9})-L([1-9][0-9]{0,8})$`)
	waveDisplayIDPattern = regexp.MustCompile(`^([A-Z][A-Z0-9]{1,9})-L([1-9][0-9]{0,8})-W([1-9][0-9]{0,8})$`)
)

// ParseLaneDisplayID reads a lane display id such as HDN-L3 into the project
// code and the lane's number. ok is false when s is not one.
func ParseLaneDisplayID(s string) (code string, number int, ok bool) {
	m := laneDisplayIDPattern.FindStringSubmatch(s)
	if m == nil {
		return "", 0, false
	}
	number, _ = strconv.Atoi(m[2])
	return m[1], number, true
}

// ParseWaveDisplayID reads a wave display id such as HDN-L3-W2 into the
// project code, the lane's number and the wave's seq. ok is false when s is
// not one.
func ParseWaveDisplayID(s string) (code string, laneNumber, seq int, ok bool) {
	m := waveDisplayIDPattern.FindStringSubmatch(s)
	if m == nil {
		return "", 0, 0, false
	}
	laneNumber, _ = strconv.Atoi(m[2])
	seq, _ = strconv.Atoi(m[3])
	return m[1], laneNumber, seq, true
}
