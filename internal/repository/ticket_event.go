package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// TicketEventRepo reads and writes milestone events.
type TicketEventRepo struct {
	pool *pgxpool.Pool
}

func NewTicketEventRepo(pool *pgxpool.Pool) *TicketEventRepo {
	return &TicketEventRepo{pool: pool}
}

const ticketEventColumns = `id, ticket_id, lane_id, wave_id, run_id, type, occurred_at, source, data, created_at`

func scanTicketEvent(row pgx.Row, e *models.TicketEvent) error {
	var data []byte
	if err := row.Scan(&e.ID, &e.TicketID, &e.LaneID, &e.WaveID, &e.RunID, &e.Type, &e.OccurredAt,
		&e.Source, &data, &e.CreatedAt); err != nil {
		return err
	}
	e.Data = map[string]any{}
	if err := json.Unmarshal(data, &e.Data); err != nil {
		return fmt.Errorf("unmarshal event data: %w", err)
	}
	return nil
}

// Create stores an event, unless the ticket already has the same one
// (models.TicketEvent.DedupeKey says what "the same" is). created is false
// when it was a duplicate; e then holds the event that was stored first, with
// its id, source and data, and nothing was written. An empty source is
// coordinator and a zero occurred_at is now.
//
// The check is the insert itself, against a unique index, so two reports of
// one event that arrive together still leave one row.
func (r *TicketEventRepo) Create(ctx context.Context, e *models.TicketEvent) (created bool, err error) {
	if e.Source == "" {
		e.Source = models.EventSourceCoordinator
	}
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	dataJSON, err := json.Marshal(data)
	if err != nil {
		return false, fmt.Errorf("marshal event data: %w", err)
	}
	var dedupeKey *string
	if key := e.DedupeKey(); key != "" {
		dedupeKey = &key
	}
	var occurredAt any // NULL takes the column default, now
	if !e.OccurredAt.IsZero() {
		occurredAt = e.OccurredAt
	}

	err = scanTicketEvent(r.pool.QueryRow(ctx,
		`INSERT INTO ticket_events (ticket_id, lane_id, wave_id, run_id, type, occurred_at, source, data, dedupe_key)
		 VALUES ($1, $2, $3, $4, $5, COALESCE($6, NOW()), $7, $8, $9)
		 ON CONFLICT (ticket_id, type, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING
		 RETURNING `+ticketEventColumns,
		e.TicketID, e.LaneID, e.WaveID, e.RunID, string(e.Type), occurredAt, string(e.Source), dataJSON, dedupeKey,
	), e)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	// The insert met an event with the same key and wrote nothing.
	err = scanTicketEvent(r.pool.QueryRow(ctx,
		`SELECT `+ticketEventColumns+` FROM ticket_events
		  WHERE ticket_id = $1 AND type = $2 AND dedupe_key = $3`,
		e.TicketID, string(e.Type), dedupeKey,
	), e)
	return false, err
}

// ListByTicket returns a ticket's events, oldest first.
func (r *TicketEventRepo) ListByTicket(ctx context.Context, ticketID uuid.UUID) ([]models.TicketEvent, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+ticketEventColumns+` FROM ticket_events
		  WHERE ticket_id = $1 ORDER BY occurred_at, created_at, id`, ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := []models.TicketEvent{}
	for rows.Next() {
		var e models.TicketEvent
		if err := scanTicketEvent(rows, &e); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}
