package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// What a deploy write refuses. A deploy or a wave the project does not have
// is pgx.ErrNoRows.
var (
	// ErrDeployRunning: a deploy is started while another of the same wave to
	// the same environment is still running.
	ErrDeployRunning = errors.New("a deploy of this wave to this environment is already running")
	// ErrDeployNotRunning: a deploy is finished that has been finished already.
	ErrDeployNotRunning = errors.New("the deploy is not running")
	// ErrDeployNotSucceeded: a deploy is rolled back that did not succeed, or
	// has been rolled back already.
	ErrDeployNotSucceeded = errors.New("the deploy is not in succeeded")
)

// DeployRepo reads and writes deploy records.
type DeployRepo struct {
	pool *pgxpool.Pool
}

func NewDeployRepo(pool *pgxpool.Pool) *DeployRepo {
	return &DeployRepo{pool: pool}
}

// deploySelect reads a deploy with its wave's lane and display id.
const deploySelect = `SELECT d.id, d.project_id, d.wave_id, w.seq, l.number, COALESCE(p.code, ''), w.lane_id,
		d.environment, d.version, d.commit_sha, d.status, d.browser_passed, d.browser_failed, d.notes,
		d.started_by, d.started_at, d.finished_at, d.created_at, d.updated_at,
		CASE WHEN d.status = 'running' THEN GREATEST(FLOOR(EXTRACT(EPOCH FROM NOW() - d.started_at)), 0)::bigint END
	FROM deploys d JOIN waves w ON w.id = d.wave_id JOIN lanes l ON l.id = w.lane_id
	JOIN projects p ON p.id = l.project_id `

func scanDeploy(row pgx.Row) (*models.Deploy, error) {
	d := &models.Deploy{}
	var waveSeq, laneNumber int
	var code string
	if err := row.Scan(&d.ID, &d.ProjectID, &d.WaveID, &waveSeq, &laneNumber, &code, &d.LaneID,
		&d.Environment, &d.Version, &d.CommitSHA, &d.Status, &d.BrowserPassed, &d.BrowserFailed, &d.Notes,
		&d.StartedBy, &d.StartedAt, &d.FinishedAt, &d.CreatedAt, &d.UpdatedAt, &d.RunningSeconds); err != nil {
		return nil, err
	}
	d.WaveDisplayID = models.WaveDisplayID(code, laneNumber, waveSeq)
	return d, nil
}

func (r *DeployRepo) query(ctx context.Context, sql string, args ...any) ([]models.Deploy, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	deploys := []models.Deploy{}
	for rows.Next() {
		d, err := scanDeploy(rows)
		if err != nil {
			return nil, err
		}
		deploys = append(deploys, *d)
	}
	return deploys, rows.Err()
}

// Create records the start of a deploy of one of the project's waves. It
// reads environment, version, commit, notes, started-by and (when set) the
// start time from d, and fills in the rest. The deploy is running. It sets
// the heartbeat of the wave's lane.
//
// A wave the project does not have gives pgx.ErrNoRows, and a wave that
// already has a deploy running to that environment ErrDeployRunning. Whether
// the wave is in a status that can be deployed is the caller's to decide.
func (r *DeployRepo) Create(ctx context.Context, projectID, waveID uuid.UUID, d *models.Deploy) error {
	return r.create(ctx, projectID, waveID, d, nil, false)
}

// GetByID returns one of the project's deploys, or pgx.ErrNoRows.
func (r *DeployRepo) GetByID(ctx context.Context, projectID, id uuid.UUID) (*models.Deploy, error) {
	return scanDeploy(r.pool.QueryRow(ctx, deploySelect+`WHERE d.project_id = $1 AND d.id = $2`, projectID, id))
}

// Running returns the wave's deploy to an environment that is still running,
// or pgx.ErrNoRows. There is at most one.
func (r *DeployRepo) Running(ctx context.Context, waveID uuid.UUID, environment string) (*models.Deploy, error) {
	return scanDeploy(r.pool.QueryRow(ctx,
		deploySelect+`WHERE d.wave_id = $1 AND d.environment = $2 AND d.status = 'running'`, waveID, environment))
}

// ListByWave returns the wave's deploys, the most recently started first.
func (r *DeployRepo) ListByWave(ctx context.Context, waveID uuid.UUID) ([]models.Deploy, error) {
	return r.query(ctx, deploySelect+`WHERE d.wave_id = $1 ORDER BY d.started_at DESC, d.id`, waveID)
}

// ListByLane returns the deploys of all the lane's waves, the most recently
// started first: the lane's deploy history.
func (r *DeployRepo) ListByLane(ctx context.Context, laneID uuid.UUID) ([]models.Deploy, error) {
	return r.query(ctx, deploySelect+`WHERE w.lane_id = $1 ORDER BY d.started_at DESC, d.id`, laneID)
}

// DeployFinish is the result a running deploy is finished with. Status is
// succeeded, failed or rolled_back. A nil field leaves what the deploy was
// started with.
type DeployFinish struct {
	Status        models.DeployStatus
	BrowserPassed *int
	BrowserFailed *int
	Notes         *string
	Version       *string
	CommitSHA     *string
	// WaveEntry, when not nil, is written to the lane log if finishing the
	// deploy moved its wave to deployed.
	WaveEntry *models.LaneLogEntry
	// Entry, when not nil, builds the lane log entry of the finish itself
	// from what it did. It is written whatever the result was; a nil entry
	// writes nothing.
	Entry func(*DeployOutcome) *models.LaneLogEntry
	// Mirror, when not nil, makes a succeeded deploy write a deployed event
	// on each merged ticket of its wave (see FinishLogged). It builds the
	// execution log entry that mirrors an event, from the event as it was
	// stored and the ticket's attempt.
	Mirror func(event *models.TicketEvent, attempt int) *models.ExecutionLogEntry
}

// notInStatus tells a deploy that exists but is not in the status a write
// needs from one the project does not have.
func (r *DeployRepo) notInStatus(ctx context.Context, tx pgx.Tx, projectID, id uuid.UUID, refusal error) error {
	var exists bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM deploys WHERE project_id = $1 AND id = $2)`, projectID, id).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return refusal
	}
	return pgx.ErrNoRows
}

// Finish ends a running deploy with its result and stamps finished_at. When
// the deploy succeeded and its wave is merged, the wave moves to deployed in
// the same transaction; waveDeployed reports whether it did. A deploy that
// failed or was rolled back leaves its wave where it is. The heartbeat of the
// wave's lane is set.
//
// A deploy that is not running gives ErrDeployNotRunning, so of two finishes
// sent at once one is refused, and a deploy the project does not have
// pgx.ErrNoRows.
func (r *DeployRepo) Finish(ctx context.Context, projectID, id uuid.UUID, f DeployFinish) (deploy *models.Deploy, waveDeployed bool, err error) {
	out, err := r.FinishLogged(ctx, projectID, id, f)
	if err != nil {
		return nil, false, err
	}
	return out.Deploy, out.WaveDeployed, nil
}

// RollBack marks a deploy that succeeded as rolled back afterwards. With
// notes it replaces the deploy's notes. finished_at keeps the time the deploy
// itself ended. The wave is left where it is.
//
// A deploy that is not in succeeded gives ErrDeployNotSucceeded, and a deploy
// the project does not have pgx.ErrNoRows.
func (r *DeployRepo) RollBack(ctx context.Context, projectID, id uuid.UUID, notes *string) (*models.Deploy, error) {
	return r.RollBackLogged(ctx, projectID, id, notes, nil)
}
