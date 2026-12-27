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
	// Timeline is everything that happened, newest first: log entries,
	// milestone events, run starts and ends, and the lane log entries worth a
	// person's attention, with bursts folded (see ActivityItem.Earlier).
	Timeline []ActivityItem `json:"timeline" doc:"What happened, newest first, at most limit rows: log entries, milestone events, run starts and ends with role and model, and lane entries (gates, deploys, the agent cap, the coordinator). A burst about one ticket is one row, with the rest under earlier."`
	// Attention is the stale lanes and overdue runs as they stand now.
	Attention ActivityAttention `json:"attention" doc:"The stale lanes and the overdue runs as they stand now, by each project's lane_stale_minutes and run_overdue_minutes."`
}

// ActivityKind says what a row of the feed's timeline is.
type ActivityKind string

const (
	// ActivityKindLog is an entry of a ticket's log (a mirrored milestone
	// event is left out: the event itself is in the timeline).
	ActivityKindLog ActivityKind = "log"
	// ActivityKindMilestone is a milestone event of a ticket.
	ActivityKindMilestone ActivityKind = "milestone"
	// ActivityKindRunStarted and ActivityKindRunEnded are the start and the
	// end of an agent run.
	ActivityKindRunStarted ActivityKind = "run_started"
	ActivityKindRunEnded   ActivityKind = "run_ended"
	// ActivityKindLane is a lane log entry worth a person's attention: see
	// ActivityLaneEvents.
	ActivityKindLane ActivityKind = "lane"
)

// ActivityKinds lists every kind of timeline row.
var ActivityKinds = []ActivityKind{ActivityKindLog, ActivityKindMilestone, ActivityKindRunStarted, ActivityKindRunEnded, ActivityKindLane}

func (ActivityKind) EnumName() string     { return "activity kind" }
func (ActivityKind) EnumValues() []string { return enumStrings(ActivityKinds) }

// LaneEventCoordinatorChanged is metadata.event of the lane log entry written
// when a lane's coordinator changes.
const LaneEventCoordinatorChanged = "coordinator_changed"

// ActivityLaneEvents are the lane log entries the timeline shows, by their
// metadata.event: a gate submitted, approved or rejected, a deploy that
// succeeded, failed or was rolled back, and a change of coordinator. An
// entry of kind cap_exceeded is shown too, as the event cap_exceeded.
var ActivityLaneEvents = []string{
	"gate_submitted", "gate_approved", "gate_rejected",
	"deploy_succeeded", "deploy_failed", "deploy_rolled_back",
	LaneEventCoordinatorChanged,
}

// ActivityBurstGap is how close two timeline entries about the same ticket
// (or the same run, for a run with no ticket) must be to be shown as one row.
const ActivityBurstGap = 2 * time.Minute

// ActivityRun is the agent run a timeline row is about.
type ActivityRun struct {
	ID        uuid.UUID  `json:"id"`
	Role      RunRole    `json:"role"`
	Model     string     `json:"model,omitempty"`
	Label     string     `json:"label,omitempty"`
	Status    RunStatus  `json:"status"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	// DurationSeconds is how long the run ran, or has run so far.
	DurationSeconds int64 `json:"duration_seconds"`
	Overdue         bool  `json:"overdue" doc:"True while the run is running and has been for longer than the project's run_overdue_minutes for its role."`
}

// ActivityItem is one row of the feed's timeline.
type ActivityItem struct {
	ID   string       `json:"id" doc:"The row's kind and the id of what it is about, for example run_ended:<run id>."`
	Kind ActivityKind `json:"kind"`
	At   time.Time    `json:"at"`
	// Event says what happened within the kind: a log entry's event_type, a
	// milestone's type, a run's status (running for a start), or a lane
	// entry's event (gate_rejected, deploy_failed, cap_exceeded, ...).
	Event   string `json:"event" doc:"What happened, within the kind: a log entry's event_type, a milestone event's type, a run's status (running for a start), or a lane entry's event: gate_submitted, gate_approved, gate_rejected, deploy_succeeded, deploy_failed, deploy_rolled_back, cap_exceeded or coordinator_changed."`
	Summary string `json:"summary" doc:"The row in one line."`
	Detail  string `json:"detail,omitempty" doc:"What goes with it: the owner's notes of a rejected gate, a run's outcome, the reason of a lane entry."`
	// Attention marks a row somebody should look at.
	Attention bool `json:"attention" doc:"True for a row somebody should look at, of the row itself and not of its earlier entries, which have their own: a gate submitted or rejected, a deploy failed or rolled back, the agent cap exceeded, a CI failure, a merge dropped, a flaky test, a review that is not an approval, a run that failed or was abandoned, and the start of a run that is now overdue."`

	ProjectSlug string `json:"project_slug"`
	ProjectName string `json:"project_name"`

	// The ticket the row links to, when it has one.
	TicketID        *uuid.UUID `json:"ticket_id,omitempty"`
	TicketDisplayID string     `json:"ticket_display_id,omitempty"`
	TicketTitle     string     `json:"ticket_title,omitempty"`
	TicketStatus    string     `json:"ticket_status,omitempty"`
	// The lane and wave the row belongs to. A row with no ticket links to
	// its lane.
	LaneDisplayID string `json:"lane_display_id,omitempty"`
	LaneName      string `json:"lane_name,omitempty"`
	WaveDisplayID string `json:"wave_display_id,omitempty"`

	Run   *ActivityRun `json:"run,omitempty"`
	Actor string       `json:"actor,omitempty"`

	// Earlier holds the rest of a burst: the entries about the same ticket
	// (or run) that came before this one, each no more than ActivityBurstGap
	// before the next, newest first. The row itself is the newest.
	Earlier []ActivityItem `json:"earlier,omitempty" doc:"The rest of a burst, newest first: the entries about the same ticket (or the same run, for a run with no ticket) that came before this one, each no more than two minutes before the next. Lane rows are never folded into a burst."`
}

// ActivityStaleLane is an active lane nobody has written to for longer than
// its project's lane_stale_minutes.
type ActivityStaleLane struct {
	ProjectSlug string `json:"project_slug"`
	ProjectName string `json:"project_name"`
	DisplayID   string `json:"display_id"`
	Name        string `json:"name"`
	Coordinator string `json:"coordinator,omitempty"`
	// LastHeartbeatAt and HeartbeatAgeSeconds are left out for a lane that
	// was never written to.
	LastHeartbeatAt     *time.Time `json:"last_heartbeat_at,omitempty"`
	HeartbeatAgeSeconds *int64     `json:"heartbeat_age_seconds,omitempty"`
	StaleAfterSeconds   int64      `json:"stale_after_seconds"`
}

// ActivityOverdueRun is a run that has been running for longer than its
// project allows its role.
type ActivityOverdueRun struct {
	ProjectSlug         string    `json:"project_slug"`
	ProjectName         string    `json:"project_name"`
	ID                  uuid.UUID `json:"id"`
	Role                RunRole   `json:"role"`
	Model               string    `json:"model,omitempty"`
	Label               string    `json:"label,omitempty"`
	LaneDisplayID       string    `json:"lane_display_id,omitempty"`
	TicketDisplayID     string    `json:"ticket_display_id,omitempty"`
	TicketTitle         string    `json:"ticket_title,omitempty"`
	StartedAt           time.Time `json:"started_at"`
	RunningSeconds      int64     `json:"running_seconds"`
	OverdueAfterSeconds int64     `json:"overdue_after_seconds"`
	OverdueBySeconds    int64     `json:"overdue_by_seconds"`
}

// ActivityAttention is what the feed flags whatever happened lately: it is
// the state now, not an event.
type ActivityAttention struct {
	StaleLanes  []ActivityStaleLane  `json:"stale_lanes"`
	OverdueRuns []ActivityOverdueRun `json:"overdue_runs"`
}
