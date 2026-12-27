package models

import "testing"

func TestEventStage(t *testing.T) {
	cases := []struct {
		event TicketEvent
		want  Stage
		moves bool
	}{
		{TicketEvent{Type: EventTypePROpened}, StageInCI, true},
		{TicketEvent{Type: EventTypeCI, Data: EventData{"result": "pass"}}, StageInReview, true},
		{TicketEvent{Type: EventTypeCI, Data: EventData{"result": "fail"}}, StageBuilding, true},
		{TicketEvent{Type: EventTypeCI}, StageBuilding, true},
		{TicketEvent{Type: EventTypeReview, Data: EventData{"verdict": "approved"}}, StageInReview, true},
		{TicketEvent{Type: EventTypeReview, Data: EventData{"verdict": "changes_requested"}}, StageBuilding, true},
		{TicketEvent{Type: EventTypeReview, Data: EventData{"verdict": "rejected"}}, StageBuilding, true},
		{TicketEvent{Type: EventTypeFixRound}, StageBuilding, true},
		{TicketEvent{Type: EventTypeMergeQueued}, StageInMergeQueue, true},
		{TicketEvent{Type: EventTypeMergeDropped}, StageBuilding, true},
		{TicketEvent{Type: EventTypeMerged}, StageMerged, true},
		{TicketEvent{Type: EventTypeDeployed}, StageDeployed, true},
		{TicketEvent{Type: EventTypeFlakyTest}, "", false},
		{TicketEvent{Type: "unheard_of"}, "", false},
	}
	for _, tc := range cases {
		got, moves := EventStage(tc.event)
		if got != tc.want || moves != tc.moves {
			t.Errorf("EventStage(%s %v) = %q, %v; want %q, %v", tc.event.Type, tc.event.Data, got, moves, tc.want, tc.moves)
		}
	}
}

// Every event type either moves a ticket to a stage or is listed as neutral,
// so a new type cannot be added without deciding which.
func TestEveryEventTypeHasAStageRule(t *testing.T) {
	neutral := map[EventType]bool{}
	for _, et := range StageNeutralEventTypes {
		neutral[et] = true
	}
	for _, et := range EventTypes {
		stage, moves := EventStage(TicketEvent{Type: et})
		if moves == neutral[et] {
			t.Errorf("%s: moves = %v and neutral = %v", et, moves, neutral[et])
		}
		if moves && !ValidEnum(Stage(""), string(stage)) {
			t.Errorf("%s gives %q, which is not a stage", et, stage)
		}
	}
}

func TestDeriveStage(t *testing.T) {
	merged := &TicketEvent{Type: EventTypeMerged}
	flaky := &TicketEvent{Type: EventTypeFlakyTest}
	cases := []struct {
		name     string
		status   TicketStatus
		latest   *TicketEvent
		decision bool
		want     Stage
	}{
		{"no events, not started", TicketStatusReady, nil, false, ""},
		{"no events, claimed", TicketStatusInProgress, nil, false, StageBuilding},
		{"no events, in review", TicketStatusInReview, nil, false, ""},
		{"the event wins over the status", TicketStatusInProgress, merged, false, StageMerged},
		{"a closed ticket keeps its stage", TicketStatusDone, merged, false, StageMerged},
		{"a neutral event is as none", TicketStatusInProgress, flaky, false, StageBuilding},
		{"a neutral event, not started", TicketStatusBacklog, flaky, false, ""},
		{"an open decision wins", TicketStatusDone, merged, true, StageWaitingOnOwner},
		{"an open decision with no events", TicketStatusBacklog, nil, true, StageWaitingOnOwner},
	}
	for _, tc := range cases {
		if got := DeriveStage(tc.status, tc.latest, tc.decision); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if Stage("").EnumName() != "stage" || len(Stage("").EnumValues()) != len(Stages) {
		t.Error("Stage does not describe itself as an enum")
	}
}
