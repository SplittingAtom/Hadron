package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// TicketEventRepo reads and writes milestone events.
type TicketEventRepo struct {
	pool db
}

func NewTicketEventRepo(pool *pgxpool.Pool) *TicketEventRepo {
	return &TicketEventRepo{pool: db{pool}}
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

// querier is what a pool and a transaction have in common.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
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
	return createTicketEvent(ctx, r.pool, e)
}

// Record is Create for an event that is also written to the ticket's
// execution log, in one transaction: an event that is stored has its log
// entry, and a duplicate writes neither. mirror builds the entry from the
// event as it was stored.
func (r *TicketEventRepo) Record(ctx context.Context, e *models.TicketEvent, mirror func(*models.TicketEvent) *models.ExecutionLogEntry) (created bool, err error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	created, err = createTicketEvent(ctx, tx, e)
	if err != nil {
		return false, err
	}
	if created {
		if err := mirrorTicketEventTx(ctx, tx, e, mirror(e)); err != nil {
			return false, err
		}
	}
	return created, tx.Commit(ctx)
}

// mirrorTicketEventTx writes the execution log entry that mirrors a stored
// event, inside the transaction that stored it.
func mirrorTicketEventTx(ctx context.Context, tx pgx.Tx, e *models.TicketEvent, entry *models.ExecutionLogEntry) error {
	metadataJSON, err := json.Marshal(entry.Metadata)
	if err != nil {
		return fmt.Errorf("marshal log metadata: %w", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO execution_log (ticket_id, attempt, event_type, kind, message, metadata, person_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		e.TicketID, entry.Attempt, entry.EventType, string(entry.Kind), entry.Message, metadataJSON, models.PersonID(ctx))
	return err
}

func createTicketEvent(ctx context.Context, q querier, e *models.TicketEvent) (created bool, err error) {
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
	var occurredAt any // NULL takes the column default, now
	if !e.OccurredAt.IsZero() {
		occurredAt = e.OccurredAt
	}

	// Reports of one CI run or one queueing can reach the ticket by two
	// routes at once; the ticket's row is the lock that makes them decide one
	// after the other. It holds for the caller's transaction.
	if e.Type == models.EventTypeCI || queueCounterpart(e.Type) != "" {
		var locked bool
		if err := q.QueryRow(ctx, `SELECT true FROM tickets WHERE id = $1 FOR UPDATE`, e.TicketID).Scan(&locked); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}

	// A queueing and a drop are told apart by what came before them; see
	// models.TicketEvent.QueueRound.
	if err := placeInQueue(ctx, q, e, occurredAt); err != nil {
		return false, err
	}
	var dedupeKey *string
	if key := e.DedupeKey(); key != "" {
		dedupeKey = &key
	}
	if found, err := legacyCIEvent(ctx, q, e); err != nil || found {
		return false, err
	}
	if found, err := pairCIEvent(ctx, q, e, occurredAt); err != nil || found {
		return false, err
	}
	if found, err := syncedQueueEvent(ctx, q, e, occurredAt); err != nil || found {
		return false, err
	}

	err = scanTicketEvent(q.QueryRow(ctx,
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
	err = scanTicketEvent(q.QueryRow(ctx,
		`SELECT `+ticketEventColumns+` FROM ticket_events
		  WHERE ticket_id = $1 AND type = $2 AND dedupe_key = $3`,
		e.TicketID, string(e.Type), dedupeKey,
	), e)
	return false, err
}

// pullRequestBefore is the number of the pull request a ticket had opened
// last at an instant, as text: the pr_number of its newest pr_opened event
// that occurred at or before the instant. ticket and at are SQL expressions.
func pullRequestBefore(ticket, at string) string {
	return `(SELECT p.data->>'pr_number' FROM ticket_events p
	          WHERE p.ticket_id = ` + ticket + ` AND p.type = 'pr_opened' AND p.occurred_at <= ` + at + `
	          ORDER BY p.occurred_at DESC, p.created_at DESC, p.id DESC LIMIT 1)`
}

// PullRequestAt returns the number of the pull request the ticket had opened
// last at an instant (now when at is zero), and 0 when it had opened none.
func (r *TicketEventRepo) PullRequestAt(ctx context.Context, ticketID uuid.UUID, at time.Time) (int, error) {
	var instant any // NULL is now
	if !at.IsZero() {
		instant = at
	}
	var number *int
	err := r.pool.QueryRow(ctx, `SELECT `+pullRequestBefore("$1", "COALESCE($2, NOW())")+`::int`, ticketID, instant).Scan(&number)
	if err != nil || number == nil {
		return 0, err
	}
	return *number, nil
}

// legacyCIEvent looks, for a ci event that names a pull request and an
// attempt, for the same attempt stored without a pull request: an event from
// before ci carried pr_number. That one is of the pull request the ticket
// had opened last when it occurred, so it is the same event when that is the
// pull request e names, and e then becomes it, as for any duplicate. An
// older event of another pull request, or of a time the ticket had opened
// none, is a different event.
func legacyCIEvent(ctx context.Context, q querier, e *models.TicketEvent) (bool, error) {
	if e.Type != models.EventTypeCI {
		return false, nil
	}
	// "pr:65:attempt:2" is "attempt:2" without its pull request.
	withPR := e.DedupeKey()
	rest, named := strings.CutPrefix(withPR, "pr:")
	if !named {
		return false, nil
	}
	_, without, _ := strings.Cut(rest, ":")
	err := scanTicketEvent(q.QueryRow(ctx,
		`SELECT `+ticketEventColumns+` FROM ticket_events
		  WHERE ticket_id = $1 AND type = 'ci' AND dedupe_key = $2
		    AND 'pr:' || `+pullRequestBefore("ticket_events.ticket_id", "ticket_events.occurred_at")+` || ':' || dedupe_key = $3`,
		e.TicketID, without, withPR), e)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// queueCounterpart is the event type whose count places a merge_queued or a
// merge_dropped event: each is counted against the other. Empty for any
// other type.
func queueCounterpart(t models.EventType) models.EventType {
	switch t {
	case models.EventTypeMergeQueued:
		return models.EventTypeMergeDropped
	case models.EventTypeMergeDropped:
		return models.EventTypeMergeQueued
	}
	return ""
}

// ListByTicket returns a ticket's events, oldest first.
func (r *TicketEventRepo) ListByTicket(ctx context.Context, ticketID uuid.UUID) ([]models.TicketEvent, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+ticketEventColumns+` FROM ticket_events
		  WHERE ticket_id = $1 ORDER BY occurred_at, created_at, id`, ticketID)
	if err != nil {
		return nil, err
	}
	return collectTicketEvents(rows)
}

// ListPage returns one page of a ticket's events, oldest first, and how many
// there are in all. With types it returns only events of those types.
func (r *TicketEventRepo) ListPage(ctx context.Context, ticketID uuid.UUID, types []models.EventType, params models.PaginationParams) ([]models.TicketEvent, int, error) {
	// An empty array means no filter.
	filter := make([]string, len(types))
	for i, t := range types {
		filter[i] = string(t)
	}
	const where = ` FROM ticket_events WHERE ticket_id = $1 AND (cardinality($2::text[]) = 0 OR type = ANY($2::text[]))`

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*)`+where, ticketID, filter).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx,
		`SELECT `+ticketEventColumns+where+` ORDER BY occurred_at, created_at, id LIMIT $3 OFFSET $4`,
		ticketID, filter, params.PerPage, params.Offset())
	if err != nil {
		return nil, 0, err
	}
	events, err := collectTicketEvents(rows)
	return events, total, err
}

// latestEventOrder puts a ticket's latest event first: the one that occurred
// last, and of two that occurred together the one reported last.
const latestEventOrder = `occurred_at DESC, created_at DESC, id DESC`

// Latest returns the ticket's latest event, or pgx.ErrNoRows when it has
// none. A ticket's stage is derived from it.
func (r *TicketEventRepo) Latest(ctx context.Context, ticketID uuid.UUID) (*models.TicketEvent, error) {
	e := &models.TicketEvent{}
	if err := scanTicketEvent(r.pool.QueryRow(ctx,
		`SELECT `+ticketEventColumns+` FROM ticket_events WHERE ticket_id = $1
		  ORDER BY `+latestEventOrder+` LIMIT 1`, ticketID), e); err != nil {
		return nil, err
	}
	return e, nil
}

// LatestByTickets is Latest for many tickets in one query, for a list. A
// ticket without events is absent from the map. With except, events of those
// types are passed over, so the map holds each ticket's latest event of any
// other type: the derived stage leaves out the types that do not move a
// ticket.
func (r *TicketEventRepo) LatestByTickets(ctx context.Context, ticketIDs []uuid.UUID, except ...models.EventType) (map[uuid.UUID]models.TicketEvent, error) {
	latest := map[uuid.UUID]models.TicketEvent{}
	if len(ticketIDs) == 0 {
		return latest, nil
	}
	skip := make([]string, len(except))
	for i, t := range except {
		skip[i] = string(t)
	}
	rows, err := r.pool.Query(ctx,
		`SELECT DISTINCT ON (ticket_id) `+ticketEventColumns+` FROM ticket_events
		  WHERE ticket_id = ANY($1) AND type <> ALL($2::text[])
		  ORDER BY ticket_id, `+latestEventOrder, ticketIDs, skip)
	if err != nil {
		return nil, err
	}
	events, err := collectTicketEvents(rows)
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		latest[e.TicketID] = e
	}
	return latest, nil
}

// LatestOfTypeByTickets returns each ticket's latest event of one type, in
// one query. A ticket with no event of the type is absent from the map.
func (r *TicketEventRepo) LatestOfTypeByTickets(ctx context.Context, ticketIDs []uuid.UUID, eventType models.EventType) (map[uuid.UUID]models.TicketEvent, error) {
	latest := map[uuid.UUID]models.TicketEvent{}
	if len(ticketIDs) == 0 {
		return latest, nil
	}
	rows, err := r.pool.Query(ctx,
		`SELECT DISTINCT ON (ticket_id) `+ticketEventColumns+` FROM ticket_events
		  WHERE ticket_id = ANY($1) AND type = $2
		  ORDER BY ticket_id, `+latestEventOrder, ticketIDs, string(eventType))
	if err != nil {
		return nil, err
	}
	events, err := collectTicketEvents(rows)
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		latest[e.TicketID] = e
	}
	return latest, nil
}

// WaveOf returns the wave an event on the ticket belongs to, and that wave's
// lane: its open wave, or failing that the closed wave it was put in last (see
// ticketWave). Both are nil for a ticket with neither.
func (r *TicketEventRepo) WaveOf(ctx context.Context, ticketID uuid.UUID) (laneID, waveID *uuid.UUID, err error) {
	laneID, waveID, _, err = ticketWave(ctx, r.pool, ticketID)
	return laneID, waveID, err
}

func collectTicketEvents(rows pgx.Rows) ([]models.TicketEvent, error) {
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
