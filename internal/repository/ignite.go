package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// ListReadyUnblocked returns the top ready tickets that have no unfinished
// blockers, in the order they are offered (readyOrder: the active wave's
// position, then priority, then age), plus the total count of such tickets.
func (r *TicketRepo) ListReadyUnblocked(ctx context.Context, projectID uuid.UUID, limit int) ([]models.Ticket, int, error) {
	where := "project_id = $1 AND deleted_at IS NULL AND status = 'ready' AND " + noOpenBlockersClause

	var total int
	if err := r.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM tickets WHERE %s`, where), projectID,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx,
		fmt.Sprintf(`SELECT %s FROM tickets %s WHERE %s ORDER BY %s LIMIT $2`,
			ticketColumns, activeWaveJoin, where, readyOrder),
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

// ListBlockedReady returns ready tickets that are waiting on unfinished
// blockers, the oldest first, up to limit, and how many there are in all.
func (r *TicketRepo) ListBlockedReady(ctx context.Context, projectID uuid.UUID, limit int) ([]BlockedTicket, int, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT t.id, COALESCE(t.display_id, ''), t.title,
			array_agg(COALESCE(blocker.display_id, LEFT(blocker.id::text, 8)) ORDER BY blocker.created_at),
			COUNT(*) OVER ()
		 FROM tickets t
		 JOIN ticket_dependencies d ON d.blocked_id = t.id
		 JOIN tickets blocker ON blocker.id = d.blocker_id AND `+openBlocker+`
		 WHERE t.project_id = $1 AND t.status = 'ready' AND t.deleted_at IS NULL
		 GROUP BY t.id, t.display_id, t.title
		 ORDER BY MIN(t.created_at)
		 LIMIT $2`,
		projectID, limit,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var blocked []BlockedTicket
	total := 0
	for rows.Next() {
		var b BlockedTicket
		if err := rows.Scan(&b.ID, &b.DisplayID, &b.Title, &b.BlockerRefs, &total); err != nil {
			return nil, 0, err
		}
		blocked = append(blocked, b)
	}
	return blocked, total, rows.Err()
}

// OpenBlockers returns what each of the tickets waits for: the references of
// its unfinished blockers, by ticket. A ticket that waits for nothing is not
// in the map.
func (r *TicketRepo) OpenBlockers(ctx context.Context, ticketIDs []uuid.UUID) (map[uuid.UUID][]string, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT d.blocked_id, array_agg(COALESCE(blocker.display_id, blocker.id::text) ORDER BY blocker.created_at)
		   FROM ticket_dependencies d JOIN tickets blocker ON blocker.id = d.blocker_id AND `+openBlocker+`
		  WHERE d.blocked_id = ANY($1) GROUP BY d.blocked_id`, ticketIDs)
	if err != nil {
		return nil, err
	}
	blockers := map[uuid.UUID][]string{}
	var id uuid.UUID
	var refs []string
	_, err = pgx.ForEachRow(rows, []any{&id, &refs}, func() error {
		blockers[id] = refs
		refs = nil
		return nil
	})
	return blockers, err
}

// LatestLogEntries returns the newest entry of each lane's log, by lane, in
// one query: its time, kind and message. A lane with an empty log has none.
func (r *LaneRepo) LatestLogEntries(ctx context.Context, laneIDs []uuid.UUID) (map[uuid.UUID]models.LaneLogEntry, error) {
	latest := map[uuid.UUID]models.LaneLogEntry{}
	if len(laneIDs) == 0 {
		return latest, nil
	}
	rows, err := r.pool.Query(ctx,
		`SELECT DISTINCT ON (lane_id) id, lane_id, at, kind, message
		   FROM lane_log WHERE lane_id = ANY($1)
		  ORDER BY lane_id, at DESC, seq DESC`, laneIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e models.LaneLogEntry
		if err := rows.Scan(&e.ID, &e.LaneID, &e.At, &e.Kind, &e.Message); err != nil {
			return nil, err
		}
		latest[e.LaneID] = e
	}
	return latest, rows.Err()
}

// RunSigns is what the server last heard of a run, each part nil when there
// is none: the newest milestone event that carries the run's id, the newest
// entry of its ticket's log written since the run started (whoever wrote
// it: a log entry names no run), and the run's last update when it has been
// updated since it was created.
type RunSigns struct {
	Event     *models.TicketEvent
	EventAt   *time.Time
	LogType   string
	LogAt     *time.Time
	UpdatedAt *time.Time
}

// LastSigns reads the RunSigns of each of the runs, by run, in one query. An
// event counts from when the server stored it, not from when it says it
// happened.
func (r *AgentRunRepo) LastSigns(ctx context.Context, runIDs []uuid.UUID) (map[uuid.UUID]RunSigns, error) {
	signs := map[uuid.UUID]RunSigns{}
	if len(runIDs) == 0 {
		return signs, nil
	}
	rows, err := r.pool.Query(ctx,
		`SELECT r.id, e.type, e.data, e.created_at, COALESCE(l.event_type, ''), l.timestamp,
		        CASE WHEN r.updated_at > r.created_at THEN r.updated_at END
		   FROM agent_runs r
		   LEFT JOIN LATERAL (
		        SELECT type, data, created_at FROM ticket_events
		         WHERE run_id = r.id ORDER BY created_at DESC LIMIT 1) e ON TRUE
		   LEFT JOIN LATERAL (
		        SELECT event_type, timestamp FROM execution_log
		         WHERE ticket_id = r.ticket_id AND timestamp >= r.started_at
		         ORDER BY timestamp DESC LIMIT 1) l ON TRUE
		  WHERE r.id = ANY($1)`, runIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id        uuid.UUID
			s         RunSigns
			eventType *string
			data      []byte
		)
		if err := rows.Scan(&id, &eventType, &data, &s.EventAt, &s.LogType, &s.LogAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		if eventType != nil {
			s.Event = &models.TicketEvent{Type: models.EventType(*eventType)}
			if err := json.Unmarshal(data, &s.Event.Data); err != nil {
				return nil, fmt.Errorf("event data of run %s: %w", id, err)
			}
		}
		signs[id] = s
	}
	return signs, rows.Err()
}
