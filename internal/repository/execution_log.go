package repository

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

type ExecutionLogRepo struct {
	pool *pgxpool.Pool
}

func NewExecutionLogRepo(pool *pgxpool.Pool) *ExecutionLogRepo {
	return &ExecutionLogRepo{pool: pool}
}

func (r *ExecutionLogRepo) Append(ctx context.Context, entry *models.ExecutionLogEntry) error {
	metadataJSON, _ := json.Marshal(entry.Metadata)

	return r.pool.QueryRow(ctx,
		`INSERT INTO execution_log (ticket_id, attempt, event_type, message, metadata)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, timestamp`,
		entry.TicketID, entry.Attempt, entry.EventType, entry.Message, metadataJSON,
	).Scan(&entry.ID, &entry.Timestamp)
}

func (r *ExecutionLogRepo) ListByTicket(ctx context.Context, ticketID uuid.UUID, params models.PaginationParams) ([]models.ExecutionLogEntry, int, error) {
	var total int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM execution_log WHERE ticket_id = $1`, ticketID).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx,
		`SELECT id, ticket_id, attempt, timestamp, event_type, message, metadata
		 FROM execution_log WHERE ticket_id = $1 ORDER BY timestamp DESC LIMIT $2 OFFSET $3`,
		ticketID, params.PerPage, params.Offset(),
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var entries []models.ExecutionLogEntry
	for rows.Next() {
		var e models.ExecutionLogEntry
		var metadataJSON []byte
		if err := rows.Scan(&e.ID, &e.TicketID, &e.Attempt, &e.Timestamp, &e.EventType, &e.Message, &metadataJSON); err != nil {
			return nil, 0, err
		}
		if len(metadataJSON) > 0 {
			_ = json.Unmarshal(metadataJSON, &e.Metadata)
		}
		entries = append(entries, e)
	}

	return entries, total, nil
}
