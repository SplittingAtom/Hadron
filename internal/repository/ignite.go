package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// ListReadyUnblocked returns the top ready tickets that have no unfinished
// blockers, in priority order, plus the total count of such tickets.
func (r *TicketRepo) ListReadyUnblocked(ctx context.Context, projectID uuid.UUID, limit int) ([]models.Ticket, int, error) {
	where := "project_id = $1 AND deleted_at IS NULL AND status = 'ready' AND " + noOpenBlockersClause

	var total int
	if err := r.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM tickets WHERE %s`, where), projectID,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx,
		fmt.Sprintf(`SELECT %s FROM tickets WHERE %s
			ORDER BY CASE priority WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 END,
			created_at ASC LIMIT $2`, ticketColumns, where),
		projectID, limit,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	tickets, err := scanTicketRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return tickets, total, nil
}

// BlockedTicket is a ready ticket that cannot start yet, with the references
// of its unfinished blockers.
type BlockedTicket struct {
	ID          uuid.UUID
	DisplayID   string
	Title       string
	BlockerRefs []string
}

// ListBlockedReady returns ready tickets that are waiting on unfinished blockers.
func (r *TicketRepo) ListBlockedReady(ctx context.Context, projectID uuid.UUID, limit int) ([]BlockedTicket, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT t.id, COALESCE(t.display_id, ''), t.title,
			array_agg(COALESCE(b.display_id, LEFT(b.id::text, 8)) ORDER BY b.created_at)
		 FROM tickets t
		 JOIN ticket_dependencies d ON d.blocked_id = t.id
		 JOIN tickets b ON b.id = d.blocker_id AND b.status NOT IN ('done', 'cancelled') AND b.deleted_at IS NULL
		 WHERE t.project_id = $1 AND t.status = 'ready' AND t.deleted_at IS NULL
		 GROUP BY t.id, t.display_id, t.title
		 ORDER BY MIN(t.created_at)
		 LIMIT $2`,
		projectID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var blocked []BlockedTicket
	for rows.Next() {
		var b BlockedTicket
		if err := rows.Scan(&b.ID, &b.DisplayID, &b.Title, &b.BlockerRefs); err != nil {
			return nil, err
		}
		blocked = append(blocked, b)
	}
	return blocked, rows.Err()
}
