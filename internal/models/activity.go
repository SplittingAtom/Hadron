package models

import (
	"time"

	"github.com/google/uuid"
)

// ActivityEvent is an execution log entry enriched with ticket and project context
// for the cross-project activity feed.
type ActivityEvent struct {
	ID              uuid.UUID `json:"id"`
	TicketID        uuid.UUID `json:"ticket_id"`
	Attempt         int       `json:"attempt"`
	Timestamp       time.Time `json:"timestamp"`
	EventType       string    `json:"event_type"`
	Message         string    `json:"message"`
	Metadata        any       `json:"metadata,omitempty"`
	TicketDisplayID *string   `json:"ticket_display_id,omitempty"`
	TicketTitle     string    `json:"ticket_title"`
	TicketStatus    string    `json:"ticket_status"`
	AssignedTo      *string   `json:"assigned_to,omitempty"`
	ProjectSlug     string    `json:"project_slug"`
	ProjectName     string    `json:"project_name"`
}

// ActivityTicket is a recently updated ticket with project context.
type ActivityTicket struct {
	ID          uuid.UUID  `json:"id"`
	DisplayID   *string    `json:"display_id,omitempty"`
	Title       string     `json:"title"`
	Status      string     `json:"status"`
	Priority    string     `json:"priority"`
	TicketType  string     `json:"ticket_type"`
	AssignedTo  *string    `json:"assigned_to,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
	ProjectSlug string     `json:"project_slug"`
	ProjectName string     `json:"project_name"`
	Cost        *AgentCost `json:"cost,omitempty"`
}

// ActiveAgent summarizes an agent currently holding tickets in an active state.
type ActiveAgent struct {
	Name          string    `json:"name"`
	ProjectSlug   string    `json:"project_slug"`
	ProjectName   string    `json:"project_name"`
	ActiveTickets int       `json:"active_tickets"`
	LastActivity  time.Time `json:"last_activity"`
}

// ActivityFeed is the payload for the global agent activity endpoint.
type ActivityFeed struct {
	Events  []ActivityEvent  `json:"events"`
	Tickets []ActivityTicket `json:"tickets"`
	Agents  []ActiveAgent    `json:"agents"`
}
