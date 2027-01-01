package models

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// MaxBulkTickets is the most tickets one bulk request may name.
const MaxBulkTickets = 100

// BulkTransitionRequest moves every listed ticket to one status. Reason and
// AgentID mean what they mean in TransitionTicketRequest.
type BulkTransitionRequest struct {
	Tickets []string     `json:"tickets" openapi:"required"`
	Status  TicketStatus `json:"status" openapi:"required"`
	Reason  string       `json:"reason,omitempty"`
	AgentID string       `json:"agent_id,omitempty" max:"255"`
}

// BulkLabelRequest adds labels to, and removes labels from, every listed
// ticket. A label a ticket already has is not added twice, and removing one
// it does not have changes nothing.
type BulkLabelRequest struct {
	Tickets []string `json:"tickets" openapi:"required"`
	Add     []string `json:"add,omitempty"`
	Remove  []string `json:"remove,omitempty"`
}

// BulkLinkRequest links every listed ticket to one target: each listed ticket
// is the source of a link of LinkType to TicketID, as in LinkTicketRequest.
type BulkLinkRequest struct {
	Tickets  []string       `json:"tickets" openapi:"required"`
	TicketID string         `json:"ticket_id" openapi:"required"`
	LinkType TicketLinkType `json:"link_type" openapi:"required"`
}

// BulkCloseRequest closes every listed ticket with completion evidence. The
// evidence fields of the request apply to every ticket; a ticket listed as an
// object carries its own, which win over them field by field.
type BulkCloseRequest struct {
	Tickets []BulkCloseTicket `json:"tickets" openapi:"required"`
	// A summary is required to complete one ticket and not here: a ticket
	// already in review has one.
	CompleteTicketRequest `openapi:"optional"`
	AgentID               string `json:"agent_id,omitempty" max:"255"`
}

// BulkCloseTicket is one entry of a bulk close: a ticket reference alone
// ("HDN-1"), or an object with the reference and that ticket's own evidence
// ({"ticket": "HDN-1", "commit_sha": "..."}).
type BulkCloseTicket struct {
	Ticket                string `json:"ticket" openapi:"required"`
	CompleteTicketRequest `openapi:"optional"`
}

func (b *BulkCloseTicket) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &b.Ticket) == nil {
		return nil
	}
	// A plain type, so that decoding it does not come back here.
	type entry BulkCloseTicket
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var e entry
	if err := dec.Decode(&e); err != nil {
		return fmt.Errorf("expected a ticket reference or {ticket, summary, branch, pr_url, commit_sha, verification, evidence}: %w", err)
	}
	*b = BulkCloseTicket(e)
	return nil
}

// BulkTicketResult is what a bulk request did to one ticket.
type BulkTicketResult struct {
	// Ref is the ticket as the request named it.
	Ref string `json:"ref"`
	// TicketID and DisplayID are set when the reference named a ticket of the
	// project, whether or not the change was made.
	TicketID  *uuid.UUID `json:"ticket_id,omitempty"`
	DisplayID string     `json:"display_id,omitempty"`
	OK        bool       `json:"ok"`
	// Status is the ticket's status after a transition or a close that
	// succeeded.
	Status TicketStatus `json:"status,omitempty"`
	// Labels is the ticket's labels after a label change that succeeded.
	Labels *[]string `json:"labels,omitempty"`
	// Error is the code and message the single-ticket endpoint would have
	// answered with.
	Error *APIError `json:"error,omitempty"`
}

// BulkResponse lists one result per distinct ticket, in the order the request
// first named them.
type BulkResponse struct {
	Results   []BulkTicketResult `json:"results"`
	Succeeded int                `json:"succeeded"`
	Failed    int                `json:"failed"`
}
