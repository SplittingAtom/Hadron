package repository

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// AddCost adds a cost report to the ticket's running total and returns the new
// total. The ticket row is locked while it is read and written, so reports
// that arrive together are all counted. An unknown ticket gives pgx.ErrNoRows.
func (r *TicketRepo) AddCost(ctx context.Context, projectID, ticketID uuid.UUID, report models.ReportCostRequest) (*models.AgentCost, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var current []byte
	if err := tx.QueryRow(ctx,
		`SELECT cost FROM tickets WHERE id=$1 AND project_id=$2 FOR UPDATE`,
		ticketID, projectID,
	).Scan(&current); err != nil {
		return nil, err
	}

	cost := &models.AgentCost{}
	if len(current) > 0 {
		if err := json.Unmarshal(current, cost); err != nil {
			return nil, err
		}
	}
	cost.Add(report)

	updated, err := json.Marshal(cost)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE tickets SET cost=$1 WHERE id=$2 AND project_id=$3`,
		updated, ticketID, projectID,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return cost, nil
}
