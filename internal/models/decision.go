package models

import (
	"time"

	"github.com/google/uuid"
)

// DecisionStatus is where a decision record stands. It is not stored: it is
// read off the record. A record that has been superseded is superseded
// whether or not it was answered first.
type DecisionStatus string

const (
	DecisionStatusOpen       DecisionStatus = "open"
	DecisionStatusDecided    DecisionStatus = "decided"
	DecisionStatusSuperseded DecisionStatus = "superseded"
)

// DecisionStatuses lists every status, in the order a record moves through
// them.
var DecisionStatuses = []DecisionStatus{DecisionStatusOpen, DecisionStatusDecided, DecisionStatusSuperseded}

func (DecisionStatus) EnumName() string     { return "decision status" }
func (DecisionStatus) EnumValues() []string { return enumStrings(DecisionStatuses) }

// Limits on the options of a decision. Those of its texts are on the requests.
const (
	MaxDecisionOptions = 20
	MaxDecisionOption  = 500
)

// Decision is a question put to the owner and, once it is answered, the
// answer. A record with no Chosen is an open question.
//
// A decision is about exactly one of a ticket, a spec, a lane or a benchmark. It is never
// edited or deleted: a change is a new record whose SupersedesID names the
// old one, so the chain of records is the history.
type Decision struct {
	ID        uuid.UUID `json:"id"`
	ProjectID uuid.UUID `json:"project_id"`
	// Key is the short name the decision goes by, such as CR-4. One current
	// (not superseded) record of a project has a given key.
	Key      string         `json:"key"`
	Question string         `json:"question"`
	Options  []string       `json:"options"`
	Status   DecisionStatus `json:"status"`

	Chosen string `json:"chosen,omitempty"`
	Note   string `json:"note,omitempty"`
	// DecidedBy is who made the decision and RecordedBy who entered the
	// answer; the owner usually answers in conversation and an agent records
	// it. AskedBy is who created the record.
	DecidedBy  string     `json:"decided_by,omitempty"`
	DecidedAt  *time.Time `json:"decided_at,omitempty"`
	AskedBy    string     `json:"asked_by"`
	RecordedBy string     `json:"recorded_by,omitempty"`
	// KeepsAsker says, of a record about to be stored, that AskedBy is who
	// asked the one it supersedes and not who is storing it.
	KeepsAsker bool `json:"-"`

	// The target: exactly one of the four ids is set.
	TicketID        *uuid.UUID `json:"ticket_id,omitempty"`
	TicketDisplayID string     `json:"ticket_display_id,omitempty"`
	SpecID          *uuid.UUID `json:"spec_id,omitempty"`
	SpecDisplayID   string     `json:"spec_display_id,omitempty"`
	SpecTitle       string     `json:"spec_title,omitempty"`
	LaneID          *uuid.UUID `json:"lane_id,omitempty"`
	LaneDisplayID   string     `json:"lane_display_id,omitempty"`

	BenchmarkID          *uuid.UUID `json:"benchmark_id,omitempty"`
	BenchmarkDisplayID   string     `json:"benchmark_display_id,omitempty"`
	BenchmarkEnvironment string     `json:"benchmark_environment,omitempty"`
	// The answer to a decision with one of these two is carried out.
	BenchmarkFlagID   *uuid.UUID         `json:"benchmark_flag_id,omitempty" doc:"Set when Hadron asks about a flag on a benchmark. The answer is carried out, and is one of: File a ticket; Accept and the result, with for N days or until YYYY-MM-DD; Change the baseline to N; Change the target to N; End the acceptance."`
	BenchmarkProposal *BenchmarkProposal `json:"benchmark_proposal,omitempty" doc:"A number for the benchmark. Approve and the number puts it in force, and Reject leaves it."`
	// BenchmarkTicket is the flag's ticket.
	BenchmarkTicket string `json:"benchmark_ticket,omitempty" doc:"The ticket that was filed for the flag."`

	// SupersedesID is the record this one replaced; SupersededByID and
	// SupersededAt are set on a record that has itself been replaced.
	SupersedesID   *uuid.UUID `json:"supersedes_id,omitempty"`
	SupersededByID *uuid.UUID `json:"superseded_by_id,omitempty"`
	SupersededAt   *time.Time `json:"superseded_at,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// DecisionAbout says which of a ticket's own records a decision in its brief
// is about.
type DecisionAbout string

const (
	DecisionAboutTicket DecisionAbout = "ticket"
	DecisionAboutSpec   DecisionAbout = "spec"
	DecisionAboutLane   DecisionAbout = "lane"
)

// DecisionAbouts lists what a decision in a ticket's brief can be about.
var DecisionAbouts = []DecisionAbout{DecisionAboutTicket, DecisionAboutSpec, DecisionAboutLane}

func (DecisionAbout) EnumName() string     { return "decision target" }
func (DecisionAbout) EnumValues() []string { return enumStrings(DecisionAbouts) }

// TicketDecision is a decision as a ticket's brief carries it: the record,
// and whether it is about the ticket itself, the ticket's spec, or a lane the
// ticket is in.
type TicketDecision struct {
	Decision
	About DecisionAbout `json:"about"`
}

// DecisionDetail is one decision with the records it replaced, newest first.
type DecisionDetail struct {
	Decision
	History []Decision `json:"history"`
}

// CreateDecisionRequest asks a question, or records one together with its
// answer. Exactly one of TicketID, SpecID, LaneID and BenchmarkID says what it is
// about.
type CreateDecisionRequest struct {
	Key      string   `json:"key" max:"64" openapi:"required"`
	Question string   `json:"question" max:"4000" openapi:"required"`
	Options  []string `json:"options,omitempty"`

	TicketID string     `json:"ticket_id,omitempty" doc:"The ticket the decision is about: its display id or its UUID."`
	SpecID   *uuid.UUID `json:"spec_id,omitempty" ref:"spec" doc:"The spec the decision is about."`
	LaneID   string     `json:"lane_id,omitempty" doc:"The lane the decision is about: its display id, such as HDN-L2, or its UUID."`

	BenchmarkID          string             `json:"benchmark_id,omitempty" doc:"The benchmark the decision is about: its reference, such as HDN-B3, its key or its UUID."`
	BenchmarkEnvironment string             `json:"benchmark_environment,omitempty" max:"100" doc:"With benchmark_id. Required to propose a baseline."`
	BenchmarkProposal    *BenchmarkProposal `json:"benchmark_proposal,omitempty" doc:"With benchmark_id: a number to approve, such as a target or a wider limit. Hadron puts what it is at the head of the question, gives the options Approve, with the number, and Reject, and puts the number in force when it is approved."`

	// Supersedes names the record this one replaces, by UUID or key.
	Supersedes string `json:"supersedes,omitempty" doc:"The decision this one replaces: its key or its UUID."`

	// The answer, when it is already known. Chosen and DecidedBy go together.
	Chosen    string     `json:"chosen,omitempty" max:"4000"`
	Note      string     `json:"note,omitempty" max:"4000"`
	DecidedBy string     `json:"decided_by,omitempty" max:"255"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`

	AgentID string `json:"agent_id,omitempty" max:"255" doc:"Who is entering the record. The key's agent label or name when left out."`
}

// AnswerDecisionRequest records the answer to a decision.
type AnswerDecisionRequest struct {
	Chosen    string     `json:"chosen" max:"4000" openapi:"required"`
	DecidedBy string     `json:"decided_by" max:"255" openapi:"required"`
	Note      string     `json:"note,omitempty" max:"4000"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	// Supersede lets the answer replace one already given.
	Supersede bool   `json:"supersede,omitempty"`
	AgentID   string `json:"agent_id,omitempty" max:"255" doc:"Who is entering the answer. The key's agent label or name when left out."`
}

// DecisionFilter selects decisions for a list. Superseded records are left
// out unless Status asks for them.
type DecisionFilter struct {
	Status *DecisionStatus
	Key    string
	// Query is matched, case-insensitively, anywhere in the key, question,
	// options, chosen value or note.
	Query string
	// Words must each be somewhere in those same texts.
	Words    []string
	TicketID *uuid.UUID
	SpecID   *uuid.UUID
	LaneID   *uuid.UUID
	// BenchmarkID selects those about one benchmark, its flags included.
	BenchmarkID *uuid.UUID
}
