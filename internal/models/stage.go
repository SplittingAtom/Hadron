package models

// Stage is where a ticket stands in the pipeline from building to deployed.
// It is never stored and nobody sets it: it is read off the ticket's
// milestone events and its open decisions each time the ticket is read (see
// DeriveStage). A ticket that is not being worked on and has no milestone
// events has no stage.
type Stage string

const (
	StageBuilding       Stage = "building"
	StageInCI           Stage = "in_ci"
	StageInReview       Stage = "in_review"
	StageInMergeQueue   Stage = "in_merge_queue"
	StageMerged         Stage = "merged"
	StageDeployed       Stage = "deployed"
	StageWaitingOnOwner Stage = "waiting_on_owner"
)

// Stages lists every stage: the pipeline in order, then waiting_on_owner,
// which a ticket can be in at any point of it.
var Stages = []Stage{
	StageBuilding, StageInCI, StageInReview, StageInMergeQueue, StageMerged, StageDeployed,
	StageWaitingOnOwner,
}

func (Stage) EnumName() string     { return "stage" }
func (Stage) EnumValues() []string { return enumStrings(Stages) }

// StageNeutralEventTypes are the event types that say nothing about where a
// ticket is in the pipeline, so the stage is read from the latest event of
// any other type. A flaky test is an observation: it can be reported while
// CI runs, after a drop from the merge queue or after the merge, and the
// ticket stays where it was.
var StageNeutralEventTypes = []EventType{EventTypeFlakyTest}

// EventStage is the stage a milestone event leaves its ticket in. ok is false
// for an event that does not move the ticket (StageNeutralEventTypes).
//
//	pr_opened                         in_ci           CI runs on the pull request
//	ci, result pass                   in_review       the pull request waits for review
//	ci, any other result              building        the implementer has a failure to fix
//	review, verdict approved          in_review       until the pull request is queued
//	review, any other verdict         building        changes were asked for, or it was rejected
//	fix_round                         building
//	merge_queued                      in_merge_queue
//	merge_dropped                     building        whatever the reason, it is out of the queue
//	merged                            merged
//	deployed                          deployed
//	flaky_test                        (no change)
//
// The stage filter of GET /tickets holds the same table in SQL
// (repository.ticketStageSQL); a test runs every event type through both.
func EventStage(e TicketEvent) (stage Stage, ok bool) {
	switch e.Type {
	case EventTypePROpened:
		return StageInCI, true
	case EventTypeCI:
		if e.Data["result"] == string(CIResultPass) {
			return StageInReview, true
		}
		return StageBuilding, true
	case EventTypeReview:
		if e.Data["verdict"] == string(ReviewVerdictApproved) {
			return StageInReview, true
		}
		return StageBuilding, true
	case EventTypeFixRound, EventTypeMergeDropped:
		return StageBuilding, true
	case EventTypeMergeQueued:
		return StageInMergeQueue, true
	case EventTypeMerged:
		return StageMerged, true
	case EventTypeDeployed:
		return StageDeployed, true
	}
	return "", false
}

// DeriveStage is a ticket's stage, or "" when it has none.
//
//   - waiting_on_owner while the ticket has an open decision: a decision
//     record about the ticket itself that is neither answered nor superseded.
//   - Otherwise the stage of its latest milestone event that moves it. latest
//     is that event, nil when the ticket has none.
//   - Otherwise building while the ticket is in_progress: it has been claimed
//     and nothing has been reported yet.
//   - Otherwise none.
func DeriveStage(status TicketStatus, latest *TicketEvent, openDecision bool) Stage {
	if openDecision {
		return StageWaitingOnOwner
	}
	if latest != nil {
		if stage, ok := EventStage(*latest); ok {
			return stage
		}
	}
	if status == TicketStatusInProgress {
		return StageBuilding
	}
	return ""
}
