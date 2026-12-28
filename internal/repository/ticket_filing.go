package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// LockFiling holds the project's row until the caller's transaction ends, so
// that tickets filed at the same moment are looked for and created one after
// the other. Creating a ticket takes the same lock, for its number.
func (r *TicketRepo) LockFiling(ctx context.Context, projectID uuid.UUID) error {
	var one int
	return r.pool.QueryRow(ctx, `SELECT 1 FROM projects WHERE id = $1 FOR NO KEY UPDATE`, projectID).Scan(&one)
}

// titleMatchQuery is built by concatenation because of its % operator, which
// lets the trigram index find the candidates.
var titleMatchQuery = `SELECT ` + ticketColumns + `
	FROM tickets
	WHERE project_id = $1
	  AND deleted_at IS NULL
	  AND title % $2::text
	  AND similarity(title, $2::text) >= $3::float8
	ORDER BY similarity(title, $2::text) DESC, created_at DESC
	LIMIT $4`

// TitleMatches returns the tickets whose title is like the given one, the
// closest first: by the trigram similarity that ranks titles in Search, and
// at least min of it.
func (r *TicketRepo) TitleMatches(ctx context.Context, projectID uuid.UUID, title string, min float64, limit int) ([]models.Ticket, error) {
	rows, err := r.pool.Query(ctx, titleMatchQuery, projectID, title, min, limit)
	if err != nil {
		return nil, fmt.Errorf("find titles like it: %w", err)
	}
	defer rows.Close()
	tickets, err := scanTicketRows(rows)
	if err != nil {
		return nil, err
	}
	return tickets, rows.Err()
}
