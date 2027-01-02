package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// clockDifference is how far ahead of this server's clock the time of a run may
// be. Runs go by when they were measured, so one from the future would stay the
// newest.
const clockDifference = 5 * time.Minute

// firstBenchmarkDay is the earliest a run can have been measured. An earlier
// time is a mistake, such as a date that was left at its zero.
var firstBenchmarkDay = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

const (
	maxBenchmarkError  = 2000
	maxBenchmarkDataOf = 100
)

// SendRun stores a run with its results, all or nothing, and reports whether it
// did: a run whose key the project has is answered as it is stored, with a
// warning when what was sent differs. The third
// compared result of a benchmark in an environment makes the baseline. by is
// who sends it. A refusal is an InvalidFieldError.
func (s *BenchmarkService) SendRun(ctx context.Context, project *models.Project, req models.SendBenchmarkRunRequest, by string) (run *models.BenchmarkRunDetail, stored bool, err error) {
	if err := prepare(&req, &by); err != nil {
		return nil, false, err
	}
	if req.RunKey == "" {
		return nil, false, &InvalidFieldError{Field: "run_key", Message: "is required: the job's own id for the run"}
	}
	var id uuid.UUID
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockProject(ctx, project.ID); err != nil {
			return err
		}
		// Before anything else of it is checked: the method may have gone up
		// since it was stored.
		known, err := s.repo.FindRun(ctx, project.ID, nil, req.RunKey)
		if err == nil {
			id = known.ID
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		stored = true
		if id, err = s.storeRun(ctx, project, req, by); err != nil || req.History {
			return err
		}
		return s.followRun(ctx, project, id, req.Environment, by)
	})
	if err != nil {
		return nil, false, err
	}
	run, err = s.GetRun(ctx, project, id)
	if err == nil && !stored && !sameRun(run, req) {
		run.Warning = fmt.Sprintf("run_key %s was sent before with other content. The stored run is unchanged, and nothing of this one was stored: "+
			"send a new measurement under a run_key of its own", req.RunKey)
	}
	return run, stored, err
}

// followRun lets the flags follow a run that was stored: of what it measured, and
// of everything else that has one in the environment, whose acceptance may have
// passed its last day.
func (s *BenchmarkService) followRun(ctx context.Context, project *models.Project, id uuid.UUID, environment, by string) error {
	places, err := s.repo.OpenFlagsIn(ctx, project.ID, environment)
	if err != nil {
		return err
	}
	results, err := s.repo.RunResults(ctx, id)
	if err != nil {
		return err
	}
	for _, res := range results {
		places = append(places, repository.BenchmarkPlace{BenchmarkID: res.BenchmarkID, Environment: environment})
	}
	return s.followUp(ctx, project.ID, places, cause{by: by, decidedBy: hadronItself, what: "how it stands now", runID: &id})
}

// sameRun reports whether a run that is sent again says what the stored one
// does. Who sends it, and the order of the results, make no difference.
func sameRun(stored *models.BenchmarkRunDetail, sent models.SendBenchmarkRunRequest) bool {
	if sent.Environment != stored.Environment || sent.Version != stored.Version || sent.Note != stored.Note || sent.History != stored.History ||
		sent.MeasuredAt == nil || sent.MeasuredAt.Sub(stored.MeasuredAt).Abs() > time.Microsecond || // which the database rounds to
		len(sent.Results) != len(stored.Results) {
		return false
	}
	results := make(map[string]models.SendBenchmarkResult, len(stored.Results))
	for _, r := range stored.Results {
		results[r.Key] = models.SendBenchmarkResult{Key: r.Key, Method: r.Method, First: r.First, Second: r.Second, DataSize: r.DataSize, Error: r.Error}
	}
	for _, r := range sent.Results {
		if !reflect.DeepEqual(results[r.Key], r) {
			return false
		}
		delete(results, r.Key) // a second one of the same key is another run
	}
	return true
}

func (s *BenchmarkService) storeRun(ctx context.Context, project *models.Project, req models.SendBenchmarkRunRequest, by string) (uuid.UUID, error) {
	run := &models.BenchmarkRun{RunKey: req.RunKey, Note: req.Note, History: req.History, SentBy: by}
	var errs [2]error
	run.Environment, errs[0] = requiredText("environment", req.Environment)
	run.Version, errs[1] = requiredText("version", req.Version)
	if err := firstError(errs[:]...); err != nil {
		return uuid.Nil, err
	}
	switch {
	case req.MeasuredAt == nil || req.MeasuredAt.IsZero():
		return uuid.Nil, &InvalidFieldError{Field: "measured_at", Message: "is required: when the first measurement began"}
	case req.MeasuredAt.Before(firstBenchmarkDay):
		return uuid.Nil, &InvalidFieldError{Field: "measured_at", Message: "is before 2000-01-01"}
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
			DataSize: sent.DataSize, Error: sent.Error, Compared: !req.History && b.Kind.Comparable(sent.First, sent.Second)}
	}

	id, err := s.repo.AddRun(ctx, project.ID, run)
	if err != nil {
		return uuid.Nil, err
	}
	var compared []repository.BenchmarkPlace
	for i := range results {
		if err := s.repo.AddResult(ctx, id, &results[i]); err != nil {
			return uuid.Nil, err
		}
		if results[i].Compared {
			compared = append(compared, repository.BenchmarkPlace{BenchmarkID: results[i].BenchmarkID, Environment: run.Environment})
		}
	}
	baselines, err := s.repo.BaselinesInForce(ctx, compared)
	if err != nil {
		return uuid.Nil, err
	}
	for i := range results {
		place := repository.BenchmarkPlace{BenchmarkID: results[i].BenchmarkID, Environment: run.Environment}
		if results[i].Compared && baselines[place] == nil {
			if err := s.firstBaseline(ctx, project.ID, place, results[i].Method, by); err != nil {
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
		if size.Count < 0 || size.Of == "" {
			return refuse("data_size needs a count of zero or more and what it is of")
		}
		if err := CheckLength(at+".data_size.of", size.Of, maxBenchmarkDataOf); err != nil {
			return err
		}
	}
	if sent.Error != "" {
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
		case !valueInRange(&m.Value) || !valueInRange(m.Low) || !valueInRange(m.High):
			return refuse("value, low and high must be from 0 to %s", amount(models.MaxBenchmarkValue))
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

func valueInRange(value *float64) bool {
	return value == nil || *value >= 0 && *value <= models.MaxBenchmarkValue
}

// firstBaseline makes the baseline from the median of the first runs, once
// there are enough. It is fixed from then on: a run that arrives later with an
// earlier time, or the voiding of one of these, does not move it. A result that
// was accepted, over its target, before there was a baseline may be worse than
// this one, which nobody has accepted.
func (s *BenchmarkService) firstBaseline(ctx context.Context, projectID uuid.UUID, place repository.BenchmarkPlace, method int, by string) error {
	benchmarkID, environment := place.BenchmarkID, place.Environment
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
	if err := s.repo.AddChange(ctx, benchmarkID, models.BenchmarkChange{Field: models.BenchmarkFieldBaseline, Environment: environment,
		NewValue: baseline.Value, Reason: fmt.Sprintf("The median of the first %d runs", models.BaselineRuns), EnteredBy: by}); err != nil {
		return err
	}
	last, err := s.repo.LastFlag(ctx, place)
	if err != nil || last == nil || !acceptanceLeft(last) {
		return err
	}
	b, err := s.repo.Find(ctx, projectID, &benchmarkID, "")
	if err != nil {
		return err
	}
	accepted := &models.BenchmarkResult{First: &models.BenchmarkMeasurement{Value: *last.AcceptedValue}}
	if models.JudgeBenchmark(b, &baseline.Value, accepted).State != models.BenchmarkWorse {
		return nil
	}
	return s.endAccepted(ctx, place, nil, "the result is worse than its first baseline too", "", by)
}

// Runs returns a page of the project's runs, the newest measured first, in one
// environment or, when it is empty, in all, and how many there are.
func (s *BenchmarkService) Runs(ctx context.Context, project *models.Project, environment string, page models.PaginationParams) ([]models.BenchmarkRun, int, error) {
	if err := cleanText("environment", &environment); err != nil {
		return nil, 0, err
	}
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
// the reason. One that is voided already stays as it is. It takes an approval
// where it would make things look better: see clears. by is who enters it.
func (s *BenchmarkService) VoidRun(ctx context.Context, project *models.Project, id uuid.UUID, req models.VoidBenchmarkRunRequest, by string) (*models.BenchmarkRunDetail, error) {
	if err := prepare(&req, &by); err != nil {
		return nil, err
	}
	if _, err := requiredText("reason", req.Reason); err != nil {
		return nil, err
	}
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockProject(ctx, project.ID); err != nil {
			return err
		}
		run, err := s.GetRun(ctx, project, id)
		if err != nil || run.VoidedAt != nil {
			return err
		}
		void := func() error { return s.repo.VoidRun(ctx, id, req.Reason, by, req.ApprovedBy) }
		follow := func() error {
			places := make([]repository.BenchmarkPlace, len(run.Results))
			for i, res := range run.Results {
				places[i] = repository.BenchmarkPlace{BenchmarkID: res.BenchmarkID, Environment: run.Environment}
			}
			decidedBy := req.ApprovedBy
			if decidedBy == "" {
				decidedBy = by
			}
			if err := s.endAccepted(ctx, repository.BenchmarkPlace{}, &id, "the run it was given for was voided", req.ApprovedBy, by); err != nil {
				return err
			}
			return s.followUp(ctx, project.ID, places, cause{by: by, decidedBy: decidedBy, what: "the run of version " + run.Version + " was voided"})
		}
		if req.ApprovedBy != "" {
			if err := void(); err != nil {
				return err
			}
			return follow()
		}
		cleared, err := s.clears(ctx, project, run, void)
		if err != nil {
			return err
		}
		if len(cleared) > 0 {
			return &ApprovalRequiredError{What: cleared} // which undoes the voiding
		}
		return follow()
	})
	if err != nil {
		return nil, err
	}
	return s.GetRun(ctx, project, id)
}

// clears voids the run and says what that makes look better than it was: a
// benchmark that was worse or over target and is less so or no longer, a result
// that would have gone into a first baseline, or one of an earlier method, which
// shows what a new baseline hid. Without this rule a
// slowdown could be voided away and become the baseline of the next method.
func (s *BenchmarkService) clears(ctx context.Context, project *models.Project, run *models.BenchmarkRunDetail, void func() error) ([]string, error) {
	var cleared, keys []string
	var places []repository.BenchmarkPlace
	for _, res := range run.Results {
		if !res.Compared {
			continue // nothing is judged by it
		}
		place := repository.BenchmarkPlace{BenchmarkID: res.BenchmarkID, Environment: run.Environment}
		keys, places = append(keys, res.Key), append(places, place)
		has, err := s.repo.HasBaseline(ctx, place, res.Method)
		if err != nil {
			return nil, err
		}
		if !has {
			cleared = append(cleared, fmt.Sprintf("the run has a result of %s from before there is a baseline in %s", res.Key, run.Environment))
		}
	}
	benchmarks, err := s.repo.ByKeys(ctx, project.ID, keys)
	if err != nil {
		return nil, err
	}
	for _, b := range benchmarks {
		for _, res := range run.Results {
			if res.BenchmarkID == b.ID && res.Compared && res.Method < b.Method {
				cleared = append(cleared, fmt.Sprintf("the run has a result of %s by its earlier method %d, which shows what that method ended with", b.Key, res.Method))
			}
		}
	}
	before, err := s.standing(ctx, benchmarks, places)
	if err != nil {
		return nil, err
	}
	if err := void(); err != nil {
		return nil, err
	}
	after, err := s.standing(ctx, benchmarks, places)
	if err != nil {
		return nil, err
	}
	for _, b := range benchmarks {
		place := repository.BenchmarkPlace{BenchmarkID: b.ID, Environment: run.Environment}
		was, is := before[place], after[place]
		if was.verdict.Bad() && (is.result == nil || b.Better.Looser(*is.result.Value, *was.result.Value)) {
			cleared = append(cleared, fmt.Sprintf("%s is worse or over target in %s, and would be less so or no longer without this run", b.Key, run.Environment))
		}
	}
	return cleared, nil
}
