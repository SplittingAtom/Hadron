package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/splittingatom/hadron/internal/models"
)

// ErrSubmissionChanged: an item is marked for a submission that is not the
// gate's latest.
var ErrSubmissionChanged = errors.New("the gate has been submitted again")

// AcceptanceIncompleteError: a gate is approved while an item of its user
// acceptance list is not marked, or failed.
type AcceptanceIncompleteError struct{ Acceptance models.GateAcceptance }

func (e *AcceptanceIncompleteError) Error() string { return "the user acceptance list is not complete" }

// acceptanceSelect reads an item with its mark of the gate's latest
// submission and its latest one from before.
const acceptanceSelect = `SELECT i.id, i.gate_id, i.step, i.expect, i.url, i.source_ticket_id, COALESCE(t.display_id, ''),
		i.created_by, i.created_at, i.updated_at,
		m.submission, m.result, m.note, m.marked_by, m.marked_at,
		o.submission, o.result, o.note, o.marked_by, o.marked_at
	FROM gate_acceptance_items i JOIN gates g ON g.id = i.gate_id
	LEFT JOIN tickets t ON t.id = i.source_ticket_id
	LEFT JOIN gate_acceptance_marks m ON m.item_id = i.id AND m.submission = g.submission
	LEFT JOIN LATERAL (SELECT * FROM gate_acceptance_marks p WHERE p.item_id = i.id AND p.submission < g.submission
		ORDER BY p.submission DESC LIMIT 1) o ON true `

func scanAcceptance(row pgx.Row) (*models.AcceptanceItem, error) {
	i := &models.AcceptanceItem{}
	// The columns of a mark, all of them null when there is none.
	var marks [2]struct {
		submission       *int
		result, note, by *string
		at               *time.Time
	}
	if err := row.Scan(&i.ID, &i.GateID, &i.Step, &i.Expect, &i.URL, &i.SourceTicketID, &i.SourceTicketDisplayID,
		&i.CreatedBy, &i.CreatedAt, &i.UpdatedAt,
		&marks[0].submission, &marks[0].result, &marks[0].note, &marks[0].by, &marks[0].at,
		&marks[1].submission, &marks[1].result, &marks[1].note, &marks[1].by, &marks[1].at); err != nil {
		return nil, err
	}
	for n, to := range []**models.AcceptanceMark{&i.Mark, &i.Previous} {
		if m := marks[n]; m.submission != nil {
			*to = &models.AcceptanceMark{Submission: *m.submission, Result: models.AcceptanceResult(*m.result),
				Note: *m.note, MarkedBy: *m.by, MarkedAt: *m.at}
		}
	}
	return i, nil
}

func queryAcceptance(ctx context.Context, q conn, where string, args ...any) ([]models.AcceptanceItem, error) {
	rows, err := q.Query(ctx, acceptanceSelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []models.AcceptanceItem{}
	for rows.Next() {
		i, err := scanAcceptance(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *i)
	}
	return items, rows.Err()
}

// ListAcceptanceByGates returns the user acceptance items of each of the
// gates, in the order they were added, in one query. Every gate asked for is
// in the map.
func (r *GateRepo) ListAcceptanceByGates(ctx context.Context, gateIDs []uuid.UUID) (map[uuid.UUID][]models.AcceptanceItem, error) {
	out := make(map[uuid.UUID][]models.AcceptanceItem, len(gateIDs))
	for _, id := range gateIDs {
		out[id] = []models.AcceptanceItem{}
	}
	if len(gateIDs) == 0 {
		return out, nil
	}
	items, err := queryAcceptance(ctx, r.pool, `WHERE i.gate_id = ANY($1) ORDER BY i.gate_id, i.seq`, gateIDs)
	for _, i := range items {
		out[i.GateID] = append(out[i.GateID], i)
	}
	return out, err
}

// GetAcceptanceItem returns one item of one of the project's gates, or
// pgx.ErrNoRows.
func (r *GateRepo) GetAcceptanceItem(ctx context.Context, projectID, itemID uuid.UUID) (*models.AcceptanceItem, error) {
	return scanAcceptance(r.pool.QueryRow(ctx, acceptanceSelect+`WHERE g.project_id = $1 AND i.id = $2`, projectID, itemID))
}

// AddAcceptanceItem adds an item to an open or rejected gate. A submitted or
// approved one gives ErrGateNotEditable, and a source ticket that is not the
// project's ErrGateItemSourceTicket.
func (r *GateRepo) AddAcceptanceItem(ctx context.Context, projectID, gateID uuid.UUID, item models.AcceptanceItem) (*models.AcceptanceItem, error) {
	var id uuid.UUID
	err := r.editGate(ctx, projectID, gateID, func(tx pgx.Tx, _ *lockedGate) error {
		err := tx.QueryRow(ctx,
			`INSERT INTO gate_acceptance_items (gate_id, step, expect, url, source_ticket_id, created_by, created_by_id)
			 SELECT $1, $2, $3, $4, $5, $6, $8::uuid
			  WHERE $5::uuid IS NULL OR EXISTS (SELECT 1 FROM tickets WHERE id = $5 AND project_id = $7)
			 RETURNING id`,
			gateID, item.Step, item.Expect, item.URL, item.SourceTicketID, item.CreatedBy, projectID, models.PersonID(ctx),
		).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrGateItemSourceTicket
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return r.GetAcceptanceItem(ctx, projectID, id)
}

// UpdateAcceptanceItem changes an item of an open or rejected gate. A nil
// field stays as it is.
func (r *GateRepo) UpdateAcceptanceItem(ctx context.Context, projectID uuid.UUID, item *models.AcceptanceItem, step, expect, url *string) (*models.AcceptanceItem, error) {
	err := r.editGate(ctx, projectID, item.GateID, func(tx pgx.Tx, _ *lockedGate) error {
		return exactlyOne(tx.Exec(ctx,
			`UPDATE gate_acceptance_items SET step = COALESCE($2, step), expect = COALESCE($3, expect), url = COALESCE($4, url) WHERE id = $1`,
			item.ID, step, expect, url))
	})
	if err != nil {
		return nil, err
	}
	return r.GetAcceptanceItem(ctx, projectID, item.ID)
}

// DeleteAcceptanceItem takes an item off the list of an open or rejected
// gate, with its marks. The lane log keeps what it said and its last result.
func (r *GateRepo) DeleteAcceptanceItem(ctx context.Context, projectID uuid.UUID, item *models.AcceptanceItem, actor string) error {
	return r.editGate(ctx, projectID, item.GateID, func(tx pgx.Tx, g *lockedGate) error {
		if err := exactlyOne(tx.Exec(ctx, `DELETE FROM gate_acceptance_items WHERE id = $1`, item.ID)); err != nil {
			return err
		}
		metadata := map[string]any{"event": "gate_acceptance_removed", "gate": g.displayID, "gate_id": item.GateID.String(), "item_id": item.ID.String()}
		if actor != "" {
			metadata["actor"] = actor
		}
		last := item.Mark
		if last == nil {
			last = item.Previous
		}
		if last != nil {
			metadata["last_mark"] = last
		}
		return appendLaneLogTx(ctx, tx, &models.LaneLogEntry{
			LaneID: g.laneID, Kind: models.LaneLogKindNote, Metadata: metadata,
			Message: fmt.Sprintf("Gate %s: user acceptance item removed: %s", g.displayID, item.Step),
		})
	})
}

// MarkAcceptance records what came of trying an item in a submission, in
// place of an earlier mark of that submission. A nil mark takes it away.
//
// A gate that is not submitted gives ErrGateNotSubmitted, and a submission
// that is not its latest ErrSubmissionChanged. Marks and decisions take the
// same locks, so a gate cannot be approved over a mark that is being made.
func (r *GateRepo) MarkAcceptance(ctx context.Context, projectID uuid.UUID, item *models.AcceptanceItem, submission int, mark *models.AcceptanceMark) (*models.AcceptanceItem, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		g, err := lockGateTx(ctx, tx, projectID, item.GateID)
		switch {
		case err != nil:
			return err
		case g.status != models.GateStatusSubmitted:
			return ErrGateNotSubmitted
		case g.submission != submission:
			return ErrSubmissionChanged
		case mark == nil:
			_, err = tx.Exec(ctx, `DELETE FROM gate_acceptance_marks WHERE item_id = $1 AND submission = $2`, item.ID, submission)
			return err
		}
		// The item may have gone while this waited: a withdrawal, a removal
		// and a new submission. That changes the submission, checked above.
		_, err = tx.Exec(ctx,
			`INSERT INTO gate_acceptance_marks (item_id, submission, result, note, marked_by, marked_by_id) VALUES ($1, $2, $3, $4, $5, $6)
			 ON CONFLICT (item_id, submission) DO UPDATE
			    SET result = EXCLUDED.result, note = EXCLUDED.note, marked_by = EXCLUDED.marked_by, marked_by_id = EXCLUDED.marked_by_id, marked_at = NOW()`,
			item.ID, submission, string(mark.Result), mark.Note, mark.MarkedBy, models.PersonID(ctx))
		return err
	})
	if err != nil {
		return nil, err
	}
	return r.GetAcceptanceItem(ctx, projectID, item.ID)
}

// exactlyOne gives pgx.ErrNoRows for a write that found no row: the item was
// removed meanwhile.
func exactlyOne(tag pgconn.CommandTag, err error) error {
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

// editGate runs a change to what an open or rejected gate asks for, under the
// gate's lock.
func (r *GateRepo) editGate(ctx context.Context, projectID, gateID uuid.UUID, change func(pgx.Tx, *lockedGate) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		g, err := lockGateTx(ctx, tx, projectID, gateID)
		if err != nil {
			return err
		}
		if !g.status.Editable() {
			return ErrGateNotEditable
		}
		return change(tx, g)
	})
}

// acceptanceTx reads a gate's list in the transaction that decides on it.
func acceptanceTx(ctx context.Context, tx pgx.Tx, gateID uuid.UUID) (models.GateAcceptance, error) {
	items, err := queryAcceptance(ctx, tx, `WHERE i.gate_id = $1 ORDER BY i.seq`, gateID)
	return models.NewGateAcceptance(items), err
}

// logAcceptance adds to a gate's log entry what came of the list: the counts,
// and every item that did not simply pass.
func logAcceptance(entry *models.LaneLogEntry, a models.GateAcceptance) *models.LaneLogEntry {
	metadata, ok := entry.Metadata.(map[string]any)
	if a.Total == 0 || !ok {
		return entry
	}
	notPassed := []map[string]any{}
	for _, item := range a.Items {
		if item.Mark == nil || item.Mark.Result == models.AcceptancePassed {
			continue
		}
		notPassed = append(notPassed, map[string]any{"step": item.Step, "result": string(item.Mark.Result), "note": item.Mark.Note, "marked_by": item.Mark.MarkedBy})
	}
	metadata["acceptance"] = map[string]any{"total": a.Total, "passed": a.Passed, "failed": a.Failed,
		"skipped": a.Skipped, "unmarked": a.Unmarked, "not_passed": notPassed}
	entry.Message += fmt.Sprintf("; user acceptance: %d of %d passed, %d failed, %d skipped, %d not marked", a.Passed, a.Total, a.Failed, a.Skipped, a.Unmarked)
	return entry
}
