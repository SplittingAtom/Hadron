package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// EditLabels adds labels to a live ticket and removes others, and returns the
// labels it then has. The ticket's row is locked while the new list is worked
// out from the stored one, so two edits at once both take effect, whichever
// comes first. Labels the ticket had keep their order and new ones follow in
// the order given. A call that changes nothing writes nothing.
//
// found is false when the project has no such live ticket.
func (r *TicketRepo) EditLabels(ctx context.Context, projectID, ticketID uuid.UUID, add, remove []string) (labels []string, found bool, err error) {
	if add == nil {
		add = []string{}
	}
	if remove == nil {
		remove = []string{}
	}

	var raw []byte
	err = r.pool.QueryRow(ctx,
		`WITH cur AS (
			SELECT id, CASE WHEN jsonb_typeof(labels) = 'array' THEN labels ELSE '[]'::jsonb END AS old
			FROM tickets
			WHERE id = $1 AND project_id = $2 AND deleted_at IS NULL
			FOR NO KEY UPDATE
		), next AS (
			SELECT cur.id, cur.old, (
				SELECT COALESCE(jsonb_agg(label ORDER BY pos), '[]'::jsonb)
				FROM (
					SELECT label, MIN(pos) AS pos
					FROM (
						SELECT e.label, e.pos
						FROM jsonb_array_elements_text(cur.old) WITH ORDINALITY AS e(label, pos)
						UNION ALL
						SELECT a.label, 1000000 + a.pos
						FROM unnest($3::text[]) WITH ORDINALITY AS a(label, pos)
					) candidates
					WHERE label <> ALL($4::text[])
					GROUP BY label
				) kept
			) AS new
			FROM cur
		), changed AS (
			UPDATE tickets t SET labels = next.new
			FROM next
			WHERE t.id = next.id AND next.new <> next.old
		)
		SELECT new FROM next`,
		ticketID, projectID, add, remove,
	).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	labels = []string{}
	if err := json.Unmarshal(raw, &labels); err != nil {
		return nil, false, err
	}
	return labels, true, nil
}
