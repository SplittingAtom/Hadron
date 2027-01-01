package models

import (
	"time"

	"github.com/google/uuid"
)

// MilestoneLogEventType is the event_type of the execution log entry that
// mirrors a milestone event, so that the ticket's log and the activity feed
// show it.
const MilestoneLogEventType = "milestone"

// EventData is the data of a milestone event: an object whose fields depend
// on the event's type. EventDataTypes says which struct describes each type.
type EventData map[string]any

// The structs below are the data of each event type. They are the single
// statement of what a type's data holds: the request check reads them (the
// field names, the types, `openapi:"required"` and `min`), the OpenAPI
// document is generated from them, and the data that is stored is one of
// them written back as JSON.
//
// A field tagged `openapi:"required"` must be sent, and a required string
// must not be blank. `min` is the smallest value a number takes.

// PROpenedData is the data of a pr_opened event.
type PROpenedData struct {
	PRNumber int    `json:"pr_number" openapi:"required" min:"1"`
	PRURL    string `json:"pr_url" max:"500" openapi:"required"`
	Branch   string `json:"branch,omitempty" max:"255"`
}

// CIResult is how a CI run ended.
type CIResult string

const (
	CIResultPass CIResult = "pass"
	CIResultFail CIResult = "fail"
)

// CIResults lists every CI result.
var CIResults = []CIResult{CIResultPass, CIResultFail}

// CIData is the data of a ci event. Attempt counts the CI runs of a pull
// request from 1; two reports of the same attempt of the same pull request
// are one event. PRNumber is the pull request the run was on: left out, the
// server fills it with the pull request the ticket opened last before the
// run (TicketEventService.fillPullRequest), and a ticket with no pr_opened
// event has none, so that its attempts count for the ticket.
//
// HeadSHA is the commit the run was on. The GitHub sync sends it instead of
// an attempt, which it cannot know; TicketEvent.DedupeKey and the repository
// (pairCIEvent) say how a report by attempt and a report by commit are found
// to be one run.
type CIData struct {
	Result   CIResult `json:"result" openapi:"required"`
	Minutes  *float64 `json:"minutes,omitempty" min:"0"`
	Attempt  int      `json:"attempt,omitempty" min:"1"`
	PRNumber int      `json:"pr_number,omitempty" min:"1"`
	HeadSHA  string   `json:"head_sha,omitempty"`
}

// ReviewVerdict is what a review concluded.
type ReviewVerdict string

const (
	ReviewVerdictApproved         ReviewVerdict = "approved"
	ReviewVerdictChangesRequested ReviewVerdict = "changes_requested"
	ReviewVerdictRejected         ReviewVerdict = "rejected"
)

// ReviewVerdicts lists every review verdict.
var ReviewVerdicts = []ReviewVerdict{ReviewVerdictApproved, ReviewVerdictChangesRequested, ReviewVerdictRejected}

// ReviewData is the data of a review event. RunID is the reviewer's agent
// run, of the same project. The counts are the review's findings by what was
// decided about them.
type ReviewData struct {
	RunID    *uuid.UUID    `json:"run_id,omitempty" ref:"run"`
	Verdict  ReviewVerdict `json:"verdict" openapi:"required"`
	FixNow   int           `json:"fix_now" min:"0"`
	FollowUp int           `json:"follow_up" min:"0"`
	Dropped  int           `json:"dropped" min:"0"`
}

// FixRoundData is the data of a fix_round event. Round counts from 1.
// PRNumber is the pull request the fixes were pushed to, filled by the server
// as for a ci event when it is left out. A fix_round is never a duplicate.
type FixRoundData struct {
	Round    int    `json:"round" openapi:"required" min:"1"`
	Reason   string `json:"reason,omitempty"`
	PRNumber int    `json:"pr_number,omitempty" min:"1"`
}

// MergeQueuedData is the data of a merge_queued event.
type MergeQueuedData struct {
	PRNumber int `json:"pr_number" openapi:"required" min:"1"`
}

// MergeDropReason is why a pull request left the merge queue unmerged.
type MergeDropReason string

const (
	MergeDropReasonConflict MergeDropReason = "conflict"
	MergeDropReasonFlaky    MergeDropReason = "flaky"
	MergeDropReasonFailure  MergeDropReason = "failure"
)

// MergeDropReasons lists every merge drop reason.
var MergeDropReasons = []MergeDropReason{MergeDropReasonConflict, MergeDropReasonFlaky, MergeDropReasonFailure}

// MergeDroppedData is the data of a merge_dropped event. PRNumber is the
// pull request that left the queue: left out, the server fills it with the
// pull request of the ticket's newest merge_queued event at or before the
// drop (TicketEventService.fillPullRequest).
type MergeDroppedData struct {
	Reason   MergeDropReason `json:"reason" openapi:"required"`
	PRNumber int             `json:"pr_number,omitempty" min:"1"`
}

// MergedData is the data of a merged event.
type MergedData struct {
	PRNumber  int    `json:"pr_number" openapi:"required" min:"1"`
	CommitSHA string `json:"commit_sha" max:"64" openapi:"required"`
}

// FlakyTestData is the data of a flaky_test event. Ticket is the follow-up
// ticket filed for the test, of the same project: its display id or UUID.
type FlakyTestData struct {
	Test   string `json:"test" openapi:"required"`
	Ticket string `json:"ticket,omitempty"`
}

// DeployedData is the data of a deployed event. DeployID names the deploy:
// the UUID of a deploy record when the server wrote the event for a succeeded
// deploy, and any text that names it when a client posts the event by hand.
// Two deployed events of a ticket with the same deploy_id are one event. The
// other fields say where and what was deployed; the server fills them from
// the deploy record.
type DeployedData struct {
	DeployID    string `json:"deploy_id" openapi:"required"`
	Environment string `json:"environment,omitempty"`
	Version     string `json:"version,omitempty"`
	CommitSHA   string `json:"commit_sha,omitempty"`
}

// EventDataTypes maps each event type to a zero value of the struct that
// describes its data.
var EventDataTypes = map[EventType]any{
	EventTypePROpened:     PROpenedData{},
	EventTypeCI:           CIData{},
	EventTypeReview:       ReviewData{},
	EventTypeFixRound:     FixRoundData{},
	EventTypeMergeQueued:  MergeQueuedData{},
	EventTypeMergeDropped: MergeDroppedData{},
	EventTypeMerged:       MergedData{},
	EventTypeFlakyTest:    FlakyTestData{},
	EventTypeDeployed:     DeployedData{},
}

func (CIResult) EnumName() string     { return "CI result" }
func (CIResult) EnumValues() []string { return enumStrings(CIResults) }

func (ReviewVerdict) EnumName() string     { return "review verdict" }
func (ReviewVerdict) EnumValues() []string { return enumStrings(ReviewVerdicts) }

func (MergeDropReason) EnumName() string     { return "merge drop reason" }
func (MergeDropReason) EnumValues() []string { return enumStrings(MergeDropReasons) }

// CreateTicketEventRequest is the body of POST /tickets/{id}/events.
type CreateTicketEventRequest struct {
	Type EventType `json:"type" openapi:"required"`
	Data EventData `json:"data" openapi:"required" doc:"The fields of the event's type, and no others: the alternative that goes with type. Each type's fields are also listed in GET /api/v1/agent-api."`
	// OccurredAt is when it happened. Now when left out; never in the future.
	OccurredAt *time.Time `json:"occurred_at,omitempty" doc:"When it happened. Now when left out. It may be earlier, and not in the future: more than a minute ahead of the server is refused."`
	// Source is who reports it; coordinator when left out.
	Source EventSource `json:"source,omitempty" doc:"Who reports it. coordinator when left out."`
	// RunID is the agent run the event belongs to, of the same project.
	RunID *uuid.UUID `json:"run_id,omitempty" ref:"run" doc:"The agent run the event belongs to. It must be a run of this project."`
}

// EventLogKind is the kind of the execution log entry that mirrors an event
// of this type: a queue drop and a flaky test have kinds of their own, so
// that GET /tickets/{id}/log?kind= finds them, and every other event is info.
func EventLogKind(t EventType) LogKind {
	switch t {
	case EventTypeMergeDropped:
		return LogKindQueueDrop
	case EventTypeFlakyTest:
		return LogKindFlake
	}
	return LogKindInfo
}
