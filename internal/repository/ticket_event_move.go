package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// EventTicket is the part of a ticket that decides what an event does to it,
// read under a row lock in the transaction that stores the event.
type EventTicket struct {
	Status            models.TicketStatus
	Attempts          int
	CompletionSummary string
	CommitSHA         string
	Branch            string
	PullRequestURL    string
}

// TicketMove is what a stored event does to its ticket: the status it moves
// to, the completion evidence the ticket has afterwards, and the log entry
// that records the move.
type TicketMove struct {
	From models.TicketStatus
	To   models.TicketStatus
	// ClosedBy is recorded as closed_by when To is a closed status.
	ClosedBy string
	// The evidence as it is after the move. An empty field keeps what the
	// ticket has.
	Summary        string
	CommitSHA      string
	Branch         string
	PullRequestURL string
	// Log is written to the ticket's execution log with the move.
	Log *models.ExecutionLogEntry
}

// RecordAndMove is Record for a project whose events move tickets
// (merged_means_done). The event, its log entry, the ticket's move and the
// move's log entry are one transaction: none is written without the others.
//
// decide is asked once, only for an event that was stored, with the ticket as
// it stands under a row lock; it returns nil when the event leaves the ticket
// where it is. A duplicate event is not stored and moves nothing. The move
// that was made is returned, nil when there was none. A deleted ticket gives
// pgx.ErrNoRows.
func (r *TicketEventRepo) RecordAndMove(ctx context.Context, projectID uuid.UUID, e *models.TicketEvent,
	mirror func(*models.TicketEvent) *models.ExecutionLogEntry,
	decide func(*models.TicketEvent, EventTicket) *TicketMove,
) (created bool, move *TicketMove, err error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, nil, err
	}
	defer tx.Rollback(ctx)

	// The ticket is locked before the event is stored, so that two events
	// for one ticket decide one after the other.
	var t EventTicket
	if err := tx.QueryRow(ctx,
		`SELECT status, attempts, COALESCE(completion_summary, ''), COALESCE(commit_sha, ''),
		        COALESCE(branch, ''), COALESCE(pull_request_url, '')
		   FROM tickets WHERE id = $1 AND project_id = $2 AND deleted_at IS NULL FOR UPDATE`,
		e.TicketID, projectID).Scan(&t.Status, &t.Attempts, &t.CompletionSummary, &t.CommitSHA, &t.Branch, &t.PullRequestURL); err != nil {
		return false, nil, err
	}

	created, err = createTicketEvent(ctx, tx, e)
	if err != nil {
		return false, nil, err
	}
	if !created {
		return false, nil, tx.Commit(ctx)
	}
	if err := insertLogEntry(ctx, tx, e.TicketID, mirror(e)); err != nil {
		return false, nil, err
	}

	if move = decide(e, t); move != nil {
		move.From = t.Status
		closedBy := ""
		if move.To.IsClosed() {
			closedBy = move.ClosedBy
		}
		// closed_at and closed_by are written only on entering a closed
		// status, as in TicketRepo.UpdateStatus.
		if _, err := tx.Exec(ctx,
			`UPDATE tickets SET status = $1,
				completed_at       = COALESCE(completed_at, NOW()),
				completion_summary = COALESCE(NULLIF($2, ''), completion_summary),
				commit_sha         = COALESCE(NULLIF($3, ''), commit_sha),
				branch             = COALESCE(NULLIF($4, ''), branch),
				pull_request_url   = COALESCE(NULLIF($5, ''), pull_request_url),
				closed_at          = CASE WHEN $6 THEN NOW() ELSE closed_at END,
				closed_by          = CASE WHEN $6 THEN NULLIF($7, '') ELSE closed_by END,
				closed_by_id       = CASE WHEN $6 THEN $10::uuid ELSE closed_by_id END
			  WHERE id = $8 AND project_id = $9`,
			string(move.To), move.Summary, move.CommitSHA, move.Branch, move.PullRequestURL,
			move.To.IsClosed(), closedBy, e.TicketID, projectID, models.PersonID(ctx)); err != nil {
			return false, nil, err
		}
		if move.Log != nil {
			if err := insertLogEntry(ctx, tx, e.TicketID, move.Log); err != nil {
				return false, nil, err
			}
		}
	}
	return true, move, tx.Commit(ctx)
}

// insertLogEntry writes an execution log entry inside a transaction. An entry
// that names no kind is info, as in ExecutionLogRepo.Append.
func insertLogEntry(ctx context.Context, tx pgx.Tx, ticketID uuid.UUID, entry *models.ExecutionLogEntry) error {
	metadataJSON, err := json.Marshal(entry.Metadata)
	if err != nil {
		return fmt.Errorf("marshal log metadata: %w", err)
	}
	kind := entry.Kind
	if kind == "" {
		kind = models.LogKindInfo
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO execution_log (ticket_id, attempt, event_type, kind, message, metadata, person_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		ticketID, entry.Attempt, entry.EventType, string(kind), entry.Message, metadataJSON, models.PersonID(ctx))
	return err
}
