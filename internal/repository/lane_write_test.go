package repository_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// The service checks most of what follows before it calls the repository.
// These are the checks the repository makes again inside its transaction,
// which hold when the service's reading is out of date.

// Every write of this file's repository methods sets the lane's heartbeat.
func TestLaneWritesSetTheHeartbeat(t *testing.T) {
	ctx := context.Background()
	lanes, waves := repository.NewLaneRepo(pool(t)), repository.NewWaveRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	wave := newWave(t, lane.ID)
	if lane.LastHeartbeatAt != nil {
		t.Fatalf("a lane the repository created has a heartbeat: %v", lane.LastHeartbeatAt)
	}
	name := "Renamed"

	for what, write := range map[string]func() error{
		"Update":     func() error { return errOf(lanes.Update(ctx, project.ID, lane.ID, repository.LaneUpdate{Name: &name})) },
		"SetNext":    func() error { return errOf(lanes.SetNext(ctx, project.ID, lane.ID, "n", nil)) },
		"UpdateName": func() error { return errOf(waves.UpdateName(ctx, project.ID, wave.ID, name)) },
		"ReplaceTickets": func() error {
			return waves.ReplaceTickets(ctx, project.ID, wave.ID, []uuid.UUID{newTicket(t, project.ID)}, noEntries)
		},
	} {
		exec(t, `UPDATE lanes SET last_heartbeat_at = NULL WHERE id = $1`, lane.ID)
		if err := write(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		got, err := lanes.GetByID(ctx, project.ID, lane.ID)
		if err != nil || got.LastHeartbeatAt == nil {
			t.Errorf("after %s: heartbeat %v, %v", what, got.LastHeartbeatAt, err)
		}
	}
}

func TestLaneAndWaveWritesOnWhatIsNotThere(t *testing.T) {
	ctx := context.Background()
	lanes, waves := repository.NewLaneRepo(pool(t)), repository.NewWaveRepo(pool(t))
	project, other := newProject(t, true), newProject(t, true)
	lane := newLane(t, project.ID)
	wave := newWave(t, lane.ID)
	name := "x"

	for what, err := range map[string]error{
		"Update of another project's lane": errOf(lanes.Update(ctx, other.ID, lane.ID, repository.LaneUpdate{Name: &name})),
		"SetNext of an unknown lane":       errOf(lanes.SetNext(ctx, project.ID, uuid.New(), "n", nil)),
		// The lane is planned, not active: the compare-and-set finds nothing.
		"Transition from a status the lane is not in": errOf(lanes.Transition(ctx, project.ID, lane.ID, models.LaneStatusActive, models.LaneStatusClosed, nil)),
		"UpdateName of another project's wave":        errOf(waves.UpdateName(ctx, other.ID, wave.ID, "x")),
		"Transition from a status the wave is not in": errOf(waves.Transition(ctx, project.ID, wave.ID, models.WaveStatusActive, models.WaveStatusMerged, nil)),
		"ReplaceTickets of another project's wave":    waves.ReplaceTickets(ctx, other.ID, wave.ID, nil, noEntries),
	} {
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s = %v, want pgx.ErrNoRows", what, err)
		}
	}

	// A refused transition wrote nothing: the entry and the move are one
	// transaction.
	entry := &models.LaneLogEntry{LaneID: lane.ID, Kind: models.LaneLogKindStatus, Message: "must not be written"}
	if _, err := lanes.Transition(ctx, project.ID, lane.ID, models.LaneStatusActive, models.LaneStatusClosed,
		func(repository.LaneLeft) *models.LaneLogEntry { return entry }); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("Transition = %v, want pgx.ErrNoRows", err)
	}
	if n := count(t, `SELECT COUNT(*) FROM lane_log WHERE lane_id = $1`, lane.ID); n != 0 {
		t.Errorf("a refused transition left %d log entries", n)
	}
}

func errOf[T any](_ T, err error) error { return err }

func noEntries(repository.MembershipChange) []*models.LaneLogEntry { return nil }

// A wave that was closed after the service read it takes no ticket: the
// repository reads the status again under a lock.
func TestClosedWaveTakesNoTickets(t *testing.T) {
	ctx := context.Background()
	waves, tickets := repository.NewWaveRepo(pool(t)), repository.NewTicketRepo(pool(t))
	project := newProject(t, true)
	lane := newLane(t, project.ID)
	wave := newWave(t, lane.ID)
	held := newTicket(t, project.ID)
	if err := waves.ReplaceTickets(ctx, project.ID, wave.ID, []uuid.UUID{held}, noEntries); err != nil {
		t.Fatal(err)
	}
	if _, err := waves.SetStatus(ctx, project.ID, wave.ID, models.WaveStatusPlanned, models.WaveStatusCancelled); err != nil {
		t.Fatal(err)
	}

	if err := waves.ReplaceTickets(ctx, project.ID, wave.ID, nil, noEntries); !errors.Is(err, repository.ErrWaveClosed) {
		t.Errorf("ReplaceTickets on a cancelled wave = %v, want ErrWaveClosed", err)
	}
	if n := count(t, `SELECT COUNT(*) FROM wave_tickets WHERE wave_id = $1`, wave.ID); n != 1 {
		t.Errorf("the cancelled wave holds %d tickets, want the one it had", n)
	}

	// A ticket created into it is not created at all.
	before := count(t, `SELECT COUNT(*) FROM tickets WHERE project_id = $1`, project.ID)
	ticket := &models.Ticket{Title: "Must not exist", Description: "d", TicketType: models.TicketTypeFeature, Priority: models.PriorityMedium}
	err := tickets.Create(ctx, project.ID, ticket, repository.NewTicketRelations{Wave: &repository.NewTicketWave{WaveID: wave.ID}})
	if !errors.Is(err, repository.ErrWaveClosed) {
		t.Errorf("Create into a cancelled wave = %v, want ErrWaveClosed", err)
	}
	if after := count(t, `SELECT COUNT(*) FROM tickets WHERE project_id = $1`, project.ID); after != before {
		t.Errorf("tickets went from %d to %d", before, after)
	}

	// Without a log entry to write, a placement still places.
	open := newWave(t, lane.ID)
	placed := &models.Ticket{Title: "Placed", Description: "d", TicketType: models.TicketTypeFeature, Priority: models.PriorityMedium}
	if err := tickets.Create(ctx, project.ID, placed, repository.NewTicketRelations{Wave: &repository.NewTicketWave{WaveID: open.ID}}); err != nil {
		t.Fatal(err)
	}
	refs, err := waves.ListTicketRefs(ctx, []uuid.UUID{open.ID, wave.ID})
	if err != nil || len(refs[open.ID]) != 1 || refs[open.ID][0].TicketID != placed.ID || len(refs[wave.ID]) != 1 {
		t.Errorf("ListTicketRefs = %+v, %v", refs, err)
	}
	if none, err := waves.ListTicketRefs(ctx, nil); err != nil || len(none) != 0 {
		t.Errorf("ListTicketRefs of no waves = %+v, %v", none, err)
	}
}
