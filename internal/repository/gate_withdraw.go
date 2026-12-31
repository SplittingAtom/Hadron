package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// GateSubmittedError: a lane's status is changed by hand while its gate is
// submitted. The owner's decision is what moves such a lane, so the move is
// refused; Gate is the gate's display id.
type GateSubmittedError struct {
	Gate string
}

func (e *GateSubmittedError) Error() string {
	return fmt.Sprintf("gate %s is submitted and awaits the owner", e.Gate)
}

// refuseSubmittedGateTx returns a GateSubmittedError when the lane has a
// submitted gate. The caller holds the lane's row lock, which every gate
// write takes first, so no gate of the lane is submitted or decided between
// this check and the caller's commit.
func refuseSubmittedGateTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID) error {
	var seq, laneNumber int
	var code string
	err := tx.QueryRow(ctx,
		`SELECT g.seq, l.number, COALESCE(p.code, '')
		   FROM gates g JOIN lanes l ON l.id = g.lane_id JOIN projects p ON p.id = l.project_id
		  WHERE g.lane_id = $1 AND g.status = 'submitted'`, laneID,
	).Scan(&seq, &laneNumber, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return &GateSubmittedError{Gate: models.GateDisplayID(code, laneNumber, seq)}
}

// Withdraw takes a submission back before the owner has decided: the gate
// returns to the status it was submitted from (open, or rejected for a gate
// that was rejected before), its round goes down by one, and its lane returns
// from at_gate to active. A `status` entry in the lane log records it, with
// the reason. All or nothing.
//
// The marks made so far stay, as marks of a submission that is over. The
// evidence stays on the gate, as the draft of the next submission. A gate
// that is not submitted gives ErrGateNotSubmitted, so a withdrawal and a
// decision sent at once cannot both happen.
func (r *GateRepo) Withdraw(ctx context.Context, projectID, id uuid.UUID, withdrawnBy, reason string) (*models.Gate, error) {
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		g, err := lockGateTx(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		if g.status != models.GateStatusSubmitted {
			return ErrGateNotSubmitted
		}
		// A gate that has a decision was rejected before this submission, and
		// goes back to rejected; one that has none goes back to open, which
		// has no submission at all.
		if _, err := tx.Exec(ctx,
			`UPDATE gates
			    SET status = CASE WHEN decided_at IS NULL THEN 'open' ELSE 'rejected' END,
			        round = round - 1,
			        submitted_by = CASE WHEN decided_at IS NULL THEN NULL ELSE submitted_by END,
			        submitted_by_id = CASE WHEN decided_at IS NULL THEN NULL ELSE submitted_by_id END,
			        submitted_at = CASE WHEN decided_at IS NULL THEN NULL ELSE submitted_at END
			  WHERE id = $1 AND status = 'submitted'`, id); err != nil {
			return err
		}
		acceptance, err := acceptanceTx(ctx, tx, id)
		if err != nil {
			return err
		}
		to := g.laneStatus
		if g.laneStatus == models.LaneStatusAtGate {
			to = models.LaneStatusActive
			if _, err := tx.Exec(ctx, `UPDATE lanes SET status = 'active' WHERE id = $1`, g.laneID); err != nil {
				return err
			}
		}
		return appendLaneLogTx(ctx, tx, logAcceptance(gateLogEntry(g, id, "withdrawn", withdrawnBy, reason, g.round, to), acceptance))
	})
	if err != nil {
		return nil, err
	}
	return r.GetByID(ctx, projectID, id)
}
