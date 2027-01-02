package models

import (
	"time"

	"github.com/google/uuid"
)

// APIResponse is the standard response envelope.
type APIResponse struct {
	Data  any           `json:"data,omitempty"`
	Error *APIError     `json:"error,omitempty"`
	Meta  *ResponseMeta `json:"meta"`
}

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

type ResponseMeta struct {
	RequestID string    `json:"request_id"`
	Timestamp time.Time `json:"timestamp"`
	// Warnings says what the caller should know about a request that
	// succeeded: "over agent cap 3/2" on a run started over its lane's cap.
	Warnings []string `json:"warnings,omitempty" doc:"What the caller should know about a request that succeeded. POST /runs sets it when the run was started over its lane's agent cap: over agent cap 3/2 in lane HDN-L1 (3 running, a cap of 2). POST /benchmark-runs sets it when the run_key was known and the run differs from the stored one."`
}

// PaginatedResponse wraps a list with pagination metadata.
type PaginatedResponse struct {
	Items      any             `json:"items"`
	Pagination *PaginationMeta `json:"pagination"`
}

type PaginationMeta struct {
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	Pages   int `json:"pages"`
}

// PaginationParams holds pagination query parameters.
type PaginationParams struct {
	Page    int
	PerPage int
}

func (p PaginationParams) Offset() int {
	return (p.Page - 1) * p.PerPage
}

func DefaultPagination() PaginationParams {
	return PaginationParams{Page: 1, PerPage: 50}
}

// AcceptanceCriterion is shared by specs and tickets.
type AcceptanceCriterion struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Passed      *bool  `json:"passed,omitempty"`
}

// AgentCost tracks token usage and cost. TokensIn, TokensOut and Dollars are
// the totals; Measured and Estimated say how much of each came from measured
// figures and how much from estimates, and always add up to the totals.
//
// A ticket's cost comes from two sources that are kept apart: cost reports
// (POST /tickets/{id}/cost) and agent runs that have ended. A ticket without
// runs has neither Reported nor Runs, and everything above is its reports. A
// ticket with runs has both: Reported is the sum of its reports, Runs the sum
// of its ended runs, and the totals and the two sides above are the sum of
// the two. Neither source overwrites the other.
type AgentCost struct {
	TokensIn  int64    `json:"tokens_in"`
	TokensOut int64    `json:"tokens_out"`
	Dollars   float64  `json:"dollars"`
	Model     string   `json:"model,omitempty"`
	Measured  CostPart `json:"measured"`
	Estimated CostPart `json:"estimated"`
	// Reported is the part that came from cost reports. Set with Runs.
	Reported *CostSides `json:"reported,omitempty"`
	// Runs is the part that came from the ticket's ended agent runs, with
	// the figures of each model. Set once a run of the ticket has ended.
	Runs *RunCost `json:"runs,omitempty"`
}

// CriterionResult records pass/fail on a criterion.
type CriterionResult struct {
	CriterionID string `json:"criterion_id"`
	Passed      bool   `json:"passed"`
	Notes       string `json:"notes,omitempty"`
}

// ExecutionLogEntry tracks agent actions on a ticket.
type ExecutionLogEntry struct {
	ID        uuid.UUID `json:"id"`
	TicketID  uuid.UUID `json:"ticket_id"`
	Attempt   int       `json:"attempt"`
	Timestamp time.Time `json:"timestamp"`
	EventType string    `json:"event_type"`
	Kind      LogKind   `json:"kind"`
	Message   string    `json:"message"`
	Metadata  any       `json:"metadata,omitempty"`
	// References are the tickets the message names by display id. Only
	// GET /tickets/{id}/log fills them in.
	References []TicketReference `json:"references,omitempty"`
}

// StatusResponse is the data of an endpoint that has nothing to return but
// that it worked.
type StatusResponse struct {
	Status string `json:"status"`
}

// CostReportResponse is the data of POST /tickets/{id}/cost. Status is what
// the endpoint has always returned; Cost is the ticket's total after the
// report.
type CostReportResponse struct {
	Status string     `json:"status"`
	Cost   *AgentCost `json:"cost"`
}

// Briefing is the data of GET /ignite: the session briefing as Markdown.
type Briefing struct {
	Content string `json:"content"`
}

// MarkdownDocument is the data of a reference document asked for with
// ?format=json.
type MarkdownDocument struct {
	Content string `json:"content"`
	Format  string `json:"format"`
}
