package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// TelemetryRepo computes the telemetry of a lane or of a project. Every
// figure is aggregated in the database: a method reads the rows of its
// answer, never the tickets, events or runs behind them.
//
// What each figure means is said once, on the models (models.Telemetry) and
// in the API reference ("Telemetry"). The queries here follow those
// definitions; change them together.
type TelemetryRepo struct {
	pool *pgxpool.Pool
}

func NewTelemetryRepo(pool *pgxpool.Pool) *TelemetryRepo {
	return &TelemetryRepo{pool: pool}
}

// TelemetryScope says what a telemetry query covers: one lane, or a project
// over a window. From and To bound the two series, and Bucket is the time
// between their points.
type TelemetryScope struct {
	ProjectID uuid.UUID
	// Lane is the lane of a lane's telemetry, nil for the project's.
	Lane   *models.Lane
	From   time.Time
	To     time.Time
	Bucket time.Duration
}

// id is the query argument that names the scope: $1 everywhere below.
func (sc TelemetryScope) id() uuid.UUID {
	if sc.Lane != nil {
		return sc.Lane.ID
	}
	return sc.ProjectID
}

// since is the start of the window for the figures that count what happened
// within it. A lane's figures cover everything its tickets ever did, so a
// lane has none.
func (sc TelemetryScope) since() *time.Time {
	if sc.Lane != nil {
		return nil
	}
	return &sc.From
}

func (sc TelemetryScope) bucketSeconds() float64 {
	return sc.Bucket.Seconds()
}

// laneTicketsCTE is the CTE `scope`: the tickets of the lane ($1), or of
// every lane of the project ($1), one row each. A ticket is in a lane when
// one of the lane's waves that is not cancelled holds it; a deleted ticket is
// in none. added_at is when it was put in the earliest of those waves.
func (sc TelemetryScope) laneTicketsCTE() string {
	where := `l.project_id = $1`
	if sc.Lane != nil {
		where = `w.lane_id = $1`
	}
	return `scope AS (
		SELECT t.id, t.status::text AS status, t.closed_at, MIN(wt.added_at) AS added_at
		  FROM wave_tickets wt
		  JOIN waves w ON w.id = wt.wave_id
		  JOIN lanes l ON l.id = w.lane_id
		  JOIN tickets t ON t.id = wt.ticket_id
		 WHERE ` + where + ` AND w.status <> 'cancelled' AND t.deleted_at IS NULL
		 GROUP BY t.id)`
}

// eventsCTE is the CTE `ev`: the milestone events the rework figures count.
// For a lane they are every event of the lane's tickets; for the project,
// the events of its tickets that occurred within the window ($2 to $3).
func (sc TelemetryScope) eventsCTE() (sql string, args []any) {
	if sc.Lane != nil {
		return sc.laneTicketsCTE() + `,
		ev AS (SELECT e.ticket_id, e.type, e.data FROM ticket_events e JOIN scope s ON s.id = e.ticket_id)`,
			[]any{sc.id()}
	}
	return `ev AS (
		SELECT e.ticket_id, e.type, e.data
		  FROM ticket_events e JOIN tickets t ON t.id = e.ticket_id
		 WHERE t.project_id = $1 AND t.deleted_at IS NULL AND e.occurred_at >= $2 AND e.occurred_at <= $3)`,
		[]any{sc.id(), sc.From, sc.To}
}

// runsWhere is the condition that selects the scope's agent runs from
// agent_runs r: the runs in the lane, or the project's runs started within
// the window ($2 to $3).
func (sc TelemetryScope) runsWhere() (sql string, args []any) {
	if sc.Lane != nil {
		return `r.lane_id = $1`, []any{sc.id()}
	}
	return `r.project_id = $1 AND r.started_at >= $2 AND r.started_at <= $3`, []any{sc.id(), sc.From, sc.To}
}

// Progress counts the scope's tickets and draws the burn-up: one point per
// bucket from From, and a last one at To.
func (r *TelemetryRepo) Progress(ctx context.Context, sc TelemetryScope) (*models.TelemetryProgress, error) {
	p := &models.TelemetryProgress{ByStatus: []models.StatusCount{}, BurnUp: []models.BurnUpPoint{}}

	err := r.pool.QueryRow(ctx, `WITH `+sc.laneTicketsCTE()+`
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE s.status = 'done'),
		       COUNT(*) FILTER (WHERE s.status = 'cancelled'),
		       COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM ticket_events e WHERE e.ticket_id = s.id AND e.type = 'merged')),
		       COALESCE(ROUND(100.0 * COUNT(*) FILTER (WHERE s.status = 'done')
		                / NULLIF(COUNT(*) FILTER (WHERE s.status <> 'cancelled'), 0), 1), 0)::float8
		  FROM scope s`, sc.id(),
	).Scan(&p.Tickets, &p.Done, &p.Cancelled, &p.Merged, &p.PercentDone)
	if err != nil {
		return nil, err
	}

	rows, err := r.pool.Query(ctx, `WITH `+sc.laneTicketsCTE()+`
		SELECT s.status, COUNT(*) FROM scope s GROUP BY s.status ORDER BY s.status`, sc.id())
	if err != nil {
		return nil, err
	}
	if p.ByStatus, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.StatusCount, error) {
		var c models.StatusCount
		err := row.Scan(&c.Status, &c.Count)
		return c, err
	}); err != nil {
		return nil, err
	}

	// A cancelled ticket leaves the scope line when it is cancelled. merged
	// is read once per point and nowhere else, so without MATERIALIZED it is
	// computed again for every point.
	rows, err = r.pool.Query(ctx, `WITH `+sc.laneTicketsCTE()+`,
		merged AS MATERIALIZED (
			SELECT e.ticket_id, MIN(e.occurred_at) AS at
			  FROM ticket_events e JOIN scope s ON s.id = e.ticket_id
			 WHERE e.type = 'merged' GROUP BY e.ticket_id),
		points AS (
			SELECT generate_series($2::timestamptz, $3::timestamptz, $4::float8 * interval '1 second') AS at
			UNION SELECT $3::timestamptz)
		SELECT p.at,
		       (SELECT COUNT(*) FROM scope s
		         WHERE s.added_at <= p.at AND NOT (s.status = 'cancelled' AND s.closed_at <= p.at)),
		       (SELECT COUNT(*) FROM merged m WHERE m.at <= p.at),
		       (SELECT COUNT(*) FROM scope s WHERE s.status = 'done' AND s.closed_at <= p.at)
		  FROM points p ORDER BY p.at`, sc.id(), sc.From, sc.To, sc.bucketSeconds())
	if err != nil {
		return nil, err
	}
	if p.BurnUp, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.BurnUpPoint, error) {
		var b models.BurnUpPoint
		err := row.Scan(&b.At, &b.Scope, &b.Merged, &b.Done)
		b.At = b.At.UTC()
		return b, err
	}); err != nil {
		return nil, err
	}
	return p, nil
}

// maxAddedTickets is how many of the tickets added mid-lane a plan names.
const maxAddedTickets = 50

// Plan compares what each lane of the scope held when it started with what
// it holds now. For the project the lanes are those not closed before the
// window.
//
// When a ticket joined a lane is the earlier of its membership's added_at
// and the first plan_change entry of the lane that names it as added or
// moved: moving a ticket between two waves of a lane starts a new
// membership, and the lane log still knows it was there before.
func (r *TelemetryRepo) Plan(ctx context.Context, sc TelemetryScope) (*models.TelemetryPlan, error) {
	lanes, args := `SELECT l.id, l.started_at FROM lanes l WHERE l.id = $1`, []any{sc.id()}
	if sc.Lane == nil {
		lanes = `SELECT l.id, l.started_at FROM lanes l
		          WHERE l.project_id = $1 AND (l.closed_at IS NULL OR l.closed_at >= $2)`
		args = append(args, sc.From)
	}
	plan := &models.TelemetryPlan{AddedTickets: []string{}}
	var added []string
	err := r.pool.QueryRow(ctx, `WITH lanes_in AS (`+lanes+`),
		members AS (
			SELECT w.lane_id, COALESCE(t.display_id, t.id::text) AS name, MIN(wt.added_at) AS added_at
			  FROM wave_tickets wt
			  JOIN waves w ON w.id = wt.wave_id
			  JOIN lanes_in l ON l.id = w.lane_id
			  JOIN tickets t ON t.id = wt.ticket_id
			 WHERE w.status <> 'cancelled' AND t.deleted_at IS NULL
			 GROUP BY w.lane_id, t.id),
		entries AS (
			SELECT g.id, g.lane_id, g.at, g.metadata
			  FROM lane_log g JOIN lanes_in l ON l.id = g.lane_id
			 WHERE g.kind = 'plan_change'),
		changes AS (
			SELECT g.lane_id, g.at, x.key AS what, y.value->>'ticket' AS name
			  FROM entries g,
			       LATERAL jsonb_each(CASE WHEN jsonb_typeof(g.metadata) = 'object' THEN g.metadata ELSE '{}'::jsonb END) x,
			       LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(x.value) = 'array' THEN x.value ELSE '[]'::jsonb END) y
			 WHERE x.key IN ('added', 'moved', 'removed') AND jsonb_typeof(y.value) = 'object'),
		joined AS (
			SELECT m.lane_id, m.name, l.started_at,
			       LEAST(m.added_at, (SELECT MIN(c.at) FROM changes c
			                           WHERE c.lane_id = m.lane_id AND c.name = m.name AND c.what IN ('added', 'moved'))) AS joined_at
			  FROM members m JOIN lanes_in l ON l.id = m.lane_id)
		SELECT (SELECT COUNT(*) FROM joined j WHERE j.started_at IS NULL OR j.joined_at <= j.started_at),
		       (SELECT COUNT(*) FROM joined j WHERE j.joined_at > j.started_at),
		       (SELECT COUNT(DISTINCT (c.lane_id, c.name))
		          FROM changes c JOIN lanes_in l ON l.id = c.lane_id
		         WHERE c.what = 'removed' AND c.at > l.started_at
		           AND NOT EXISTS (SELECT 1 FROM members m WHERE m.lane_id = c.lane_id AND m.name = c.name)),
		       (SELECT COUNT(*) FROM entries),
		       (SELECT COUNT(*) FROM entries g JOIN lanes_in l ON l.id = g.lane_id WHERE g.at > l.started_at),
		       (SELECT COALESCE(array_agg(a.name ORDER BY a.joined_at, a.name), '{}')
		          FROM (SELECT j.name, j.joined_at FROM joined j WHERE j.joined_at > j.started_at
		                 ORDER BY j.joined_at, j.name LIMIT `+fmt.Sprint(maxAddedTickets)+`) a)`, args...,
	).Scan(&plan.Planned, &plan.Added, &plan.Removed, &plan.PlanChanges, &plan.PlanChangesMidLane, &added)
	if err != nil {
		return nil, err
	}
	if added != nil {
		plan.AddedTickets = added
	}
	return plan, nil
}

// stageDurationsSQL computes the stage durations of the tickets a CTE named
// scope selects, as (grp, id, started_at): one row per group and stage that
// has a sample. $1 and $2 bound when a sample's interval ended; either may be
// NULL for no bound.
//
// Each interval runs from an instant to the first event of a kind at or
// after it, so every sample is zero or more, and a ticket gives at most one
// sample to a stage however many pull requests, CI runs or reviews it had:
//
//	begun      the earlier of the ticket's claim (tickets.started_at) and the
//	           start of its first implementer run
//	build               begun            -> first pr_opened at or after it
//	pr_to_ci_pass       first pr_opened  -> first ci pass at or after it
//	review              that ci pass     -> first approved review at or after it
//	merge_queue         first merge_queued -> first merged at or after it
//	merged_to_deployed  first merged     -> first deployed at or after it
//	lead_time           begun            -> first merged at or after it
//
// A ticket that lacks the start or the end of an interval gives it no
// sample.
//
// The events are read once and never looked up per ticket: begun is found
// with one join to the runs, the starts and the first CI pass with window
// functions over each ticket's events, and the ends in one aggregate. Looking
// each instant up per ticket (ten index probes a ticket) took a second for
// 1,800 tickets when the planner's statistics were behind; this does not
// depend on them.
func stageDurationsSQL(scope string) string {
	return `WITH scope AS MATERIALIZED (` + scope + `),
	begun AS MATERIALIZED (
		SELECT s.id, s.grp, LEAST(s.started_at, MIN(r.started_at)) AS begun
		  FROM scope s
		  LEFT JOIN agent_runs r ON r.ticket_id = s.id AND r.role = 'implementer'
		 GROUP BY s.id, s.grp, s.started_at),
	ev AS (
		SELECT b.id, b.grp, b.begun, e.type, e.occurred_at AS at,
		       (e.type = 'ci' AND e.data->>'result' = 'pass') AS is_pass,
		       (e.type = 'review' AND e.data->>'verdict' = 'approved') AS is_approval
		  FROM ticket_events e JOIN begun b ON b.id = e.ticket_id
		 WHERE e.type IN ('pr_opened', 'ci', 'review', 'merge_queued', 'merged', 'deployed')),
	starts AS (
		SELECT ev.*,
		       MIN(at) FILTER (WHERE type = 'pr_opened') OVER w AS pr,
		       MIN(at) FILTER (WHERE type = 'merge_queued') OVER w AS queued,
		       MIN(at) FILTER (WHERE type = 'merged') OVER w AS merged
		  FROM ev WINDOW w AS (PARTITION BY id)),
	passes AS (
		SELECT starts.*, MIN(at) FILTER (WHERE is_pass AND at >= pr) OVER w AS ci_pass
		  FROM starts WINDOW w AS (PARTITION BY id)),
	t2 AS (
		SELECT id, grp, begun, pr, queued, merged, ci_pass,
		       MIN(at) FILTER (WHERE type = 'pr_opened' AND at >= begun) AS built,
		       MIN(at) FILTER (WHERE is_approval AND at >= ci_pass) AS approved,
		       MIN(at) FILTER (WHERE type = 'merged' AND at >= queued) AS unqueued,
		       MIN(at) FILTER (WHERE type = 'deployed' AND at >= merged) AS deployed,
		       MIN(at) FILTER (WHERE type = 'merged' AND at >= begun) AS delivered
		  FROM passes
		 GROUP BY id, grp, begun, pr, queued, merged, ci_pass),
	samples AS (
		          SELECT grp, 'build' AS stage, begun AS s, built AS e FROM t2
		UNION ALL SELECT grp, 'pr_to_ci_pass', pr, ci_pass FROM t2
		UNION ALL SELECT grp, 'review', ci_pass, approved FROM t2
		UNION ALL SELECT grp, 'merge_queue', queued, unqueued FROM t2
		UNION ALL SELECT grp, 'merged_to_deployed', merged, deployed FROM t2
		UNION ALL SELECT grp, 'lead_time', begun, delivered FROM t2)
	SELECT grp, stage, COUNT(*),
	       percentile_cont(0.5) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM (e - s))::float8),
	       percentile_cont(0.9) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM (e - s))::float8)
	  FROM samples
	 WHERE s IS NOT NULL AND e IS NOT NULL AND ($1::timestamptz IS NULL OR e >= $1) AND ($2::timestamptz IS NULL OR e <= $2)
	 GROUP BY grp, stage`
}

// stageRow is one row of stageDurationsSQL.
type stageRow struct {
	group string
	models.StageDuration
}

func (r *TelemetryRepo) stageRows(ctx context.Context, scope string, args ...any) ([]stageRow, error) {
	rows, err := r.pool.Query(ctx, stageDurationsSQL(scope), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (stageRow, error) {
		var s stageRow
		err := row.Scan(&s.group, &s.Stage, &s.Count, &s.P50Seconds, &s.P90Seconds)
		return s, err
	})
}

// StageDurations returns the p50 and p90 of each stage, one entry per stage
// in the order of models.TelemetryStages; a stage without a sample has a
// count of zero and null quantiles. For a lane the samples are those of its
// tickets, whenever they ended; for the project, those of its tickets whose
// interval ended within the window.
func (r *TelemetryRepo) StageDurations(ctx context.Context, sc TelemetryScope) ([]models.StageDuration, error) {
	var found []stageRow
	var err error
	if sc.Lane != nil {
		found, err = r.stageRows(ctx, `
			SELECT '' AS grp, t.id, t.started_at
			  FROM wave_tickets wt JOIN waves w ON w.id = wt.wave_id JOIN tickets t ON t.id = wt.ticket_id
			 WHERE w.lane_id = $3 AND w.status <> 'cancelled' AND t.deleted_at IS NULL
			 GROUP BY t.id`, nil, nil, sc.id())
	} else {
		// Only a ticket with an event in the window can have an interval
		// that ended in it.
		found, err = r.stageRows(ctx, `
			SELECT '' AS grp, t.id, t.started_at
			  FROM tickets t
			 WHERE t.project_id = $3 AND t.deleted_at IS NULL
			   AND EXISTS (SELECT 1 FROM ticket_events e WHERE e.ticket_id = t.id AND e.occurred_at >= $1)`,
			sc.From, sc.To, sc.id())
	}
	if err != nil {
		return nil, err
	}
	return allStages(found), nil
}

// allStages lays rows of one group out as one entry per stage, in order.
func allStages(found []stageRow) []models.StageDuration {
	out := make([]models.StageDuration, len(models.TelemetryStages))
	for i, stage := range models.TelemetryStages {
		out[i] = models.StageDuration{Stage: stage}
		for _, row := range found {
			if row.Stage == stage {
				out[i] = row.StageDuration
			}
		}
	}
	return out
}

// maxFlakyTests is how many flaky tests a rework answer names.
const maxFlakyTests = 10

// Rework counts the scope's fix rounds, CI runs, queue drops, flaky tests
// and reviews from its milestone events.
func (r *TelemetryRepo) Rework(ctx context.Context, sc TelemetryScope) (*models.TelemetryRework, error) {
	events, args := sc.eventsCTE()
	rw := &models.TelemetryRework{}
	drops := make([]int, len(models.MergeDropReasons))
	err := r.pool.QueryRow(ctx, `WITH `+events+`
		SELECT COUNT(*) FILTER (WHERE type = 'fix_round'),
		       COUNT(DISTINCT ticket_id) FILTER (WHERE type = 'fix_round'),
		       COALESCE((SELECT MAX(n) FROM (SELECT COUNT(*) AS n FROM ev WHERE type = 'fix_round' GROUP BY ticket_id) f), 0),
		       COUNT(*) FILTER (WHERE type = 'ci'),
		       COUNT(*) FILTER (WHERE type = 'ci' AND data->>'result' = 'pass'),
		       COUNT(*) FILTER (WHERE type = 'ci' AND data->>'result' = 'fail'),
		       (COUNT(*) FILTER (WHERE type = 'ci' AND data->>'result' = 'fail')::float8
		         / NULLIF(COUNT(*) FILTER (WHERE type = 'ci'), 0)),
		       COUNT(*) FILTER (WHERE type = 'merge_dropped'),
		       COUNT(*) FILTER (WHERE type = 'merge_dropped' AND data->>'reason' = 'conflict'),
		       COUNT(*) FILTER (WHERE type = 'merge_dropped' AND data->>'reason' = 'flaky'),
		       COUNT(*) FILTER (WHERE type = 'merge_dropped' AND data->>'reason' = 'failure'),
		       COUNT(*) FILTER (WHERE type = 'flaky_test'),
		       COUNT(DISTINCT data->>'test') FILTER (WHERE type = 'flaky_test'),
		       COUNT(*) FILTER (WHERE type = 'review'),
		       COUNT(*) FILTER (WHERE type = 'review' AND data->>'verdict' = 'approved'),
		       COUNT(*) FILTER (WHERE type = 'review' AND data->>'verdict' = 'changes_requested'),
		       COUNT(*) FILTER (WHERE type = 'review' AND data->>'verdict' = 'rejected'),
		       COALESCE(SUM((data->>'fix_now')::int) FILTER (WHERE type = 'review'), 0),
		       COALESCE(SUM((data->>'follow_up')::int) FILTER (WHERE type = 'review'), 0),
		       COALESCE(SUM((data->>'dropped')::int) FILTER (WHERE type = 'review'), 0)
		  FROM ev`, args...,
	).Scan(&rw.FixRounds.Total, &rw.FixRounds.Tickets, &rw.FixRounds.MaxPerTicket,
		&rw.CI.Runs, &rw.CI.Passed, &rw.CI.Failed, &rw.CI.FailRate,
		&rw.QueueDrops.Total, &drops[0], &drops[1], &drops[2],
		&rw.FlakyTests.Total, &rw.FlakyTests.DistinctTests,
		&rw.Reviews.Total, &rw.Reviews.Approved, &rw.Reviews.ChangesRequested, &rw.Reviews.Rejected,
		&rw.Reviews.FixNow, &rw.Reviews.FollowUp, &rw.Reviews.Dropped)
	if err != nil {
		return nil, err
	}
	// The three counts above are in the order of models.MergeDropReasons.
	rw.QueueDrops.ByReason = make([]models.QueueDropReason, len(models.MergeDropReasons))
	for i, reason := range models.MergeDropReasons {
		rw.QueueDrops.ByReason[i] = models.QueueDropReason{Reason: reason, Count: drops[i]}
	}

	rows, err := r.pool.Query(ctx, `WITH `+events+`
		SELECT data->>'test', COUNT(*) FROM ev WHERE type = 'flaky_test'
		 GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT `+fmt.Sprint(maxFlakyTests), args...)
	if err != nil {
		return nil, err
	}
	if rw.FlakyTests.Tests, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.FlakyTest, error) {
		var f models.FlakyTest
		err := row.Scan(&f.Test, &f.Count)
		return f, err
	}); err != nil {
		return nil, err
	}
	return rw, nil
}

// Cost adds up the scope's agent runs, running ones included, in one query:
// the total, and the total split by lane, by wave, by role and by model.
// doneTickets is what the total is divided by for PerDoneTicket.
func (r *TelemetryRepo) Cost(ctx context.Context, sc TelemetryScope, doneTickets int) (*models.TelemetryCost, error) {
	where, args := sc.runsWhere()
	rows, err := r.pool.Query(ctx, `WITH runs AS (
			SELECT COALESCE(p.code || '-L' || l.number, '') AS lane,
			       COALESCE(p.code || '-L' || wl.number || '-W' || w.seq, '') AS wave,
			       r.role::text AS role, r.model::text AS model,
			       r.tokens_in + r.tokens_out AS tokens, r.dollars, r.estimated
			  FROM agent_runs r
			  JOIN projects p ON p.id = r.project_id
			  LEFT JOIN lanes l ON l.id = r.lane_id
			  LEFT JOIN waves w ON w.id = r.wave_id
			  LEFT JOIN lanes wl ON wl.id = w.lane_id
			 WHERE `+where+`)
		SELECT GROUPING(lane, wave, role, model) AS dim,
		       COALESCE(lane, wave, role, model, '') AS label,
		       COALESCE(SUM(dollars), 0)::float8,
		       COALESCE(SUM(dollars) FILTER (WHERE NOT estimated), 0)::float8,
		       COALESCE(SUM(dollars) FILTER (WHERE estimated), 0)::float8,
		       COUNT(*),
		       COALESCE(SUM(tokens), 0)::bigint,
		       COALESCE(SUM(tokens) FILTER (WHERE NOT estimated), 0)::bigint,
		       COALESCE(SUM(tokens) FILTER (WHERE estimated), 0)::bigint
		  FROM runs
		 GROUP BY GROUPING SETS ((), (lane), (wave), (role), (model))
		 ORDER BY 1, 3 DESC, 7 DESC, 2`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// GROUPING sets a bit for each column that is not grouped by, the first
	// column highest: 15 is the total, and each split clears its own bit.
	cost := &models.TelemetryCost{
		ByLane: []models.CostBreakdown{}, ByWave: []models.CostBreakdown{},
		ByRole: []models.CostBreakdown{}, ByModel: []models.CostBreakdown{},
	}
	splits := map[int]*[]models.CostBreakdown{7: &cost.ByLane, 11: &cost.ByWave, 13: &cost.ByRole, 14: &cost.ByModel}
	for rows.Next() {
		var dim int
		var b models.CostBreakdown
		if err := rows.Scan(&dim, &b.Label, &b.Dollars, &b.Measured, &b.Estimated,
			&b.Count, &b.Tokens, &b.MeasuredTokens, &b.EstimatedTokens); err != nil {
			return nil, err
		}
		if split, ok := splits[dim]; ok {
			*split = append(*split, b)
		} else {
			b.Label = "total"
			cost.Total = b
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	cost.PerDoneTicket.DoneTickets = doneTickets
	if doneTickets > 0 {
		dollars := cost.Total.Dollars / float64(doneTickets)
		tokens := float64(cost.Total.Tokens) / float64(doneTickets)
		cost.PerDoneTicket.Dollars, cost.PerDoneTicket.Tokens = &dollars, &tokens
	}
	return cost, nil
}

// DoneTickets counts the project's tickets closed as done within the window:
// what the project's cost is divided by.
func (r *TelemetryRepo) DoneTickets(ctx context.Context, sc TelemetryScope) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM tickets
		  WHERE project_id = $1 AND deleted_at IS NULL AND status = 'done' AND closed_at >= $2 AND closed_at <= $3`,
		sc.ProjectID, sc.From, sc.To).Scan(&n)
	return n, err
}

// Concurrency sweeps the starts and ends of the scope's runs to find how
// many ran at once: the most within each bucket, the most over the window,
// and how many are running now.
func (r *TelemetryRepo) Concurrency(ctx context.Context, sc TelemetryScope) (*models.TelemetryConcurrency, error) {
	c := &models.TelemetryConcurrency{Series: []models.ConcurrencyPoint{}}

	which := `r.project_id = $1`
	counts := `SELECT (SELECT COALESCE(SUM(l.agent_cap), 0) FROM lanes l WHERE l.project_id = $1 AND l.status = 'active'),
	                  (SELECT COUNT(*) FROM agent_runs r WHERE r.project_id = $1 AND r.status = 'running'),
	                  (SELECT COUNT(*) FROM lane_log g JOIN lanes l ON l.id = g.lane_id
	                    WHERE l.project_id = $1 AND g.kind = 'cap_exceeded' AND g.at >= $2 AND g.at <= $3)`
	if sc.Lane != nil {
		which = `r.lane_id = $1`
		counts = `SELECT (SELECT l.agent_cap FROM lanes l WHERE l.id = $1),
		                 (SELECT COUNT(*) FROM agent_runs r WHERE r.lane_id = $1 AND r.status = 'running'),
		                 (SELECT COUNT(*) FROM lane_log g
		                   WHERE g.lane_id = $1 AND g.kind = 'cap_exceeded' AND g.at >= $2 AND g.at <= $3)`
	}
	if err := r.pool.QueryRow(ctx, counts, sc.id(), sc.From, sc.To).Scan(&c.Cap, &c.Running, &c.CapExceeded); err != nil {
		return nil, err
	}

	// sweep holds the number running after each start (+1) and end (-1), in
	// time order with ends before starts at the same instant. A bucket's
	// figure is the larger of what was running when it began and the most
	// reached inside it.
	rows, err := r.pool.Query(ctx, `WITH runs AS (
			SELECT r.started_at, r.ended_at FROM agent_runs r
			 WHERE `+which+` AND r.started_at <= $3 AND (r.ended_at IS NULL OR r.ended_at >= $2)),
		deltas AS (
			SELECT started_at AS at, 1 AS d FROM runs
			UNION ALL SELECT ended_at, -1 FROM runs WHERE ended_at IS NOT NULL),
		sweep AS (SELECT at, d, SUM(d) OVER (ORDER BY at, d) AS running FROM deltas),
		buckets AS (SELECT generate_series($2::timestamptz, $3::timestamptz, $4::float8 * interval '1 second') AS at),
		series AS (
			SELECT b.at, GREATEST(
			         COALESCE((SELECT s.running FROM sweep s WHERE s.at <= b.at ORDER BY s.at DESC, s.d DESC LIMIT 1), 0),
			         COALESCE((SELECT MAX(s.running) FROM sweep s
			                    WHERE s.at > b.at AND s.at < b.at + $4::float8 * interval '1 second' AND s.at <= $3), 0)
			       ) AS running
			  FROM buckets b)
		SELECT at, running, MAX(running) OVER () FROM series ORDER BY at`,
		sc.id(), sc.From, sc.To, sc.bucketSeconds())
	if err != nil {
		return nil, err
	}
	if c.Series, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.ConcurrencyPoint, error) {
		var p models.ConcurrencyPoint
		err := row.Scan(&p.At, &p.Running, &c.Peak)
		p.At = p.At.UTC()
		return p, err
	}); err != nil {
		return nil, err
	}
	return c, nil
}
