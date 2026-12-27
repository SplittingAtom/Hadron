package repository_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// stageEventData holds, for every event type, each data that could change
// the stage it gives. TestStageSQLMatchesDeriveStage fails for an event type
// that is missing here.
var stageEventData = map[models.EventType][]map[string]any{
	models.EventTypePROpened:     {{"pr_number": 1, "pr_url": "https://example.com/pulls/1"}},
	models.EventTypeCI:           {{"result": "pass"}, {"result": "fail"}, {}},
	models.EventTypeReview:       {{"verdict": "approved"}, {"verdict": "changes_requested"}, {"verdict": "rejected"}, {}},
	models.EventTypeFixRound:     {{"round": 1}},
	models.EventTypeMergeQueued:  {{"pr_number": 1}},
	models.EventTypeMergeDropped: {{"reason": "conflict"}, {"reason": "flaky"}, {"reason": "failure"}},
	models.EventTypeMerged:       {{"pr_number": 1, "commit_sha": "abc1234"}},
	models.EventTypeFlakyTest:    {{"test": "TestSometimes"}},
	models.EventTypeDeployed:     {{"deploy_id": "d-1"}},
}

// sqlStage is the stage the SQL of the filter gives a ticket: the one value
// of the stage filter that selects it, or "" when none does. Any other
// answer fails the test.
func sqlStage(t *testing.T, tickets *repository.TicketRepo, projectID uuid.UUID, label string) models.Stage {
	t.Helper()
	var found []models.Stage
	for _, stage := range models.Stages {
		n, err := tickets.Count(context.Background(), projectID, models.TicketFilter{Stage: []models.Stage{stage}})
		if err != nil {
			t.Fatalf("%s: count stage %s: %v", label, stage, err)
		}
		if n > 1 {
			t.Fatalf("%s: stage %s selects %d tickets of a project that has one", label, stage, n)
		}
		if n == 1 {
			found = append(found, stage)
		}
	}
	switch len(found) {
	case 0:
		return ""
	case 1:
		return found[0]
	}
	t.Fatalf("%s: the ticket is in several stages at once: %v", label, found)
	return ""
}

// TestStageSQLMatchesDeriveStage runs every event type, with every data that
// matters, on a ticket in every status, with and without an open decision,
// through both mappings: models.DeriveStage, which gives the stage a ticket
// is returned with, and the SQL behind the stage filter. They must agree.
func TestStageSQLMatchesDeriveStage(t *testing.T) {
	ctx := context.Background()
	tickets := repository.NewTicketRepo(pool(t))
	events := repository.NewTicketEventRepo(pool(t))

	type variant struct {
		eventType models.EventType // "" for a ticket with no events
		data      map[string]any
	}
	variants := []variant{{}}
	for _, et := range models.EventTypes {
		datas, ok := stageEventData[et]
		if !ok {
			t.Errorf("event type %s has no case in stageEventData", et)
		}
		for _, data := range datas {
			variants = append(variants, variant{et, data})
		}
	}

	seen := map[models.Stage]bool{}
	for _, v := range variants {
		// One project per variant, holding one ticket, so that a filter's
		// count is the answer for that ticket.
		project := newProject(t, true)
		ticket := newTicket(t, project.ID)
		var latest *models.TicketEvent
		if v.eventType != "" {
			latest = &models.TicketEvent{TicketID: ticket, Type: v.eventType, Data: v.data}
			if _, err := events.Create(ctx, latest); err != nil {
				t.Fatalf("create %s event: %v", v.eventType, err)
			}
		}
		raw, _ := json.Marshal(v.data)

		for _, decision := range []bool{false, true} {
			if decision {
				exec(t, `INSERT INTO decisions (project_id, key, question, asked_by, ticket_id) VALUES ($1, 'Q-1', 'Which?', 'test', $2)`,
					project.ID, ticket)
			}
			for _, status := range models.TicketStatuses {
				exec(t, `UPDATE tickets SET status = $1 WHERE id = $2`, string(status), ticket)
				label := fmt.Sprintf("event %q %s, status %s, open decision %v", v.eventType, raw, status, decision)

				want := models.DeriveStage(status, latest, decision)
				if got := sqlStage(t, tickets, project.ID, label); got != want {
					t.Errorf("%s: the SQL gives %q and DeriveStage %q", label, got, want)
				}
				// The read path gives what DeriveStage gives.
				read, err := tickets.GetByID(ctx, project.ID, ticket)
				if err != nil || read.Stage != want {
					t.Errorf("%s: read stage %q, %v; want %q", label, read.Stage, err, want)
				}
				seen[want] = true
			}
		}
	}
	for _, stage := range models.Stages {
		if !seen[stage] {
			t.Errorf("no case reached stage %s", stage)
		}
	}
}

// The stage follows the latest event by occurred_at, then by when it was
// reported, passes over flaky_test, and is filled in by every read.
func TestStageFollowsTheLatestEvent(t *testing.T) {
	ctx := context.Background()
	tickets := repository.NewTicketRepo(pool(t))
	events := repository.NewTicketEventRepo(pool(t))
	project := newProject(t, true)
	ticket := newTicket(t, project.ID)
	quiet := newTicket(t, project.ID)

	stage := func() models.Stage {
		t.Helper()
		got, err := tickets.GetByID(ctx, project.ID, ticket)
		if err != nil {
			t.Fatal(err)
		}
		return got.Stage
	}
	report := func(et models.EventType, at time.Time, data map[string]any) {
		t.Helper()
		if _, err := events.Create(ctx, &models.TicketEvent{TicketID: ticket, Type: et, OccurredAt: at, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	if got := stage(); got != "" {
		t.Errorf("a new ticket has stage %q", got)
	}

	noon := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	report(models.EventTypeMergeQueued, noon, map[string]any{"pr_number": 7})
	if got := stage(); got != models.StageInMergeQueue {
		t.Errorf("after merge_queued: %q", got)
	}
	// Reported later, but it happened earlier: the stage does not go back.
	report(models.EventTypePROpened, noon.Add(-time.Hour), map[string]any{"pr_number": 7})
	if got := stage(); got != models.StageInMergeQueue {
		t.Errorf("after a late report of an earlier event: %q", got)
	}
	// Two events at the same moment: the one reported last is the latest.
	report(models.EventTypeMergeDropped, noon, map[string]any{"reason": "conflict"})
	if got := stage(); got != models.StageBuilding {
		t.Errorf("after merge_dropped at the same moment: %q", got)
	}
	report(models.EventTypeMerged, noon.Add(time.Hour), map[string]any{"pr_number": 7})
	report(models.EventTypeFlakyTest, noon.Add(2*time.Hour), map[string]any{"test": "TestSometimes"})
	if got := stage(); got != models.StageMerged {
		t.Errorf("a flaky test after the merge: %q", got)
	}

	// The filter agrees, and the list, the spec's list and next carry it.
	merged := models.TicketFilter{Stage: []models.Stage{models.StageMerged, models.StageDeployed}}
	listed, total, err := tickets.List(ctx, project.ID, merged, models.PaginationParams{Page: 1, PerPage: 10})
	if err != nil || total != 1 || len(listed) != 1 || listed[0].ID != ticket || listed[0].Stage != models.StageMerged {
		t.Errorf("list by stage = %+v, total %d, %v", listed, total, err)
	}
	summary, err := tickets.Summary(ctx, project.ID, merged)
	if err != nil || summary.Total != 1 {
		t.Errorf("summary by stage = %+v, %v", summary, err)
	}
	all, _, err := tickets.List(ctx, project.ID, models.TicketFilter{}, models.PaginationParams{Page: 1, PerPage: 10})
	if err != nil || len(all) != 2 {
		t.Fatalf("list = %d tickets, %v", len(all), err)
	}
	for _, got := range all {
		if want := map[uuid.UUID]models.Stage{ticket: models.StageMerged, quiet: ""}[got.ID]; got.Stage != want {
			t.Errorf("listed ticket %s has stage %q, want %q", got.ID, got.Stage, want)
		}
	}

	spec := uuid.New()
	exec(t, `INSERT INTO specs (id, project_id, title, description, author) VALUES ($1, $2, 'A spec', 'd', 'test')`, spec, project.ID)
	exec(t, `UPDATE tickets SET spec_id = $1, status = 'ready' WHERE id = $2`, spec, ticket)
	ofSpec, err := tickets.ListBySpec(ctx, project.ID, spec)
	if err != nil || len(ofSpec) != 1 || ofSpec[0].Stage != models.StageMerged {
		t.Errorf("ListBySpec = %+v, %v", ofSpec, err)
	}
	exec(t, `UPDATE tickets SET status = 'backlog' WHERE id = $1`, quiet)
	next, err := tickets.GetNextReady(ctx, project.ID, nil, nil)
	if err != nil || next.ID != ticket || next.Stage != models.StageMerged {
		t.Errorf("GetNextReady = %+v, %v", next, err)
	}

	// With types to pass over, LatestByTickets gives the latest of the rest.
	latest, err := events.LatestByTickets(ctx, []uuid.UUID{ticket})
	if err != nil || latest[ticket].Type != models.EventTypeFlakyTest {
		t.Errorf("latest = %+v, %v", latest[ticket], err)
	}
	latest, err = events.LatestByTickets(ctx, []uuid.UUID{ticket}, models.EventTypeFlakyTest, models.EventTypeMerged)
	if err != nil || latest[ticket].Type != models.EventTypeMergeDropped {
		t.Errorf("latest but flaky_test and merged = %+v, %v", latest[ticket], err)
	}
}

// A decision counts only while it is open and only when it is about the
// ticket itself.
func TestStageWaitsOnlyOnTheTicketsOwnOpenDecisions(t *testing.T) {
	ctx := context.Background()
	tickets := repository.NewTicketRepo(pool(t))
	project := newProject(t, true)
	ticket := newTicket(t, project.ID)
	spec := uuid.New()
	exec(t, `INSERT INTO specs (id, project_id, title, description, author) VALUES ($1, $2, 'A spec', 'd', 'test')`, spec, project.ID)
	exec(t, `UPDATE tickets SET spec_id = $1, status = 'in_progress' WHERE id = $2`, spec, ticket)
	lane := newLane(t, project.ID)

	check := func(when string, want models.Stage) {
		t.Helper()
		got, err := tickets.GetByID(ctx, project.ID, ticket)
		if err != nil || got.Stage != want {
			t.Errorf("%s: stage %q, %v; want %q", when, got.Stage, err, want)
		}
		if viaSQL := sqlStage(t, tickets, project.ID, when); viaSQL != want {
			t.Errorf("%s: the filter gives %q, want %q", when, viaSQL, want)
		}
	}

	exec(t, `INSERT INTO decisions (project_id, key, question, asked_by, spec_id) VALUES ($1, 'S-1', 'Which?', 'test', $2)`, project.ID, spec)
	exec(t, `INSERT INTO decisions (project_id, key, question, asked_by, lane_id) VALUES ($1, 'L-1', 'Which?', 'test', $2)`, project.ID, lane.ID)
	check("decisions open on the spec and a lane", models.StageBuilding)

	exec(t, `INSERT INTO decisions (project_id, key, question, asked_by, ticket_id) VALUES ($1, 'T-1', 'Which?', 'test', $2)`, project.ID, ticket)
	exec(t, `INSERT INTO decisions (project_id, key, question, asked_by, ticket_id) VALUES ($1, 'T-2', 'And?', 'test', $2)`, project.ID, ticket)
	check("two open decisions on the ticket", models.StageWaitingOnOwner)

	exec(t, `UPDATE decisions SET chosen = 'a', decided_by = 'owner', decided_at = NOW(), recorded_by = 'test' WHERE project_id = $1 AND key = 'T-1'`, project.ID)
	check("one of two answered", models.StageWaitingOnOwner)
	exec(t, `UPDATE decisions SET superseded_at = NOW() WHERE project_id = $1 AND key = 'T-2'`, project.ID)
	check("the other superseded", models.StageBuilding)
}

func TestStageReadsFailOnAClosedPool(t *testing.T) {
	ctx := context.Background()
	project := newProject(t, true)
	ticket := newTicket(t, project.ID)
	closed := repository.NewTicketRepo(closedPool(t))
	if _, err := closed.GetByID(ctx, project.ID, ticket); err == nil {
		t.Error("GetByID on a closed pool succeeded")
	}
	if _, _, err := closed.List(ctx, project.ID, models.TicketFilter{}, models.PaginationParams{Page: 1, PerPage: 5}); err == nil {
		t.Error("List on a closed pool succeeded")
	}
}
