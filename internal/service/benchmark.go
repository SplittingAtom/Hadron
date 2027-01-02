package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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
	// For flags: see WithDecisions.
	decisions *DecisionService
	tickets   *TicketService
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
	if !benchmarkKeyPattern.MatchString(ref) {
		return nil, pgx.ErrNoRows
	}
	return s.repo.Find(ctx, project.ID, nil, ref)
}

// Get is Find with how the benchmark stands in an environment, or, when that is
// empty, in the one of its newest run.
func (s *BenchmarkService) Get(ctx context.Context, project *models.Project, ref, environment string) (*models.BenchmarkStatus, error) {
	if err := cleanText("environment", &environment); err != nil {
		return nil, err
	}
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
	if all[0].Environment != "" {
		all[0].Earlier, err = s.earlierMethods(ctx, b, all[0].Environment)
	}
	return &all[0], err
}

// List returns a page of the project's benchmarks, each with how it stands, and
// how many there are. trend is how many of its newest values each has with it.
func (s *BenchmarkService) List(ctx context.Context, project *models.Project, environment string, trend int, page models.PaginationParams) ([]models.BenchmarkStatus, int, error) {
	if err := cleanText("environment", &environment); err != nil {
		return nil, 0, err
	}
	list, total, err := s.repo.List(ctx, project.ID, page)
	if err != nil {
		return nil, 0, err
	}
	statuses, err := s.statuses(ctx, list, environment)
	if err == nil && trend > 0 {
		err = s.trends(ctx, statuses, trend)
	}
	return statuses, total, err
}

// statuses says how each benchmark stands.
//
// It reads every result of the benchmarks that are listed to find their
// environments, and what it costs grows with them: about 200 ms for 40
// benchmarks with 1,000 results each in two environments. Whoever has to make it faster should begin with
// BenchmarkRepo.Environments, by keeping the environments of a benchmark in a
// table of their own, written when a run is stored or voided.
func (s *BenchmarkService) statuses(ctx context.Context, list []models.Benchmark, environment string) ([]models.BenchmarkStatus, error) {
	out := make([]models.BenchmarkStatus, len(list))
	at := make(map[uuid.UUID]int, len(list))
	ids := make([]uuid.UUID, len(list))
	for i, b := range list {
		out[i] = models.BenchmarkStatus{Benchmark: b, Environment: environment, Environments: []string{}, WorseIn: []string{}, OverTargetIn: []string{}, Flags: []models.BenchmarkFlag{}}
		at[b.ID], ids[i] = i, b.ID
	}
	environments, err := s.repo.Environments(ctx, ids)
	if err != nil {
		return nil, err
	}
	newest := make([]time.Time, len(list))
	compared := make(map[repository.BenchmarkPlace]int, len(environments))
	everywhere := make([]repository.BenchmarkPlace, len(environments))
	for n, e := range environments {
		i := at[e.BenchmarkID]
		everywhere[n] = repository.BenchmarkPlace{BenchmarkID: e.BenchmarkID, Environment: e.Environment}
		compared[everywhere[n]] = e.Compared
		out[i].Environments = append(out[i].Environments, e.Environment)
		if environment == "" && e.Newest != nil && e.Newest.After(newest[i]) {
			newest[i], out[i].Environment = *e.Newest, e.Environment
		}
	}
	standing, err := s.standing(ctx, list, everywhere)
	if err != nil {
		return nil, err
	}
	flags, err := s.openFlags(ctx, list, standing)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Flags = append(out[i].Flags, flags[out[i].ID]...)
	}
	for _, place := range everywhere {
		b, verdict := &out[at[place.BenchmarkID]], standing[place].verdict
		if verdict.State == models.BenchmarkWorse {
			b.WorseIn = append(b.WorseIn, place.Environment)
		}
		if verdict.OverTarget {
			b.OverTargetIn = append(b.OverTargetIn, place.Environment)
		}
	}

	shown := make([]repository.BenchmarkPlace, len(list))
	for i := range out {
		shown[i] = repository.BenchmarkPlace{BenchmarkID: out[i].ID, Environment: out[i].Environment}
	}
	latest, err := s.repo.Newest(ctx, shown, false, false)
	if err != nil {
		return nil, err
	}
	judged, err := s.repo.Newest(ctx, shown, true, false)
	if err != nil {
		return nil, err
	}
	baselines, err := s.repo.BaselinesInForce(ctx, shown)
	if err != nil {
		return nil, err
	}
	for i, place := range shown {
		b := &out[i]
		b.ComparedRuns = compared[place]
		b.Latest, b.Judged, b.Baseline = latest[place], judged[place], baselines[place]
		b.BenchmarkVerdict = models.JudgeBenchmark(&b.Benchmark, baselineValue(b.Baseline), b.Judged)
		if b.Judged != nil && b.Judged.Run.ID == b.Latest.Run.ID {
			b.Judged = nil
		}
	}
	return out, nil
}

// stand is how a benchmark stands in one environment by its newest result that
// was measured, nil for none.
type stand struct {
	verdict models.BenchmarkVerdict
	result  *models.BenchmarkResult
	// baseline is what the result is compared with, nil for none yet.
	baseline *float64
}

// standing says how the benchmarks stand in the places, for the rules that a
// failed run must not get round.
func (s *BenchmarkService) standing(ctx context.Context, benchmarks []models.Benchmark, places []repository.BenchmarkPlace) (map[repository.BenchmarkPlace]stand, error) {
	newest, err := s.repo.Newest(ctx, places, true, true)
	if err != nil {
		return nil, err
	}
	baselines, err := s.repo.BaselinesInForce(ctx, places)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]*models.Benchmark, len(benchmarks))
	for i := range benchmarks {
		byID[benchmarks[i].ID] = &benchmarks[i]
	}
	out := make(map[repository.BenchmarkPlace]stand, len(places))
	for _, place := range places {
		baseline := baselineValue(baselines[place])
		out[place] = stand{models.JudgeBenchmark(byID[place.BenchmarkID], baseline, newest[place]), newest[place], baseline}
	}
	return out, nil
}

// maxEarlierMethods is how many earlier methods an answer about a benchmark has.
const maxEarlierMethods = 20

// earlierMethods says what the methods before the current one ended with in an
// environment, the newest first.
func (s *BenchmarkService) earlierMethods(ctx context.Context, b *models.Benchmark, environment string) ([]models.BenchmarkMethod, error) {
	last, err := s.repo.LastOfEarlierMethods(ctx, repository.BenchmarkPlace{BenchmarkID: b.ID, Environment: environment})
	if err != nil {
		return nil, err
	}
	baselines, err := s.repo.Baselines(ctx, b.ID, environment)
	if err != nil {
		return nil, err
	}
	found := map[int]*models.BenchmarkMethod{}
	method := func(n int) *models.BenchmarkMethod {
		if found[n] == nil {
			found[n] = &models.BenchmarkMethod{Method: n}
		}
		return found[n]
	}
	for i := range last {
		method(last[i].Method).Last = &last[i]
	}
	for i := range baselines {
		if baselines[i].Method < b.Method && baselines[i].ReplacedAt == nil {
			method(baselines[i].Method).Baseline = &baselines[i]
		}
	}
	var out []models.BenchmarkMethod
	for _, n := range slices.Sorted(maps.Keys(found)) {
		m := found[n]
		if m.Baseline != nil && m.Last != nil {
			m.ChangePercent = models.ChangePercent(m.Baseline.Value, *m.Last.Value)
		}
		out = append(out, *m)
	}
	slices.Reverse(out)
	return out[:min(len(out), maxEarlierMethods)], nil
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
	if err := cleanText("environment", &environment); err != nil {
		return nil, err
	}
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
		return &InvalidFieldError{Field: field, Message: fmt.Sprintf("must be from 0 to %s", amount(most))}
	}
	return nil
}

// prepare cleans the texts of a request and the name of who sent it, and then
// checks how long they are.
func prepare(request any, by *string) error {
	if err := firstError(cleanTexts(request), cleanText("agent_id", by)); err != nil {
		return err
	}
	return firstError(checkLengths(request), CheckActor(*by))
}

// cleanTexts cleans every text of a request for a benchmark, those inside its
// results too: Hadron's own keys are taken out, as they are of a note, and the
// space around it. A NUL character, which the database cannot hold, is refused, and
// so is what is not UTF-8.
// request is a pointer. It comes before the lengths are checked, since a key that
// is taken out leaves a mark that may be longer.
func cleanTexts(request any) error { return cleanValue("", reflect.ValueOf(request)) }

// cleanText is cleanTexts for one text by itself.
func cleanText(name string, text *string) error { return cleanValue(name, reflect.ValueOf(text)) }

func cleanValue(name string, v reflect.Value) error {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			return cleanValue(name, v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			if err := cleanValue(fmt.Sprintf("%s[%d]", name, i), v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			field := v.Type().Field(i)
			inner, _ := textLimit(field)
			switch {
			case !field.IsExported():
				continue
			case field.Anonymous:
				inner = name
			case name != "":
				inner = name + "." + inner
			}
			if err := cleanValue(inner, v.Field(i)); err != nil {
				return err
			}
		}
	case reflect.String:
		if strings.ContainsRune(v.String(), 0) {
			return &InvalidFieldError{Field: name, Message: "must not contain a NUL character"}
		}
		if !utf8.ValidString(v.String()) {
			return &InvalidFieldError{Field: name, Message: "is not valid UTF-8"}
		}
		v.SetString(noteText(v.String()))
	}
	return nil
}

func amount(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }

func requiredText(field, text string) (string, error) {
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
	if err := benchmarkAmount("target", target, models.MaxBenchmarkValue); err != nil {
		return err
	}
	var old any
	if b.Target != nil {
		old = *b.Target
		// The same value again changes nothing, but to approve one that was
		// proposed, or made stricter without an approval.
		waits := !b.TargetApproved || *b.ApprovedTarget != target
		if *b.Target == target && !(waits && c.approved()) {
			return nil
		}
	}
	looser := ""
	if b.TargetApproved && b.Better.Looser(*b.Target, target) {
		looser = fmt.Sprintf("the approved target would be easier, %s in place of %s %s", amount(target), amount(*b.Target), b.Unit)
	}
	c.add(models.BenchmarkFieldTarget, "", old, target, looser)
	b.Target, b.TargetReason = &target, c.approval.Reason
	now := time.Now().UTC()
	switch {
	case c.approved():
		b.TargetApproved, b.ApprovedTarget, b.TargetApprovedBy, b.TargetApprovedAt = true, &target, c.approval.ApprovedBy, &now
		b.TargetTightenedBy, b.TargetTightenedAt = "", nil
	case b.TargetApproved:
		// What was approved stays beside it, so that nobody seems to have
		// approved what they have not.
		b.TargetTightenedBy, b.TargetTightenedAt = c.by, &now
	}
	return nil
}

// Define stores a new benchmark. by is who enters it. A refusal is an
// InvalidFieldError, an ApprovalRequiredError or a DuplicateBenchmarkError.
func (s *BenchmarkService) Define(ctx context.Context, project *models.Project, req models.CreateBenchmarkRequest, by string) (*models.BenchmarkStatus, error) {
	if err := prepare(&req, &by); err != nil {
		return nil, err
	}
	if req.Method != nil && *req.Method != 1 {
		return nil, &InvalidFieldError{Field: "method", Message: "a new benchmark starts at method 1: send 1 or leave it out"}
	}
	b := &models.Benchmark{ProjectID: project.ID, Key: req.Key, Better: req.Better, Kind: req.Kind, CreatedBy: by}
	var errs [4]error
	b.Name, errs[0] = requiredText("name", req.Name)
	b.Area, errs[1] = requiredText("area", req.Area)
	b.Unit, errs[2] = requiredText("unit", req.Unit)
	b.How, errs[3] = requiredText("how", req.How)
	if err := firstError(checkBenchmarkKey(b.Key), firstError(errs[:]...)); err != nil {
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
		if err := s.record(ctx, b.ID, c); err != nil {
			return err
		}
		return s.followTarget(ctx, b, c)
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
	if err := prepare(&req, &by); err != nil {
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
		before := *b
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
		if err := s.record(ctx, b.ID, c); err != nil || len(c.changes) == 0 {
			return err
		}
		if err := s.endAcceptances(ctx, &before, b, c); err != nil {
			return err
		}
		if err := s.followTarget(ctx, b, c); err != nil {
			return err
		}
		return s.followChange(ctx, b, c)
	})
	if err != nil {
		return nil, err
	}
	return s.repo.Find(ctx, project.ID, &b.ID, "")
}

// endAcceptances ends what was accepted when b is held to something else or
// stricter than it was, as before has it: what was accepted may be a problem now
// that nobody has seen. What is looser makes nothing worse, and ends none.
func (s *BenchmarkService) endAcceptances(ctx context.Context, before, b *models.Benchmark, c *changeSet) error {
	stricterTarget := b.TargetApproved && (!before.TargetApproved || b.Better.Looser(*b.Target, *before.Target))
	for _, change := range c.changes {
		why := "its " + string(change.Field) + " was changed"
		switch {
		case change.Field == models.BenchmarkFieldBaseline || change.Field == models.BenchmarkFieldMethod:
		case change.Field == models.BenchmarkFieldTarget && stricterTarget:
			why = "its target is new or stricter"
		case change.Field == models.BenchmarkFieldLimit && b.LimitPercent < before.LimitPercent:
			why = "its limit is stricter"
		default:
			continue
		}
		place := repository.BenchmarkPlace{BenchmarkID: b.ID, Environment: change.Environment}
		if err := s.endAccepted(ctx, place, nil, why, c.approval.ApprovedBy, c.by); err != nil {
			return err
		}
	}
	return nil
}

// endAccepted ends the acceptances of a place, or those given for a run, and
// records each.
func (s *BenchmarkService) endAccepted(ctx context.Context, place repository.BenchmarkPlace, runID *uuid.UUID, why, approvedBy, by string) error {
	ended, err := s.repo.EndAcceptances(ctx, place, runID, why)
	if err != nil {
		return err
	}
	for _, e := range ended {
		if err := s.repo.AddChange(ctx, e.BenchmarkID, models.BenchmarkChange{Field: models.BenchmarkFieldAcceptance, Environment: e.Environment,
			OldValue: e.Until, Reason: "It ended: " + why, ApprovedBy: approvedBy, EnteredBy: by}); err != nil {
			return err
		}
	}
	return nil
}

// followChange lets the flags of b follow what was changed about it.
func (s *BenchmarkService) followChange(ctx context.Context, b *models.Benchmark, c *changeSet) error {
	environments, err := s.repo.Environments(ctx, []uuid.UUID{b.ID})
	if err != nil {
		return err
	}
	var places []repository.BenchmarkPlace
	for _, e := range environments {
		places = append(places, repository.BenchmarkPlace{BenchmarkID: b.ID, Environment: e.Environment})
	}
	fields := make([]string, len(c.changes))
	for i, change := range c.changes {
		fields[i] = string(change.Field)
	}
	why := cause{by: c.by, decidedBy: c.approval.ApprovedBy, what: "a change of its " + strings.Join(fields, " and ")}
	if why.decidedBy == "" {
		why.decidedBy = c.by
	}
	return s.followUp(ctx, b.ProjectID, places, why)
}

// raiseMethod gives b a higher method, with which a new baseline starts. That
// needs approval while b is worse or over target anywhere, by its newest result
// that was measured: a failed run does not hide a slowdown. It needs approval too
// where there are results and no baseline yet, which it would pass over.
func (s *BenchmarkService) raiseMethod(ctx context.Context, c *changeSet, b *models.Benchmark, method int) error {
	if method < b.Method || method > models.MaxBenchmarkMethod {
		return &InvalidFieldError{Field: "method", Message: fmt.Sprintf("only goes up: it is %d now, and the most is %d", b.Method, models.MaxBenchmarkMethod)}
	}
	environments, err := s.repo.Environments(ctx, []uuid.UUID{b.ID})
	if err != nil {
		return err
	}
	places := make([]repository.BenchmarkPlace, len(environments))
	for i, e := range environments {
		places[i] = repository.BenchmarkPlace{BenchmarkID: b.ID, Environment: e.Environment}
	}
	standing, err := s.standing(ctx, []models.Benchmark{*b}, places)
	if err != nil {
		return err
	}
	baselines, err := s.repo.BaselinesInForce(ctx, places)
	if err != nil {
		return err
	}
	var bad, early, why []string
	for i, place := range places {
		if standing[place].verdict.Bad() {
			bad = append(bad, place.Environment)
		}
		if environments[i].Compared > 0 && baselines[place] == nil {
			early = append(early, place.Environment)
		}
	}
	if len(bad) > 0 {
		why = append(why, "the benchmark is worse or over target in "+strings.Join(bad, ", "))
	}
	if len(early) > 0 {
		why = append(why, "its results in "+strings.Join(early, ", ")+" from before there is a baseline would count for none")
	}
	looser := ""
	if len(why) > 0 {
		looser = "a new method starts a new baseline, and " + strings.Join(why, ", and ")
	}
	c.add(models.BenchmarkFieldMethod, "", b.Method, method, looser)
	b.Method = method
	return nil
}

// SetBaseline puts another baseline in force for the benchmark's current
// method: a run's result, or a value. One that is looser needs approval, and so
// does one where there is none yet, in place of the median of the first runs.
func (s *BenchmarkService) SetBaseline(ctx context.Context, project *models.Project, ref string, req models.SetBenchmarkBaselineRequest, by string) (*models.BenchmarkStatus, error) {
	if err := prepare(&req, &by); err != nil {
		return nil, err
	}
	environment := req.Environment
	switch {
	case (req.RunID == nil) == (req.Value == nil):
		return nil, &InvalidFieldError{Field: "run_id", Message: "send either run_id or value, and not both"}
	case req.Value != nil && environment == "":
		return nil, &InvalidFieldError{Field: "environment", Message: "is required with value"}
	}
	b, err := s.change(ctx, project, ref, func(ctx context.Context, b *models.Benchmark) (*changeSet, error) {
		next := models.BenchmarkBaseline{Method: b.Method, RunIDs: []uuid.UUID{}}
		if req.Value != nil {
			if err := benchmarkAmount("value", *req.Value, models.MaxBenchmarkValue); err != nil {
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

		place := repository.BenchmarkPlace{BenchmarkID: b.ID, Environment: environment}
		baselines, err := s.repo.BaselinesInForce(ctx, []repository.BenchmarkPlace{place})
		if err != nil {
			return nil, err
		}
		c := newChangeSet(models.BenchmarkApproval{Reason: req.Reason, ApprovedBy: req.ApprovedBy}, by)
		switch now := baselines[place]; {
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
