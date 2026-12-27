package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// AgentRunChange holds the fields of a run to change. A nil field is left as
// it is.
type AgentRunChange struct {
	Model     *string
	Label     *string
	Worktree  *string
	Branch    *string
	TokensIn  *int64
	TokensOut *int64
	Dollars   *float64
	Estimated *bool
}

// sets renders the change as the SET clauses of an UPDATE, numbering its
// arguments after the ones already in args.
func (c AgentRunChange) sets(args []any) ([]string, []any) {
	var sets []string
	add := func(column string, value any) {
		args = append(args, value)
		sets = append(sets, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if c.Model != nil {
		add("model", *c.Model)
	}
	if c.Label != nil {
		add("label", *c.Label)
	}
	if c.Worktree != nil {
		add("worktree", *c.Worktree)
	}
	if c.Branch != nil {
		add("branch", *c.Branch)
	}
	if c.TokensIn != nil {
		add("tokens_in", *c.TokensIn)
	}
	if c.TokensOut != nil {
		add("tokens_out", *c.TokensOut)
	}
	if c.Dollars != nil {
		add("dollars", *c.Dollars)
	}
	if c.Estimated != nil {
		add("estimated", *c.Estimated)
	}
	return sets, args
}

// Update changes the fields of a run that change names and returns the run,
// or pgx.ErrNoRows when the project has no such run. When the run has ended
// and has a ticket, the ticket's cost is recomputed in the same transaction,
// so a figure corrected after the end reaches the ticket.
func (r *AgentRunRepo) Update(ctx context.Context, projectID, id uuid.UUID, change AgentRunChange) (*models.AgentRun, error) {
	sets, args := change.sets([]any{projectID, id})
	if len(sets) == 0 {
		return r.GetByID(ctx, projectID, id)
	}
	return r.write(ctx,
		`UPDATE agent_runs SET `+strings.Join(sets, ", ")+` WHERE project_id = $1 AND id = $2 RETURNING `+agentRunColumns,
		args)
}

// End ends a running run: it sets the status, the outcome, ended_at and the
// fields change names, and recomputes the cost of the run's ticket in the
// same transaction. It returns pgx.ErrNoRows when the project has no such run
// that is still running, so a run is ended once.
func (r *AgentRunRepo) End(ctx context.Context, projectID, id uuid.UUID, status models.RunStatus, outcome string, change AgentRunChange) (*models.AgentRun, error) {
	sets, args := change.sets([]any{projectID, id, string(status), outcome})
	sets = append(sets, "status = $3", "outcome = $4", "ended_at = NOW()")
	return r.write(ctx,
		`UPDATE agent_runs SET `+strings.Join(sets, ", ")+`
		 WHERE project_id = $1 AND id = $2 AND status = 'running' RETURNING `+agentRunColumns,
		args)
}

// write runs an UPDATE of one run and, when the run it returns has ended and
// has a ticket, brings the ticket's cost up to date before committing.
func (r *AgentRunRepo) write(ctx context.Context, sql string, args []any) (*models.AgentRun, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	run, err := scanAgentRun(tx.QueryRow(ctx, sql, args...))
	if err != nil {
		return nil, err
	}
	if run.Status.IsEnded() && run.TicketID != nil {
		if _, err := recomputeRunCost(ctx, tx, *run.TicketID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return run, nil
}

// CountRunning returns how many runs are running in the lane.
func (r *AgentRunRepo) CountRunning(ctx context.Context, projectID, laneID uuid.UUID) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM agent_runs WHERE project_id = $1 AND lane_id = $2 AND status = 'running'`,
		projectID, laneID).Scan(&n)
	return n, err
}

// recomputeRunCost sets the runs part of a ticket's cost to the sum of the
// ticket's ended runs, by model, and returns the ticket's cost. What cost
// reports added is left alone (models.AgentCost.SetRuns). It reads every
// ended run each time, so it can be run again without changing anything.
//
// The ticket's row is locked first. Two runs of one ticket that end at the
// same moment therefore recompute one after the other, and the second sees
// the first.
func recomputeRunCost(ctx context.Context, tx pgx.Tx, ticketID uuid.UUID) (*models.AgentCost, error) {
	var current []byte
	if err := tx.QueryRow(ctx, `SELECT cost FROM tickets WHERE id = $1 FOR UPDATE`, ticketID).Scan(&current); err != nil {
		return nil, err
	}
	cost, err := decodeCost(current)
	if err != nil {
		return nil, err
	}

	// A running run's figures are not final, so only ended runs count.
	rows, err := tx.Query(ctx,
		`SELECT model, estimated, COUNT(*), COALESCE(SUM(tokens_in), 0)::bigint,
		        COALESCE(SUM(tokens_out), 0)::bigint, COALESCE(SUM(dollars), 0)::float8
		   FROM agent_runs
		  WHERE ticket_id = $1 AND status <> 'running'
		  GROUP BY model, estimated
		  ORDER BY MIN(started_at), model, estimated`, ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var usage []models.RunUsage
	for rows.Next() {
		var u models.RunUsage
		if err := rows.Scan(&u.Model, &u.Estimated, &u.Runs, &u.TokensIn, &u.TokensOut, &u.Dollars); err != nil {
			return nil, err
		}
		usage = append(usage, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// The ticket's model is that of the run that ended last and named one.
	var model string
	err = tx.QueryRow(ctx,
		`SELECT model FROM agent_runs
		  WHERE ticket_id = $1 AND status <> 'running' AND model <> ''
		  ORDER BY ended_at DESC NULLS LAST, id LIMIT 1`, ticketID).Scan(&model)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	cost.SetRuns(models.NewRunCost(usage), model)
	updated, err := json.Marshal(cost)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE tickets SET cost = $1 WHERE id = $2`, updated, ticketID); err != nil {
		return nil, err
	}
	return cost, nil
}

// decodeCost reads a ticket's stored cost. A ticket with none has a zero cost.
func decodeCost(stored []byte) (*models.AgentCost, error) {
	cost := &models.AgentCost{}
	if len(stored) > 0 && string(stored) != "null" {
		if err := json.Unmarshal(stored, cost); err != nil {
			return nil, err
		}
	}
	return cost, nil
}
