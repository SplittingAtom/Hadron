package models

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// The requests and answers of the lane and wave endpoints. A lane or a wave
// is named, wherever one is, by its UUID or by its display id (HDN-L3,
// HDN-L3-W2); a ticket by its UUID or its display id (HDN-12).

// CreateLaneRequest is the body of POST /lanes. A lane starts planned.
type CreateLaneRequest struct {
	Name string `json:"name" max:"255" openapi:"required"`
	Goal string `json:"goal,omitempty"`
	// SpecID is the spec the lane delivers.
	SpecID *uuid.UUID `json:"spec_id,omitempty" ref:"spec"`
	// AgentCap is how many agents the lane may run at once.
	AgentCap    *int   `json:"agent_cap,omitempty" doc:"How many agents the lane may run at once, 1 to 100. Owner key only: leave it out, and the lane gets the project's settings.default_agent_cap (3 unless the owner changed it). An agent key or the web UI that names any other number gets 403 OWNER_KEY_REQUIRED."`
	Coordinator string `json:"coordinator,omitempty" max:"255" doc:"Who coordinates the lane: an agent id."`
	// RequiresGateID is the gate that must be approved before the lane may
	// start.
	RequiresGateID string `json:"requires_gate_id,omitempty" doc:"A gate of another lane of this project that the owner must approve before this lane may start: its display id, such as HDN-L2-G1, or its UUID."`
}

// UpdateLaneRequest is the body of PATCH /lanes/{id}. Only the fields sent
// change. The status is changed by a transition and next by POST /next.
type UpdateLaneRequest struct {
	Name *string `json:"name,omitempty" max:"255"`
	Goal *string `json:"goal,omitempty"`
	// SpecID moves the lane to another spec of the project.
	SpecID *uuid.UUID `json:"spec_id,omitempty" ref:"spec" openapi:"nullable" expect:"the display id (HDN-S3) or UUID of a spec, or null to take the lane out of its spec" doc:"A spec of this project, or null to take the lane out of its spec."`
	// DetachSpec takes the lane out of its spec. The handler sets it when the
	// body carries "spec_id": null.
	DetachSpec  bool    `json:"-"`
	AgentCap    *int    `json:"agent_cap,omitempty" doc:"How many agents the lane may run at once, 1 to 100. Owner key only: an agent key or the web UI that sends a number other than the lane's own gets 403 OWNER_KEY_REQUIRED. A change is written to the lane log."`
	Coordinator *string `json:"coordinator,omitempty" max:"255"`
	// RequiresGateID changes the gate the lane waits on before it may start.
	RequiresGateID *string `json:"requires_gate_id,omitempty" openapi:"nullable" expect:"a gate's display id or UUID, or null to lift the requirement" doc:"A gate of another lane of this project that the owner must approve before this lane may start, by display id or UUID, or null to lift the requirement. Only a planned lane takes it."`
	// ClearRequiredGate lifts the requirement. The handler sets it when the
	// body carries "requires_gate_id": null.
	ClearRequiredGate bool `json:"-"`
}

// TransitionLaneRequest is the body of POST /lanes/{id}/transition.
type TransitionLaneRequest struct {
	Status LaneStatus `json:"status" openapi:"required"`
	// Reason is kept on the lane log entry that records the move.
	Reason string `json:"reason,omitempty"`
	// AgentID names who made the change, for the lane log. Left out, it is
	// the key's agent label or name.
	AgentID string `json:"agent_id,omitempty"`
}

// SetLaneNextRequest is the body of POST /lanes/{id}/next.
type SetLaneNextRequest struct {
	Next string `json:"next" openapi:"required" doc:"What the coordinator will do next. It replaces the lane's next; the earlier values stay in the lane log as entries of kind next."`
	// AgentID names who made the change, for the lane log. Left out, it is
	// the key's agent label or name.
	AgentID string `json:"agent_id,omitempty"`
}

// AppendLaneLogRequest is the body of POST /lanes/{id}/log.
type AppendLaneLogRequest struct {
	// Kind is note, plan_change or decision. The server writes the other
	// kinds itself, so the service refuses them and the decoder's check of
	// the whole enum is switched off.
	Kind    LaneLogKind `json:"kind,omitempty" enum:"-" doc:"note (when left out), plan_change or decision. The server writes next, status and cap_exceeded entries itself."`
	Message string      `json:"message" openapi:"required"`
	Reason  string      `json:"reason,omitempty" doc:"Why the plan changed. A plan_change entry needs one."`
	Wave    string      `json:"wave,omitempty" doc:"The wave of this lane the entry is about: its display id or its UUID."`
	// DecisionID names the decision record a decision entry is about.
	DecisionID string `json:"decision_id,omitempty" doc:"The decision record a decision entry is about: its UUID or its key. A decision entry needs one."`
	Metadata   any    `json:"metadata,omitempty"`
	// AgentID names who made the change, for the lane log. Left out, it is
	// the key's agent label or name.
	AgentID string `json:"agent_id,omitempty"`
}

// CreateWaveRequest is the body of POST /lanes/{id}/waves. The wave is added
// at the end of the lane, planned and empty.
type CreateWaveRequest struct {
	Name string `json:"name,omitempty" max:"255"`
}

// UpdateWaveRequest is the body of PATCH /waves/{id}.
type UpdateWaveRequest struct {
	Name *string `json:"name,omitempty" max:"255"`
}

// TransitionWaveRequest is the body of POST /waves/{id}/transition.
type TransitionWaveRequest struct {
	Status WaveStatus `json:"status" openapi:"required"`
	// Reason is kept on the lane log entry that records the move.
	Reason string `json:"reason,omitempty"`
	// AgentID names who made the change, for the lane log. Left out, it is
	// the key's agent label or name.
	AgentID string `json:"agent_id,omitempty"`
}

// SetWaveTicketsRequest is the body of PUT /waves/{id}/tickets: the wave's
// tickets, all of them, in rank order.
type SetWaveTicketsRequest struct {
	Tickets []string `json:"tickets" openapi:"required" doc:"Every ticket of the wave in rank order, each by display id or UUID. A ticket left out leaves the wave; an empty list empties it."`
	Reason  string   `json:"reason" openapi:"required" doc:"Why the plan changed. It is kept on the plan_change entry in the lane log."`
	// AgentID names who made the change, for the lane log. Left out, it is
	// the key's agent label or name.
	AgentID string `json:"agent_id,omitempty"`
}

// MaxWaveTickets is the most tickets one wave holds.
const MaxWaveTickets = 500

// WaveTicketRef is a ticket as a wave lists it.
type WaveTicketRef struct {
	TicketID  uuid.UUID    `json:"ticket_id"`
	DisplayID string       `json:"display_id,omitempty"`
	Title     string       `json:"title"`
	Status    TicketStatus `json:"status"`
	Priority  Priority     `json:"priority"`
	// Position is the ticket's rank in the wave, from 1.
	Position int       `json:"position"`
	AddedAt  time.Time `json:"added_at"`
	// Stage, LastEvent and PullRequest say where the ticket stands in the
	// pipeline. GET /lanes/{id} fills them; the answers that carry one wave
	// leave them out.
	Stage       Stage              `json:"stage,omitempty" doc:"Only in GET /lanes/{id}: where the ticket stands in the pipeline, as a ticket read gives it. Absent for a ticket that is not in progress and has no milestone events."`
	LastEvent   *WaveTicketEvent   `json:"last_event,omitempty" doc:"Only in GET /lanes/{id}: the ticket's latest milestone event, the one its stage is read from. A flaky_test event is not a milestone. Absent for a ticket with none."`
	PullRequest *WaveTicketPullRef `json:"pull_request,omitempty" doc:"Only in GET /lanes/{id}: the ticket's pull request, from its latest pr_opened event. Absent for a ticket with none."`
}

// WaveTicketEvent is a ticket's latest milestone event as a wave lists it.
type WaveTicketEvent struct {
	Type       EventType `json:"type"`
	OccurredAt time.Time `json:"occurred_at"`
	Data       EventData `json:"data"`
}

// WaveTicketPullRef is a ticket's pull request as a wave lists it.
type WaveTicketPullRef struct {
	Number int    `json:"number"`
	URL    string `json:"url,omitempty"`
}

// WaveDetail is a wave with its tickets in rank order.
type WaveDetail struct {
	Wave
	Tickets []WaveTicketRef `json:"tickets"`
}

// LaneDetail is a lane with its waves in order, each with its tickets, and
// its deploy history: every deploy of its waves, newest first.
type LaneDetail struct {
	Lane
	Waves []WaveDetail `json:"waves"`
	// Gates are the lane's gates in seq order, each with its checklist. A
	// lane has one gate at a time.
	Gates []GateDetail `json:"gates"`
	// RequiresGate is the gate the lane's requires_gate_id names: the gate
	// that must be approved before the lane may start.
	RequiresGate *GateSummary `json:"requires_gate,omitempty"`
	// Deploys is the lane's deploy history: every deploy of its waves,
	// newest first.
	Deploys []Deploy `json:"deploys"`
}

// LaneRef names a lane in a ticket filter: by ID, or by the project code and
// number of its display id.
type LaneRef struct {
	ID     *uuid.UUID
	Code   string
	Number int
}

// WaveRef names a wave in a ticket filter or a request: by ID, or by the
// project code, lane number and seq of its display id.
type WaveRef struct {
	ID         *uuid.UUID
	Code       string
	LaneNumber int
	Seq        int
}

// ParseLaneRef reads a lane's UUID or display id. Display ids are matched
// without regard to case.
func ParseLaneRef(raw string) (LaneRef, bool) {
	raw = strings.TrimSpace(raw)
	if id, err := uuid.Parse(raw); err == nil {
		return LaneRef{ID: &id}, true
	}
	code, number, ok := ParseLaneDisplayID(strings.ToUpper(raw))
	return LaneRef{Code: code, Number: number}, ok
}

// ParseWaveRef reads a wave's UUID or display id. Display ids are matched
// without regard to case.
func ParseWaveRef(raw string) (WaveRef, bool) {
	raw = strings.TrimSpace(raw)
	if id, err := uuid.Parse(raw); err == nil {
		return WaveRef{ID: &id}, true
	}
	code, laneNumber, seq, ok := ParseWaveDisplayID(strings.ToUpper(raw))
	return WaveRef{Code: code, LaneNumber: laneNumber, Seq: seq}, ok
}
