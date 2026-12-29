package repository

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// ActivityRepo aggregates cross-project agent activity.
type ActivityRepo struct {
	pool db
}

func NewActivityRepo(pool *pgxpool.Pool) *ActivityRepo {
	return &ActivityRepo{pool: db{pool}}
}

var activeStatuses = []string{"assigned", "in_progress", "in_review"}

// RecentEvents returns the newest execution log entries across all projects,
// enriched with ticket and project context. When filtered is true, only events
// from the given project slugs are returned (an empty slug list yields none).
func (r *ActivityRepo) RecentEvents(ctx context.Context, limit int, filtered bool, slugs []string) ([]models.ActivityEvent, error) {
	return r.recentEvents(ctx, limit, filtered, slugs, false)
}

// recentEvents is RecentEvents; with skipMirrors it leaves out the entries
// that mirror a milestone event, for a reader that has the events themselves.
func (r *ActivityRepo) recentEvents(ctx context.Context, limit int, filtered bool, slugs []string, skipMirrors bool) ([]models.ActivityEvent, error) {
	base := `SELECT el.id, el.ticket_id, el.attempt, el.timestamp, el.event_type, el.message, el.metadata,
	        t.display_id, t.title, t.status, t.assigned_to,
	        p.slug, p.name
	 FROM execution_log el
	 JOIN tickets t ON t.id = el.ticket_id
	 JOIN projects p ON p.id = t.project_id
	 WHERE t.deleted_at IS NULL AND p.archived_at IS NULL`
	if skipMirrors {
		base += ` AND NOT (el.event_type = '` + models.MilestoneLogEventType + `' AND el.metadata ? 'event')`
	}

	var rows pgx.Rows
	var err error
	if filtered {
		rows, err = r.pool.Query(ctx, base+` AND p.slug = ANY($2) ORDER BY el.timestamp DESC LIMIT $1`, limit, slugs)
	} else {
		rows, err = r.pool.Query(ctx, base+` ORDER BY el.timestamp DESC LIMIT $1`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := []models.ActivityEvent{}
	for rows.Next() {
		var e models.ActivityEvent
		var metadataJSON []byte
		if err := rows.Scan(&e.ID, &e.TicketID, &e.Attempt, &e.Timestamp, &e.EventType, &e.Message, &metadataJSON,
			&e.TicketDisplayID, &e.TicketTitle, &e.TicketStatus, &e.AssignedTo,
			&e.ProjectSlug, &e.ProjectName); err != nil {
			return nil, err
		}
		if len(metadataJSON) > 0 && string(metadataJSON) != "null" {
			_ = json.Unmarshal(metadataJSON, &e.Metadata)
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// RecentTickets returns the most recently updated tickets across all projects.
// When filtered is true, only tickets from the given project slugs are returned.
func (r *ActivityRepo) RecentTickets(ctx context.Context, limit int, filtered bool, slugs []string) ([]models.ActivityTicket, error) {
	base := `SELECT t.id, t.display_id, t.title, t.status, t.priority, t.ticket_type,
	        t.assigned_to, t.updated_at, t.cost, p.slug, p.name
	 FROM tickets t
	 JOIN projects p ON p.id = t.project_id
	 WHERE t.deleted_at IS NULL AND p.archived_at IS NULL`

	var rows pgx.Rows
	var err error
	if filtered {
		rows, err = r.pool.Query(ctx, base+` AND p.slug = ANY($2) ORDER BY t.updated_at DESC LIMIT $1`, limit, slugs)
	} else {
		rows, err = r.pool.Query(ctx, base+` ORDER BY t.updated_at DESC LIMIT $1`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tickets := []models.ActivityTicket{}
	for rows.Next() {
		var t models.ActivityTicket
		var costJSON []byte
		if err := rows.Scan(&t.ID, &t.DisplayID, &t.Title, &t.Status, &t.Priority, &t.TicketType,
			&t.AssignedTo, &t.UpdatedAt, &costJSON, &t.ProjectSlug, &t.ProjectName); err != nil {
			return nil, err
		}
		if len(costJSON) > 0 && string(costJSON) != "null" {
			t.Cost = &models.AgentCost{}
			_ = json.Unmarshal(costJSON, t.Cost)
		}
		tickets = append(tickets, t)
	}
	return tickets, rows.Err()
}

// ActiveAgents returns agents that currently hold tickets in an active state,
// grouped per project, most recently active first. When filtered is true, only
// agents in the given projects are returned.
func (r *ActivityRepo) ActiveAgents(ctx context.Context, filtered bool, slugs []string) ([]models.ActiveAgent, error) {
	base := `SELECT t.assigned_to, p.slug, p.name, COUNT(*), MAX(t.updated_at)
	 FROM tickets t
	 JOIN projects p ON p.id = t.project_id
	 WHERE t.deleted_at IS NULL AND p.archived_at IS NULL AND t.assigned_to IS NOT NULL AND t.status = ANY($1)`
	const tail = `
	 GROUP BY t.assigned_to, p.slug, p.name
	 ORDER BY MAX(t.updated_at) DESC`

	var rows pgx.Rows
	var err error
	if filtered {
		rows, err = r.pool.Query(ctx, base+` AND p.slug = ANY($2)`+tail, activeStatuses, slugs)
	} else {
		rows, err = r.pool.Query(ctx, base+tail, activeStatuses)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	agents := []models.ActiveAgent{}
	for rows.Next() {
		var a models.ActiveAgent
		if err := rows.Scan(&a.Name, &a.ProjectSlug, &a.ProjectName, &a.ActiveTickets, &a.LastActivity); err != nil {
			return nil, err
		}
		agents = append(agents, a)
	}
	return agents, rows.Err()
}
