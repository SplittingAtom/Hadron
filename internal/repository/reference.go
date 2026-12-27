package repository

import (
	"context"

	"github.com/google/uuid"

	"github.com/splittingatom/hadron/internal/models"
)

// ResolveReferences looks up the project's tickets with the given display
// ids, in one query, and returns the ones that exist keyed by display id. A
// deleted ticket is returned and marked as such. Tickets of other projects
// are never returned.
func (r *TicketRepo) ResolveReferences(ctx context.Context, projectID uuid.UUID, displayIDs []string) (map[string]models.TicketReference, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT display_id, id, title, status, deleted_at IS NOT NULL
		 FROM tickets WHERE project_id = $1 AND display_id = ANY($2)`,
		projectID, displayIDs,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	found := make(map[string]models.TicketReference, len(displayIDs))
	for rows.Next() {
		var ref models.TicketReference
		if err := rows.Scan(&ref.DisplayID, &ref.TicketID, &ref.Title, &ref.Status, &ref.Deleted); err != nil {
			return nil, err
		}
		found[ref.DisplayID] = ref
	}
	return found, rows.Err()
}
