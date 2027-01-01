package models

import (
	"time"

	"github.com/google/uuid"
)

// User acceptance: what people try in the running application while a gate is
// submitted. Agents write the items before the submission. People mark them.

// AcceptanceResult is what came of trying an item.
type AcceptanceResult string

const (
	AcceptancePassed  AcceptanceResult = "passed"
	AcceptanceFailed  AcceptanceResult = "failed"
	AcceptanceSkipped AcceptanceResult = "skipped"
)

// AcceptanceResults lists every result. The check constraint on
// gate_acceptance_marks.result holds the same list.
var AcceptanceResults = []AcceptanceResult{AcceptancePassed, AcceptanceFailed, AcceptanceSkipped}

func (AcceptanceResult) EnumName() string     { return "acceptance result" }
func (AcceptanceResult) EnumValues() []string { return enumStrings(AcceptanceResults) }

// AcceptanceMark is what a person found when they tried an item.
type AcceptanceMark struct {
	// Submission is the gate's submission the item was tried in.
	Submission int              `json:"submission"`
	Result     AcceptanceResult `json:"result"`
	// Note says what went wrong, or why the item was skipped.
	Note     string    `json:"note,omitempty"`
	MarkedBy string    `json:"marked_by"`
	MarkedAt time.Time `json:"marked_at"`
}

// AcceptanceItem is one thing for a person to try.
type AcceptanceItem struct {
	ID     uuid.UUID `json:"id"`
	GateID uuid.UUID `json:"gate_id"`
	// Step is what to do and Expect what should happen.
	Step                  string     `json:"step"`
	Expect                string     `json:"expect"`
	URL                   string     `json:"url,omitempty"`
	SourceTicketID        *uuid.UUID `json:"source_ticket_id,omitempty"`
	SourceTicketDisplayID string     `json:"source_ticket_display_id,omitempty"`
	CreatedBy             string     `json:"created_by,omitempty"`
	// Mark is of the gate's latest submission, and Previous the latest one
	// from before it.
	Mark      *AcceptanceMark `json:"mark,omitempty" doc:"The mark of the gate's latest submission. Absent: not marked."`
	Previous  *AcceptanceMark `json:"previous,omitempty" doc:"The latest mark from an earlier submission. It does not count for this one."`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// GateAcceptance is a gate's user acceptance list, with the counts of the
// latest submission's marks.
type GateAcceptance struct {
	Total    int `json:"total"`
	Passed   int `json:"passed"`
	Failed   int `json:"failed"`
	Skipped  int `json:"skipped"`
	Unmarked int `json:"unmarked"`
	// Complete says that nothing on the list holds back an approval.
	Complete bool             `json:"complete" doc:"Every item passed or was skipped, or there are none. An approval needs it."`
	Items    []AcceptanceItem `json:"items"`
}

// NewGateAcceptance counts the items' marks.
func NewGateAcceptance(items []AcceptanceItem) GateAcceptance {
	a := GateAcceptance{Total: len(items), Items: items}
	for _, item := range items {
		switch {
		case item.Mark == nil:
			a.Unmarked++
		case item.Mark.Result == AcceptancePassed:
			a.Passed++
		case item.Mark.Result == AcceptanceFailed:
			a.Failed++
		default:
			a.Skipped++
		}
	}
	a.Complete = a.Failed+a.Unmarked == 0
	return a
}

// AddAcceptanceItemRequest is the body of POST /gates/{id}/acceptance.
type AddAcceptanceItemRequest struct {
	Step         string `json:"step" openapi:"required" doc:"What the person does, one action, in words somebody who did not build it can follow. No passwords or keys."`
	Expect       string `json:"expect" openapi:"required" doc:"What they should then see."`
	URL          string `json:"url,omitempty" doc:"Where to do it: an http or https address."`
	SourceTicket string `json:"source_ticket,omitempty" doc:"The ticket the item is about: its display id or its UUID."`
	// AgentID names who added the item. Left out, it is the key's agent
	// label or name.
	AgentID string `json:"agent_id,omitempty" max:"255"`
}

// UpdateAcceptanceItemRequest is the body of PATCH /gate-acceptance/{id}. Only
// the fields sent change.
type UpdateAcceptanceItemRequest struct {
	Step   *string `json:"step,omitempty"`
	Expect *string `json:"expect,omitempty"`
	URL    *string `json:"url,omitempty" doc:"An http or https address. Empty takes it away."`
}

// MarkAcceptanceRequest is the body of PUT /gate-acceptance/{id}/mark. Who
// marked it is who the request comes from: the body cannot name someone else.
type MarkAcceptanceRequest struct {
	Submission int              `json:"submission" openapi:"required" doc:"The gate's submission that was tried, as GET /gates/{id} gives it."`
	Result     AcceptanceResult `json:"result" openapi:"required"`
	Note       string           `json:"note,omitempty" doc:"What went wrong, or why the item is skipped. Required with failed and skipped."`
}
