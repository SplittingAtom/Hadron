package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// Counts returns how many benchmarks a project has, how many of them are
// switched on, and how many proposed numbers wait for an answer.
func (r *BenchmarkRepo) Counts(ctx context.Context, projectID uuid.UUID) (total, active, proposed int, err error) {
	err = r.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE active),
		(SELECT count(*) FROM decisions WHERE project_id = $1 AND benchmark_proposal IS NOT NULL AND chosen IS NULL AND superseded_at IS NULL)
		FROM benchmarks WHERE project_id = $1`, projectID).Scan(&total, &active, &proposed)
	return total, active, proposed, err
}

// NewestRunAndDeploy returns when the newest run that counts was measured in an
// environment, and when the last succeeded deploy to it ended, each nil for none.
func (r *BenchmarkRepo) NewestRunAndDeploy(ctx context.Context, projectID uuid.UUID, environment string) (run, deploy *time.Time, err error) {
	err = r.pool.QueryRow(ctx, `SELECT
		(SELECT max(measured_at) FROM benchmark_runs WHERE project_id = $1 AND environment = $2 AND voided_at IS NULL AND NOT history),
		(SELECT max(finished_at) FROM deploys WHERE project_id = $1 AND environment = $2 AND status = 'succeeded')`,
		projectID, environment).Scan(&run, &deploy)
	return run, deploy, err
}

// Trends returns the newest n values of each place, the first measured first,
// with the benchmark's current method. Voided runs, history and failures are
// left out.
func (r *BenchmarkRepo) Trends(ctx context.Context, places []BenchmarkPlace, n int) (map[uuid.UUID][]models.BenchmarkPoint, error) {
	benchmarks, environments := split(places)
	rows, _ := r.pool.Query(ctx, `SELECT want.benchmark_id, p.at, p.better, p.first_value, p.second_value, p.compared
		FROM unnest($1::uuid[], $2::text[]) AS want(benchmark_id, environment)
		CROSS JOIN LATERAL (SELECT run.measured_at AS at, run.created_at AS sent, b.better, res.first_value, res.second_value, res.compared
		     FROM benchmark_results res JOIN benchmark_runs run ON run.id = res.run_id JOIN benchmarks b ON b.id = res.benchmark_id
		    WHERE res.benchmark_id = want.benchmark_id AND run.environment = want.environment AND res.method = b.method
		      AND run.voided_at IS NULL AND NOT run.history AND res.error IS NULL
		    ORDER BY run.measured_at DESC, run.created_at DESC LIMIT $3) p
		ORDER BY want.benchmark_id, p.at, p.sent`, benchmarks, environments, n)
	trends := make(map[uuid.UUID][]models.BenchmarkPoint, len(places))
	_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var id uuid.UUID
		var p models.BenchmarkPoint
		var better models.BenchmarkBetter
		var first, second *float64
		if err := row.Scan(&id, &p.MeasuredAt, &better, &first, &second, &p.Compared); err != nil {
			return struct{}{}, err
		}
		measured := func(v *float64) *models.BenchmarkMeasurement {
			if v == nil {
				return nil
			}
			return &models.BenchmarkMeasurement{Value: *v}
		}
		p.Value = *better.CountingValue(measured(first), measured(second))
		trends[id] = append(trends[id], p)
		return struct{}{}, nil
	})
	return trends, err
}
