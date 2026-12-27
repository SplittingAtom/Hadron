package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

func milestoneEntry(e *models.TicketEvent) *models.ExecutionLogEntry {
	return &models.ExecutionLogEntry{Attempt: 2, EventType: models.MilestoneLogEventType,
		Kind: models.EventLogKind(e.Type), Message: string(e.Type), Metadata: map[string]any{"event": e}}
}

// Record stores an event and its log entry together, and neither for a
// duplicate.
func TestTicketEventRecordMirrorsIntoTheLog(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewTicketEventRepo(pool(t))
	ticket := newTicket(t, newProject(t, true).ID)
	logged := func() int {
		t.Helper()
		return count(t, `SELECT count(*) FROM execution_log WHERE ticket_id = $1`, ticket)
	}

	first := &models.TicketEvent{TicketID: ticket, Type: models.EventTypeMergeDropped, Data: models.EventData{"reason": "flaky"}}
	created, err := repo.Record(ctx, first, milestoneEntry)
	if err != nil || !created || first.ID == uuid.Nil {
		t.Fatalf("record = %v, %v, %+v", created, err, first)
	}
	if n := count(t, `SELECT count(*) FROM execution_log WHERE ticket_id = $1 AND event_type = 'milestone'
		AND kind = 'queue_drop' AND attempt = 2 AND message = 'merge_dropped' AND metadata->'event'->>'id' = $2`,
		ticket, first.ID.String()); n != 1 {
		t.Errorf("%d matching log entries, want 1", n)
	}

	merged := &models.TicketEvent{TicketID: ticket, Type: models.EventTypeMerged, Data: models.EventData{"pr_number": 41}}
	if created, err := repo.Record(ctx, merged, milestoneEntry); err != nil || !created {
		t.Fatalf("record = %v, %v", created, err)
	}
	again := &models.TicketEvent{TicketID: ticket, Type: models.EventTypeMerged, Source: models.EventSourceGitHubSync,
		Data: models.EventData{"pr_number": 41}}
	created, err = repo.Record(ctx, again, func(*models.TicketEvent) *models.ExecutionLogEntry {
		t.Error("a duplicate asked for a log entry")
		return &models.ExecutionLogEntry{}
	})
	if err != nil || created || again.ID != merged.ID {
		t.Errorf("duplicate record = %v, %v, id %s; want the event stored first", created, err, again.ID)
	}
	if n := logged(); n != 2 {
		t.Errorf("%d log entries, want 2", n)
	}

	t.Run("a failure leaves neither the event nor the entry", func(t *testing.T) {
		before := count(t, `SELECT count(*) FROM ticket_events WHERE ticket_id = $1`, ticket)
		for name, mirror := range map[string]func(*models.TicketEvent) *models.ExecutionLogEntry{
			"a kind the log refuses": func(*models.TicketEvent) *models.ExecutionLogEntry {
				return &models.ExecutionLogEntry{EventType: "milestone", Kind: "celebration"}
			},
			"metadata that is not JSON": func(*models.TicketEvent) *models.ExecutionLogEntry {
				return &models.ExecutionLogEntry{EventType: "milestone", Kind: models.LogKindInfo, Metadata: make(chan int)}
			},
		} {
			if _, err := repo.Record(ctx, &models.TicketEvent{TicketID: ticket, Type: models.EventTypeDeployed}, mirror); err == nil {
				t.Errorf("%s: recorded", name)
			}
		}
		if _, err := repo.Record(ctx, &models.TicketEvent{TicketID: uuid.New(), Type: models.EventTypeDeployed}, milestoneEntry); pgCode(err) != "23503" {
			t.Errorf("unknown ticket: err = %v, want a foreign key violation", err)
		}
		if after := count(t, `SELECT count(*) FROM ticket_events WHERE ticket_id = $1`, ticket); after != before || logged() != 2 {
			t.Errorf("events went from %d to %d and the log holds %d entries", before, after, logged())
		}
	})
}

// A pull request queued again after a drop is a new event, and a drop is the
// same drop until something is queued again. Both are placed by when they
// occurred, so a late report of an old event is still that event.
func TestTicketEventQueueRounds(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewTicketEventRepo(pool(t))
	ticket := newTicket(t, newProject(t, true).ID)
	base := time.Now().Add(-time.Hour)
	report := func(eventType models.EventType, minute int, source models.EventSource, data models.EventData) (*models.TicketEvent, bool) {
		t.Helper()
		e := &models.TicketEvent{TicketID: ticket, Type: eventType, Source: source, Data: data,
			OccurredAt: base.Add(time.Duration(minute) * time.Minute)}
		created, err := repo.Create(ctx, e)
		if err != nil {
			t.Fatalf("%s at minute %d: %v", eventType, minute, err)
		}
		return e, created
	}
	const coordinator, sync = models.EventSourceCoordinator, models.EventSourceGitHubSync
	pr := models.EventData{"pr_number": 41}

	// A drop before anything was queued has nothing to be told by.
	for range 2 {
		if e, created := report(models.EventTypeMergeDropped, 0, coordinator, models.EventData{"reason": "conflict"}); !created || e.QueueRound != 0 {
			t.Errorf("a drop with nothing queued: created = %v, round = %d", created, e.QueueRound)
		}
	}

	ticket = newTicket(t, newProject(t, true).ID)
	q1, created := report(models.EventTypeMergeQueued, 1, coordinator, pr)
	if !created || q1.QueueRound != 0 {
		t.Fatalf("first queueing: created = %v, round = %d", created, q1.QueueRound)
	}
	d1, created := report(models.EventTypeMergeDropped, 2, coordinator, models.EventData{"reason": "flaky"})
	if !created || d1.QueueRound != 1 {
		t.Fatalf("first drop: created = %v, round = %d", created, d1.QueueRound)
	}
	if e, created := report(models.EventTypeMergeDropped, 2, sync, models.EventData{"reason": "flaky"}); created || e.ID != d1.ID {
		t.Errorf("the same drop from the sync: created = %v", created)
	}
	q2, created := report(models.EventTypeMergeQueued, 3, coordinator, pr)
	if !created || q2.QueueRound != 1 || q2.ID == q1.ID {
		t.Fatalf("second queueing: created = %v, round = %d", created, q2.QueueRound)
	}
	if e, created := report(models.EventTypeMergeQueued, 4, sync, pr); created || e.ID != q2.ID {
		t.Errorf("the second queueing from the sync: created = %v", created)
	}
	if e, created := report(models.EventTypeMergeDropped, 5, sync, models.EventData{"reason": "failure"}); !created || e.QueueRound != 2 {
		t.Errorf("second drop: created = %v, round = %d", created, e.QueueRound)
	}
	// Late reports, with the times things happened at.
	if e, created := report(models.EventTypeMergeQueued, 1, sync, pr); created || e.ID != q1.ID {
		t.Errorf("late report of the first queueing: created = %v, id %s, want %s", created, e.ID, q1.ID)
	}
	if e, created := report(models.EventTypeMergeDropped, 2, sync, models.EventData{"reason": "flaky"}); created || e.ID != d1.ID {
		t.Errorf("late report of the first drop: created = %v", created)
	}
	// Another pull request of the same ticket is another queueing.
	if _, created := report(models.EventTypeMergeQueued, 6, coordinator, models.EventData{"pr_number": 42}); !created {
		t.Error("another pull request was taken for a duplicate")
	}
}

func TestTicketEventLatestListPageAndWave(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewTicketEventRepo(pool(t))
	project := newProject(t, true)
	ticket, other, quiet := newTicket(t, project.ID), newTicket(t, project.ID), newTicket(t, project.ID)
	base := time.Now().Add(-time.Hour)
	at := func(ticketID uuid.UUID, eventType models.EventType, minute int) *models.TicketEvent {
		t.Helper()
		e := &models.TicketEvent{TicketID: ticketID, Type: eventType, OccurredAt: base.Add(time.Duration(minute) * time.Minute)}
		if _, err := repo.Create(ctx, e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	at(ticket, models.EventTypePROpened, 1)
	at(ticket, models.EventTypeCI, 2)
	merged := at(ticket, models.EventTypeMerged, 9)
	at(ticket, models.EventTypeReview, 3) // reported last, occurred earlier
	at(other, models.EventTypeCI, 1)
	// Two at the same moment: the one reported last is the latest.
	queued := at(other, models.EventTypeMergeQueued, 1)

	latest, err := repo.Latest(ctx, ticket)
	if err != nil || latest.ID != merged.ID {
		t.Errorf("latest = %+v, %v; want the merge", latest, err)
	}
	if _, err := repo.Latest(ctx, quiet); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("latest of a ticket without events: err = %v, want pgx.ErrNoRows", err)
	}

	many, err := repo.LatestByTickets(ctx, []uuid.UUID{ticket, other, quiet, uuid.New()})
	if err != nil || len(many) != 2 || many[ticket].ID != merged.ID || many[other].ID != queued.ID {
		t.Errorf("LatestByTickets = %+v, %v", many, err)
	}
	if none, err := repo.LatestByTickets(ctx, nil); err != nil || none == nil || len(none) != 0 {
		t.Errorf("LatestByTickets of no tickets = %v, %v", none, err)
	}

	page, total, err := repo.ListPage(ctx, ticket, nil, models.PaginationParams{Page: 2, PerPage: 3})
	if err != nil || total != 4 || len(page) != 1 || page[0].ID != merged.ID {
		t.Errorf("page 2 = %+v, total %d, %v", page, total, err)
	}
	page, total, err = repo.ListPage(ctx, ticket, []models.EventType{models.EventTypeCI, models.EventTypeReview}, models.PaginationParams{Page: 1, PerPage: 50})
	if err != nil || total != 2 || len(page) != 2 || page[0].Type != models.EventTypeCI || page[1].Type != models.EventTypeReview {
		t.Errorf("filtered = %+v, total %d, %v", page, total, err)
	}
	if page, total, err := repo.ListPage(ctx, quiet, nil, models.PaginationParams{Page: 1, PerPage: 50}); err != nil || total != 0 || page == nil {
		t.Errorf("a ticket without events: %v, %d, %v", page, total, err)
	}

	// The wave of a ticket: its open wave, then the closed wave it was put
	// in last; a cancelled wave does not count.
	if laneID, waveID, err := repo.WaveOf(ctx, ticket); err != nil || laneID != nil || waveID != nil {
		t.Errorf("a ticket in no wave: %v, %v, %v", laneID, waveID, err)
	}
	lane := newLane(t, project.ID)
	waves := repository.NewWaveRepo(pool(t))
	is := func(when string, want *models.Wave) {
		t.Helper()
		laneID, waveID, err := repo.WaveOf(ctx, ticket)
		openID, openErr := waves.OpenWaveOf(ctx, ticket)
		switch {
		case err != nil || openErr != nil:
			t.Errorf("%s: %v, %v", when, err, openErr)
		case want == nil:
			if laneID != nil || waveID != nil || openID != nil {
				t.Errorf("%s: wave = %v, %v, open %v, want none", when, laneID, waveID, openID)
			}
		case laneID == nil || *laneID != lane.ID || waveID == nil || *waveID != want.ID:
			t.Errorf("%s: wave = %v, %v, want %s", when, laneID, waveID, want.ID)
		case (openID != nil) != (want.Status != models.WaveStatusClosed):
			t.Errorf("%s: open wave = %v", when, openID)
		}
	}
	move := func(w *models.Wave, to models.WaveStatus) {
		t.Helper()
		moved, err := waves.SetStatus(ctx, project.ID, w.ID, w.Status, to)
		if err != nil {
			t.Fatal(err)
		}
		*w = *moved
	}
	join := func(w *models.Wave) {
		t.Helper()
		if _, err := waves.AddTicket(ctx, w.ID, ticket, 1); err != nil {
			t.Fatal(err)
		}
		if has, err := waves.HasTicket(ctx, w.ID, ticket); err != nil || !has {
			t.Errorf("the wave does not have the ticket it was given: %v, %v", has, err)
		}
	}

	called := newWave(t, lane.ID)
	if has, err := waves.HasTicket(ctx, called.ID, ticket); err != nil || has {
		t.Errorf("a wave the ticket is not in has it: %v, %v", has, err)
	}
	join(called)
	is("in a planned wave", called)
	move(called, models.WaveStatusCancelled)
	is("after its only wave is cancelled", nil)

	first := newWave(t, lane.ID)
	join(first)
	move(first, models.WaveStatusActive)
	move(first, models.WaveStatusMerged)
	move(first, models.WaveStatusClosed)
	is("after its wave closed", first)

	second := newWave(t, lane.ID)
	join(second)
	is("in a second wave", second)
	move(second, models.WaveStatusActive)
	move(second, models.WaveStatusMerged)
	move(second, models.WaveStatusClosed)
	is("after both closed", second)

	third := newWave(t, lane.ID)
	join(third)
	move(third, models.WaveStatusCancelled)
	is("after a later wave was cancelled", second)
}

func TestLaneTouch(t *testing.T) {
	ctx := context.Background()
	lanes := repository.NewLaneRepo(pool(t))
	project, stranger := newProject(t, true), newProject(t, true)
	lane := newLane(t, project.ID)
	beat := func() *time.Time {
		t.Helper()
		l, err := lanes.GetByID(ctx, project.ID, lane.ID)
		if err != nil {
			t.Fatal(err)
		}
		return l.LastHeartbeatAt
	}
	// Another project cannot touch the lane, and a lane that is not there is
	// not an error.
	if err := lanes.Touch(ctx, stranger.ID, lane.ID); err != nil || beat() != nil {
		t.Errorf("touch from another project: err = %v, heartbeat = %v", err, beat())
	}
	if err := lanes.Touch(ctx, project.ID, uuid.New()); err != nil {
		t.Errorf("touch of an unknown lane: %v", err)
	}
	if err := lanes.Touch(ctx, project.ID, lane.ID); err != nil || beat() == nil || time.Since(*beat()) > time.Minute {
		t.Errorf("touch: err = %v, heartbeat = %v", err, beat())
	}
	if err := repository.NewLaneRepo(closedPool(t)).Touch(ctx, project.ID, lane.ID); err == nil {
		t.Error("touch on a closed pool succeeded")
	}
}

func TestTicketEventReadsReportDatabaseFailures(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewTicketEventRepo(closedPool(t))
	if _, err := repo.Record(ctx, &models.TicketEvent{Type: models.EventTypeCI}, milestoneEntry); err == nil {
		t.Error("record on a closed pool succeeded")
	}
	if _, err := repo.Create(ctx, &models.TicketEvent{Type: models.EventTypeMergeQueued}); err == nil {
		t.Error("create of a queueing on a closed pool succeeded")
	}
	if _, _, err := repo.ListPage(ctx, uuid.New(), nil, models.PaginationParams{Page: 1, PerPage: 1}); err == nil {
		t.Error("list on a closed pool succeeded")
	}
	if _, err := repo.Latest(ctx, uuid.New()); err == nil || errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("latest on a closed pool: err = %v", err)
	}
	if _, err := repo.LatestByTickets(ctx, []uuid.UUID{uuid.New()}); err == nil {
		t.Error("latest of many on a closed pool succeeded")
	}
	if _, _, err := repo.WaveOf(ctx, uuid.New()); err == nil {
		t.Error("the wave of a ticket on a closed pool succeeded")
	}
}
