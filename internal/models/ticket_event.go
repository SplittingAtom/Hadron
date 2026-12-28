package models

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// EventType is the kind of a milestone event: a pipeline stage a ticket
// passed through. Events change a ticket's status only in a project that has
// merged_means_done on (ProjectSettings.ClosesOnMerge).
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
	ID         uuid.UUID   `json:"id"`
	TicketID   uuid.UUID   `json:"ticket_id"`
	LaneID     *uuid.UUID  `json:"lane_id,omitempty"`
	WaveID     *uuid.UUID  `json:"wave_id,omitempty"`
	RunID      *uuid.UUID  `json:"run_id,omitempty"`
	Type       EventType   `json:"type"`
	OccurredAt time.Time   `json:"occurred_at"`
	Source     EventSource `json:"source"`
	Data       EventData   `json:"data"`
	CreatedAt  time.Time   `json:"created_at"`

	// Transition is the move this event made on its ticket, in the answer
	// to the request that recorded it. It is not stored with the event: the
	// ticket's log has the move.
	Transition *EventTransition `json:"transition,omitempty" doc:"Only in the answer to POST /tickets/{id}/events, and only when recording the event moved the ticket: the status it left and the one it entered. Events move tickets only in a project whose merged_means_done setting is on."`

	// QueueRound places a merge_queued or merge_dropped event in the
	// ticket's history of queueing and dropping, for DedupeKey. The
	// repository fills it in when it stores the event:
	//
	//   - for merge_queued, the number of merge_dropped events of the same
	//     pull request that occurred at or before it;
	//   - for merge_dropped, the number of merge_queued events of the same
	//     pull request that occurred at or before it (of the ticket, for a
	//     drop that names no pull request).
	QueueRound int `json:"-"`

	// QueueOrdinal is set by a reporter that knows the pull request's whole
	// queue history, which the GitHub sync does: 1 for the first time the
	// pull request was queued (or dropped), 2 for the second. The repository
	// then works QueueRound out from it instead of from the times of the
	// events it has, so a report that arrives late gets the key it would
	// have had on time. Zero means not known.
	QueueOrdinal int `json:"-"`
}

// EventTransition is a ticket's move from one status to another, made by an
// event.
type EventTransition struct {
	From TicketStatus `json:"from"`
	To   TicketStatus `json:"to"`
}

// DedupeKey says what makes an event the same event as another of its type on
// the same ticket, so that the coordinator and the GitHub sync can both
// report it and it is stored once. Empty means the event is never a
// duplicate.
//
//   - pr_opened and merged are the same event when they name the same pull
//     request: "pr:41".
//   - merge_queued is the same event when it names the same pull request and
//     the pull request has not been dropped from the queue in between:
//     "pr:41", and "pr:41:requeue:1" after one merge_dropped. Queueing a pull
//     request again after a drop is a new event.
//   - merge_dropped is the same event when it is of the same pull request
//     and no merge_queued of it came in between: "pr:41:drop:2" is the drop
//     that followed the pull request's second queueing. A drop names its
//     pull request or is given the one queued last
//     (TicketEventService.fillPullRequest); one reported for a ticket with
//     no merge_queued event has neither a pull request nor a key. ("queue:2"
//     is the key of a drop stored before drops carried pr_number, counted
//     over the ticket; the repository still finds such a drop.)
//   - ci is the same event when it names the same attempt of the same pull
//     request: "pr:65:attempt:2". One that names no pull request (the ticket
//     had no pr_opened event to take it from, or the event was stored before
//     ci carried pr_number) is told by its attempt alone: "attempt:2". The
//     repository treats such an older event as the same as a new one that
//     names the pull request the ticket had opened last when the older one
//     occurred (legacyCIEvent).
//     A ci event that names no attempt but names its pull request and the
//     commit it ran on is told by those and its result:
//     "pr:65:sha:0123456789ab:pass" (the first twelve characters of
//     head_sha). That is what the GitHub sync writes. How a report by attempt
//     and a report by commit are found to be the same run is the
//     repository's pairCIEvent.
//   - deployed is the same event when it names the same deploy:
//     "deploy:<deploy_id>" (DeployDedupeKey). A succeeded deploy record
//     writes the event with its UUID as deploy_id, so finishing a deploy
//     again, or posting the event by hand with that UUID, stores nothing new.
//   - Every other type, and an event that does not carry the field, has no
//     key and is always stored.
func (e TicketEvent) DedupeKey() string {
	switch e.Type {
	case EventTypePROpened, EventTypeMerged:
		if n, ok := wholeNumber(e.Data["pr_number"]); ok {
			return "pr:" + n
		}
	case EventTypeMergeQueued:
		if n, ok := wholeNumber(e.Data["pr_number"]); ok {
			if e.QueueRound > 0 {
				return "pr:" + n + ":requeue:" + strconv.Itoa(e.QueueRound)
			}
			return "pr:" + n
		}
	case EventTypeMergeDropped:
		if e.QueueRound > 0 {
			if n, ok := wholeNumber(e.Data["pr_number"]); ok {
				return "pr:" + n + ":drop:" + strconv.Itoa(e.QueueRound)
			}
			return "queue:" + strconv.Itoa(e.QueueRound)
		}
	case EventTypeCI:
		if n, ok := wholeNumber(e.Data["attempt"]); ok {
			return CIDedupeKey(e.Data["pr_number"], n)
		}
		pr, named := wholeNumber(e.Data["pr_number"])
		sha := ShortSHA(e.Data["head_sha"])
		if result, _ := e.Data["result"].(string); named && sha != "" && result != "" {
			return "pr:" + pr + ":sha:" + sha + ":" + result
		}
	case EventTypeDeployed:
		if id, ok := e.Data["deploy_id"].(string); ok {
			return DeployDedupeKey(id)
		}
	}
	return ""
}

// CIDedupeKey is the dedupe key of a ci event that names an attempt:
// "pr:65:attempt:2" when it also names a pull request, and "attempt:2" when
// it does not.
func CIDedupeKey(prNumber any, attempt string) string {
	if pr, ok := wholeNumber(prNumber); ok {
		return "pr:" + pr + ":attempt:" + attempt
	}
	return "attempt:" + attempt
}

// ShortSHADigits is how many characters of a commit's id identify it in a
// dedupe key and when two reports are compared: a person writes twelve, and
// GitHub sends forty.
const ShortSHADigits = 12

// ShortSHA is a commit id as events compare it: trimmed, in lower case, and
// cut to ShortSHADigits, so that "ABC1234DEF567" and the forty characters
// that start with it are one commit. Empty for anything that is not text.
func ShortSHA(v any) string {
	text, _ := v.(string)
	text = strings.ToLower(strings.TrimSpace(text))
	if len(text) > ShortSHADigits {
		text = text[:ShortSHADigits]
	}
	return text
}

// EventNumber reads a positive whole number out of an event's data, as text:
// its pr_number or attempt, however the JSON carried it.
func EventNumber(v any) (string, bool) { return wholeNumber(v) }

// maxDedupeKey is the width of ticket_events.dedupe_key.
const maxDedupeKey = 100

// DeployDedupeKey is the dedupe key of a deployed event that names deployID:
// "deploy:" and the id, without the space around it. An id too long for the
// column is replaced by its SHA-256, so that any text still gives one key. A
// blank id gives no key.
func DeployDedupeKey(deployID string) string {
	deployID = strings.TrimSpace(deployID)
	if deployID == "" {
		return ""
	}
	key := "deploy:" + deployID
	if len(key) > maxDedupeKey {
		sum := sha256.Sum256([]byte(deployID))
		key = "deploy:sha256:" + hex.EncodeToString(sum[:])
	}
	return key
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
