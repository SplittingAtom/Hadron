package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// BenchmarkRepo stores benchmarks, the runs that measured them, their baselines
// and what was changed about them.
type BenchmarkRepo struct {
	pool db
}

func NewBenchmarkRepo(pool *pgxpool.Pool) *BenchmarkRepo {
	return &BenchmarkRepo{pool: db{pool}}
}

// LockProject makes one transaction at a time write benchmarks or runs of the
// project, until it ends.
func (r *BenchmarkRepo) LockProject(ctx context.Context, projectID uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `SELECT 1 FROM projects WHERE id = $1 FOR NO KEY UPDATE`, projectID)
	return err
}

const benchmarkColumns = `benchmarks.id, benchmarks.project_id, ` + benchmarkRef + `, key, name, area, unit, better, kind, limit_percent,
	target, target_reason, target_approved_at IS NOT NULL, approved_target, COALESCE(target_approved_by, ''), target_approved_at,
	COALESCE(target_tightened_by, ''), target_tightened_at,
	how, method, active, created_by, created_at, updated_at`

func scanBenchmark(row pgx.CollectableRow) (models.Benchmark, error) {
	var b models.Benchmark
	err := row.Scan(&b.ID, &b.ProjectID, &b.DisplayID, &b.Key, &b.Name, &b.Area, &b.Unit, &b.Better, &b.Kind, &b.LimitPercent,
		&b.Target, &b.TargetReason, &b.TargetApproved, &b.ApprovedTarget, &b.TargetApprovedBy, &b.TargetApprovedAt,
		&b.TargetTightenedBy, &b.TargetTightenedAt,
		&b.How, &b.Method, &b.Active, &b.CreatedBy, &b.CreatedAt, &b.UpdatedAt)
	return b, err
}

// Create stores a benchmark under the project's next number. It does nothing
// and returns pgx.ErrNoRows when the project has one with that key.
func (r *BenchmarkRepo) Create(ctx context.Context, b *models.Benchmark) (*models.Benchmark, error) {
	rows, _ := r.pool.Query(ctx,
		`WITH numbered AS (
		     UPDATE projects SET benchmark_seq = benchmark_seq + 1
		      WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM benchmarks WHERE project_id = $1 AND key = $2)
		     RETURNING benchmark_seq)
		 INSERT INTO benchmarks (project_id, number, key, name, area, unit, better, kind, limit_percent, target, target_reason,
		     target_approved_by, target_approved_at, approved_target, how, created_by, created_by_id)
		 SELECT $1, benchmark_seq, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16 FROM numbered
		 RETURNING `+benchmarkColumns,
		b.ProjectID, b.Key, b.Name, b.Area, b.Unit, b.Better, b.Kind, b.LimitPercent, b.Target, b.TargetReason,
		nullable(b.TargetApprovedBy), b.TargetApprovedAt, b.ApprovedTarget, b.How, b.CreatedBy, models.PersonID(ctx))
	created, err := pgx.CollectExactlyOneRow(rows, scanBenchmark)
	return &created, err
}

// Save writes what may change of b.
func (r *BenchmarkRepo) Save(ctx context.Context, b *models.Benchmark) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE benchmarks SET name = $2, area = $3, how = $4, limit_percent = $5, target = $6, target_reason = $7,
		     target_approved_by = $8, target_approved_at = $9, method = $10, active = $11,
		     approved_target = $12, target_tightened_by = $13, target_tightened_at = $14, updated_at = NOW() WHERE id = $1`,
		b.ID, b.Name, b.Area, b.How, b.LimitPercent, b.Target, b.TargetReason, nullable(b.TargetApprovedBy), b.TargetApprovedAt,
		b.Method, b.Active, b.ApprovedTarget, nullable(b.TargetTightenedBy), b.TargetTightenedAt)
	return err
}

// Find returns the project's benchmark with that id, or with that key when id is
// nil, or pgx.ErrNoRows.
func (r *BenchmarkRepo) Find(ctx context.Context, projectID uuid.UUID, id *uuid.UUID, key string) (*models.Benchmark, error) {
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkColumns+` FROM benchmarks
		WHERE project_id = $1 AND (id = $2 OR $2 IS NULL AND key = $3)`, projectID, id, key)
	b, err := pgx.CollectExactlyOneRow(rows, scanBenchmark)
	return &b, err
}

// ByKeys returns the project's benchmarks with one of these keys.
func (r *BenchmarkRepo) ByKeys(ctx context.Context, projectID uuid.UUID, keys []string) ([]models.Benchmark, error) {
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkColumns+` FROM benchmarks WHERE project_id = $1 AND key = ANY($2)`, projectID, keys)
	return pgx.CollectRows(rows, scanBenchmark)
}

// List returns a page of the project's benchmarks by area and number, and how
// many there are.
func (r *BenchmarkRepo) List(ctx context.Context, projectID uuid.UUID, page models.PaginationParams) ([]models.Benchmark, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM benchmarks WHERE project_id = $1`, projectID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkColumns+` FROM benchmarks WHERE project_id = $1
		ORDER BY area, number LIMIT $2 OFFSET $3`, projectID, page.PerPage, page.Offset())
	list, err := pgx.CollectRows(rows, scanBenchmark)
	return list, total, err
}

// BenchmarkPlace is a benchmark in one environment.
type BenchmarkPlace struct {
	BenchmarkID uuid.UUID
	Environment string
}

// split makes the two arrays a statement unnests places from.
func split(places []BenchmarkPlace) (ids []uuid.UUID, environments []string) {
	ids, environments = make([]uuid.UUID, len(places)), make([]string, len(places))
	for i, p := range places {
		ids[i], environments[i] = p.BenchmarkID, p.Environment
	}
	return ids, environments
}

// BenchmarkEnvironment is an environment a benchmark has results in.
type BenchmarkEnvironment struct {
	BenchmarkID uuid.UUID
	Environment string
	// Newest is when the newest result that is not history was measured, nil
	// when all are.
	Newest *time.Time
	// Compared counts the compared results with the benchmark's method.
	Compared int
}

// Environments returns where the benchmarks have results, by name. Voided runs
// are left out.
func (r *BenchmarkRepo) Environments(ctx context.Context, benchmarks []uuid.UUID) ([]BenchmarkEnvironment, error) {
	rows, _ := r.pool.Query(ctx,
		`SELECT res.benchmark_id, run.environment, max(run.measured_at) FILTER (WHERE NOT run.history),
		        count(*) FILTER (WHERE res.compared AND res.method = b.method)
		 FROM benchmark_results res JOIN benchmark_runs run ON run.id = res.run_id JOIN benchmarks b ON b.id = res.benchmark_id
		 WHERE res.benchmark_id = ANY($1) AND run.voided_at IS NULL
		 GROUP BY res.benchmark_id, run.environment ORDER BY run.environment`, benchmarks)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[BenchmarkEnvironment])
}

const benchmarkRunColumns = `run.id, run.run_key, run.environment, run.version, run.measured_at, run.note, run.history, run.sent_by,
	run.created_at, run.voided_at, COALESCE(run.voided_by, ''), COALESCE(run.void_reason, ''), COALESCE(run.void_approved_by, ''),
	(SELECT count(*) FROM benchmark_results c WHERE c.run_id = run.id),
	(SELECT count(*) FROM benchmark_results c WHERE c.run_id = run.id AND c.error IS NOT NULL)`

func runFields(r *models.BenchmarkRun) []any {
	return []any{&r.ID, &r.RunKey, &r.Environment, &r.Version, &r.MeasuredAt, &r.Note, &r.History, &r.SentBy,
		&r.CreatedAt, &r.VoidedAt, &r.VoidedBy, &r.VoidReason, &r.VoidApprovedBy, &r.ResultCount, &r.FailedCount}
}

const (
	benchmarkResultColumns = `benchmarks.id, ` + benchmarkRef + `, benchmarks.key, benchmarks.name, benchmarks.unit, benchmarks.better, res.method,
		res.first_value, res.first_samples, res.first_low, res.first_high, res.second_value, res.second_samples, res.second_low, res.second_high,
		res.data_count, COALESCE(res.data_of, ''), COALESCE(res.error, ''), res.compared AND run.voided_at IS NULL, ` + benchmarkRunColumns
	benchmarkResultTables = ` benchmark_results res JOIN benchmark_runs run ON run.id = res.run_id JOIN benchmarks ON benchmarks.id = res.benchmark_id `
	// Newest first. Runs measured at the same moment go by when they were sent.
	benchmarkResultOrder = ` run.measured_at DESC, run.created_at DESC, run.id `
)

func scanBenchmarkResult(row pgx.CollectableRow) (models.BenchmarkResult, error) {
	res := models.BenchmarkResult{Run: &models.BenchmarkRun{}}
	var better models.BenchmarkBetter
	var first, second models.BenchmarkMeasurement
	var firstValue, secondValue *float64
	var count *int64
	var of string
	err := row.Scan(append([]any{&res.BenchmarkID, &res.DisplayID, &res.Key, &res.Name, &res.Unit, &better, &res.Method,
		&firstValue, &first.Samples, &first.Low, &first.High, &secondValue, &second.Samples, &second.Low, &second.High,
		&count, &of, &res.Error, &res.Compared}, runFields(res.Run)...)...)
	if firstValue != nil {
		first.Value = *firstValue
		res.First = &first
	}
	if secondValue != nil {
		second.Value = *secondValue
		res.Second = &second
	}
	if count != nil {
		res.DataSize = &models.BenchmarkDataSize{Count: *count, Of: of}
	}
	res.Value = better.CountingValue(res.First, res.Second)
	return res, err
}

// Newest returns for each place the benchmark's newest result there, with its
// current method, that is neither voided nor history. With judged, results that
// had too few samples are passed over, and with measured also the failed ones.
// A place with none is left out.
func (r *BenchmarkRepo) Newest(ctx context.Context, places []BenchmarkPlace, judged, measured bool) (map[BenchmarkPlace]*models.BenchmarkResult, error) {
	benchmarks, environments := split(places)
	rows, _ := r.pool.Query(ctx,
		`SELECT newest.* FROM unnest($1::uuid[], $2::text[]) AS want(benchmark_id, environment)
		 CROSS JOIN LATERAL (SELECT `+benchmarkResultColumns+` FROM `+benchmarkResultTables+`
		     WHERE res.benchmark_id = want.benchmark_id AND run.environment = want.environment AND res.method = benchmarks.method
		       AND run.voided_at IS NULL AND NOT run.history
		       AND (NOT $3 OR res.compared OR res.error IS NOT NULL AND NOT $4)
		     ORDER BY `+benchmarkResultOrder+` LIMIT 1) newest`, benchmarks, environments, judged, measured)
	results, err := pgx.CollectRows(rows, scanBenchmarkResult)
	found := make(map[BenchmarkPlace]*models.BenchmarkResult, len(results))
	for i := range results {
		found[BenchmarkPlace{results[i].BenchmarkID, results[i].Run.Environment}] = &results[i]
	}
	return found, err
}

// LastOfEarlierMethods returns the newest compared result of each method a
// benchmark had before its current one, in one environment.
func (r *BenchmarkRepo) LastOfEarlierMethods(ctx context.Context, place BenchmarkPlace) ([]models.BenchmarkResult, error) {
	rows, _ := r.pool.Query(ctx, `SELECT DISTINCT ON (res.method) `+benchmarkResultColumns+` FROM `+benchmarkResultTables+`
		WHERE res.benchmark_id = $1 AND run.environment = $2 AND res.method < benchmarks.method AND res.compared AND run.voided_at IS NULL
		ORDER BY res.method DESC, `+benchmarkResultOrder, place.BenchmarkID, place.Environment)
	return pgx.CollectRows(rows, scanBenchmarkResult)
}

// FirstCompared returns the first n results of a benchmark that are compared,
// the first measured first.
func (r *BenchmarkRepo) FirstCompared(ctx context.Context, benchmarkID uuid.UUID, environment string, method, n int) ([]models.BenchmarkResult, error) {
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkResultColumns+` FROM `+benchmarkResultTables+`
		WHERE res.benchmark_id = $1 AND run.environment = $2 AND res.method = $3 AND res.compared AND run.voided_at IS NULL
		ORDER BY run.measured_at, run.created_at, run.id LIMIT $4`, benchmarkID, environment, method, n)
	return pgx.CollectRows(rows, scanBenchmarkResult)
}

// Results returns up to limit results of a benchmark, the newest measured
// first, in one environment or, when it is empty, in all.
func (r *BenchmarkRepo) Results(ctx context.Context, benchmarkID uuid.UUID, environment string, limit int) ([]models.BenchmarkResult, error) {
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkResultColumns+` FROM `+benchmarkResultTables+`
		WHERE res.benchmark_id = $1 AND ($2 = '' OR run.environment = $2) ORDER BY `+benchmarkResultOrder+` LIMIT $3`, benchmarkID, environment, limit)
	return pgx.CollectRows(rows, scanBenchmarkResult)
}

// RunResults returns the results of a run, by the benchmarks' area and number.
func (r *BenchmarkRepo) RunResults(ctx context.Context, runID uuid.UUID) ([]models.BenchmarkResult, error) {
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkResultColumns+` FROM `+benchmarkResultTables+`
		WHERE res.run_id = $1 ORDER BY benchmarks.area, benchmarks.number`, runID)
	return pgx.CollectRows(rows, scanBenchmarkResult)
}

func scanBenchmarkRun(row pgx.CollectableRow) (models.BenchmarkRun, error) {
	var run models.BenchmarkRun
	err := row.Scan(runFields(&run)...)
	return run, err
}

// FindRun returns the project's run with that id, or with that run key when id
// is nil, or pgx.ErrNoRows.
func (r *BenchmarkRepo) FindRun(ctx context.Context, projectID uuid.UUID, id *uuid.UUID, runKey string) (*models.BenchmarkRun, error) {
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkRunColumns+` FROM benchmark_runs run
		WHERE project_id = $1 AND (id = $2 OR $2 IS NULL AND run_key = $3)`, projectID, id, runKey)
	run, err := pgx.CollectExactlyOneRow(rows, scanBenchmarkRun)
	return &run, err
}

// Runs returns a page of the project's runs, the newest measured first, in one
// environment or, when it is empty, in all, and how many there are.
func (r *BenchmarkRepo) Runs(ctx context.Context, projectID uuid.UUID, environment string, page models.PaginationParams) ([]models.BenchmarkRun, int, error) {
	const where = ` FROM benchmark_runs run WHERE project_id = $1 AND ($2 = '' OR environment = $2)`
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*)`+where, projectID, environment).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, _ := r.pool.Query(ctx, `SELECT `+benchmarkRunColumns+where+` ORDER BY `+benchmarkResultOrder+` LIMIT $3 OFFSET $4`,
		projectID, environment, page.PerPage, page.Offset())
	runs, err := pgx.CollectRows(rows, scanBenchmarkRun)
	return runs, total, err
}

// AddRun stores a run without its results and returns its id.
func (r *BenchmarkRepo) AddRun(ctx context.Context, projectID uuid.UUID, run *models.BenchmarkRun) (id uuid.UUID, err error) {
	err = r.pool.QueryRow(ctx,
		`INSERT INTO benchmark_runs (project_id, run_key, environment, version, measured_at, note, history, sent_by, sent_by_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
		projectID, run.RunKey, run.Environment, run.Version, run.MeasuredAt, run.Note, run.History, run.SentBy, models.PersonID(ctx)).Scan(&id)
	return id, err
}

// AddResult stores one result of a run.
func (r *BenchmarkRepo) AddResult(ctx context.Context, runID uuid.UUID, res *models.BenchmarkResult) error {
	measured := func(m *models.BenchmarkMeasurement) []any {
		if m == nil {
			return []any{nil, nil, nil, nil}
		}
		return []any{m.Value, m.Samples, m.Low, m.High}
	}
	args := append([]any{runID, res.BenchmarkID, res.Method, nullable(res.Error), res.Compared}, measured(res.First)...)
	args = append(args, measured(res.Second)...)
	if res.DataSize == nil {
		args = append(args, nil, nil)
	} else {
		args = append(args, res.DataSize.Count, res.DataSize.Of)
	}
	_, err := r.pool.Exec(ctx,
		`INSERT INTO benchmark_results (run_id, benchmark_id, method, error, compared, first_value, first_samples, first_low, first_high,
		     second_value, second_samples, second_low, second_high, data_count, data_of)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`, args...)
	return err
}

// VoidRun voids a run, unless it is.
func (r *BenchmarkRepo) VoidRun(ctx context.Context, runID uuid.UUID, reason, by, approvedBy string) error {
	_, err := r.pool.Exec(ctx, `UPDATE benchmark_runs SET voided_at = NOW(), void_reason = $2, voided_by = $3, voided_by_id = $4, void_approved_by = $5
		WHERE id = $1 AND voided_at IS NULL`, runID, reason, by, models.PersonID(ctx), nullable(approvedBy))
	return err
}

const baselineColumns = `benchmark_id, environment, method, value, run_ids, created_at, replaced_at`

func scanBaseline(row pgx.CollectableRow) (id uuid.UUID, b models.BenchmarkBaseline, err error) {
	err = row.Scan(&id, &b.Environment, &b.Method, &b.Value, &b.RunIDs, &b.CreatedAt, &b.ReplacedAt)
	return id, b, err
}

// BaselinesInForce returns for each place the baseline of the benchmark's
// current method. A place without is left out.
func (r *BenchmarkRepo) BaselinesInForce(ctx context.Context, places []BenchmarkPlace) (map[BenchmarkPlace]*models.BenchmarkBaseline, error) {
	benchmarks, environments := split(places)
	rows, err := r.pool.Query(ctx,
		`SELECT `+baselineColumns+` FROM benchmark_baselines base
		 WHERE replaced_at IS NULL AND method = (SELECT method FROM benchmarks b WHERE b.id = base.benchmark_id)
		   AND (benchmark_id, environment) IN (SELECT * FROM unnest($1::uuid[], $2::text[]))`, benchmarks, environments)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := map[BenchmarkPlace]*models.BenchmarkBaseline{}
	for rows.Next() {
		id, b, err := scanBaseline(rows)
		if err != nil {
			return nil, err
		}
		found[BenchmarkPlace{id, b.Environment}] = &b
	}
	return found, rows.Err()
}

// HasBaseline reports whether a benchmark has a baseline for the method in the
// environment.
func (r *BenchmarkRepo) HasBaseline(ctx context.Context, place BenchmarkPlace, method int) (has bool, err error) {
	err = r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM benchmark_baselines WHERE benchmark_id = $1 AND environment = $2 AND method = $3)`,
		place.BenchmarkID, place.Environment, method).Scan(&has)
	return has, err
}

// Baselines returns every baseline a benchmark had, the newest first, in one
// environment or, when it is empty, in all.
func (r *BenchmarkRepo) Baselines(ctx context.Context, benchmarkID uuid.UUID, environment string) ([]models.BenchmarkBaseline, error) {
	rows, _ := r.pool.Query(ctx, `SELECT `+baselineColumns+` FROM benchmark_baselines
		WHERE benchmark_id = $1 AND ($2 = '' OR environment = $2) ORDER BY created_at DESC, id`, benchmarkID, environment)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.BenchmarkBaseline, error) {
		_, b, err := scanBaseline(row)
		return b, err
	})
}

// SetBaseline puts b in force, and keeps the one it replaces.
func (r *BenchmarkRepo) SetBaseline(ctx context.Context, benchmarkID uuid.UUID, b models.BenchmarkBaseline) error {
	if _, err := r.pool.Exec(ctx, `UPDATE benchmark_baselines SET replaced_at = NOW()
		WHERE benchmark_id = $1 AND environment = $2 AND method = $3 AND replaced_at IS NULL`, benchmarkID, b.Environment, b.Method); err != nil {
		return err
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO benchmark_baselines (benchmark_id, environment, method, value, run_ids) VALUES ($1, $2, $3, $4, $5)`,
		benchmarkID, b.Environment, b.Method, b.Value, b.RunIDs)
	return err
}

// AddChange records a change to a benchmark.
func (r *BenchmarkRepo) AddChange(ctx context.Context, benchmarkID uuid.UUID, c models.BenchmarkChange) error {
	// pgx takes a text for JSON that is written already.
	for _, value := range []*any{&c.OldValue, &c.NewValue} {
		if text, ok := (*value).(string); ok {
			*value, _ = json.Marshal(text)
		}
	}
	_, err := r.pool.Exec(ctx,
		`INSERT INTO benchmark_changes (benchmark_id, field, environment, old_value, new_value, reason, approved_by, entered_by, entered_by_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		benchmarkID, c.Field, nullable(c.Environment), c.OldValue, c.NewValue, c.Reason, nullable(c.ApprovedBy), c.EnteredBy, models.PersonID(ctx))
	return err
}

// Changes returns what was changed about a benchmark, the newest first. An
// environment leaves out the baselines of the others.
func (r *BenchmarkRepo) Changes(ctx context.Context, benchmarkID uuid.UUID, environment string) ([]models.BenchmarkChange, error) {
	rows, _ := r.pool.Query(ctx,
		`SELECT field, COALESCE(environment, ''), old_value, new_value, reason, COALESCE(approved_by, ''), entered_by, created_at
		 FROM benchmark_changes WHERE benchmark_id = $1 AND ($2 = '' OR environment IS NULL OR environment = $2)
		 ORDER BY created_at DESC, field, id`, benchmarkID, environment)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.BenchmarkChange, error) {
		var c models.BenchmarkChange
		err := row.Scan(&c.Field, &c.Environment, &c.OldValue, &c.NewValue, &c.Reason, &c.ApprovedBy, &c.EnteredBy, &c.CreatedAt)
		return c, err
	})
}
