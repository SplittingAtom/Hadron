package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
)

// clockDifference is how far ahead of this server's clock the time of a run may
// be. Runs go by when they were measured, so one from the future would stay the
// newest.
const clockDifference = 5 * time.Minute

const (
	maxBenchmarkError  = 2000
	maxBenchmarkDataOf = 100
)

// SendRun stores a run with its results, all or nothing, and reports whether it
// did: a run whose key the project has is answered as it is stored. The third
// compared result of a benchmark in an environment makes the baseline. by is
// who sends it. A refusal is an InvalidFieldError.
func (s *BenchmarkService) SendRun(ctx context.Context, project *models.Project, req models.SendBenchmarkRunRequest, by string) (run *models.BenchmarkRunDetail, stored bool, err error) {
	runKey := strings.TrimSpace(req.RunKey)
	if runKey == "" {
		return nil, false, &InvalidFieldError{Field: "run_key", Message: "is required: the job's own id for the run"}
	}
	if err := firstError(checkLengths(req), CheckActor(by)); err != nil {
		return nil, false, err
	}
	var id uuid.UUID
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockProject(ctx, project.ID); err != nil {
			return err
		}
		// Before anything else of it is checked: the method may have gone up
		// since it was stored.
		known, err := s.repo.FindRun(ctx, project.ID, nil, runKey)
		if err == nil {
			id = known.ID
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		stored = true
		id, err = s.storeRun(ctx, project, runKey, req, by)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	run, err = s.GetRun(ctx, project, id)
	return run, stored, err
}

func (s *BenchmarkService) storeRun(ctx context.Context, project *models.Project, runKey string, req models.SendBenchmarkRunRequest, by string) (uuid.UUID, error) {
	run := &models.BenchmarkRun{RunKey: runKey, Note: noteText(req.Note), History: req.History, SentBy: by}
	var errs [2]error
	run.Environment, errs[0] = requiredText("environment", req.Environment)
	run.Version, errs[1] = requiredText("version", req.Version)
	if err := firstError(errs[:]...); err != nil {
		return uuid.Nil, err
	}
	switch {
	case req.MeasuredAt == nil || req.MeasuredAt.IsZero():
		return uuid.Nil, &InvalidFieldError{Field: "measured_at", Message: "is required: when the first measurement began"}
	case time.Until(*req.MeasuredAt) > clockDifference:
		return uuid.Nil, &InvalidFieldError{Field: "measured_at", Message: "is in the future"}
	case len(req.Results) == 0:
		return uuid.Nil, &InvalidFieldError{Field: "results", Message: "is required: at least one result"}
	}
	run.MeasuredAt = *req.MeasuredAt

	benchmarks, err := s.measured(ctx, project, req)
	if err != nil {
		return uuid.Nil, err
	}
	results := make([]models.BenchmarkResult, len(req.Results))
	for i, sent := range req.Results {
		b := benchmarks[sent.Key]
		if err := checkResult(fmt.Sprintf("results[%d] (%s)", i, sent.Key), b.Kind, req.History, sent); err != nil {
			return uuid.Nil, err
		}
		results[i] = models.BenchmarkResult{BenchmarkID: b.ID, Method: sent.Method, First: sent.First, Second: sent.Second,
			DataSize: sent.DataSize, Error: noteText(sent.Error), Compared: !req.History && b.Kind.Comparable(sent.First, sent.Second)}
	}

	id, err := s.repo.AddRun(ctx, project.ID, run)
	if err != nil {
		return uuid.Nil, err
	}
	var compared []uuid.UUID
	var environments []string
	for i := range results {
		if err := s.repo.AddResult(ctx, id, &results[i]); err != nil {
			return uuid.Nil, err
		}
		if results[i].Compared {
			compared, environments = append(compared, results[i].BenchmarkID), append(environments, run.Environment)
		}
	}
	baselines, err := s.repo.BaselinesInForce(ctx, compared, environments)
	if err != nil {
		return uuid.Nil, err
	}
	for i := range results {
		if res := &results[i]; res.Compared && baselines[res.BenchmarkID] == nil {
			if err := s.firstBaseline(ctx, res.BenchmarkID, run.Environment, res.Method, by); err != nil {
				return uuid.Nil, err
			}
		}
	}
	return id, nil
}

// measured returns the benchmarks a run has results for, by key. It refuses a
// run that names one the project has not, one twice, or one by another method
// than its current, and names each.
func (s *BenchmarkService) measured(ctx context.Context, project *models.Project, req models.SendBenchmarkRunRequest) (map[string]models.Benchmark, error) {
	keys := make([]string, len(req.Results))
	for i, sent := range req.Results {
		keys[i] = sent.Key
	}
	list, err := s.repo.ByKeys(ctx, project.ID, keys)
	if err != nil {
		return nil, err
	}
	found := make(map[string]models.Benchmark, len(list))
	for _, b := range list {
		found[b.Key] = b
	}
	var wrong []string
	seen := map[string]bool{}
	for _, sent := range req.Results {
		b, known := found[sent.Key]
		switch {
		case !known:
			wrong = append(wrong, fmt.Sprintf("no benchmark %q", sent.Key))
		case seen[sent.Key]:
			wrong = append(wrong, fmt.Sprintf("%s is there twice", sent.Key))
		case req.History && (sent.Method < 1 || sent.Method > models.MaxBenchmarkMethod):
			wrong = append(wrong, fmt.Sprintf("%s has no method", sent.Key))
		case !req.History && sent.Method != b.Method:
			wrong = append(wrong, fmt.Sprintf("%s is at method %d and the run has method %d", sent.Key, b.Method, sent.Method))
		}
		seen[sent.Key] = true
	}
	if len(wrong) > 0 {
		return nil, &InvalidFieldError{Field: "results", Message: strings.Join(wrong, "; ") + ". Nothing of the run was stored"}
	}
	return found, nil
}

// checkResult refuses a result that lacks what its kind needs.
func checkResult(at string, kind models.BenchmarkKind, history bool, sent models.SendBenchmarkResult) error {
	refuse := func(format string, args ...any) error {
		return &InvalidFieldError{Field: at, Message: fmt.Sprintf(format, args...)}
	}
	if err := CheckLength(at+".error", sent.Error, maxBenchmarkError); err != nil {
		return err
	}
	if size := sent.DataSize; size != nil {
		if size.Count < 0 || strings.TrimSpace(size.Of) == "" {
			return refuse("data_size needs a count of zero or more and what it is of")
		}
		if err := CheckLength(at+".data_size.of", size.Of, maxBenchmarkDataOf); err != nil {
			return err
		}
	}
	if strings.TrimSpace(sent.Error) != "" {
		if sent.First != nil || sent.Second != nil {
			return refuse("send either an error or measurements, and not both")
		}
		return nil
	}
	switch {
	case sent.First == nil:
		return refuse("needs first, or an error that says why it could not be measured")
	case kind == models.BenchmarkTimed && !history && sent.Second == nil:
		return refuse("is timed, and needs both first and second")
	case kind != models.BenchmarkTimed && sent.Second != nil:
		return refuse("is %s, and is measured once: send first only", kind)
	}
	for _, m := range []*models.BenchmarkMeasurement{sent.First, sent.Second} {
		switch {
		case m == nil:
		case m.Value < 0 || m.Low != nil && *m.Low < 0 || m.High != nil && *m.High < 0:
			return refuse("value, low and high must be zero or more")
		case m.Low != nil && m.High != nil && *m.Low > *m.High:
			return refuse("low is above high")
		case m.Samples != nil && (*m.Samples < 0 || *m.Samples > math.MaxInt32):
			return refuse("samples must be from 0 to %d", math.MaxInt32)
		case m.Samples == nil && kind != models.BenchmarkExact && !history:
			return refuse("is %s, and needs samples", kind)
		}
	}
	return nil
}

// firstBaseline makes the baseline from the median of the first runs, once
// there are enough. It is fixed from then on: a run that arrives later with an
// earlier time, or the voiding of one of these, does not move it.
func (s *BenchmarkService) firstBaseline(ctx context.Context, benchmarkID uuid.UUID, environment string, method int, by string) error {
	first, err := s.repo.FirstCompared(ctx, benchmarkID, environment, method, models.BaselineRuns)
	if err != nil || len(first) < models.BaselineRuns {
		return err
	}
	values := make([]float64, len(first))
	runs := make([]uuid.UUID, len(first))
	for i, res := range first {
		values[i], runs[i] = *res.Value, res.Run.ID
	}
	baseline := models.BenchmarkBaseline{Environment: environment, Method: method, Value: models.Median(values), RunIDs: runs}
	if err := s.repo.SetBaseline(ctx, benchmarkID, baseline); err != nil {
		return err
	}
	return s.repo.AddChange(ctx, benchmarkID, models.BenchmarkChange{Field: models.BenchmarkFieldBaseline, Environment: environment,
		NewValue: baseline.Value, Reason: fmt.Sprintf("The median of the first %d runs", models.BaselineRuns), EnteredBy: by})
}

// Runs returns a page of the project's runs, the newest measured first, in one
// environment or, when it is empty, in all, and how many there are.
func (s *BenchmarkService) Runs(ctx context.Context, project *models.Project, environment string, page models.PaginationParams) ([]models.BenchmarkRun, int, error) {
	return s.repo.Runs(ctx, project.ID, environment, page)
}

// GetRun returns a run with its results, a voided one too, or pgx.ErrNoRows.
func (s *BenchmarkService) GetRun(ctx context.Context, project *models.Project, id uuid.UUID) (*models.BenchmarkRunDetail, error) {
	run, err := s.repo.FindRun(ctx, project.ID, &id, "")
	if err != nil {
		return nil, err
	}
	results, err := s.repo.RunResults(ctx, id)
	if err != nil {
		return nil, err
	}
	for i := range results {
		results[i].Run = nil
	}
	return &models.BenchmarkRunDetail{BenchmarkRun: *run, Results: results}, nil
}

// VoidRun takes a bad run out of every comparison. It stays to be seen, with
// the reason. One that is voided already stays as it is.
func (s *BenchmarkService) VoidRun(ctx context.Context, project *models.Project, id uuid.UUID, req models.VoidBenchmarkRunRequest, by string) (*models.BenchmarkRunDetail, error) {
	reason, err := requiredText("reason", req.Reason)
	if err := firstError(err, checkLengths(req), CheckActor(by)); err != nil {
		return nil, err
	}
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockProject(ctx, project.ID); err != nil {
			return err
		}
		if _, err := s.repo.FindRun(ctx, project.ID, &id, ""); err != nil {
			return err
		}
		return s.repo.VoidRun(ctx, id, reason, by)
	})
	if err != nil {
		return nil, err
	}
	return s.GetRun(ctx, project, id)
}
