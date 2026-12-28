package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// AgentRunRepo reads and writes agent runs.
type AgentRunRepo struct {
	pool *pgxpool.Pool
}

func NewAgentRunRepo(pool *pgxpool.Pool) *AgentRunRepo {
	return &AgentRunRepo{pool: pool}
}

const agentRunColumns = `id, ` + runRef + `, project_id, lane_id, wave_id, ticket_id, role, model, label, parent_run_id,
	worktree, branch, status, outcome, resumed_from, started_at, ended_at,
	tokens_in, tokens_out, dollars::float8, estimated, created_at, updated_at`

func scanAgentRun(row pgx.Row) (*models.AgentRun, error) {
	run := &models.AgentRun{}
	err := row.Scan(&run.ID, &run.DisplayID, &run.ProjectID, &run.LaneID, &run.WaveID, &run.TicketID, &run.Role, &run.Model,
		&run.Label, &run.ParentRunID, &run.Worktree, &run.Branch, &run.Status, &run.Outcome, &run.ResumedFrom,
		&run.StartedAt, &run.EndedAt, &run.TokensIn, &run.TokensOut, &run.Dollars, &run.Estimated,
		&run.CreatedAt, &run.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return run, nil
}

// Create stores a new run and fills in its id and times. It writes every
// field of run except those: an empty role is implementer, an empty status is
// running, and a zero started_at is now. Estimated is stored as it is given,
// so a caller that takes it from a request applies the request's default
// (estimated unless it says measured) first.
func (r *AgentRunRepo) Create(ctx context.Context, projectID uuid.UUID, run *models.AgentRun) error {
	return createAgentRun(ctx, r.pool, projectID, run)
}

// CreateInLane is Create for a run that has a lane. It takes the lane's row
// lock first, so the start is ordered against the lane's transitions and its
// gate: a lane whose gate is submitted takes no new run (a
// GateSubmittedError), since the owner is deciding on the lane as it stands,
// and a lane cannot be closed between this check and the run's start. It
// returns how many runs the lane had running before this one, counted under
// the same lock, and sets the lane's heartbeat.
func (r *AgentRunRepo) CreateInLane(ctx context.Context, projectID uuid.UUID, run *models.AgentRun) (running int, err error) {
	if run.LaneID == nil {
		return 0, r.Create(ctx, projectID, run)
	}
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := lockLaneTx(ctx, tx, *run.LaneID); err != nil {
			return err
		}
		if err := refuseSubmittedGateTx(ctx, tx, *run.LaneID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*) FROM agent_runs WHERE project_id = $1 AND lane_id = $2 AND status = 'running'`,
			projectID, *run.LaneID).Scan(&running); err != nil {
			return err
		}
		return createAgentRun(ctx, tx, projectID, run)
	})
	return running, err
}

func createAgentRun(ctx context.Context, q querier, projectID uuid.UUID, run *models.AgentRun) error {
	if run.Role == "" {
		run.Role = models.RunRoleImplementer
	}
	if run.Status == "" {
		run.Status = models.RunStatusRunning
	}
	var startedAt any // NULL takes the column default, now
	if !run.StartedAt.IsZero() {
		startedAt = run.StartedAt
	}
	run.ProjectID = projectID
	return q.QueryRow(ctx,
		`INSERT INTO agent_runs (project_id, lane_id, wave_id, ticket_id, role, model, label, parent_run_id,
			worktree, branch, status, outcome, resumed_from, started_at, ended_at,
			tokens_in, tokens_out, dollars, estimated)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, COALESCE($14, NOW()), $15,
			$16, $17, $18, $19)
		 RETURNING id, `+runRef+`, started_at, created_at, updated_at`,
		projectID, run.LaneID, run.WaveID, run.TicketID, string(run.Role), run.Model, run.Label, run.ParentRunID,
		run.Worktree, run.Branch, string(run.Status), run.Outcome, run.ResumedFrom, startedAt, run.EndedAt,
		run.TokensIn, run.TokensOut, run.Dollars, run.Estimated,
	).Scan(&run.ID, &run.DisplayID, &run.StartedAt, &run.CreatedAt, &run.UpdatedAt)
}

// GetByID returns one of the project's runs, or pgx.ErrNoRows.
func (r *AgentRunRepo) GetByID(ctx context.Context, projectID, id uuid.UUID) (*models.AgentRun, error) {
	return scanAgentRun(r.pool.QueryRow(ctx,
		`SELECT `+agentRunColumns+` FROM agent_runs WHERE project_id = $1 AND id = $2`, projectID, id))
}

// LaneRun is a run as a lane's summary shows it: the run, and the display id
// of its ticket.
type LaneRun struct {
	models.AgentRun
	TicketDisplayID string
}

// ListRunningInLanes returns the runs of the lanes that have not ended,
// longest running first, in one query.
func (r *AgentRunRepo) ListRunningInLanes(ctx context.Context, projectID uuid.UUID, laneIDs []uuid.UUID) ([]LaneRun, error) {
	runs := []LaneRun{}
	if len(laneIDs) == 0 {
		return runs, nil
	}
	rows, err := r.pool.Query(ctx,
		`SELECT r.id, COALESCE(NULLIF(p.code, '') || '-', '') || 'R' || r.number, r.lane_id, r.wave_id, r.ticket_id, r.role, r.model, r.label, r.started_at,
		        COALESCE(t.display_id, '')
		   FROM agent_runs r JOIN projects p ON p.id = r.project_id LEFT JOIN tickets t ON t.id = r.ticket_id
		  WHERE r.project_id = $1 AND r.lane_id = ANY($2) AND r.status = 'running'
		  ORDER BY r.started_at, r.id`, projectID, laneIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		run := LaneRun{}
		run.ProjectID, run.Status = projectID, models.RunStatusRunning
		if err := rows.Scan(&run.ID, &run.DisplayID, &run.LaneID, &run.WaveID, &run.TicketID, &run.Role, &run.Model, &run.Label,
			&run.StartedAt, &run.TicketDisplayID); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

// AgentRunFilter narrows a list of runs. A nil or empty field does not
// filter.
type AgentRunFilter struct {
	LaneID   *uuid.UUID
	WaveID   *uuid.UUID
	TicketID *uuid.UUID
	Status   models.RunStatus
}

// List returns the project's runs that match the filter, newest first, and
// how many match in all.
func (r *AgentRunRepo) List(ctx context.Context, projectID uuid.UUID, f AgentRunFilter, params models.PaginationParams) ([]models.AgentRun, int, error) {
	where := []string{`project_id = $1`}
	args := []any{projectID}
	add := func(column string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if f.LaneID != nil {
		add("lane_id", *f.LaneID)
	}
	if f.WaveID != nil {
		add("wave_id", *f.WaveID)
	}
	if f.TicketID != nil {
		add("ticket_id", *f.TicketID)
	}
	if f.Status != "" {
		add("status", string(f.Status))
	}
	cond := strings.Join(where, " AND ")

	var total int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM agent_runs WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, params.PerPage, params.Offset())
	rows, err := r.pool.Query(ctx,
		fmt.Sprintf(`SELECT %s FROM agent_runs WHERE %s ORDER BY started_at DESC, id LIMIT $%d OFFSET $%d`,
			agentRunColumns, cond, len(args)-1, len(args)),
		args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	runs := []models.AgentRun{}
	for rows.Next() {
		run, err := scanAgentRun(rows)
		if err != nil {
			return nil, 0, err
		}
		runs = append(runs, *run)
	}
	return runs, total, rows.Err()
}
