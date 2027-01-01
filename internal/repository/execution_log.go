package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

type ExecutionLogRepo struct {
	pool db
}

func NewExecutionLogRepo(pool *pgxpool.Pool) *ExecutionLogRepo {
	return &ExecutionLogRepo{pool: db{pool}}
}

// Append writes an entry. One that names no kind is info, which is what every
// entry Hadron writes for itself (claimed, completed, cancelled) is.
func (r *ExecutionLogRepo) Append(ctx context.Context, entry *models.ExecutionLogEntry) error {
	metadataJSON, _ := json.Marshal(entry.Metadata)
	if entry.Kind == "" {
		entry.Kind = models.LogKindInfo
	}

	return r.pool.QueryRow(ctx,
		`INSERT INTO execution_log (ticket_id, attempt, event_type, kind, message, metadata, person_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING id, timestamp`,
		entry.TicketID, entry.Attempt, entry.EventType, entry.Kind, entry.Message, metadataJSON, models.PersonID(ctx),
	).Scan(&entry.ID, &entry.Timestamp)
}

// AppendOnce writes an entry unless the ticket's log already has one whose
// metadata holds value under key, and reports whether it wrote. It is how a
// job that runs again and again (the GitHub sync) leaves each of its notes
// once.
func (r *ExecutionLogRepo) AppendOnce(ctx context.Context, entry *models.ExecutionLogEntry, key, value string) (bool, error) {
	metadataJSON, err := json.Marshal(entry.Metadata)
	if err != nil {
		return false, err
	}
	if entry.Kind == "" {
		entry.Kind = models.LogKindInfo
	}
	err = r.pool.QueryRow(ctx,
		`INSERT INTO execution_log (ticket_id, attempt, event_type, kind, message, metadata, person_id)
		 SELECT $1, $2, $3, $4, $5, $6, $9::uuid
		  WHERE NOT EXISTS (SELECT 1 FROM execution_log WHERE ticket_id = $1 AND metadata->>($7::text) = $8::text)
		 RETURNING id, timestamp`,
		entry.TicketID, entry.Attempt, entry.EventType, entry.Kind, entry.Message, metadataJSON, key, value, models.PersonID(ctx),
	).Scan(&entry.ID, &entry.Timestamp)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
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
		 FROM execution_log `+where+` ORDER BY timestamp DESC, seq DESC LIMIT $3 OFFSET $4`,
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

	return entries, total, rows.Err()
}
