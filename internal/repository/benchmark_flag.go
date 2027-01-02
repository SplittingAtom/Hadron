package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// ByIDs returns the benchmarks with these ids.
func (r *BenchmarkRepo) ByIDs(ctx context.Context, ids []uuid.UUID) ([]models.Benchmark, error) {
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkColumns+` FROM benchmarks WHERE id = ANY($1)`, ids)
	return pgx.CollectRows(rows, scanBenchmark)
}

// Active returns the project's benchmarks that are switched on, by area and
// number.
func (r *BenchmarkRepo) Active(ctx context.Context, projectID uuid.UUID) ([]models.Benchmark, error) {
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkColumns+` FROM benchmarks WHERE project_id = $1 AND active ORDER BY area, number`, projectID)
	return pgx.CollectRows(rows, scanBenchmark)
}

// flagSelect reads a flag with its current decision and its ticket.
const flagSelect = `SELECT f.id, f.benchmark_id, f.environment, f.opened_at, COALESCE(d.key, ''), f.ticket_id, COALESCE(t.display_id, ''),
	COALESCE(t.deleted_at IS NOT NULL OR t.status IN ('done', 'cancelled'), false),
	COALESCE(to_char(f.accepted_until, 'YYYY-MM-DD'), ''), f.accepted_value, COALESCE(f.accepted_by, ''), f.asked_again
	FROM benchmark_flags f
	LEFT JOIN decisions d ON d.benchmark_flag_id = f.id AND d.superseded_at IS NULL
	LEFT JOIN tickets t ON t.id = f.ticket_id `

func scanFlag(row pgx.CollectableRow) (models.BenchmarkFlag, error) {
	var f models.BenchmarkFlag
	err := row.Scan(&f.ID, &f.BenchmarkID, &f.Environment, &f.OpenedAt, &f.DecisionKey, &f.TicketID, &f.TicketDisplayID,
		&f.TicketClosed, &f.AcceptedUntil, &f.AcceptedValue, &f.AcceptedBy, &f.AskedAgain)
	return f, err
}

// OpenFlags returns the open flags of the benchmarks.
func (r *BenchmarkRepo) OpenFlags(ctx context.Context, benchmarks []uuid.UUID) (map[BenchmarkPlace]*models.BenchmarkFlag, error) {
	rows, _ := r.pool.Query(ctx, flagSelect+`WHERE f.closed_at IS NULL AND f.benchmark_id = ANY($1)`, benchmarks)
	flags, err := pgx.CollectRows(rows, scanFlag)
	found := make(map[BenchmarkPlace]*models.BenchmarkFlag, len(flags))
	for i := range flags {
		found[BenchmarkPlace{flags[i].BenchmarkID, flags[i].Environment}] = &flags[i]
	}
	return found, err
}

// OpenFlagsIn returns where the project has open flags in an environment.
func (r *BenchmarkRepo) OpenFlagsIn(ctx context.Context, projectID uuid.UUID, environment string) ([]BenchmarkPlace, error) {
	rows, _ := r.pool.Query(ctx, `SELECT f.benchmark_id, f.environment FROM benchmark_flags f JOIN benchmarks b ON b.id = f.benchmark_id
		WHERE b.project_id = $1 AND f.environment = $2 AND f.closed_at IS NULL`, projectID, environment)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[BenchmarkPlace])
}

// OpenFlag stores a flag and returns its id and how many the benchmark has had,
// this one included.
func (r *BenchmarkRepo) OpenFlag(ctx context.Context, place BenchmarkPlace) (id uuid.UUID, number int, err error) {
	if err = r.pool.QueryRow(ctx, `INSERT INTO benchmark_flags (benchmark_id, environment) VALUES ($1, $2) RETURNING id`,
		place.BenchmarkID, place.Environment).Scan(&id); err != nil {
		return id, 0, err
	}
	err = r.pool.QueryRow(ctx, `SELECT count(*) FROM benchmark_flags WHERE benchmark_id = $1`, place.BenchmarkID).Scan(&number)
	return id, number, err
}

// LastFlag returns the newest flag of a place, open or closed, and nil for none.
func (r *BenchmarkRepo) LastFlag(ctx context.Context, place BenchmarkPlace) (*models.BenchmarkFlag, error) {
	rows, _ := r.pool.Query(ctx, flagSelect+`WHERE f.benchmark_id = $1 AND f.environment = $2 ORDER BY f.opened_at DESC, f.closed_at DESC NULLS FIRST LIMIT 1`,
		place.BenchmarkID, place.Environment)
	flag, err := pgx.CollectExactlyOneRow(rows, scanFlag)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &flag, err
}

// ReopenFlag opens a closed flag again, with its decision, ticket and
// acceptance.
func (r *BenchmarkRepo) ReopenFlag(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE benchmark_flags SET closed_at = NULL, closed_reason = NULL WHERE id = $1`, id)
	return err
}

// EndedAcceptance is an acceptance that was taken away: until when it was.
type EndedAcceptance struct {
	BenchmarkPlace
	Until string
}

// EndAcceptances takes the acceptances away that have days left, those of closed
// flags too: of the place's benchmark, in its environment or, when that is
// empty, in all. With a run it is those given for a result of it, whichever the
// benchmark. why ends the sentence that says so.
func (r *BenchmarkRepo) EndAcceptances(ctx context.Context, place BenchmarkPlace, runID *uuid.UUID, why string) ([]EndedAcceptance, error) {
	rows, _ := r.pool.Query(ctx, `WITH held AS (
		     SELECT id, to_char(accepted_until, 'YYYY-MM-DD') AS until, accepted_by FROM benchmark_flags
		      WHERE accepted_until >= (NOW() AT TIME ZONE 'UTC')::date
		        AND CASE WHEN $3::uuid IS NOT NULL THEN accepted_run_id = $3 ELSE benchmark_id = $1 AND ($2 = '' OR environment = $2) END FOR UPDATE)
		 UPDATE benchmark_flags f SET accepted_until = NULL, accepted_value = NULL, accepted_by = NULL, accepted_run_id = NULL,
		        asked_again = 'It was accepted until ' || held.until || ' by ' || held.accepted_by || '. That has ended: ' || $4::text || '.'
		   FROM held WHERE f.id = held.id RETURNING f.benchmark_id, f.environment, held.until`, place.BenchmarkID, place.Environment, runID, why)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (e EndedAcceptance, err error) {
		return e, row.Scan(&e.BenchmarkID, &e.Environment, &e.Until)
	})
}

// CloseFlag closes a flag. It is opened again only for an acceptance that still
// counts.
func (r *BenchmarkRepo) CloseFlag(ctx context.Context, id uuid.UUID, reason string) error {
	_, err := r.pool.Exec(ctx, `UPDATE benchmark_flags SET closed_at = NOW(), closed_reason = $2 WHERE id = $1`, id, reason)
	return err
}

// SetFlagTicket names the ticket that was filed for a flag.
func (r *BenchmarkRepo) SetFlagTicket(ctx context.Context, id, ticketID uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE benchmark_flags SET ticket_id = $2 WHERE id = $1`, id, ticketID)
	return err
}

// Accept records that the result of a run is accepted until a day.
func (r *BenchmarkRepo) Accept(ctx context.Context, id uuid.UUID, until string, value float64, runID uuid.UUID, by string) error {
	_, err := r.pool.Exec(ctx, `UPDATE benchmark_flags SET accepted_until = $2::text::date, accepted_value = $3, accepted_by = $4, accepted_run_id = $5, asked_again = '' WHERE id = $1`,
		id, until, value, by, runID)
	return err
}

// EndAcceptance takes an acceptance away. why is kept for the question that is
// asked again.
func (r *BenchmarkRepo) EndAcceptance(ctx context.Context, id uuid.UUID, why string) error {
	_, err := r.pool.Exec(ctx, `UPDATE benchmark_flags SET accepted_until = NULL, accepted_value = NULL, accepted_by = NULL, accepted_run_id = NULL, asked_again = $2 WHERE id = $1`, id, why)
	return err
}

// VersionsSince returns what ran in an environment after a time, the newest
// first: the versions of its runs, and those of the recorded deployments to it.
func (r *BenchmarkRepo) VersionsSince(ctx context.Context, projectID uuid.UUID, environment string, since time.Time) ([]string, error) {
	rows, _ := r.pool.Query(ctx,
		`SELECT version FROM (
		     SELECT version, measured_at AS at FROM benchmark_runs
		      WHERE project_id = $1 AND environment = $2 AND measured_at > $3 AND voided_at IS NULL AND NOT history
		     UNION ALL
		     SELECT COALESCE(NULLIF(commit_sha, ''), version), finished_at FROM deploys
		      WHERE project_id = $1 AND environment = $2 AND finished_at > $3 AND status = 'succeeded') ran
		 WHERE version <> '' GROUP BY version ORDER BY max(at) DESC, version`, projectID, environment, since)
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// DeployedVersion is what a gate's lane was last deployed to an environment
// with, and nothing when no succeeded deploy of it there names a version.
func (r *BenchmarkRepo) DeployedVersion(ctx context.Context, laneID uuid.UUID, environment string) (version string, deployID *uuid.UUID, err error) {
	err = r.pool.QueryRow(ctx,
		`SELECT COALESCE(NULLIF(d.commit_sha, ''), d.version), d.id FROM deploys d JOIN waves w ON w.id = d.wave_id
		  WHERE w.lane_id = $1 AND d.environment = $2 AND d.status = 'succeeded' AND (d.commit_sha <> '' OR d.version <> '')
		  ORDER BY d.finished_at DESC, d.id LIMIT 1`, laneID, environment).Scan(&version, &deployID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	return version, deployID, err
}

// BenchmarkAttempt says whether a benchmark was measured on a version, and with
// what error its newest try ended when it was not.
type BenchmarkAttempt struct {
	BenchmarkID uuid.UUID
	Measured    bool
	Error       string
}

// AttemptsOn returns the benchmarks that runs in an environment measured, or
// tried to, on a version. With a deploy the versions that were deployed there
// after it count too, each from when its deploy started, since the end is when
// somebody recorded it: a result it had before says nothing of what the deploy brought. Commits are the same when one is the
// beginning of the other. A result with too few samples to be compared was
// measured.
func (r *BenchmarkRepo) AttemptsOn(ctx context.Context, projectID uuid.UUID, environment, version string, deployID *uuid.UUID) ([]BenchmarkAttempt, error) {
	rows, _ := r.pool.Query(ctx,
		`WITH wanted AS (
		     SELECT lower($3::text) AS version, '-infinity'::timestamptz AS since
		     UNION ALL
		     SELECT lower(named), d.started_at FROM deploys d CROSS JOIN LATERAL (VALUES (d.commit_sha), (d.version)) AS v(named)
		      WHERE d.project_id = $1 AND d.environment = $2 AND d.status = 'succeeded' AND named <> ''
		        AND d.finished_at >= (SELECT finished_at FROM deploys WHERE id = $4))
		 SELECT res.benchmark_id, bool_or(res.error IS NULL),
		        COALESCE((array_agg(res.error ORDER BY run.measured_at DESC) FILTER (WHERE res.error IS NOT NULL))[1], '')
		   FROM benchmark_runs run JOIN benchmark_results res ON res.run_id = run.id
		  WHERE run.project_id = $1 AND run.environment = $2 AND run.voided_at IS NULL AND NOT run.history
		    AND EXISTS (SELECT 1 FROM wanted WHERE run.measured_at >= wanted.since AND (lower(run.version) = wanted.version
		        OR lower(run.version) ~ '^[0-9a-f]{7,64}$' AND wanted.version ~ '^[0-9a-f]{7,64}$'
		           AND (starts_with(lower(run.version), wanted.version) OR starts_with(wanted.version, lower(run.version)))))
		  GROUP BY res.benchmark_id`, projectID, environment, version, deployID)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[BenchmarkAttempt])
}

// GateEnvironment is the environment whose benchmarks the project's gates look
// at.
func (r *BenchmarkRepo) GateEnvironment(ctx context.Context, projectID uuid.UUID) (string, error) {
	var stored []byte
	if err := r.pool.QueryRow(ctx, `SELECT settings FROM projects WHERE id = $1`, projectID).Scan(&stored); err != nil {
		return "", err
	}
	settings, err := models.ParseStoredProjectSettings(stored)
	return settings.GateEnvironment(), err
}
