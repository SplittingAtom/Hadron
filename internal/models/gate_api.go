package models

import (
	"strings"

	"github.com/google/uuid"
)

// The requests and answers of the gate endpoints. A gate is named, wherever
// one is, by its UUID or by its display id (HDN-L2-G1); a checklist item by
// its UUID.

// GateDecision is what the owner decides about a submitted gate.
type GateDecision string

const (
	GateDecisionApprove GateDecision = "approve"
	GateDecisionReject  GateDecision = "reject"
)

// GateDecisions lists every decision.
var GateDecisions = []GateDecision{GateDecisionApprove, GateDecisionReject}

func (GateDecision) EnumName() string     { return "gate decision" }
func (GateDecision) EnumValues() []string { return enumStrings(GateDecisions) }

// CreateGateRequest is the body of POST /lanes/{id}/gates. The gate starts
// open, with no items.
type CreateGateRequest struct {
	Title string `json:"title" max:"255" openapi:"required" doc:"What the owner is asked to approve, in a few words."`
	// AgentID names who opened the gate. Left out, it is the key's agent
	// label or name.
	AgentID string `json:"agent_id,omitempty" max:"255"`
}

// AddGateItemRequest is the body of POST /gates/{id}/items. The item starts
// open.
type AddGateItemRequest struct {
	Text string       `json:"text" openapi:"required" doc:"What has to be true, done or decided before the gate is submitted."`
	Kind GateItemKind `json:"kind,omitempty" doc:"check (when left out), decision or deploy_step. A decision item is free text: it is not tied to a decision record."`
	// SourceTicket is the ticket the item came from.
	SourceTicket string `json:"source_ticket,omitempty" doc:"The ticket the item came from: its display id or its UUID."`
	// AgentID names who added the item. Left out, it is the key's agent
	// label or name.
	AgentID string `json:"agent_id,omitempty" max:"255"`
}

// UpdateGateItemRequest is the body of PATCH /gate-items/{id}. Only the
// fields sent change.
type UpdateGateItemRequest struct {
	State     *GateItemState `json:"state,omitempty" doc:"done, waived (needs waive_note) or open, which reopens a resolved item."`
	WaiveNote string         `json:"waive_note,omitempty" doc:"Why the item is waived. Required with state waived, and refused with any other change."`
	Text      *string        `json:"text,omitempty"`
	Kind      *GateItemKind  `json:"kind,omitempty"`
	// AgentID names who changed the item: resolved_by for done and waived.
	// Left out, it is the key's agent label or name.
	AgentID string `json:"agent_id,omitempty" max:"255"`
}

// SubmitGateRequest is the body of POST /gates/{id}/submit.
type SubmitGateRequest struct {
	Evidence string `json:"evidence" openapi:"required" doc:"Markdown: what the owner should look at to decide. It replaces the evidence of an earlier round."`
	Version  string `json:"version,omitempty" max:"255" doc:"The commit or release being approved. It is used only to look for benchmark results, and only when no succeeded deploy of the lane to the project's benchmark_environment names one."`
	// AgentID names who submitted the gate. Left out, it is the key's agent
	// label or name.
	AgentID string `json:"agent_id,omitempty" max:"255"`
}

// WithdrawGateRequest is the body of POST /gates/{id}/withdraw.
type WithdrawGateRequest struct {
	Reason string `json:"reason,omitempty" doc:"Why the submission is taken back. It is kept in the lane log."`
	// AgentID names who withdrew the gate. Left out, it is the key's agent
	// label or name.
	AgentID string `json:"agent_id,omitempty" max:"255"`
}

// DecideGateRequest is the body of POST /gates/{id}/decide. Who decided is
// the owner key the request carries: the body cannot name someone else.
type DecideGateRequest struct {
	Decision       GateDecision `json:"decision" openapi:"required"`
	Notes          string       `json:"notes,omitempty" doc:"The owner's notes. Required with reject: they tell the coordinator what to change, and are kept in the lane log."`
	WithoutResults string       `json:"without_results,omitempty" max:"2000" doc:"With approve, in a project with active benchmarks: why the gate is approved though benchmarks have no result for its version. It is kept with who decided. It does not pass a benchmark that is worse or over target. Not kept when no result is missing."`
}

// GateSummary is a gate as another record refers to it: the gate a lane
// requires before it may start.
type GateSummary struct {
	ID            uuid.UUID  `json:"id"`
	DisplayID     string     `json:"display_id"`
	LaneID        uuid.UUID  `json:"lane_id"`
	LaneDisplayID string     `json:"lane_display_id"`
	Title         string     `json:"title"`
	Status        GateStatus `json:"status"`
}

// Summary is the gate as another record refers to it.
func (g *Gate) Summary() *GateSummary {
	return &GateSummary{ID: g.ID, DisplayID: g.DisplayID, LaneID: g.LaneID, LaneDisplayID: g.LaneDisplayID, Title: g.Title, Status: g.Status}
}

// LaneSummary is a lane as another record refers to it: a lane that waits on
// a gate.
type LaneSummary struct {
	ID        uuid.UUID  `json:"id"`
	DisplayID string     `json:"display_id"`
	Name      string     `json:"name"`
	Status    LaneStatus `json:"status"`
}

// GateDetail is a gate with its checklist in the order the items were added.
type GateDetail struct {
	Gate
	Items []GateItem `json:"items"`
	// Acceptance is what people try before the gate is approved.
	Acceptance GateAcceptance `json:"acceptance"`
	// Benchmarks is left out of a gate that is approved.
	Benchmarks *GateBenchmarks `json:"benchmarks,omitempty" doc:"What the gate needs of the benchmarks before it can be approved. Left out once it is, and in a project without active benchmarks."`
	// Unblocks lists the lanes that require this gate: the lanes approving
	// it lets start.
	Unblocks []LaneSummary `json:"unblocks"`
}

// GateRef names a gate in a request: by ID, or by the project code, lane
// number and seq of its display id.
type GateRef struct {
	ID         *uuid.UUID
	Code       string
	LaneNumber int
	Seq        int
}

// ParseGateRef reads a gate's UUID or display id. Display ids are matched
// without regard to case.
func ParseGateRef(raw string) (GateRef, bool) {
	raw = strings.TrimSpace(raw)
	if id, err := uuid.Parse(raw); err == nil {
		return GateRef{ID: &id}, true
	}
	code, laneNumber, seq, ok := ParseGateDisplayID(strings.ToUpper(raw))
	return GateRef{Code: code, LaneNumber: laneNumber, Seq: seq}, ok
}
