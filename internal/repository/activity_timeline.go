package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// This file reads what the activity feed's timeline is made of besides the
// tickets' log entries: milestone events, run starts and ends, and the lane
// log entries worth a person's attention; and what the feed flags as it
// stands now, the stale lanes and the overdue runs. Each read is one query
// across projects, newest first, cut to a limit. projects narrows a read to
// the slugs given, as RecentEvents is narrowed.

// ProjectFilter narrows a read across projects to some of them. The zero value
// reads every project; On with no slugs reads none.
type ProjectFilter struct {
	On    bool
	Slugs []string
	// Archived asks a list of projects for the archived ones. The feed never
	// has them.
	Archived bool
}

// slugs is the filter's list as a query argument, never NULL.
func (f ProjectFilter) slugs() []string {
	if f.Slugs == nil {
		return []string{}
	}
	return f.Slugs
}

// TimelineLogs returns the newest log entries that do not mirror a milestone
// event: the timeline has the events themselves.
func (r *ActivityRepo) TimelineLogs(ctx context.Context, limit int, f ProjectFilter) ([]models.ActivityEvent, error) {
	return r.recentEvents(ctx, limit, f.On, f.slugs(), true)
}

// TimelineMilestone is a milestone event as the timeline shows it: the row,
// with everything but its wording, and the event the wording is made from.
type TimelineMilestone struct {
	Item  models.ActivityItem
	Event models.TicketEvent
}

// laneDisplaySQL and waveDisplaySQL build display ids from rows p of
// projects, l of lanes and w of waves, ” when the lane or wave is missing.
const (
	laneDisplaySQL = `COALESCE(p.code || '-L' || l.number, '')`
	waveDisplaySQL = `COALESCE(p.code || '-L' || l.number || '-W' || w.seq, '')`
)

// activityRunColumns reads the run a timeline row is about from a row r of
// agent_runs that may be missing, with ro joined for its role's threshold.
// $1 is now.
const activityRunColumns = `r.id, COALESCE(r.role, ''), COALESCE(r.model, ''), COALESCE(r.label, ''), COALESCE(r.status, ''),
	r.started_at, r.ended_at,
	COALESCE(r.status = 'running' AND EXTRACT(EPOCH FROM ($1::timestamptz - r.started_at)) > ro.overdue_s, FALSE)`

// activityRun is what activityRunColumns scans into.
type activityRun struct {
	id        *uuid.UUID
	role      string
	model     string
	label     string
	status    string
	startedAt *time.Time
	endedAt   *time.Time
	overdue   bool
}

func (a *activityRun) dest() []any {
	return []any{&a.id, &a.role, &a.model, &a.label, &a.status, &a.startedAt, &a.endedAt, &a.overdue}
}

// view is the run for the API, nil when the row had none.
func (a *activityRun) view(now time.Time) *models.ActivityRun {
	if a.id == nil || a.startedAt == nil {
		return nil
	}
	end := now
	if a.endedAt != nil {
		end = *a.endedAt
	}
	seconds := int64(end.Sub(*a.startedAt) / time.Second)
	if seconds < 0 {
		seconds = 0
	}
	return &models.ActivityRun{
		ID: *a.id, Role: models.RunRole(a.role), Model: a.model, Label: a.label, Status: models.RunStatus(a.status),
		StartedAt: *a.startedAt, EndedAt: a.endedAt, DurationSeconds: seconds, Overdue: a.overdue,
	}
}

// overdueArgs are each project's overdue threshold per role, as three arrays
// to unnest: roCTE reads them as $2 to $4.
func overdueArgs(thresholds []models.HealthThresholds) (ids []uuid.UUID, roles []string, seconds []float64) {
	ids, roles, seconds = []uuid.UUID{}, []string{}, []float64{}
	for _, th := range thresholds {
		for _, role := range models.RunRoles {
			ids = append(ids, th.ProjectID)
			roles = append(roles, string(role))
			seconds = append(seconds, th.RunOverdue[role].Seconds())
		}
	}
	return ids, roles, seconds
}

const roCTE = `ro AS (SELECT * FROM unnest($2::uuid[], $3::text[], $4::float8[]) AS t(project_id, role, overdue_s))`

// TimelineMilestones returns the newest milestone events, by when the server
// stored them, each with its ticket, its lane and wave, and the run that
// reported it. Events of deleted tickets are left out.
func (r *ActivityRepo) TimelineMilestones(ctx context.Context, thresholds []models.HealthThresholds, limit int, f ProjectFilter, now time.Time) ([]TimelineMilestone, error) {
	ids, roles, seconds := overdueArgs(thresholds)
	rows, err := r.pool.Query(ctx, `WITH `+roCTE+`
		SELECT e.id, e.type, e.data, e.occurred_at, e.created_at,
		       t.id, COALESCE(t.display_id, ''), t.title, t.status::text, p.slug, p.name,
		       `+laneDisplaySQL+`, COALESCE(l.name, ''), `+waveDisplaySQL+`,
		       `+activityRunColumns+`
		  FROM ticket_events e
		  JOIN tickets t ON t.id = e.ticket_id AND t.deleted_at IS NULL
		  JOIN projects p ON p.id = t.project_id
		  LEFT JOIN lanes l ON l.id = e.lane_id
		  LEFT JOIN waves w ON w.id = e.wave_id
		  LEFT JOIN agent_runs r ON r.id = e.run_id
		  LEFT JOIN ro ON ro.project_id = r.project_id AND ro.role = r.role
		 WHERE p.archived_at IS NULL AND (NOT $5::boolean OR p.slug = ANY($6))
		 ORDER BY e.created_at DESC, e.id
		 LIMIT $7`, now, ids, roles, seconds, f.On, f.slugs(), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (TimelineMilestone, error) {
		var (
			m        TimelineMilestone
			data     []byte
			ticketID uuid.UUID
			run      activityRun
		)
		it := &m.Item
		dest := append([]any{&m.Event.ID, &m.Event.Type, &data, &m.Event.OccurredAt, &it.At,
			&ticketID, &it.TicketDisplayID, &it.TicketTitle, &it.TicketStatus, &it.ProjectSlug, &it.ProjectName,
			&it.LaneDisplayID, &it.LaneName, &it.WaveDisplayID}, run.dest()...)
		if err := row.Scan(dest...); err != nil {
			return m, err
		}
		if err := json.Unmarshal(data, &m.Event.Data); err != nil {
			return m, err
		}
		it.ID = string(models.ActivityKindMilestone) + ":" + m.Event.ID.String()
		it.Kind, it.Event = models.ActivityKindMilestone, string(m.Event.Type)
		it.TicketID, it.Run = &ticketID, run.view(now)
		return m, nil
	})
}

// TimelineRuns returns the newest starts and ends of agent runs: a run that
// has ended is two rows, one at each time. A run on a deleted ticket is left
// out. Summary is left for the caller to word; Detail is the outcome of a
// run that ended.
func (r *ActivityRepo) TimelineRuns(ctx context.Context, thresholds []models.HealthThresholds, limit int, f ProjectFilter, now time.Time) ([]models.ActivityItem, error) {
	ids, roles, seconds := overdueArgs(thresholds)
	rows, err := r.pool.Query(ctx, `WITH `+roCTE+`
		SELECT x.kind, x.at, r.outcome,
		       t.id, COALESCE(t.display_id, ''), COALESCE(t.title, ''), COALESCE(t.status::text, ''), p.slug, p.name,
		       `+laneDisplaySQL+`, COALESCE(l.name, ''), `+waveDisplaySQL+`,
		       `+activityRunColumns+`
		  FROM agent_runs r
		 CROSS JOIN LATERAL (VALUES ('run_started', r.started_at), ('run_ended', r.ended_at)) AS x(kind, at)
		  JOIN projects p ON p.id = r.project_id
		  LEFT JOIN ro ON ro.project_id = r.project_id AND ro.role = r.role
		  LEFT JOIN tickets t ON t.id = r.ticket_id AND t.deleted_at IS NULL
		  LEFT JOIN lanes l ON l.id = r.lane_id
		  LEFT JOIN waves w ON w.id = r.wave_id
		 WHERE x.at IS NOT NULL AND (r.ticket_id IS NULL OR t.id IS NOT NULL)
		   AND p.archived_at IS NULL AND (NOT $5::boolean OR p.slug = ANY($6))
		 ORDER BY x.at DESC, r.id, x.kind
		 LIMIT $7`, now, ids, roles, seconds, f.On, f.slugs(), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.ActivityItem, error) {
		var (
			it       models.ActivityItem
			outcome  string
			ticketID *uuid.UUID
			run      activityRun
		)
		dest := append([]any{&it.Kind, &it.At, &outcome,
			&ticketID, &it.TicketDisplayID, &it.TicketTitle, &it.TicketStatus, &it.ProjectSlug, &it.ProjectName,
			&it.LaneDisplayID, &it.LaneName, &it.WaveDisplayID}, run.dest()...)
		if err := row.Scan(dest...); err != nil {
			return it, err
		}
		it.TicketID, it.Run = ticketID, run.view(now)
		it.ID = string(it.Kind) + ":" + it.Run.ID.String()
		it.Event = string(models.RunStatusRunning)
		if it.Kind == models.ActivityKindRunEnded {
			it.Event, it.Detail = string(it.Run.Status), outcome
		}
		return it, nil
	})
}

// TimelineLaneEntries returns the newest lane log entries the timeline
// shows: those of kind cap_exceeded, and those whose metadata.event is one of
// models.ActivityLaneEvents. Summary is the entry's message and Detail its
// reason.
func (r *ActivityRepo) TimelineLaneEntries(ctx context.Context, limit int, f ProjectFilter) ([]models.ActivityItem, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT g.id, g.at, g.kind, g.message, g.reason,
		       COALESCE(g.metadata->>'event', ''), COALESCE(g.metadata->>'actor', ''),
		       p.slug, p.name, `+laneDisplaySQL+`, l.name, `+waveDisplaySQL+`
		  FROM lane_log g
		  JOIN lanes l ON l.id = g.lane_id
		  JOIN projects p ON p.id = l.project_id
		  LEFT JOIN waves w ON w.id = g.wave_id
		 WHERE (g.kind = 'cap_exceeded' OR g.metadata->>'event' = ANY($1))
		   AND p.archived_at IS NULL AND (NOT $2::boolean OR p.slug = ANY($3))
		 ORDER BY g.at DESC, g.id
		 LIMIT $4`, models.ActivityLaneEvents, f.On, f.slugs(), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.ActivityItem, error) {
		it := models.ActivityItem{Kind: models.ActivityKindLane}
		var id uuid.UUID
		var kind models.LaneLogKind
		if err := row.Scan(&id, &it.At, &kind, &it.Summary, &it.Detail, &it.Event, &it.Actor,
			&it.ProjectSlug, &it.ProjectName, &it.LaneDisplayID, &it.LaneName, &it.WaveDisplayID); err != nil {
			return it, err
		}
		it.ID = string(models.ActivityKindLane) + ":" + id.String()
		if kind == models.LaneLogKindCapExceeded {
			it.Event = string(models.LaneLogKindCapExceeded)
		}
		return it, nil
	})
}

// StaleLanes returns the active lanes nobody has written to for longer than
// their project's lane_stale_minutes, the longest silent first (a lane never
// written to before any other), at now.
func (r *ActivityRepo) StaleLanes(ctx context.Context, thresholds []models.HealthThresholds, f ProjectFilter, now time.Time) ([]models.ActivityStaleLane, error) {
	args := append(thresholdArgs(thresholds, now), f.On, f.slugs())
	rows, err := r.pool.Query(ctx, `WITH `+thresholdsCTE+`
		SELECT p.slug, p.name, `+laneDisplaySQL+`, l.name, l.coordinator, l.last_heartbeat_at,
		       CASE WHEN l.last_heartbeat_at IS NOT NULL
		            THEN GREATEST(FLOOR(EXTRACT(EPOCH FROM ($6::timestamptz - l.last_heartbeat_at))), 0)::bigint END,
		       th.stale_s::bigint
		  FROM lanes l
		  JOIN th ON th.project_id = l.project_id
		  JOIN projects p ON p.id = l.project_id
		 WHERE `+isStaleSQL+` AND p.archived_at IS NULL AND (NOT $7::boolean OR p.slug = ANY($8))
		 ORDER BY l.last_heartbeat_at NULLS FIRST, p.slug, l.number`, args...)
	if err != nil {
		return nil, err
	}
	lanes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.ActivityStaleLane, error) {
		var l models.ActivityStaleLane
		err := row.Scan(&l.ProjectSlug, &l.ProjectName, &l.DisplayID, &l.Name, &l.Coordinator,
			&l.LastHeartbeatAt, &l.HeartbeatAgeSeconds, &l.StaleAfterSeconds)
		return l, err
	})
	if lanes == nil {
		lanes = []models.ActivityStaleLane{}
	}
	return lanes, err
}

// OverdueRuns returns the runs that have been running for longer than their
// project allows their role, the longest running first, at now. A run on a
// deleted ticket is left out.
func (r *ActivityRepo) OverdueRuns(ctx context.Context, thresholds []models.HealthThresholds, f ProjectFilter, now time.Time) ([]models.ActivityOverdueRun, error) {
	args := append(thresholdArgs(thresholds, now), f.On, f.slugs())
	rows, err := r.pool.Query(ctx, `WITH `+thresholdsCTE+`
		SELECT p.slug, p.name, r.id, r.role, r.model, r.label, `+laneDisplaySQL+`,
		       COALESCE(t.display_id, ''), COALESCE(t.title, ''), r.started_at,
		       FLOOR(EXTRACT(EPOCH FROM ($6::timestamptz - r.started_at)))::bigint, ro.overdue_s::bigint
		  FROM agent_runs r
		  JOIN ro ON ro.project_id = r.project_id AND ro.role = r.role
		  JOIN projects p ON p.id = r.project_id
		  LEFT JOIN lanes l ON l.id = r.lane_id
		  LEFT JOIN tickets t ON t.id = r.ticket_id AND t.deleted_at IS NULL
		 WHERE `+isOverdueSQL+` AND (r.ticket_id IS NULL OR t.id IS NOT NULL)
		   AND p.archived_at IS NULL AND (NOT $7::boolean OR p.slug = ANY($8))
		 ORDER BY r.started_at, r.id`, args...)
	if err != nil {
		return nil, err
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.ActivityOverdueRun, error) {
		var o models.ActivityOverdueRun
		err := row.Scan(&o.ProjectSlug, &o.ProjectName, &o.ID, &o.Role, &o.Model, &o.Label, &o.LaneDisplayID,
			&o.TicketDisplayID, &o.TicketTitle, &o.StartedAt, &o.RunningSeconds, &o.OverdueAfterSeconds)
		o.OverdueBySeconds = o.RunningSeconds - o.OverdueAfterSeconds
		return o, err
	})
	if runs == nil {
		runs = []models.ActivityOverdueRun{}
	}
	return runs, err
}
