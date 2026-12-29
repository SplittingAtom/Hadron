package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// thresholdsCTE is the two CTEs every health query starts with: th, each
// project's stale threshold, and ro, each project's overdue threshold per
// role, both in seconds. They are $1 to $5, built by thresholdArgs from the
// projects' settings, so that the defaults are stated once, in the models. A
// query that joins them sees only the projects it was given thresholds for.
// $6 is now.
const thresholdsCTE = `th AS (SELECT * FROM unnest($1::uuid[], $2::float8[]) AS t(project_id, stale_s)),
	ro AS (SELECT * FROM unnest($3::uuid[], $4::text[], $5::float8[]) AS t(project_id, role, overdue_s))`

// isStaleSQL and isOverdueSQL are models.Lane.SetHealth and
// models.AgentRun.IsOverdue over rows l of lanes and r of agent_runs, with
// th and ro joined. TestLaneStale and TestRunOverdue read each state both
// ways, on each side of each threshold, and fail when they disagree.
const (
	isStaleSQL = `(l.status = 'active' AND (l.last_heartbeat_at IS NULL
		OR EXTRACT(EPOCH FROM ($6::timestamptz - l.last_heartbeat_at)) > th.stale_s))`
	isOverdueSQL = `(r.status = 'running' AND EXTRACT(EPOCH FROM ($6::timestamptz - r.started_at)) > ro.overdue_s)`
)

func thresholdArgs(thresholds []models.HealthThresholds, now time.Time) []any {
	ids, stale := []uuid.UUID{}, []float64{}
	roleIDs, roles, overdue := []uuid.UUID{}, []string{}, []float64{}
	for _, th := range thresholds {
		ids = append(ids, th.ProjectID)
		stale = append(stale, th.LaneStale.Seconds())
		for _, role := range models.RunRoles {
			roleIDs = append(roleIDs, th.ProjectID)
			roles = append(roles, string(role))
			overdue = append(overdue, th.RunOverdue[role].Seconds())
		}
	}
	return []any{ids, stale, roleIDs, roles, overdue, now}
}

// LaneHealthFilter selects the lanes LaneHealth returns, among those of the
// projects it has thresholds for.
type LaneHealthFilter struct {
	// LaneID selects one lane, whatever its status.
	LaneID *uuid.UUID
	// ClosedSince adds the lanes closed or abandoned at or after it to the
	// lanes that are planned, active or at their gate.
	ClosedSince *time.Time
}

// LaneHealth returns each lane's state at now: stale or not, the age of its
// heartbeat, its running and overdue runs against its cap, and its ticket
// counts. One query, whatever the number of lanes and projects; lanes come
// in project slug order, then number order.
func (r *TelemetryRepo) LaneHealth(ctx context.Context, thresholds []models.HealthThresholds, f LaneHealthFilter, now time.Time) ([]models.LaneHealth, error) {
	args := append(thresholdArgs(thresholds, now), f.LaneID, f.ClosedSince)
	rows, err := r.pool.Query(ctx, `WITH `+thresholdsCTE+`,
		picked AS (
			SELECT l.*, th.stale_s FROM lanes l JOIN th ON th.project_id = l.project_id
			 WHERE CASE WHEN $7::uuid IS NOT NULL THEN l.id = $7
			            ELSE l.status IN ('planned', 'active', 'at_gate')
			                 OR ($8::timestamptz IS NOT NULL AND l.closed_at >= $8) END),
		run AS (
			SELECT r.lane_id, COUNT(*) AS running, COUNT(*) FILTER (WHERE `+isOverdueSQL+`) AS overdue
			  FROM agent_runs r
			  JOIN picked l ON l.id = r.lane_id
			  JOIN ro ON ro.project_id = r.project_id AND ro.role = r.role
			 WHERE r.status = 'running'
			 GROUP BY r.lane_id),
		tk AS (
			SELECT w.lane_id, COUNT(DISTINCT t.id) AS total,
			       COUNT(DISTINCT t.id) FILTER (WHERE t.status = 'done') AS done,
			       COUNT(DISTINCT t.id) FILTER (WHERE t.status = 'cancelled') AS cancelled
			  FROM waves w
			  JOIN picked l ON l.id = w.lane_id
			  JOIN wave_tickets wt ON wt.wave_id = w.id
			  JOIN tickets t ON t.id = wt.ticket_id
			 WHERE w.status <> 'cancelled' AND t.deleted_at IS NULL
			 GROUP BY w.lane_id)
		SELECT l.id, l.project_id, p.slug, COALESCE(p.code, '') || '-L' || l.number, l.name, l.status, l.agent_cap,
		       (l.status = 'active' AND (l.last_heartbeat_at IS NULL
		           OR EXTRACT(EPOCH FROM ($6::timestamptz - l.last_heartbeat_at)) > l.stale_s)),
		       l.last_heartbeat_at,
		       CASE WHEN l.last_heartbeat_at IS NOT NULL
		            THEN GREATEST(FLOOR(EXTRACT(EPOCH FROM ($6::timestamptz - l.last_heartbeat_at))), 0)::bigint END,
		       COALESCE(run.running, 0), COALESCE(run.overdue, 0),
		       COALESCE(tk.total, 0), COALESCE(tk.done, 0), COALESCE(tk.cancelled, 0)
		  FROM picked l
		  JOIN projects p ON p.id = l.project_id
		  LEFT JOIN run ON run.lane_id = l.id
		  LEFT JOIN tk ON tk.lane_id = l.id
		 ORDER BY p.slug, l.number`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.LaneHealth, error) {
		var h models.LaneHealth
		err := row.Scan(&h.LaneID, &h.ProjectID, &h.ProjectSlug, &h.DisplayID, &h.Name, &h.Status, &h.AgentCap,
			&h.Stale, &h.LastHeartbeatAt, &h.HeartbeatAgeSeconds,
			&h.RunningRuns, &h.OverdueRuns, &h.Tickets, &h.Done, &h.Cancelled)
		if h.LastHeartbeatAt != nil {
			at := h.LastHeartbeatAt.UTC()
			h.LastHeartbeatAt = &at
		}
		return h, err
	})
}

// OverdueRuns lists the overdue runs of the projects it has thresholds for,
// longest running first: those of one lane, or with a nil laneID all of
// them, runs outside a lane included.
func (r *TelemetryRepo) OverdueRuns(ctx context.Context, thresholds []models.HealthThresholds, laneID *uuid.UUID, now time.Time) ([]models.OverdueRun, error) {
	args := append(thresholdArgs(thresholds, now), laneID)
	rows, err := r.pool.Query(ctx, `WITH `+thresholdsCTE+`
		SELECT r.id, r.role, r.model, r.label,
		       COALESCE(p.code || '-L' || l.number, ''), COALESCE(t.display_id, ''), r.started_at,
		       FLOOR(EXTRACT(EPOCH FROM ($6::timestamptz - r.started_at)))::bigint, ro.overdue_s::bigint
		  FROM agent_runs r
		  JOIN ro ON ro.project_id = r.project_id AND ro.role = r.role
		  JOIN th ON th.project_id = r.project_id
		  JOIN projects p ON p.id = r.project_id
		  LEFT JOIN lanes l ON l.id = r.lane_id
		  LEFT JOIN tickets t ON t.id = r.ticket_id
		 WHERE `+isOverdueSQL+` AND ($7::uuid IS NULL OR r.lane_id = $7)
		 ORDER BY r.started_at, r.id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.OverdueRun, error) {
		var o models.OverdueRun
		err := row.Scan(&o.ID, &o.Role, &o.Model, &o.Label, &o.LaneDisplayID, &o.TicketDisplayID, &o.StartedAt,
			&o.RunningSeconds, &o.OverdueAfterSeconds)
		o.StartedAt = o.StartedAt.UTC()
		return o, err
	})
}

// ProjectHealth counts, for each project it has thresholds for, its lanes by
// status, its stale lanes, its running and overdue runs, its gates awaiting
// the owner and its open decisions, at now. One query, one row per project,
// in slug order.
func (r *TelemetryRepo) ProjectHealth(ctx context.Context, thresholds []models.HealthThresholds, now time.Time) ([]models.ProjectHealth, error) {
	rows, err := r.pool.Query(ctx, `WITH `+thresholdsCTE+`
		SELECT p.id, p.slug,
		       COALESCE((SELECT jsonb_object_agg(x.status, x.n)
		                   FROM (SELECT l.status, COUNT(*) AS n FROM lanes l WHERE l.project_id = p.id GROUP BY l.status) x), '{}'),
		       (SELECT COUNT(*) FROM lanes l WHERE l.project_id = p.id AND `+isStaleSQL+`),
		       (SELECT COUNT(*) FROM agent_runs r WHERE r.project_id = p.id AND r.status = 'running'),
		       (SELECT COUNT(*) FROM agent_runs r JOIN ro ON ro.project_id = r.project_id AND ro.role = r.role
		         WHERE r.project_id = p.id AND `+isOverdueSQL+`),
		       (SELECT COUNT(*) FROM gates g WHERE g.project_id = p.id AND g.status = 'submitted'),
		       (SELECT COUNT(*) FROM decisions d
		         WHERE d.project_id = p.id AND d.chosen IS NULL AND d.superseded_at IS NULL)
		  FROM projects p JOIN th ON th.project_id = p.id
		 ORDER BY p.slug`, thresholdArgs(thresholds, now)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.ProjectHealth, error) {
		h := models.ProjectHealth{LanesByStatus: map[models.LaneStatus]int{}}
		var byStatus []byte
		if err := row.Scan(&h.ProjectID, &h.ProjectSlug, &byStatus, &h.StaleLanes, &h.RunningRuns, &h.OverdueRuns,
			&h.GatesAwaitingOwner, &h.OpenDecisions); err != nil {
			return h, err
		}
		if err := json.Unmarshal(byStatus, &h.LanesByStatus); err != nil {
			return h, err
		}
		for _, status := range models.LaneStatuses {
			h.LanesByStatus[status] += 0
		}
		return h, nil
	})
}

// LaneAttention counts one lane's submitted gates and its open decisions.
func (r *TelemetryRepo) LaneAttention(ctx context.Context, laneID uuid.UUID) (gatesAwaitingOwner, openDecisions int, err error) {
	err = r.pool.QueryRow(ctx,
		`SELECT (SELECT COUNT(*) FROM gates g WHERE g.lane_id = $1 AND g.status = 'submitted'),
		        (SELECT COUNT(*) FROM decisions d
		          WHERE d.lane_id = $1 AND d.chosen IS NULL AND d.superseded_at IS NULL)`, laneID,
	).Scan(&gatesAwaitingOwner, &openDecisions)
	return gatesAwaitingOwner, openDecisions, err
}

// AllThresholds reads the stale and overdue thresholds of every project that
// is not archived.
func (r *TelemetryRepo) AllThresholds(ctx context.Context) ([]models.HealthThresholds, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, settings FROM projects WHERE archived_at IS NULL ORDER BY slug`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.HealthThresholds, error) {
		p := &models.Project{}
		var stored []byte
		if err := row.Scan(&p.ID, &stored); err != nil {
			return models.HealthThresholds{}, err
		}
		// Settings that cannot be read leave the project on the defaults: a
		// scrape of every project does not fail for one of them.
		p.Settings, _ = models.ParseStoredProjectSettings(stored)
		return models.HealthThresholdsOf(p), nil
	})
}

// Scrape reads every project's figures for one read of /metrics, at now, in
// seven queries however many projects, lanes and tickets there are. The
// stage durations are those of the intervals that ended within stageWindow
// before now.
//
// No figure carries a ticket id or free text: a lane is named by its display
// id, an event by its type and its result, verdict or reason. A run's model
// is whatever the client sent as model.
func (r *TelemetryRepo) Scrape(ctx context.Context, now time.Time, stageWindow time.Duration) (*models.TelemetryScrape, error) {
	thresholds, err := r.AllThresholds(ctx)
	if err != nil {
		return nil, err
	}
	s := &models.TelemetryScrape{}
	if s.Projects, err = r.ProjectHealth(ctx, thresholds, now); err != nil {
		return nil, err
	}
	if s.Lanes, err = r.LaneHealth(ctx, thresholds, LaneHealthFilter{}, now); err != nil {
		return nil, err
	}

	rows, err := r.pool.Query(ctx, `WITH `+thresholdsCTE+`
		SELECT p.slug, COALESCE(p.code || '-L' || l.number, ''), r.role,
		       COUNT(*), COUNT(*) FILTER (WHERE `+isOverdueSQL+`)
		  FROM agent_runs r
		  JOIN ro ON ro.project_id = r.project_id AND ro.role = r.role
		  JOIN projects p ON p.id = r.project_id
		  LEFT JOIN lanes l ON l.id = r.lane_id
		 WHERE r.status = 'running'
		 GROUP BY 1, 2, 3 ORDER BY 1, 2, 3`, thresholdArgs(thresholds, now)...)
	if err != nil {
		return nil, err
	}
	if s.Runs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.RunningCount, error) {
		var c models.RunningCount
		err := row.Scan(&c.ProjectSlug, &c.LaneDisplayID, &c.Role, &c.Running, &c.Overdue)
		return c, err
	}); err != nil {
		return nil, err
	}

	rows, err = r.pool.Query(ctx,
		`SELECT p.slug, r.role, r.model, r.estimated, COUNT(*),
		        COALESCE(SUM(r.tokens_in), 0)::bigint, COALESCE(SUM(r.tokens_out), 0)::bigint,
		        COALESCE(SUM(r.dollars), 0)::float8
		   FROM agent_runs r JOIN projects p ON p.id = r.project_id AND p.archived_at IS NULL
		  GROUP BY 1, 2, 3, 4 ORDER BY 1, 2, 3, 4`)
	if err != nil {
		return nil, err
	}
	if s.RunTotals, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.RunTotal, error) {
		var t models.RunTotal
		err := row.Scan(&t.ProjectSlug, &t.Role, &t.Model, &t.Estimated, &t.Runs, &t.TokensIn, &t.TokensOut, &t.Dollars)
		return t, err
	}); err != nil {
		return nil, err
	}

	// The result of an event is read only from the fields that hold one of a
	// closed list of values. A fix round's reason is free text and is not.
	rows, err = r.pool.Query(ctx,
		`SELECT p.slug, e.type,
		        COALESCE(CASE e.type WHEN 'ci' THEN e.data->>'result'
		                             WHEN 'review' THEN e.data->>'verdict'
		                             WHEN 'merge_dropped' THEN e.data->>'reason' END, ''),
		        COUNT(*)
		   FROM ticket_events e
		   JOIN tickets t ON t.id = e.ticket_id
		   JOIN projects p ON p.id = t.project_id AND p.archived_at IS NULL
		  GROUP BY 1, 2, 3 ORDER BY 1, 2, 3`)
	if err != nil {
		return nil, err
	}
	if s.Events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.EventCount, error) {
		var c models.EventCount
		err := row.Scan(&c.ProjectSlug, &c.Type, &c.Result, &c.Count)
		return c, err
	}); err != nil {
		return nil, err
	}

	stages, err := r.stageRows(ctx, `
		SELECT p.slug AS grp, t.id, t.started_at
		  FROM tickets t JOIN projects p ON p.id = t.project_id
		 WHERE t.deleted_at IS NULL
		   AND t.id IN (SELECT e.ticket_id FROM ticket_events e WHERE e.occurred_at >= $1)`,
		now.Add(-stageWindow), now)
	if err != nil {
		return nil, err
	}
	s.Stages = make([]models.ProjectStageDuration, 0, len(stages))
	for _, project := range s.Projects {
		for _, stage := range models.TelemetryStages {
			for _, row := range stages {
				if row.group == project.ProjectSlug && row.Stage == stage {
					s.Stages = append(s.Stages, models.ProjectStageDuration{ProjectSlug: row.group, StageDuration: row.StageDuration})
				}
			}
		}
	}
	return s, nil
}
