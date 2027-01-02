package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// BenchmarkService holds the rules for benchmarks. A project measures itself
// and sends the runs; what is stored is never changed, only voided. Anyone who
// works in the project may make a baseline, a limit or a target stricter;
// anything looser needs a recorded approval. How a benchmark stands is
// models.JudgeBenchmark's to say.
type BenchmarkService struct {
	tx    *repository.Transactor
	repo  *repository.BenchmarkRepo
	short *ShortReferenceService
}

func NewBenchmarkService(tx *repository.Transactor, repo *repository.BenchmarkRepo, short *ShortReferenceService) *BenchmarkService {
	return &BenchmarkService{tx: tx, repo: repo, short: short}
}

// ApprovalRequiredError refuses what makes a benchmark looser when the request
// names nobody who approved it.
type ApprovalRequiredError struct{ What []string }

func (e *ApprovalRequiredError) Error() string {
	return strings.Join(e.What, "; ") + ": this needs the approval of a Project Admin or the owner. " +
		"Send approved_by with who gave it, and reason. Never enter an approval that nobody gave"
}

// DuplicateBenchmarkError refuses a second benchmark with a key.
type DuplicateBenchmarkError struct{ Key string }

func (e *DuplicateBenchmarkError) Error() string {
	return fmt.Sprintf("key: the project already has a benchmark %s", e.Key)
}

// benchmarkKeyPattern keeps a key usable in a path and a script.
var benchmarkKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// Find returns the benchmark that ref names, by its reference, key or UUID, or
// pgx.ErrNoRows.
func (s *BenchmarkService) Find(ctx context.Context, project *models.Project, ref string) (*models.Benchmark, error) {
	if kind, _, _, ok := models.ParseShortRef(ref); ok && kind == models.ShortRefBenchmark || uuid.Validate(ref) == nil {
		id, err := s.short.Resolve(ctx, project, models.ShortRefBenchmark, ref)
		var unknown *UnknownReferenceError
		if errors.As(err, &unknown) {
			return nil, pgx.ErrNoRows
		}
		if err != nil {
			return nil, err
		}
		return s.repo.Find(ctx, project.ID, &id, "")
	}
	return s.repo.Find(ctx, project.ID, nil, ref)
}

// Get is Find with how the benchmark stands in an environment, or, when that is
// empty, in the one of its newest run.
func (s *BenchmarkService) Get(ctx context.Context, project *models.Project, ref, environment string) (*models.BenchmarkStatus, error) {
	b, err := s.Find(ctx, project, ref)
	if err != nil {
		return nil, err
	}
	return s.status(ctx, b, environment)
}

func (s *BenchmarkService) status(ctx context.Context, b *models.Benchmark, environment string) (*models.BenchmarkStatus, error) {
	all, err := s.statuses(ctx, []models.Benchmark{*b}, environment)
	if err != nil {
		return nil, err
	}
	return &all[0], nil
}

// List returns a page of the project's benchmarks, each with how it stands, and
// how many there are.
func (s *BenchmarkService) List(ctx context.Context, project *models.Project, environment string, page models.PaginationParams) ([]models.BenchmarkStatus, int, error) {
	list, total, err := s.repo.List(ctx, project.ID, page)
	if err != nil {
		return nil, 0, err
	}
	statuses, err := s.statuses(ctx, list, environment)
	return statuses, total, err
}

func (s *BenchmarkService) statuses(ctx context.Context, list []models.Benchmark, environment string) ([]models.BenchmarkStatus, error) {
	out := make([]models.BenchmarkStatus, len(list))
	at := make(map[uuid.UUID]int, len(list))
	ids := make([]uuid.UUID, len(list))
	for i, b := range list {
		out[i] = models.BenchmarkStatus{Benchmark: b, Environment: environment, Environments: []string{}}
		at[b.ID], ids[i] = i, b.ID
	}
	places, err := s.repo.Environments(ctx, ids)
	if err != nil {
		return nil, err
	}
	newest := make([]time.Time, len(list))
	compared := map[string]int{} // by benchmark and environment
	for _, place := range places {
		i := at[place.BenchmarkID]
		out[i].Environments = append(out[i].Environments, place.Name)
		compared[place.BenchmarkID.String()+place.Name] = place.Compared
		if environment == "" && place.Newest != nil && place.Newest.After(newest[i]) {
			newest[i], out[i].Environment = *place.Newest, place.Name
		}
	}
	environments := make([]string, len(list))
	for i := range out {
		environments[i] = out[i].Environment
		out[i].ComparedRuns = compared[out[i].ID.String()+out[i].Environment]
	}
	latest, err := s.newest(ctx, ids, environments, false, false)
	if err != nil {
		return nil, err
	}
	judged, err := s.newest(ctx, ids, environments, true, false)
	if err != nil {
		return nil, err
	}
	baselines, err := s.repo.BaselinesInForce(ctx, ids, environments)
	if err != nil {
		return nil, err
	}
	for i := range out {
		b := &out[i]
		b.Latest, b.Judged, b.Baseline = latest[b.ID], judged[b.ID], baselines[b.ID]
		b.BenchmarkVerdict = models.JudgeBenchmark(&b.Benchmark, baselineValue(b.Baseline), b.Judged)
		if b.Judged != nil && b.Judged.Run.ID == b.Latest.Run.ID {
			b.Judged = nil
		}
	}
	return out, nil
}

func (s *BenchmarkService) newest(ctx context.Context, ids []uuid.UUID, environments []string, judged, measured bool) (map[uuid.UUID]*models.BenchmarkResult, error) {
	results, err := s.repo.Newest(ctx, ids, environments, judged, measured)
	found := make(map[uuid.UUID]*models.BenchmarkResult, len(results))
	for i := range results {
		found[results[i].BenchmarkID] = &results[i]
	}
	return found, err
}

func baselineValue(b *models.BenchmarkBaseline) *float64 {
	if b == nil {
		return nil
	}
	return &b.Value
}

// History returns a benchmark's results, up to limit of them, its baselines and
// its changes, in one environment or, when it is empty, in all.
func (s *BenchmarkService) History(ctx context.Context, project *models.Project, ref, environment string, limit int) (*models.BenchmarkHistory, error) {
	b, err := s.Find(ctx, project, ref)
	if err != nil {
		return nil, err
	}
	h := &models.BenchmarkHistory{}
	if h.Results, err = s.repo.Results(ctx, b.ID, environment, limit); err != nil {
		return nil, err
	}
	if h.Baselines, err = s.repo.Baselines(ctx, b.ID, environment); err != nil {
		return nil, err
	}
	h.Changes, err = s.repo.Changes(ctx, b.ID, environment)
	return h, err
}

// benchmarkAmount checks a number that is sent in the benchmark's unit, or a
// limit.
func benchmarkAmount(field string, value, most float64) error {
	if value < 0 || value > most {
		if most == math.MaxFloat64 {
			return &InvalidFieldError{Field: field, Message: "must be zero or more"}
		}
		return &InvalidFieldError{Field: field, Message: fmt.Sprintf("must be from 0 to %s", amount(most))}
	}
	return nil
}

func amount(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }

func requiredText(field, sent string) (string, error) {
	text := noteText(sent)
	if text == "" {
		return "", &InvalidFieldError{Field: field, Message: "is required"}
	}
	return text, nil
}

// changeSet collects what one request changes about a benchmark.
type changeSet struct {
	approval models.BenchmarkApproval
	by       string
	changes  []models.BenchmarkChange
	looser   []string
}

func newChangeSet(approval models.BenchmarkApproval, by string) *changeSet {
	approval.Reason, approval.ApprovedBy = noteText(approval.Reason), strings.TrimSpace(approval.ApprovedBy)
	return &changeSet{approval: approval, by: by}
}

func (c *changeSet) approved() bool { return c.approval.ApprovedBy != "" }

// add records a change. looser says, when it is not empty, why it needs
// approval.
func (c *changeSet) add(field models.BenchmarkField, environment string, old, new any, looser string) {
	c.changes = append(c.changes, models.BenchmarkChange{Field: field, Environment: environment, OldValue: old, NewValue: new,
		Reason: c.approval.Reason, ApprovedBy: c.approval.ApprovedBy, EnteredBy: c.by})
	if looser != "" {
		c.looser = append(c.looser, looser)
	}
}

// check refuses changes that lack an approval or a reason.
func (c *changeSet) check() error {
	if len(c.looser) > 0 && !c.approved() {
		return &ApprovalRequiredError{What: c.looser}
	}
	if len(c.changes) > 0 && c.approval.Reason == "" {
		return &InvalidFieldError{Field: "reason", Message: "is required: a change to what a benchmark is held to is kept with why it was made"}
	}
	return nil
}

func (s *BenchmarkService) record(ctx context.Context, benchmarkID uuid.UUID, c *changeSet) error {
	for _, change := range c.changes {
		if err := s.repo.AddChange(ctx, benchmarkID, change); err != nil {
			return err
		}
	}
	return nil
}

// setLimit changes b's limit. from is what it is compared with.
func (c *changeSet) setLimit(b *models.Benchmark, from, limit float64) error {
	if err := benchmarkAmount("limit_percent", limit, models.MaxBenchmarkLimit); err != nil {
		return err
	}
	if limit != from {
		looser := ""
		if limit > from {
			looser = fmt.Sprintf("the limit would be wider, %s %% in place of %s %%", amount(limit), amount(from))
		}
		c.add(models.BenchmarkFieldLimit, "", from, limit, looser)
	}
	b.LimitPercent = limit
	return nil
}

// setTarget changes b's target. With an approval it counts from now on. An
// approved one that is made stricter goes on counting: were it a proposal
// again, making it stricter would be a way to stop missing it.
func (c *changeSet) setTarget(b *models.Benchmark, target float64) error {
	if err := benchmarkAmount("target", target, math.MaxFloat64); err != nil {
		return err
	}
	var old any
	if b.Target != nil {
		old = *b.Target
		if *b.Target == target && (b.TargetApproved || !c.approved()) {
			return nil
		}
	}
	looser := ""
	if b.TargetApproved && b.Better.Looser(*b.Target, target) {
		looser = fmt.Sprintf("the approved target would be easier, %s in place of %s %s", amount(target), amount(*b.Target), b.Unit)
	}
	c.add(models.BenchmarkFieldTarget, "", old, target, looser)
	b.Target, b.TargetReason = &target, c.approval.Reason
	if c.approved() {
		now := time.Now().UTC()
		b.TargetApproved, b.TargetApprovedBy, b.TargetApprovedAt = true, c.approval.ApprovedBy, &now
	}
	return nil
}

// Define stores a new benchmark. by is who enters it. A refusal is an
// InvalidFieldError, an ApprovalRequiredError or a DuplicateBenchmarkError.
func (s *BenchmarkService) Define(ctx context.Context, project *models.Project, req models.CreateBenchmarkRequest, by string) (*models.BenchmarkStatus, error) {
	b := &models.Benchmark{ProjectID: project.ID, Key: strings.TrimSpace(req.Key), Better: req.Better, Kind: req.Kind, CreatedBy: by}
	var errs [4]error
	b.Name, errs[0] = requiredText("name", req.Name)
	b.Area, errs[1] = requiredText("area", req.Area)
	b.Unit, errs[2] = requiredText("unit", req.Unit)
	b.How, errs[3] = requiredText("how", req.How)
	if err := firstError(checkLengths(req), CheckActor(by), checkBenchmarkKey(b.Key), firstError(errs[:]...)); err != nil {
		return nil, err
	}
	switch {
	case b.Better == "":
		return nil, &InvalidFieldError{Field: "better", Message: "is required: lower or higher"}
	case b.Kind == "":
		return nil, &InvalidFieldError{Field: "kind", Message: "is required: timed, exact or observed"}
	}

	c := newChangeSet(req.BenchmarkApproval, by)
	b.LimitPercent = b.Kind.DefaultLimit()
	if req.LimitPercent != nil {
		if err := c.setLimit(b, b.LimitPercent, *req.LimitPercent); err != nil {
			return nil, err
		}
	}
	if req.Target != nil {
		if err := c.setTarget(b, *req.Target); err != nil {
			return nil, err
		}
	}
	if err := c.check(); err != nil {
		return nil, err
	}
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockProject(ctx, project.ID); err != nil {
			return err
		}
		created, err := s.repo.Create(ctx, b)
		if errors.Is(err, pgx.ErrNoRows) {
			return &DuplicateBenchmarkError{Key: b.Key}
		}
		if err != nil {
			return err
		}
		b = created
		return s.record(ctx, b.ID, c)
	})
	if err != nil {
		return nil, err
	}
	return s.status(ctx, b, "")
}

func checkBenchmarkKey(key string) error {
	kind, _, _, isRef := models.ParseShortRef(key)
	switch {
	case key == "":
		return &InvalidFieldError{Field: "key", Message: "is required: a short name for the script to use, such as ticket-read"}
	case !benchmarkKeyPattern.MatchString(key):
		return &InvalidFieldError{Field: "key", Message: "must start with a lower-case letter or a digit and hold only lower-case letters, digits, dots, hyphens and underscores"}
	case isRef && kind == models.ShortRefBenchmark, uuid.Validate(key) == nil:
		return &InvalidFieldError{Field: "key", Message: "must not look like a benchmark's reference or a UUID"}
	}
	return nil
}

// Update changes a benchmark. Besides the refusals of Define there is
// pgx.ErrNoRows, as in everything below that names a benchmark.
func (s *BenchmarkService) Update(ctx context.Context, project *models.Project, ref string, req models.UpdateBenchmarkRequest, by string) (*models.BenchmarkStatus, error) {
	if err := firstError(checkLengths(req), CheckActor(by)); err != nil {
		return nil, err
	}
	if req.Name == nil && req.Area == nil && req.How == nil && req.LimitPercent == nil && req.Target == nil && req.Method == nil && req.Active == nil {
		return nil, &InvalidFieldError{Field: "name", Message: "nothing to change: send at least one of name, area, how, limit_percent, target, method and active"}
	}
	b, err := s.change(ctx, project, ref, func(ctx context.Context, b *models.Benchmark) (*changeSet, error) {
		for _, text := range []struct {
			field string
			sent  *string
			to    *string
		}{{"name", req.Name, &b.Name}, {"area", req.Area, &b.Area}, {"how", req.How, &b.How}} {
			if text.sent == nil {
				continue
			}
			var err error
			if *text.to, err = requiredText(text.field, *text.sent); err != nil {
				return nil, err
			}
		}
		c := newChangeSet(req.BenchmarkApproval, by)
		if req.Method != nil && *req.Method != b.Method {
			// Judged by what the benchmark was held to before this request.
			if err := s.raiseMethod(ctx, c, b, *req.Method); err != nil {
				return nil, err
			}
		}
		if req.LimitPercent != nil {
			if err := c.setLimit(b, b.LimitPercent, *req.LimitPercent); err != nil {
				return nil, err
			}
		}
		if req.Target != nil {
			if err := c.setTarget(b, *req.Target); err != nil {
				return nil, err
			}
		}
		if req.Active != nil && *req.Active != b.Active {
			looser := ""
			if !*req.Active {
				looser = "the benchmark would be switched off"
			}
			c.add(models.BenchmarkFieldActive, "", b.Active, *req.Active, looser)
			b.Active = *req.Active
		}
		return c, nil
	})
	if err != nil {
		return nil, err
	}
	return s.status(ctx, b, "")
}

// change locks the benchmark ref names, hands it to edit, and stores it with
// the changes edit returns.
func (s *BenchmarkService) change(ctx context.Context, project *models.Project, ref string, edit func(context.Context, *models.Benchmark) (*changeSet, error)) (b *models.Benchmark, err error) {
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockProject(ctx, project.ID); err != nil {
			return err
		}
		if b, err = s.Find(ctx, project, ref); err != nil {
			return err
		}
		c, err := edit(ctx, b)
		if err != nil {
			return err
		}
		if err := c.check(); err != nil {
			return err
		}
		if err := s.repo.Save(ctx, b); err != nil {
			return err
		}
		return s.record(ctx, b.ID, c)
	})
	if err != nil {
		return nil, err
	}
	return s.repo.Find(ctx, project.ID, &b.ID, "")
}

// raiseMethod gives b a higher method, with which a new baseline starts. That
// needs approval while b is worse or over target anywhere, by its newest result
// that was measured: a failed run does not hide a slowdown.
func (s *BenchmarkService) raiseMethod(ctx context.Context, c *changeSet, b *models.Benchmark, method int) error {
	if method < b.Method || method > models.MaxBenchmarkMethod {
		return &InvalidFieldError{Field: "method", Message: fmt.Sprintf("only goes up: it is %d now, and the most is %d", b.Method, models.MaxBenchmarkMethod)}
	}
	places, err := s.repo.Environments(ctx, []uuid.UUID{b.ID})
	if err != nil {
		return err
	}
	var bad []string
	for _, place := range places {
		ids, environments := []uuid.UUID{b.ID}, []string{place.Name}
		newest, err := s.newest(ctx, ids, environments, true, true)
		if err != nil {
			return err
		}
		baselines, err := s.repo.BaselinesInForce(ctx, ids, environments)
		if err != nil {
			return err
		}
		if models.JudgeBenchmark(b, baselineValue(baselines[b.ID]), newest[b.ID]).Bad() {
			bad = append(bad, place.Name)
		}
	}
	looser := ""
	if len(bad) > 0 {
		looser = "a new method starts a new baseline, and the benchmark is worse or over target in " + strings.Join(bad, ", ")
	}
	c.add(models.BenchmarkFieldMethod, "", b.Method, method, looser)
	b.Method = method
	return nil
}

// SetBaseline puts another baseline in force for the benchmark's current
// method: a run's result, or a value. One that is looser needs approval, and so
// does one where there is none yet, in place of the median of the first runs.
func (s *BenchmarkService) SetBaseline(ctx context.Context, project *models.Project, ref string, req models.SetBenchmarkBaselineRequest, by string) (*models.BenchmarkStatus, error) {
	if err := firstError(checkLengths(req), CheckActor(by)); err != nil {
		return nil, err
	}
	environment := strings.TrimSpace(req.Environment)
	switch {
	case (req.RunID == nil) == (req.Value == nil):
		return nil, &InvalidFieldError{Field: "run_id", Message: "send either run_id or value, and not both"}
	case req.Value != nil && environment == "":
		return nil, &InvalidFieldError{Field: "environment", Message: "is required with value"}
	}
	b, err := s.change(ctx, project, ref, func(ctx context.Context, b *models.Benchmark) (*changeSet, error) {
		next := models.BenchmarkBaseline{Method: b.Method, RunIDs: []uuid.UUID{}}
		if req.Value != nil {
			if err := benchmarkAmount("value", *req.Value, math.MaxFloat64); err != nil {
				return nil, err
			}
			next.Value = *req.Value
		} else {
			res, err := s.comparedResult(ctx, project, b, *req.RunID)
			if err != nil {
				return nil, err
			}
			if environment != "" && environment != res.Run.Environment {
				return nil, &InvalidFieldError{Field: "environment", Message: fmt.Sprintf("the run is of %s; leave environment out", res.Run.Environment)}
			}
			environment = res.Run.Environment
			next.Value, next.RunIDs = *res.Value, append(next.RunIDs, res.Run.ID)
		}
		next.Environment = environment

		baselines, err := s.repo.BaselinesInForce(ctx, []uuid.UUID{b.ID}, []string{environment})
		if err != nil {
			return nil, err
		}
		c := newChangeSet(models.BenchmarkApproval{Reason: req.Reason, ApprovedBy: req.ApprovedBy}, by)
		switch now := baselines[b.ID]; {
		case now == nil:
			c.add(models.BenchmarkFieldBaseline, environment, nil, next.Value,
				fmt.Sprintf("there is no baseline in %s yet: the first %d runs make it", environment, models.BaselineRuns))
		case b.Better.Looser(now.Value, next.Value):
			c.add(models.BenchmarkFieldBaseline, environment, now.Value, next.Value,
				fmt.Sprintf("the baseline would be worse, %s in place of %s %s", amount(next.Value), amount(now.Value), b.Unit))
		default:
			c.add(models.BenchmarkFieldBaseline, environment, now.Value, next.Value, "")
		}
		if err := c.check(); err != nil {
			return nil, err
		}
		return c, s.repo.SetBaseline(ctx, b.ID, next)
	})
	if err != nil {
		return nil, err
	}
	return s.status(ctx, b, environment)
}

// comparedResult is the run's result for b, when that can be a baseline.
func (s *BenchmarkService) comparedResult(ctx context.Context, project *models.Project, b *models.Benchmark, runID uuid.UUID) (*models.BenchmarkResult, error) {
	run, err := s.GetRun(ctx, project, runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &InvalidFieldError{Field: "run_id", Message: "the project has no such run"}
	}
	if err != nil {
		return nil, err
	}
	for _, res := range run.Results {
		if res.BenchmarkID == b.ID && res.Compared && res.Method == b.Method {
			res.Run = &run.BenchmarkRun
			return &res, nil
		}
	}
	return nil, &InvalidFieldError{Field: "run_id", Message: fmt.Sprintf("the run has no result of %s with method %d that is compared", b.DisplayID, b.Method)}
}
