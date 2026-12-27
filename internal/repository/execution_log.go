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

// Append writes an entry. One that names no kind is info, which is what every
// entry Hadron writes for itself (claimed, completed, cancelled) is.
func (r *ExecutionLogRepo) Append(ctx context.Context, entry *models.ExecutionLogEntry) error {
	metadataJSON, _ := json.Marshal(entry.Metadata)
	if entry.Kind == "" {
		entry.Kind = models.LogKindInfo
	}

	return r.pool.QueryRow(ctx,
		`INSERT INTO execution_log (ticket_id, attempt, event_type, kind, message, metadata)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 RETURNING id, timestamp`,
		entry.TicketID, entry.Attempt, entry.EventType, entry.Kind, entry.Message, metadataJSON,
	).Scan(&entry.ID, &entry.Timestamp)
}

// ListByTicket returns a ticket's entries, newest first. With kinds it returns
// only the entries of those kinds, and the total counts only those.
func (r *ExecutionLogRepo) ListByTicket(ctx context.Context, ticketID uuid.UUID, kinds []models.LogKind, params models.PaginationParams) ([]models.ExecutionLogEntry, int, error) {
	// An empty array means no filter.
	filter := make([]string, len(kinds))
	for i, k := range kinds {
		filter[i] = string(k)
	}
	const where = `WHERE ticket_id = $1 AND (cardinality($2::text[]) = 0 OR kind = ANY($2::text[]))`

	var total int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM execution_log `+where, ticketID, filter).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx,
		`SELECT id, ticket_id, attempt, timestamp, event_type, kind, message, metadata
		 FROM execution_log `+where+` ORDER BY timestamp DESC LIMIT $3 OFFSET $4`,
		ticketID, filter, params.PerPage, params.Offset(),
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var entries []models.ExecutionLogEntry
	for rows.Next() {
		var e models.ExecutionLogEntry
		var metadataJSON []byte
		if err := rows.Scan(&e.ID, &e.TicketID, &e.Attempt, &e.Timestamp, &e.EventType, &e.Kind, &e.Message, &metadataJSON); err != nil {
			return nil, 0, err
		}
		if len(metadataJSON) > 0 {
			_ = json.Unmarshal(metadataJSON, &e.Metadata)
		}
		entries = append(entries, e)
	}

	return entries, total, nil
}
