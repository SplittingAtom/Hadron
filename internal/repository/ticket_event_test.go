package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

func TestTicketEventCreateAndRead(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewTicketEventRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	wave := newWave(t, lane.ID)
	ticket := newTicket(t, project.ID)
	run := &models.AgentRun{}
	if err := repository.NewAgentRunRepo(pool(t)).Create(ctx, project.ID, run); err != nil {
		t.Fatal(err)
	}

	occurred := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	opened := &models.TicketEvent{TicketID: ticket, LaneID: &lane.ID, WaveID: &wave.ID, RunID: &run.ID,
		Type: models.EventTypePROpened, OccurredAt: occurred, Source: models.EventSourceGitHubSync,
		Data: map[string]any{"pr_number": 41, "pr_url": "https://example.com/pr/41", "branch": "hdn-11"}}
	created, err := repo.Create(ctx, opened)
	if err != nil || !created {
		t.Fatalf("create = %v, %v", created, err)
	}
	if opened.ID == uuid.Nil || opened.CreatedAt.IsZero() || !opened.OccurredAt.Equal(occurred) {
		t.Errorf("created event = %+v", opened)
	}

	// An event that names nothing but its ticket and type.
	bare := &models.TicketEvent{TicketID: ticket, Type: models.EventTypeFixRound}
	if created, err := repo.Create(ctx, bare); err != nil || !created {
		t.Fatalf("create = %v, %v", created, err)
	}
	if bare.Source != models.EventSourceCoordinator || bare.OccurredAt.IsZero() || bare.Data == nil || len(bare.Data) != 0 {
		t.Errorf("bare event = %+v", bare)
	}

	events, err := repo.ListByTicket(ctx, ticket)
	if err != nil || len(events) != 2 {
		t.Fatalf("ListByTicket = %d events, %v", len(events), err)
	}
	first := events[0] // oldest first: the pull request was opened in the past
	if first.ID != opened.ID || *first.LaneID != lane.ID || *first.WaveID != wave.ID || *first.RunID != run.ID ||
		first.Type != models.EventTypePROpened || first.Source != models.EventSourceGitHubSync ||
		first.Data["pr_number"] != float64(41) || first.Data["branch"] != "hdn-11" {
		t.Errorf("read back %+v", first)
	}
	if second := events[1]; second.ID != bare.ID || second.LaneID != nil || second.WaveID != nil || second.RunID != nil {
		t.Errorf("read back %+v", second)
	}
	if none, err := repo.ListByTicket(ctx, uuid.New()); err != nil || none == nil || len(none) != 0 {
		t.Errorf("an unknown ticket lists %v, %v", none, err)
	}

	if _, err := repo.Create(ctx, &models.TicketEvent{TicketID: ticket, Type: "celebrated"}); pgCode(err) != "23514" {
		t.Errorf("unknown type: err = %v, want a check violation", err)
	}
	if _, err := repo.Create(ctx, &models.TicketEvent{TicketID: ticket, Type: models.EventTypeCI, Source: "rumour"}); pgCode(err) != "23514" {
		t.Errorf("unknown source: err = %v, want a check violation", err)
	}
	if _, err := repo.Create(ctx, &models.TicketEvent{TicketID: uuid.New(), Type: models.EventTypeCI}); pgCode(err) != "23503" {
		t.Errorf("unknown ticket: err = %v, want a foreign key violation", err)
	}
	if _, err := repo.Create(ctx, &models.TicketEvent{TicketID: ticket, Type: models.EventTypeCI,
		Data: map[string]any{"bad": make(chan int)}}); err == nil {
		t.Error("data that is not JSON was accepted")
	}
}

// TestTicketEventsAreStoredOnce covers the uniqueness rule: the same event
// reported by the coordinator and by the GitHub sync is one row.
func TestTicketEventsAreStoredOnce(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewTicketEventRepo(pool(t))
	project := newProject(t, true)
	ticket, other := newTicket(t, project.ID), newTicket(t, project.ID)
	stored := func(ticketID uuid.UUID, eventType models.EventType) int {
		t.Helper()
		return count(t, `SELECT count(*) FROM ticket_events WHERE ticket_id = $1 AND type = $2`, ticketID, string(eventType))
	}
	report := func(ticketID uuid.UUID, eventType models.EventType, source models.EventSource, data map[string]any) (*models.TicketEvent, bool) {
		t.Helper()
		e := &models.TicketEvent{TicketID: ticketID, Type: eventType, Source: source, Data: data}
		created, err := repo.Create(ctx, e)
		if err != nil {
			t.Fatalf("%s from %s: %v", eventType, source, err)
		}
		return e, created
	}

	first, created := report(ticket, models.EventTypeMerged, models.EventSourceCoordinator,
		map[string]any{"pr_number": 41, "commit_sha": "abc123"})
	if !created {
		t.Fatal("the first report was not stored")
	}
	// The sync reports the same merge, with the number as GitHub's JSON gives it.
	again, created := report(ticket, models.EventTypeMerged, models.EventSourceGitHubSync,
		map[string]any{"pr_number": "41", "commit_sha": "abc123", "extra": true})
	if created {
		t.Error("the second report of the same merge was stored")
	}
	if again.ID != first.ID || again.Source != models.EventSourceCoordinator || again.Data["extra"] != nil {
		t.Errorf("the duplicate report returned %+v, want the event stored first", again)
	}
	if n := stored(ticket, models.EventTypeMerged); n != 1 {
		t.Errorf("%d merged events stored, want 1", n)
	}

	// Not the same event: another pull request, another type, another ticket.
	for name, created := range map[string]bool{
		"another pull request": second(report(ticket, models.EventTypeMerged, models.EventSourceGitHubSync, map[string]any{"pr_number": 42})),
		"another type":         second(report(ticket, models.EventTypeMergeQueued, models.EventSourceGitHubSync, map[string]any{"pr_number": 41})),
		"another ticket":       second(report(other, models.EventTypeMerged, models.EventSourceGitHubSync, map[string]any{"pr_number": 41})),
	} {
		if !created {
			t.Errorf("%s was treated as a duplicate", name)
		}
	}

	// CI runs are told apart by attempt.
	report(ticket, models.EventTypeCI, models.EventSourceCoordinator, map[string]any{"result": "fail", "attempt": 1})
	if _, created := report(ticket, models.EventTypeCI, models.EventSourceGitHubSync, map[string]any{"result": "fail", "attempt": 1, "minutes": 7}); created {
		t.Error("the same CI attempt was stored twice")
	}
	if _, created := report(ticket, models.EventTypeCI, models.EventSourceGitHubSync, map[string]any{"result": "pass", "attempt": 2}); !created {
		t.Error("a second CI attempt was treated as a duplicate")
	}
	if n := stored(ticket, models.EventTypeCI); n != 2 {
		t.Errorf("%d ci events stored, want 2", n)
	}

	// An event with nothing to tell it apart by is always stored.
	for range 2 {
		if _, created := report(ticket, models.EventTypeFixRound, models.EventSourceCoordinator, map[string]any{"round": 1}); !created {
			t.Error("a fix_round event was treated as a duplicate")
		}
		if _, created := report(ticket, models.EventTypeMerged, models.EventSourceCoordinator, nil); !created {
			t.Error("a merged event with no pull request was treated as a duplicate")
		}
	}

	// Both sources at once still leave one row.
	const n = 20
	results := make([]bool, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			source := models.EventSourceCoordinator
			if i%2 == 1 {
				source = models.EventSourceGitHubSync
			}
			results[i], errs[i] = repo.Create(ctx, &models.TicketEvent{TicketID: ticket, Type: models.EventTypePROpened,
				Source: source, Data: map[string]any{"pr_number": 77}})
		}()
	}
	close(start)
	wg.Wait()
	wins := 0
	for i := range n {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if results[i] {
			wins++
		}
	}
	if wins != 1 || stored(ticket, models.EventTypePROpened) != 1 {
		t.Errorf("%d of %d simultaneous reports were stored, %d rows; want 1 and 1", wins, n, stored(ticket, models.EventTypePROpened))
	}
}

func second[T any](_ T, b bool) bool { return b }

func TestTicketEventRepoReportsDatabaseFailures(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewTicketEventRepo(closedPool(t))
	if _, err := repo.Create(ctx, &models.TicketEvent{Type: models.EventTypeCI}); err == nil || errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("create on a closed pool: err = %v", err)
	}
	if _, err := repo.ListByTicket(ctx, uuid.New()); err == nil {
		t.Error("list on a closed pool succeeded")
	}
}
