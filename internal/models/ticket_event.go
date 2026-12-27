package models

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// EventType is the kind of a milestone event: a pipeline stage a ticket
// passed through. Events never change a ticket's status by themselves.
type EventType string

const (
	EventTypePROpened     EventType = "pr_opened"
	EventTypeCI           EventType = "ci"
	EventTypeReview       EventType = "review"
	EventTypeFixRound     EventType = "fix_round"
	EventTypeMergeQueued  EventType = "merge_queued"
	EventTypeMergeDropped EventType = "merge_dropped"
	EventTypeMerged       EventType = "merged"
	EventTypeFlakyTest    EventType = "flaky_test"
	EventTypeDeployed     EventType = "deployed"
)

// EventTypes lists every event type. The check constraint on
// ticket_events.type holds the same list.
var EventTypes = []EventType{
	EventTypePROpened, EventTypeCI, EventTypeReview, EventTypeFixRound, EventTypeMergeQueued,
	EventTypeMergeDropped, EventTypeMerged, EventTypeFlakyTest, EventTypeDeployed,
}

// EventSource says who reported an event.
type EventSource string

const (
	EventSourceCoordinator EventSource = "coordinator"
	EventSourceGitHubSync  EventSource = "github_sync"
)

// EventSources lists every event source. The check constraint on
// ticket_events.source holds the same list.
var EventSources = []EventSource{EventSourceCoordinator, EventSourceGitHubSync}

// TicketEvent is one milestone event on a ticket.
type TicketEvent struct {
	ID         uuid.UUID      `json:"id"`
	TicketID   uuid.UUID      `json:"ticket_id"`
	LaneID     *uuid.UUID     `json:"lane_id,omitempty"`
	WaveID     *uuid.UUID     `json:"wave_id,omitempty"`
	RunID      *uuid.UUID     `json:"run_id,omitempty"`
	Type       EventType      `json:"type"`
	OccurredAt time.Time      `json:"occurred_at"`
	Source     EventSource    `json:"source"`
	Data       map[string]any `json:"data"`
	CreatedAt  time.Time      `json:"created_at"`
}

// DedupeKey says what makes an event the same event as another of its type on
// the same ticket, so that the coordinator and the GitHub sync can both
// report it and it is stored once. Empty means the event is never a
// duplicate.
//
//   - pr_opened, merge_queued and merged are the same event when they name
//     the same pull request: "pr:41".
//   - ci is the same event when it names the same attempt: "attempt:2".
//   - Every other type, and an event that does not carry the field, has no
//     key and is always stored.
func (e TicketEvent) DedupeKey() string {
	switch e.Type {
	case EventTypePROpened, EventTypeMergeQueued, EventTypeMerged:
		if n, ok := wholeNumber(e.Data["pr_number"]); ok {
			return "pr:" + n
		}
	case EventTypeCI:
		if n, ok := wholeNumber(e.Data["attempt"]); ok {
			return "attempt:" + n
		}
	}
	return ""
}

// wholeNumber reads a positive whole number out of a decoded JSON value, so
// that 41, 41.0 and "41" give the same key.
func wholeNumber(v any) (string, bool) {
	var n int64
	switch x := v.(type) {
	case float64:
		if x != math.Trunc(x) || x > 1e15 {
			return "", false
		}
		n = int64(x)
	case int:
		n = int64(x)
	case int64:
		n = x
	case json.Number:
		parsed, err := strconv.ParseInt(x.String(), 10, 64)
		if err != nil {
			return "", false
		}
		n = parsed
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		if err != nil {
			return "", false
		}
		n = parsed
	default:
		return "", false
	}
	if n <= 0 {
		return "", false
	}
	return strconv.FormatInt(n, 10), true
}
