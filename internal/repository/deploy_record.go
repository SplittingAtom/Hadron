package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// The deploy writes as the deploy endpoints use them: each also writes its
// lane log entry, and a succeeded finish its tickets' deployed events, in the
// transaction of the write. Create, Finish and RollBack are these with
// nothing extra to write.

// deployTx reads a deploy inside a transaction, as the transaction sees it.
func deployTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*models.Deploy, error) {
	return scanDeploy(tx.QueryRow(ctx, deploySelect+`WHERE d.id = $1`, id))
}

// CreateLogged starts a deploy of a wave, as Create does, and writes the
// lane log entry that entry builds from the new deploy, in the same
// transaction. A nil entry, and a nil result of it, write nothing.
//
// The wave must be merged or deployed (ErrDeployWaveNotMerged). That is read
// under the lane's row lock, so a wave cannot be closed, or its lane's gate
// approved, between the check and the deploy's start.
func (r *DeployRepo) CreateLogged(ctx context.Context, projectID, waveID uuid.UUID, d *models.Deploy, entry func(*models.Deploy) *models.LaneLogEntry) error {
	return r.create(ctx, projectID, waveID, d, entry, true)
}

// create is CreateLogged; with strict false it does not look at the wave's
// status.
func (r *DeployRepo) create(ctx context.Context, projectID, waveID uuid.UUID, d *models.Deploy, entry func(*models.Deploy) *models.LaneLogEntry, strict bool) error {
	var startedAt *time.Time
	if !d.StartedAt.IsZero() {
		startedAt = &d.StartedAt
	}
	var created *models.Deploy
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, _, err := lockLaneOfWaveTx(ctx, tx, projectID, waveID); err != nil {
			return err
		}
		if strict {
			var status models.WaveStatus
			if err := tx.QueryRow(ctx, `SELECT status FROM waves WHERE id = $1 FOR UPDATE`, waveID).Scan(&status); err != nil {
				return err
			}
			if status != models.WaveStatusMerged && status != models.WaveStatusDeployed {
				return ErrDeployWaveNotMerged
			}
		}
		var id uuid.UUID
		err := tx.QueryRow(ctx,
			`INSERT INTO deploys (project_id, wave_id, environment, version, commit_sha, notes, started_by, started_at, started_by_id)
			 SELECT l.project_id, w.id, $3, $4, $5, $6, $7, COALESCE($8, NOW()), $9::uuid
			   FROM waves w JOIN lanes l ON l.id = w.lane_id
			  WHERE w.id = $2 AND l.project_id = $1
			 RETURNING id`,
			projectID, waveID, d.Environment, d.Version, d.CommitSHA, d.Notes, d.StartedBy, startedAt, models.PersonID(ctx),
		).Scan(&id)
		if isUniqueViolation(err, "idx_deploys_one_running") {
			return ErrDeployRunning
		}
		if err != nil {
			return err
		}
		if created, err = deployTx(ctx, tx, id); err != nil {
			return err
		}
		if entry != nil {
			return appendLaneLogTx(ctx, tx, entry(created))
		}
		return nil
	})
	if err != nil {
		return err
	}
	*d = *created
	return nil
}

// lockLaneOfDeployTx takes the row lock of the lane of one of the project's
// deploys, before the deploy and its wave are touched: the order of every
// lane write. A deploy the project does not have gives pgx.ErrNoRows.
func lockLaneOfDeployTx(ctx context.Context, tx pgx.Tx, projectID, id uuid.UUID) error {
	var laneID uuid.UUID
	// A deploy never changes wave, nor a wave lane, so this needs no lock.
	if err := tx.QueryRow(ctx,
		`SELECT w.lane_id FROM deploys d JOIN waves w ON w.id = d.wave_id WHERE d.id = $1 AND d.project_id = $2`,
		id, projectID).Scan(&laneID); err != nil {
		return err
	}
	_, err := lockLaneTx(ctx, tx, laneID)
	return err
}

// DeployOutcome is what finishing a deploy did.
type DeployOutcome struct {
	Deploy *models.Deploy
	// WaveDeployed says the finish moved the wave from merged to deployed.
	WaveDeployed bool
	// WaveStatus is the wave's status after the finish.
	WaveStatus models.WaveStatus
	// Tickets names the tickets that got a deployed event from this finish,
	// in the wave's rank order.
	Tickets []string
}

// mergedTicket is a ticket of a wave whose work has landed.
type mergedTicket struct {
	id      uuid.UUID
	name    string
	attempt int
}

// mergedTicketsTx returns the merged tickets of a wave in rank order: the
// wave's tickets that are not deleted and are done or have a merged event.
func mergedTicketsTx(ctx context.Context, tx pgx.Tx, waveID uuid.UUID) ([]mergedTicket, error) {
	rows, err := tx.Query(ctx,
		`SELECT t.id, COALESCE(t.display_id, t.id::text), COALESCE(t.attempts, 0)
		   FROM wave_tickets wt JOIN tickets t ON t.id = wt.ticket_id
		  WHERE wt.wave_id = $1 AND t.deleted_at IS NULL
		    AND `+mergedTicketSQL+`
		  ORDER BY wt.position, t.id`, waveID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tickets []mergedTicket
	for rows.Next() {
		var t mergedTicket
		if err := rows.Scan(&t.id, &t.name, &t.attempt); err != nil {
			return nil, err
		}
		tickets = append(tickets, t)
	}
	return tickets, rows.Err()
}

// FinishLogged ends a running deploy, as Finish does, and writes everything
// the finish means in one transaction: the deploy's result, the wave's move
// from merged to deployed when the deploy succeeded, the lane log entry
// f.Entry builds, the lane's heartbeat and, when f.Mirror is set and the
// deploy succeeded, a deployed event on each merged ticket of the wave with
// its mirror in the ticket's execution log.
//
// A merged ticket is one of the wave's tickets that is not deleted and is
// done or has a merged event. Its event carries the deploy's UUID as
// deploy_id with the environment, version and commit, occurred when the
// deploy finished, and belongs to the deploy's wave and lane. A ticket that
// already holds a deployed event for this deploy (posted by hand with the
// same deploy_id) gets no second one and is left out of the outcome's
// Tickets.
//
// Either all of it is stored or none of it: a finish that fails part way
// leaves the deploy running, to be finished again.
func (r *DeployRepo) FinishLogged(ctx context.Context, projectID, id uuid.UUID, f DeployFinish) (*DeployOutcome, error) {
	if !f.Status.IsFinished() || !models.ValidEnum(f.Status, string(f.Status)) {
		return nil, fmt.Errorf("a deploy is finished as succeeded, failed or rolled_back, not %q", f.Status)
	}
	out := &DeployOutcome{}
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		*out = DeployOutcome{}
		if err := lockLaneOfDeployTx(ctx, tx, projectID, id); err != nil {
			return err
		}
		var waveID uuid.UUID
		err := tx.QueryRow(ctx,
			`UPDATE deploys
			    SET status = $3, finished_at = NOW(),
			        browser_passed = COALESCE($4, browser_passed),
			        browser_failed = COALESCE($5, browser_failed),
			        notes = COALESCE($6, notes),
			        version = COALESCE($7, version),
			        commit_sha = COALESCE($8, commit_sha)
			  WHERE project_id = $1 AND id = $2 AND status = 'running'
			  RETURNING wave_id`,
			projectID, id, string(f.Status), f.BrowserPassed, f.BrowserFailed, f.Notes, f.Version, f.CommitSHA,
		).Scan(&waveID)
		if errors.Is(err, pgx.ErrNoRows) {
			return r.notInStatus(ctx, tx, projectID, id, ErrDeployNotRunning)
		}
		if err != nil {
			return err
		}

		// The wave's row is locked here, moved or not, so that its status is
		// the one the log entry reports.
		var before models.WaveStatus
		if err := tx.QueryRow(ctx, `SELECT status FROM waves WHERE id = $1 FOR UPDATE`, waveID).Scan(&before); err != nil {
			return err
		}
		out.WaveStatus = before
		if f.Status == models.DeployStatusSucceeded && before == models.WaveStatusMerged {
			if _, err := tx.Exec(ctx,
				`UPDATE waves SET status = 'deployed', deployed_at = COALESCE(deployed_at, NOW()) WHERE id = $1`, waveID); err != nil {
				return err
			}
			out.WaveDeployed, out.WaveStatus = true, models.WaveStatusDeployed
			if err := appendLaneLogTx(ctx, tx, f.WaveEntry); err != nil {
				return err
			}
		}

		if out.Deploy, err = deployTx(ctx, tx, id); err != nil {
			return err
		}
		if f.Status == models.DeployStatusSucceeded && f.Mirror != nil {
			if out.Tickets, err = deployedEventsTx(ctx, tx, out.Deploy, f.Mirror); err != nil {
				return err
			}
		}
		if f.Entry != nil {
			return appendLaneLogTx(ctx, tx, f.Entry(out))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// deployedEventsTx writes a deployed event, and its mirror in the execution
// log, on each merged ticket of a succeeded deploy's wave. It returns the
// tickets that got one.
func deployedEventsTx(ctx context.Context, tx pgx.Tx, d *models.Deploy, mirror func(*models.TicketEvent, int) *models.ExecutionLogEntry) ([]string, error) {
	tickets, err := mergedTicketsTx(ctx, tx, d.WaveID)
	if err != nil {
		return nil, err
	}
	var recorded []string
	for _, t := range tickets {
		event := &models.TicketEvent{
			TicketID: t.id, LaneID: &d.LaneID, WaveID: &d.WaveID,
			Type: models.EventTypeDeployed, Data: models.DeployedEventData(d),
		}
		if d.FinishedAt != nil {
			event.OccurredAt = *d.FinishedAt
		}
		created, err := createTicketEvent(ctx, tx, event)
		if err != nil {
			return nil, err
		}
		if !created {
			continue
		}
		if err := mirrorTicketEventTx(ctx, tx, event, mirror(event, t.attempt)); err != nil {
			return nil, err
		}
		recorded = append(recorded, t.name)
	}
	return recorded, nil
}

// RollBackLogged marks a succeeded deploy as rolled back, as RollBack does,
// and writes the lane log entry that entry builds from the deploy, with the
// lane's heartbeat, in the same transaction.
func (r *DeployRepo) RollBackLogged(ctx context.Context, projectID, id uuid.UUID, notes *string, entry func(*models.Deploy) *models.LaneLogEntry) (*models.Deploy, error) {
	var deploy *models.Deploy
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if err := lockLaneOfDeployTx(ctx, tx, projectID, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx,
			`UPDATE deploys SET status = 'rolled_back', notes = COALESCE($3, notes)
			  WHERE project_id = $1 AND id = $2 AND status = 'succeeded'`,
			projectID, id, notes)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return r.notInStatus(ctx, tx, projectID, id, ErrDeployNotSucceeded)
		}
		if deploy, err = deployTx(ctx, tx, id); err != nil {
			return err
		}
		if entry != nil {
			return appendLaneLogTx(ctx, tx, entry(deploy))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deploy, nil
}

// DeployedTickets names the tickets that hold a deployed event for a deploy,
// in the rank order of the deploy's wave: display ids, and the UUID of a
// ticket without one.
func (r *DeployRepo) DeployedTickets(ctx context.Context, d *models.Deploy) ([]string, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT COALESCE(t.display_id, t.id::text)
		   FROM ticket_events e JOIN tickets t ON t.id = e.ticket_id
		   LEFT JOIN wave_tickets wt ON wt.wave_id = e.wave_id AND wt.ticket_id = e.ticket_id
		  WHERE e.wave_id = $1 AND e.type = 'deployed' AND e.dedupe_key = $2
		  ORDER BY wt.position NULLS LAST, t.id`,
		d.WaveID, models.DeployDedupeKey(d.ID.String()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tickets := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tickets = append(tickets, name)
	}
	return tickets, rows.Err()
}

// LatestByWaves returns the deploy each wave started last, in one query. A
// wave that was never deployed is absent from the map.
func (r *DeployRepo) LatestByWaves(ctx context.Context, waveIDs []uuid.UUID) (map[uuid.UUID]models.Deploy, error) {
	latest := map[uuid.UUID]models.Deploy{}
	if len(waveIDs) == 0 {
		return latest, nil
	}
	deploys, err := r.query(ctx, deploySelect+`WHERE d.wave_id = ANY($1) ORDER BY d.started_at DESC, d.id`, waveIDs)
	if err != nil {
		return nil, err
	}
	for _, d := range deploys {
		if _, newer := latest[d.WaveID]; !newer {
			latest[d.WaveID] = d
		}
	}
	return latest, nil
}
