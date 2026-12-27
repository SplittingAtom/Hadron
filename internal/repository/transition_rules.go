package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// What ties a lane's and a wave's transitions to the work (HDN-98).
//
// Every check here runs in the transaction of the change it guards, after
// that transaction has taken the row lock of the lane. Every write to a lane,
// to one of its waves, gates or deploys, and every start of a run in it takes
// that lock first, so what a check reads is what the lane holds when the
// change commits: two calls sent at once cannot both slip past.
//
// The lock order is the lane, then the wave, gate or deploy. A write that
// took them in another order could wait on one that holds the lane.

// lockLaneTx takes a lane's row lock for the rest of the transaction, sets
// its heartbeat and returns its status. A lane that does not exist gives
// pgx.ErrNoRows.
func lockLaneTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID) (models.LaneStatus, error) {
	var status models.LaneStatus
	err := tx.QueryRow(ctx,
		`UPDATE lanes SET last_heartbeat_at = NOW() WHERE id = $1 RETURNING status`, laneID).Scan(&status)
	return status, err
}

// lockLaneOfWaveTx finds the lane of one of the project's waves and takes its
// row lock. A wave the project does not have gives pgx.ErrNoRows.
func lockLaneOfWaveTx(ctx context.Context, tx pgx.Tx, projectID, waveID uuid.UUID) (uuid.UUID, models.LaneStatus, error) {
	var laneID uuid.UUID
	// A wave never changes lane, so this needs no lock.
	if err := tx.QueryRow(ctx,
		`SELECT w.lane_id FROM waves w JOIN lanes l ON l.id = w.lane_id WHERE w.id = $1 AND l.project_id = $2`,
		waveID, projectID).Scan(&laneID); err != nil {
		return uuid.Nil, "", err
	}
	status, err := lockLaneTx(ctx, tx, laneID)
	return laneID, status, err
}

// lockLanesTx takes the row locks of several lanes in the order of their ids,
// so that two transactions that each need more than one lane cannot wait on
// each other.
func lockLanesTx(ctx context.Context, tx pgx.Tx, laneIDs []uuid.UUID) error {
	if len(laneIDs) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT id FROM lanes WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE`, laneIDs)
	return err
}

// Unfinished names what a lane or a wave still has going on, each by the id
// a caller acts on it with.
type Unfinished struct {
	// Waves that are neither closed nor cancelled: "HDN-L2-W1 (active)".
	Waves []string
	// Tickets that are not where the transition needs them: "HDN-7 (in_progress)".
	Tickets []string
	// Runs that have not ended: "<uuid> (implementer, HDN-7)".
	Runs []string
	// Deploys that are still running: "<uuid> (HDN-L2-W1 to production)".
	Deploys []string
	// Open decisions: "LT-3 (about HDN-7)".
	Decisions []string
}

// Any reports whether anything is named.
func (u Unfinished) Any() bool {
	return len(u.Waves)+len(u.Tickets)+len(u.Runs)+len(u.Deploys)+len(u.Decisions) > 0
}

// UnfinishedError refuses a transition, a gate submission or an approval
// because of work that is not finished.
type UnfinishedError struct {
	Unfinished
}

func (e *UnfinishedError) Error() string {
	var parts []string
	for _, group := range []struct {
		noun  string
		names []string
	}{{"waves", e.Waves}, {"tickets", e.Tickets}, {"runs", e.Runs}, {"deploys", e.Deploys}, {"decisions", e.Decisions}} {
		if len(group.names) > 0 {
			parts = append(parts, group.noun+" "+strings.Join(group.names, ", "))
		}
	}
	return "unfinished: " + strings.Join(parts, "; ")
}

// LaneStatusError refuses a write that the status of the lane does not
// allow: a wave started in a lane that is not active.
type LaneStatusError struct {
	Status models.LaneStatus
}

func (e *LaneStatusError) Error() string { return fmt.Sprintf("the lane is %s", e.Status) }

// GateOpenError refuses closing a lane by hand while it has a gate that is
// open or rejected: such a lane closes when the owner approves the gate.
type GateOpenError struct {
	Gate   string
	Status models.GateStatus
}

func (e *GateOpenError) Error() string { return fmt.Sprintf("gate %s is %s", e.Gate, e.Status) }

// GateRequiredError refuses abandoning a lane whose gate, not approved, is
// required by lanes that have not started: they could never start.
type GateRequiredError struct {
	Gate  string
	Lanes []string
}

func (e *GateRequiredError) Error() string {
	return fmt.Sprintf("gate %s is required by %s", e.Gate, strings.Join(e.Lanes, ", "))
}

// RequiredGateError refuses starting a lane whose required gate is not
// approved.
type RequiredGateError struct {
	Gate   string
	Title  string
	Status models.GateStatus
}

func (e *RequiredGateError) Error() string {
	return fmt.Sprintf("the required gate %s is %s", e.Gate, e.Status)
}

// DeployNotSucceededError refuses moving a wave to deployed by hand when it
// has deploy records and none of them succeeded. Deploy names the latest.
type DeployNotSucceededError struct {
	Deploy string
}

func (e *DeployNotSucceededError) Error() string {
	return "no deploy of the wave succeeded; the latest is " + e.Deploy
}

// ErrRequiredGateCycle: a lane is told to require a gate whose lane waits,
// directly or through other lanes, on this lane.
var ErrRequiredGateCycle = errors.New("the required gate's lane waits on this lane")

// ErrRequiredGateAbandoned: a lane is told to require a gate that is not
// approved and whose lane is abandoned, so it never will be.
var ErrRequiredGateAbandoned = errors.New("the required gate's lane is abandoned")

// ErrDeployWaveNotMerged: a deploy is started on a wave that is neither
// merged nor deployed.
var ErrDeployWaveNotMerged = errors.New("the wave is neither merged nor deployed")

// LaneLeft is what a lane that is closed or abandoned leaves behind that the
// record of the move must say.
type LaneLeft struct {
	// Gate is the lane's gate that is open or rejected, and GateStatus its
	// status. Only an abandoned lane leaves one.
	Gate       string
	GateStatus models.GateStatus
	// Decisions are the open decisions about the lane or its tickets. Only an
	// abandoned lane leaves any.
	Decisions []string
}

const waveNameSQL = `COALESCE(p.code, '') || '-L' || l.number || '-W' || w.seq`

func queryNames(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// openWavesTx names the lane's waves that are neither closed nor cancelled.
func openWavesTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID) ([]string, error) {
	return queryNames(ctx, tx,
		`SELECT `+waveNameSQL+` || ' (' || w.status || ')'
		   FROM waves w JOIN lanes l ON l.id = w.lane_id JOIN projects p ON p.id = l.project_id
		  WHERE w.lane_id = $1 AND w.status NOT IN ('closed', 'cancelled')
		  ORDER BY w.seq`, laneID)
}

// runningRunsTx names the runs that have not ended in a lane, or with waveID
// in one of its waves.
func runningRunsTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID, waveID *uuid.UUID) ([]string, error) {
	return queryNames(ctx, tx,
		`SELECT r.id::text || ' (' || r.role
		        || CASE WHEN t.display_id IS NULL THEN '' ELSE ', ' || t.display_id END
		        || CASE WHEN r.label = '' THEN '' ELSE ', ' || r.label END || ')'
		   FROM agent_runs r LEFT JOIN tickets t ON t.id = r.ticket_id
		  WHERE r.lane_id = $1 AND r.status = 'running' AND ($2::uuid IS NULL OR r.wave_id = $2)
		  ORDER BY r.started_at, r.id`, laneID, waveID)
}

// runningDeploysTx names the deploys that are still running in a lane, or
// with waveID of one of its waves.
func runningDeploysTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID, waveID *uuid.UUID) ([]string, error) {
	rows, err := tx.Query(ctx,
		`SELECT d.id, `+waveNameSQL+`, d.environment, d.started_at
		   FROM deploys d JOIN waves w ON w.id = d.wave_id JOIN lanes l ON l.id = w.lane_id JOIN projects p ON p.id = l.project_id
		  WHERE w.lane_id = $1 AND d.status = 'running' AND ($2::uuid IS NULL OR d.wave_id = $2)
		  ORDER BY d.started_at, d.id`, laneID, waveID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
		var id uuid.UUID
		var wave, environment string
		var startedAt time.Time
		err := row.Scan(&id, &wave, &environment, &startedAt)
		return fmt.Sprintf("%s (%s to %s, running since %s)", id, wave, environment, startedAt.UTC().Format(time.RFC3339)), err
	})
}

// openDecisionsTx names the open decisions about a lane or its tickets. A
// ticket of the lane is one that is not deleted, is in one of the lane's
// waves that was not cancelled, and is not now in an open wave of another
// lane: that ticket has moved on, and its questions with it.
func openDecisionsTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID) ([]string, error) {
	return queryNames(ctx, tx,
		`SELECT d.key || CASE WHEN t.id IS NULL THEN ' (about the lane)'
		                      ELSE ' (about ' || COALESCE(t.display_id, t.id::text) || ')' END
		   FROM decisions d LEFT JOIN tickets t ON t.id = d.ticket_id
		  WHERE d.superseded_at IS NULL AND d.chosen IS NULL
		    AND (d.lane_id = $1 OR (t.deleted_at IS NULL AND d.ticket_id IN (
		          SELECT wt.ticket_id FROM wave_tickets wt JOIN waves w ON w.id = wt.wave_id
		           WHERE w.lane_id = $1 AND w.status <> 'cancelled'
		             AND NOT EXISTS (
		                 SELECT 1 FROM wave_tickets o JOIN waves ow ON ow.id = o.wave_id
		                  WHERE o.ticket_id = wt.ticket_id AND o.wave_open AND ow.lane_id <> $1))))
		  ORDER BY d.created_at, d.id`, laneID)
}

// laneUnfinishedTx reads what a lane still has going on: its open waves, its
// running runs and deploys and, with decisions, its open decisions.
func laneUnfinishedTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID, decisions bool) (Unfinished, error) {
	var u Unfinished
	var err error
	if u.Waves, err = openWavesTx(ctx, tx, laneID); err != nil {
		return u, err
	}
	if u.Runs, err = runningRunsTx(ctx, tx, laneID, nil); err != nil {
		return u, err
	}
	if u.Deploys, err = runningDeploysTx(ctx, tx, laneID, nil); err != nil {
		return u, err
	}
	if decisions {
		if u.Decisions, err = openDecisionsTx(ctx, tx, laneID); err != nil {
			return u, err
		}
	}
	return u, nil
}

// refuseUnfinishedLaneTx returns an UnfinishedError when the lane has an
// open wave, a running run or deploy, or an open decision: what a lane does
// not close over, by hand or by the approval of its gate.
func refuseUnfinishedLaneTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID) error {
	u, err := laneUnfinishedTx(ctx, tx, laneID, true)
	if err != nil {
		return err
	}
	if u.Any() {
		return &UnfinishedError{Unfinished: u}
	}
	return nil
}

// mergedTicketSQL is true of a ticket t whose work has landed: it is done or
// has a merged event. FinishLogged gives the deployed event to the same
// tickets.
const mergedTicketSQL = `(t.status = 'done' OR EXISTS (
	SELECT 1 FROM ticket_events e WHERE e.ticket_id = t.id AND e.type = 'merged'))`

// waveTicketsTx names the wave's tickets, deleted ones left out, that
// condition is true of, in rank order.
func waveTicketsTx(ctx context.Context, tx pgx.Tx, waveID uuid.UUID, condition string) ([]string, error) {
	return queryNames(ctx, tx,
		`SELECT COALESCE(t.display_id, t.id::text) || ' (' || t.status || ')'
		   FROM wave_tickets wt JOIN tickets t ON t.id = wt.ticket_id
		  WHERE wt.wave_id = $1 AND t.deleted_at IS NULL AND `+condition+`
		  ORDER BY wt.position, wt.added_at, t.id`, waveID)
}

// unmergedTicketsTx names the wave's tickets that are not cancelled and
// whose work has not landed.
func unmergedTicketsTx(ctx context.Context, tx pgx.Tx, waveID uuid.UUID) ([]string, error) {
	return waveTicketsTx(ctx, tx, waveID, `t.status <> 'cancelled' AND NOT `+mergedTicketSQL)
}

// openTicketsTx names the wave's tickets that are neither done nor cancelled.
func openTicketsTx(ctx context.Context, tx pgx.Tx, waveID uuid.UUID) ([]string, error) {
	return waveTicketsTx(ctx, tx, waveID, `t.status NOT IN ('done', 'cancelled')`)
}

// checkWaveMoveTx refuses a wave's move to a status that its work does not
// bear out. The caller holds the lane's lock and has moved the wave.
//
//   - active: the lane is active. A wave does not start in a lane that is
//     planned, at its gate, closed or abandoned.
//   - merged: every ticket that is not cancelled is done or has a merged
//     event.
//   - deployed, by hand: the same, no deploy of the wave is running, and if
//     the wave has deploy records one of them succeeded.
//   - closed: every ticket is done or cancelled, and no deploy of the wave
//     is running.
//   - cancelled: no run of the wave is running.
func checkWaveMoveTx(ctx context.Context, tx pgx.Tx, laneID, waveID uuid.UUID, laneStatus models.LaneStatus, to models.WaveStatus) error {
	var u Unfinished
	var err error
	switch to {
	case models.WaveStatusActive:
		if laneStatus != models.LaneStatusActive {
			return &LaneStatusError{Status: laneStatus}
		}
	case models.WaveStatusMerged:
		u.Tickets, err = unmergedTicketsTx(ctx, tx, waveID)
	case models.WaveStatusDeployed:
		if u.Tickets, err = unmergedTicketsTx(ctx, tx, waveID); err != nil {
			return err
		}
		u.Deploys, err = runningDeploysTx(ctx, tx, laneID, &waveID)
	case models.WaveStatusClosed:
		if u.Tickets, err = openTicketsTx(ctx, tx, waveID); err != nil {
			return err
		}
		u.Deploys, err = runningDeploysTx(ctx, tx, laneID, &waveID)
	case models.WaveStatusCancelled:
		u.Runs, err = runningRunsTx(ctx, tx, laneID, &waveID)
	}
	if err != nil {
		return err
	}
	if u.Any() {
		return &UnfinishedError{Unfinished: u}
	}
	if to == models.WaveStatusDeployed {
		return refuseUnsucceededDeployTx(ctx, tx, waveID)
	}
	return nil
}

// refuseUnsucceededDeployTx returns a DeployNotSucceededError when the wave
// has deploy records and none of them is succeeded. A wave without records
// belongs to a client that does not keep them, and passes.
func refuseUnsucceededDeployTx(ctx context.Context, tx pgx.Tx, waveID uuid.UUID) error {
	var id uuid.UUID
	var environment string
	var status models.DeployStatus
	var succeeded bool
	err := tx.QueryRow(ctx,
		`SELECT d.id, d.environment, d.status,
		        EXISTS (SELECT 1 FROM deploys s WHERE s.wave_id = $1 AND s.status = 'succeeded')
		   FROM deploys d WHERE d.wave_id = $1 ORDER BY d.started_at DESC, d.id LIMIT 1`, waveID,
	).Scan(&id, &environment, &status, &succeeded)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && succeeded) {
		return nil
	}
	if err != nil {
		return err
	}
	return &DeployNotSucceededError{Deploy: fmt.Sprintf("%s (to %s, %s)", id, environment, status)}
}

// unapprovedGateTx returns the display id and status of the lane's gate that
// is not approved; a lane has at most one. ok is false when it has none.
func unapprovedGateTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID) (id uuid.UUID, name string, status models.GateStatus, ok bool, err error) {
	var seq, laneNumber int
	var code string
	err = tx.QueryRow(ctx,
		`SELECT g.id, g.seq, g.status, l.number, COALESCE(p.code, '')
		   FROM gates g JOIN lanes l ON l.id = g.lane_id JOIN projects p ON p.id = l.project_id
		  WHERE g.lane_id = $1 AND g.status <> 'approved'`, laneID,
	).Scan(&id, &seq, &status, &laneNumber, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", "", false, nil
	}
	if err != nil {
		return uuid.Nil, "", "", false, err
	}
	return id, models.GateDisplayID(code, laneNumber, seq), status, true, nil
}

// checkLaneMoveTx refuses a lane's move by hand to a status that its work
// does not bear out, and returns what a lane that ends leaves behind. The
// caller holds the lane's lock.
//
//   - active, from planned: the gate the lane requires is approved.
//   - closed: no wave is open, no run or deploy is running, no decision
//     about the lane or its tickets is open, and the lane has no gate that is
//     open or rejected (a lane with a gate closes by its approval).
//   - abandoned: no wave is open and no run or deploy is running. An open or
//     rejected gate and open decisions are left, and returned so that the
//     lane log says so; the move is refused while a lane that has not started
//     requires that gate.
func checkLaneMoveTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID, from, to models.LaneStatus) (LaneLeft, error) {
	var left LaneLeft
	if from == models.LaneStatusPlanned && to == models.LaneStatusActive {
		return left, refuseUnapprovedRequirementTx(ctx, tx, laneID)
	}
	if !to.IsClosed() {
		return left, nil
	}

	u, err := laneUnfinishedTx(ctx, tx, laneID, true)
	if err != nil {
		return left, err
	}
	if to == models.LaneStatusAbandoned {
		left.Decisions, u.Decisions = u.Decisions, nil
	}
	if u.Any() {
		return left, &UnfinishedError{Unfinished: u}
	}

	gateID, gate, status, has, err := unapprovedGateTx(ctx, tx, laneID)
	if err != nil || !has {
		return left, err
	}
	if to == models.LaneStatusClosed {
		return left, &GateOpenError{Gate: gate, Status: status}
	}
	waiting, err := queryNames(ctx, tx,
		`SELECT COALESCE(p.code, '') || '-L' || l.number
		   FROM lanes l JOIN projects p ON p.id = l.project_id
		  WHERE l.requires_gate_id = $1 AND l.status = 'planned' ORDER BY l.number`, gateID)
	if err != nil {
		return left, err
	}
	if len(waiting) > 0 {
		return left, &GateRequiredError{Gate: gate, Lanes: waiting}
	}
	left.Gate, left.GateStatus = gate, status
	return left, nil
}

// refuseUnapprovedRequirementTx returns a RequiredGateError when the lane
// requires a gate that is not approved.
func refuseUnapprovedRequirementTx(ctx context.Context, tx pgx.Tx, laneID uuid.UUID) error {
	var seq, laneNumber int
	var code, title string
	var status models.GateStatus
	err := tx.QueryRow(ctx,
		`SELECT g.seq, g.title, g.status, gl.number, COALESCE(p.code, '')
		   FROM lanes l JOIN gates g ON g.id = l.requires_gate_id
		   JOIN lanes gl ON gl.id = g.lane_id JOIN projects p ON p.id = gl.project_id
		  WHERE l.id = $1`, laneID,
	).Scan(&seq, &title, &status, &laneNumber, &code)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status == models.GateStatusApproved) {
		return nil
	}
	if err != nil {
		return err
	}
	return &RequiredGateError{Gate: models.GateDisplayID(code, laneNumber, seq), Title: title, Status: status}
}

// lockRequirementsTx makes the writes of required gates in a project run one
// after another, for the rest of the transaction. A cycle of requirements is
// made by writes to different lanes, which no row lock of one lane orders.
func lockRequirementsTx(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('hadron:lane-requires:' || $1::text, 0))`, projectID.String())
	return err
}

// checkRequirementTx refuses a gate that lane laneID cannot wait on: one
// whose lane waits, directly or through other lanes, on laneID
// (ErrRequiredGateCycle), and one that is not approved and whose lane is
// abandoned (ErrRequiredGateAbandoned). The caller holds lockRequirementsTx,
// and has locked the gate's lane, so neither changes before it commits.
// laneID is nil for a lane that is being created: nothing waits on it yet.
func checkRequirementTx(ctx context.Context, tx pgx.Tx, laneID *uuid.UUID, gateID uuid.UUID) error {
	var abandoned bool
	var gateLane uuid.UUID
	err := tx.QueryRow(ctx,
		`SELECT l.status = 'abandoned' AND g.status <> 'approved', l.id
		   FROM gates g JOIN lanes l ON l.id = g.lane_id WHERE g.id = $1`, gateID).Scan(&abandoned, &gateLane)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the foreign key refuses a gate that does not exist
	}
	if err != nil {
		return err
	}
	if laneID != nil && gateLane == *laneID {
		return ErrRequiredGateInvalid // its own gate
	}
	if abandoned {
		return ErrRequiredGateAbandoned
	}
	if laneID == nil {
		return nil
	}
	var cycle bool
	if err := tx.QueryRow(ctx,
		`WITH RECURSIVE chain(lane_id) AS (
			SELECT g.lane_id FROM gates g WHERE g.id = $1
			UNION
			SELECT g.lane_id FROM chain JOIN lanes l ON l.id = chain.lane_id JOIN gates g ON g.id = l.requires_gate_id
		 )
		 SELECT EXISTS (SELECT 1 FROM chain WHERE lane_id = $2)`, gateID, *laneID).Scan(&cycle); err != nil {
		return err
	}
	if cycle {
		return ErrRequiredGateCycle
	}
	return nil
}

// gateLaneTx returns the lane of a gate, or uuid.Nil for a gate that does
// not exist.
func gateLaneTx(ctx context.Context, tx pgx.Tx, gateID uuid.UUID) (uuid.UUID, error) {
	var laneID uuid.UUID
	err := tx.QueryRow(ctx, `SELECT lane_id FROM gates WHERE id = $1`, gateID).Scan(&laneID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	return laneID, err
}
