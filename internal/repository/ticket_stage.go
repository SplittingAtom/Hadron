package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/splittingatom/hadron/internal/models"
)

// ticketStageSQL is a ticket's stage as an SQL expression over a row of
// tickets, NULL for a ticket with none. It is models.DeriveStage and
// models.EventStage written again, so that the stage filter selects, counts
// and pages in the database; TestStageSQLMatchesDeriveStage runs every event
// type through both and fails when they disagree. Change them together.
const ticketStageSQL = `(CASE
	WHEN EXISTS (SELECT 1 FROM decisions sd
	              WHERE sd.ticket_id = tickets.id AND sd.chosen IS NULL AND sd.superseded_at IS NULL)
	THEN 'waiting_on_owner'
	ELSE COALESCE(
		(SELECT CASE se.type
		          WHEN 'pr_opened' THEN 'in_ci'
		          WHEN 'ci' THEN CASE WHEN se.data->>'result' = 'pass' THEN 'in_review' ELSE 'building' END
		          WHEN 'review' THEN CASE WHEN se.data->>'verdict' = 'approved' THEN 'in_review' ELSE 'building' END
		          WHEN 'fix_round' THEN 'building'
		          WHEN 'merge_queued' THEN 'in_merge_queue'
		          WHEN 'merge_dropped' THEN 'building'
		          WHEN 'merged' THEN 'merged'
		          WHEN 'deployed' THEN 'deployed'
		        END
		   FROM ticket_events se
		  WHERE se.ticket_id = tickets.id AND se.type <> 'flaky_test'
		  ORDER BY se.occurred_at DESC, se.created_at DESC, se.id DESC
		  LIMIT 1),
		CASE WHEN tickets.status = 'in_progress' THEN 'building' END)
END)`

// fillStages sets Stage on each ticket from its latest milestone event and
// its open decisions, in two queries however many tickets there are.
//
// On a schema that has been migrated down past the milestone events or the
// decisions, the tickets are returned with no stage rather than not at all:
// a ticket stays readable on the schema it was readable on before, which is
// what a rollback relies on. Any other failure is returned.
func (r *TicketRepo) fillStages(ctx context.Context, tickets ...*models.Ticket) error {
	err := r.deriveStages(ctx, tickets)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == undefinedTable {
		return nil
	}
	return err
}

// undefinedTable is the SQLSTATE of a query that names a table the schema
// does not have.
const undefinedTable = "42P01"

func (r *TicketRepo) deriveStages(ctx context.Context, tickets []*models.Ticket) error {
	if len(tickets) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(tickets))
	for i, t := range tickets {
		ids[i] = t.ID
	}

	latest, err := (&TicketEventRepo{pool: r.pool}).LatestByTickets(ctx, ids, models.StageNeutralEventTypes...)
	if err != nil {
		return err
	}
	// The same test of "open" as DecisionRepo.ListOpen.
	rows, err := r.pool.Query(ctx,
		`SELECT DISTINCT ticket_id FROM decisions
		  WHERE ticket_id = ANY($1) AND chosen IS NULL AND superseded_at IS NULL`, ids)
	if err != nil {
		return err
	}
	waiting, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	open := make(map[uuid.UUID]bool, len(waiting))
	for _, id := range waiting {
		open[id] = true
	}

	for _, t := range tickets {
		var event *models.TicketEvent
		if e, ok := latest[t.ID]; ok {
			event = &e
		}
		t.Stage = models.DeriveStage(t.Status, event, open[t.ID])
	}
	return nil
}

// fillStagesOf is fillStages for a slice of tickets.
func (r *TicketRepo) fillStagesOf(ctx context.Context, tickets []models.Ticket) error {
	refs := make([]*models.Ticket, len(tickets))
	for i := range tickets {
		refs[i] = &tickets[i]
	}
	return r.fillStages(ctx, refs...)
}
