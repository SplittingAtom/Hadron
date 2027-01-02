package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// DecisionService holds the rules for decision records.
//
//   - A decision is about exactly one of a ticket, a spec, a lane or a
//     benchmark.
//   - The answer about a flag on a benchmark, or to a number proposed for one,
//     is carried out: see BenchmarkService.answer.
//   - A key names one current record per project.
//   - A record is never edited or deleted. An open one is answered once; an
//     answer is changed, or a question reworded, by a new record that
//     supersedes the old one, which stays as history.
//   - Any caller may ask and answer. Who asked, who entered the answer and
//     who decided are kept apart.
type DecisionService struct {
	repo     *repository.DecisionRepo
	tickets  *TicketService
	specRepo *repository.SpecRepo
	logRepo  *repository.ExecutionLogRepo
	// benchmarks is set by BenchmarkService.WithDecisions.
	benchmarks *BenchmarkService
}

func NewDecisionService(repo *repository.DecisionRepo, tickets *TicketService, specRepo *repository.SpecRepo, logRepo *repository.ExecutionLogRepo) *DecisionService {
	return &DecisionService{repo: repo, tickets: tickets, specRepo: specRepo, logRepo: logRepo}
}

// DecisionConflict says why a decision could not be written as asked.
type DecisionConflict int

const (
	// DecisionKeyTaken: another current decision of the project has the key.
	DecisionKeyTaken DecisionConflict = iota
	// DecisionAnswered: the decision has an answer, and the request did not
	// ask to replace it.
	DecisionAnswered
	// DecisionSuperseded: the record has been replaced by a newer one.
	DecisionSuperseded
	// DecisionSettled: what Hadron was to carry out is done, or is not to be
	// done any more.
	DecisionSettled
	// DecisionOutOfDate: the answer names another number than the decision is
	// about now.
	DecisionOutOfDate
)

// DecisionConflictError is the refusal of a write that the state of the
// records does not allow. Handlers map it to 409.
type DecisionConflictError struct {
	Conflict DecisionConflict
	Message  string
}

func (e *DecisionConflictError) Error() string { return e.Message }

// decisionKeyPattern keeps a key usable in a path and readable in a brief.
var decisionKeyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// decisionAnswer is the answer part of a request, checked.
type decisionAnswer struct {
	Chosen, Note, DecidedBy string
	DecidedAt               time.Time
}

// checkAnswer validates an answer. decided_by is always asked for: the one
// who enters an answer is often not the one who decided, and a default would
// record the wrong name without anyone noticing.
func checkAnswer(chosen, note, decidedBy string, decidedAt *time.Time) (*decisionAnswer, error) {
	a := &decisionAnswer{
		Chosen:    strings.TrimSpace(chosen),
		Note:      strings.TrimSpace(note),
		DecidedBy: strings.TrimSpace(decidedBy),
		DecidedAt: time.Now().UTC(),
	}
	if a.Chosen == "" {
		return nil, &InvalidFieldError{Field: "chosen", Message: "is required: say what was decided"}
	}
	if a.DecidedBy == "" {
		return nil, &InvalidFieldError{Field: "decided_by", Message: "is required: name who made the decision, which may not be who is entering it"}
	}
	if err := checkLengths(models.AnswerDecisionRequest{Chosen: a.Chosen, Note: a.Note, DecidedBy: a.DecidedBy}); err != nil {
		return nil, err
	}
	if decidedAt != nil {
		a.DecidedAt = decidedAt.UTC()
	}
	return a, nil
}

// firstError returns the first of errs that is one, so that a refusal names
// one field.
func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// Create asks a question, or records a decision with its answer when the
// request carries one. actor is who is entering it.
func (s *DecisionService) Create(ctx context.Context, projectID uuid.UUID, req models.CreateDecisionRequest, actor string) (*models.Decision, error) {
	d := &models.Decision{
		ProjectID: projectID,
		Key:       strings.TrimSpace(req.Key),
		Question:  strings.TrimSpace(req.Question),
		AskedBy:   actor,
	}
	switch {
	case d.Key == "":
		return nil, &InvalidFieldError{Field: "key", Message: "is required: a short name for the decision, such as CR-4"}
	case !decisionKeyPattern.MatchString(d.Key):
		return nil, &InvalidFieldError{Field: "key", Message: "must start with a letter or a digit and hold only letters, digits, dots, hyphens and underscores"}
	case d.Question == "":
		return nil, &InvalidFieldError{Field: "question", Message: "is required"}
	}
	if _, err := uuid.Parse(d.Key); err == nil {
		return nil, &InvalidFieldError{Field: "key", Message: "must not be a UUID, which is how a decision's id is written"}
	}
	if err := firstError(checkLengths(models.CreateDecisionRequest{Key: d.Key, Question: d.Question}), CheckActor(actor)); err != nil {
		return nil, err
	}

	if len(req.Options) > models.MaxDecisionOptions {
		return nil, &InvalidFieldError{Field: "options", Message: fmt.Sprintf("takes at most %d options, got %d", models.MaxDecisionOptions, len(req.Options))}
	}
	d.Options = make([]string, 0, len(req.Options))
	for i, option := range req.Options {
		option = strings.TrimSpace(option)
		field := fmt.Sprintf("options[%d]", i)
		if option == "" {
			return nil, &InvalidFieldError{Field: field, Message: "is empty"}
		}
		if err := CheckLength(field, option, models.MaxDecisionOption); err != nil {
			return nil, err
		}
		d.Options = append(d.Options, option)
	}

	// The answer, when the decision is recorded already made.
	if strings.TrimSpace(req.Chosen) == "" {
		for _, part := range []struct {
			field string
			sent  bool
		}{
			{"note", strings.TrimSpace(req.Note) != ""},
			{"decided_by", strings.TrimSpace(req.DecidedBy) != ""},
			{"decided_at", req.DecidedAt != nil},
		} {
			if part.sent {
				return nil, &InvalidFieldError{Field: part.field, Message: "is part of an answer and the request has no chosen; send chosen as well, or leave this out to ask an open question"}
			}
		}
	} else {
		answer, err := checkAnswer(req.Chosen, req.Note, req.DecidedBy, req.DecidedAt)
		if err != nil {
			return nil, err
		}
		d.Chosen, d.Note, d.DecidedBy, d.DecidedAt, d.RecordedBy = answer.Chosen, answer.Note, answer.DecidedBy, &answer.DecidedAt, actor
	}

	if err := s.setTarget(ctx, d, req); err != nil {
		return nil, err
	}
	if err := s.setBenchmark(ctx, d, req); err != nil {
		return nil, err
	}

	var old *models.Decision
	if ref := strings.TrimSpace(req.Supersedes); ref != "" {
		var err error
		old, err = s.find(ctx, projectID, ref)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, &InvalidFieldError{Field: "supersedes", Message: "no decision " + ref}
		}
		if err != nil {
			return nil, err
		}
		if old.SupersededAt != nil {
			return nil, supersededError(old)
		}
		if old.BenchmarkFlagID != nil {
			return nil, &InvalidFieldError{Field: "supersedes", Message: old.Key + " is a question of Hadron's own, and is answered and not replaced"}
		}
		d.SupersedesID = &old.ID
	}

	created, err := s.store(ctx, d, old, actor)
	if err != nil {
		return nil, err
	}
	s.logOnTicket(ctx, created, old)
	return created, nil
}

// store writes d and turns the repository's refusals into conflicts. old is
// the record d supersedes, when there is one, and actor who is entering d. A
// decision about a lane is written to that lane's log with it.
func (s *DecisionService) store(ctx context.Context, d *models.Decision, old *models.Decision, actor string) (*models.Decision, error) {
	created, err := s.repo.Create(ctx, d, laneLogEntry(d, old, actor))
	switch {
	case errors.Is(err, repository.ErrDecisionKeyTaken):
		hint := "answer that one, or name it in supersedes to replace it"
		if old != nil {
			hint = "it is not the one this record supersedes"
		}
		return nil, &DecisionConflictError{Conflict: DecisionKeyTaken, Message: fmt.Sprintf(
			"key: the project already has a current decision %s; %s", d.Key, hint)}
	case errors.Is(err, repository.ErrDecisionSuperseded):
		// Another request replaced it between the read and the write.
		if latest, getErr := s.repo.GetByID(ctx, d.ProjectID, *d.SupersedesID); getErr == nil {
			return nil, supersededError(latest)
		}
		return nil, &DecisionConflictError{Conflict: DecisionSuperseded, Message: "the decision has already been superseded"}
	}
	return created, err
}

func supersededError(d *models.Decision) error {
	by := ""
	if d.SupersededByID != nil {
		by = " by " + d.SupersededByID.String()
	}
	return &DecisionConflictError{Conflict: DecisionSuperseded, Message: fmt.Sprintf(
		"decision %s (%s) was superseded%s on %s; a superseded record is history and cannot be changed. Name it by its key to reach the current record",
		d.Key, d.ID, by, d.SupersededAt.UTC().Format("2006-01-02"))}
}

// setTarget resolves what the decision is about. Exactly one of the four may be
// named, and it must be a live record of the project. A benchmark is left to
// setBenchmark.
func (s *DecisionService) setTarget(ctx context.Context, d *models.Decision, req models.CreateDecisionRequest) error {
	ticket, lane := strings.TrimSpace(req.TicketID), strings.TrimSpace(req.LaneID)
	named := 0
	for _, set := range []bool{ticket != "", req.SpecID != nil, lane != "", strings.TrimSpace(req.BenchmarkID) != ""} {
		if set {
			named++
		}
	}
	if named != 1 {
		field := "ticket_id"
		if named > 1 && ticket == "" {
			field = "spec_id"
			if req.SpecID == nil {
				field = "lane_id"
			}
		}
		return &InvalidFieldError{Field: field, Message: fmt.Sprintf(
			"a decision is about exactly one of a ticket, a spec, a lane or a benchmark: send one of ticket_id, spec_id, lane_id and benchmark_id, got %d", named)}
	}

	switch {
	case ticket != "":
		t, err := s.tickets.ticketRef(ctx, d.ProjectID, "ticket_id", ticket)
		if err != nil {
			return err
		}
		d.TicketID = &t.ID
	case req.SpecID != nil:
		spec, err := s.specRepo.GetByID(ctx, d.ProjectID, *req.SpecID)
		if errors.Is(err, pgx.ErrNoRows) {
			return &InvalidFieldError{Field: "spec_id", Message: "no spec " + req.SpecID.String()}
		}
		if err != nil {
			return err
		}
		if spec.DeletedAt != nil {
			return fmt.Errorf("spec_id: %w", deletedSpec(spec))
		}
		d.SpecID = &spec.ID
	case lane == "":
	default:
		id, err := s.laneID(ctx, d.ProjectID, lane)
		if err != nil {
			return err
		}
		d.LaneID = id
	}
	return nil
}

// setBenchmark resolves the benchmark the decision is about, and a number that is
// proposed for it.
func (s *DecisionService) setBenchmark(ctx context.Context, d *models.Decision, req models.CreateDecisionRequest) error {
	ref, environment := strings.TrimSpace(req.BenchmarkID), req.BenchmarkEnvironment
	if ref == "" {
		if environment != "" || req.BenchmarkProposal != nil {
			return &InvalidFieldError{Field: "benchmark_id", Message: "is required with benchmark_environment and benchmark_proposal"}
		}
		return nil
	}
	if err := firstError(cleanText("benchmark_environment", &environment), CheckLength("benchmark_environment", environment, 100)); err != nil {
		return err
	}
	b, err := s.benchmark(ctx, d.ProjectID, ref)
	if err != nil {
		return err
	}
	d.BenchmarkID, d.BenchmarkEnvironment = &b.ID, environment
	if req.BenchmarkProposal == nil {
		return nil
	}
	if d.Chosen != "" {
		return &InvalidFieldError{Field: "chosen", Message: "a proposed number is asked first, and the answer carried out. To enter one that was approved already, change the benchmark with approved_by"}
	}
	if len(d.Options) > 0 {
		return &InvalidFieldError{Field: "options", Message: "leave it out with benchmark_proposal: the options are Approve, with the number, and Reject"}
	}
	d.BenchmarkProposal = req.BenchmarkProposal
	return s.benchmarks.propose(ctx, d, b)
}

// benchmark finds the benchmark a request names in benchmark_id.
func (s *DecisionService) benchmark(ctx context.Context, projectID uuid.UUID, ref string) (*models.Benchmark, error) {
	project, err := s.tickets.projectRepo.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	b, err := s.benchmarks.Find(ctx, project, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &InvalidFieldError{Field: "benchmark_id", Message: "no benchmark " + ref}
	}
	return b, err
}

// laneID finds the lane a request names in lane_id, by UUID or display id.
func (s *DecisionService) laneID(ctx context.Context, projectID uuid.UUID, ref string) (*uuid.UUID, error) {
	id, err := s.repo.LaneID(ctx, projectID, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &InvalidFieldError{Field: "lane_id", Message: "no lane " + ref}
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// find returns the decision a caller names: by UUID any record of the
// project, by key the current record of that key.
func (s *DecisionService) find(ctx context.Context, projectID uuid.UUID, ref string) (*models.Decision, error) {
	if id, err := uuid.Parse(ref); err == nil {
		return s.repo.GetByID(ctx, projectID, id)
	}
	return s.repo.GetCurrentByKey(ctx, projectID, ref)
}

// Get returns the decision ref names, with the records it replaced. It
// returns pgx.ErrNoRows when the project has none.
func (s *DecisionService) Get(ctx context.Context, projectID uuid.UUID, ref string) (*models.DecisionDetail, error) {
	d, err := s.find(ctx, projectID, strings.TrimSpace(ref))
	if err != nil {
		return nil, err
	}
	history, err := s.repo.History(ctx, projectID, d.ID)
	if err != nil {
		return nil, err
	}
	return &models.DecisionDetail{Decision: *d, History: history}, nil
}

// Answer records the answer to the decision ref names. The second result is
// true when the answer was written as a new record.
//
// An open decision is answered in place. One that has an answer is refused
// with a conflict that quotes it, unless the request says supersede: then
// the new answer is a new record with the same key, question, options and
// target, and the old record is kept, marked superseded. Changing an answer
// is therefore always deliberate, and two agents answering the same question
// cannot overwrite one another unnoticed.
//
// approval is why the caller may not give an approval, nil when it may. It
// counts only for an answer about a benchmark that makes it looser, and refuses
// that with an ApprovalRefusedError; everybody may answer everything else.
func (s *DecisionService) Answer(ctx context.Context, projectID uuid.UUID, ref string, req models.AnswerDecisionRequest, actor string, approval error) (*models.Decision, bool, error) {
	answer, err := checkAnswer(req.Chosen, req.Note, req.DecidedBy, req.DecidedAt)
	if err != nil {
		return nil, false, err
	}
	if err := CheckActor(actor); err != nil {
		return nil, false, err
	}
	d, err := s.find(ctx, projectID, strings.TrimSpace(ref))
	if err != nil {
		return nil, false, err
	}

	if d.BenchmarkFlagID != nil || d.BenchmarkProposal != nil {
		return s.benchmarks.answer(ctx, d, answer, req.Supersede, actor, approval)
	}
	return s.record(ctx, d, answer, req.Supersede, actor)
}

// record stores an answer to d: see Answer.
func (s *DecisionService) record(ctx context.Context, d *models.Decision, answer *decisionAnswer, supersede bool, actor string) (*models.Decision, bool, error) {
	projectID := d.ProjectID
	if d.Status == models.DecisionStatusOpen {
		// The record as it will be, for the lane's log entry.
		decided := *d
		decided.Chosen, decided.DecidedBy, decided.DecidedAt, decided.RecordedBy = answer.Chosen, answer.DecidedBy, &answer.DecidedAt, actor
		answered, err := s.repo.Answer(ctx, projectID, d.ID, answer.Chosen, answer.Note, answer.DecidedBy, answer.DecidedAt, actor,
			laneLogEntry(&decided, nil, actor))
		if err != nil {
			return nil, false, err
		}
		// Someone else answered or superseded it first when answered is
		// false: read it again and treat it as what it now is.
		if d, err = s.repo.GetByID(ctx, projectID, d.ID); err != nil {
			return nil, false, err
		}
		if answered {
			s.logOnTicket(ctx, d, nil)
			return d, false, nil
		}
	}

	if d.SupersededAt != nil {
		return nil, false, supersededError(d)
	}
	if !supersede {
		return nil, false, &DecisionConflictError{Conflict: DecisionAnswered, Message: fmt.Sprintf(
			"decision %s was answered on %s by %s: %q. To replace that answer send \"supersede\": true; the old record is kept as history",
			d.Key, d.DecidedAt.UTC().Format("2006-01-02"), d.DecidedBy, d.Chosen)}
	}

	replacement := &models.Decision{
		ProjectID: projectID,
		Key:       d.Key, Question: d.Question, Options: d.Options,
		TicketID: d.TicketID, SpecID: d.SpecID, LaneID: d.LaneID,
		BenchmarkID: d.BenchmarkID, BenchmarkEnvironment: d.BenchmarkEnvironment, BenchmarkFlagID: d.BenchmarkFlagID, BenchmarkProposal: d.BenchmarkProposal,
		AskedBy:      d.AskedBy,
		KeepsAsker:   true,
		SupersedesID: &d.ID,
		Chosen:       answer.Chosen, Note: answer.Note, DecidedBy: answer.DecidedBy, DecidedAt: &answer.DecidedAt,
		RecordedBy: actor,
	}
	created, err := s.store(ctx, replacement, d, actor)
	if err != nil {
		return nil, false, err
	}
	s.logOnTicket(ctx, created, d)
	return created, true, nil
}

// decisionLogLine is what a log says of a decision that was asked, answered
// or recorded in place of an earlier one (old), and the metadata that goes
// with it.
func decisionLogLine(d *models.Decision, old *models.Decision) (string, map[string]any) {
	message := fmt.Sprintf("Decision %s asked by %s: %s", d.Key, d.AskedBy, d.Question)
	if d.DecidedAt != nil {
		message = fmt.Sprintf("Decision %s: %s Decided by %s (recorded by %s): %s", d.Key, d.Question, d.DecidedBy, d.RecordedBy, d.Chosen)
	}
	metadata := map[string]any{"decision_key": d.Key}
	if old != nil {
		message += fmt.Sprintf(" This supersedes the earlier record of %s.", old.Key)
		metadata["supersedes_id"] = old.ID
	}
	return message, metadata
}

// logOnTicket notes a decision in the log of the ticket it is about, as an
// entry of kind decision, so the ticket's history shows it. old is the
// record d replaced, when there is one.
func (s *DecisionService) logOnTicket(ctx context.Context, d *models.Decision, old *models.Decision) {
	if d.TicketID == nil {
		return
	}
	message, metadata := decisionLogLine(d, old)
	metadata["decision_id"] = d.ID
	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID:  *d.TicketID,
		EventType: "progress",
		Kind:      models.LogKindDecision,
		Message:   message,
		Metadata:  metadata,
	})
}

// laneLogEntry is the entry that records a decision about a lane in that
// lane's log: one of kind decision each time such a decision is asked,
// answered or superseded. It is nil for a decision about a ticket or a spec.
// The repository stores it with the decision and names the record in it.
func laneLogEntry(d *models.Decision, old *models.Decision, actor string) *models.LaneLogEntry {
	if d.LaneID == nil {
		return nil
	}
	message, metadata := decisionLogLine(d, old)
	return &models.LaneLogEntry{
		LaneID:   *d.LaneID,
		Kind:     models.LaneLogKindDecision,
		Message:  message,
		Metadata: withActor(actor, metadata),
	}
}

// DecisionQuery is the filter of a list as a request spells it: a ticket and
// a lane may be named by display id.
type DecisionQuery struct {
	Status *models.DecisionStatus
	Key    string
	Query  string
	Words  []string
	Ticket string
	SpecID *uuid.UUID
	Lane   string
	// Benchmark is a reference, a key or a UUID.
	Benchmark string
}

// List returns the decisions a query selects, newest first, with the total.
// Superseded records are listed only when the status asks for them.
func (s *DecisionService) List(ctx context.Context, projectID uuid.UUID, q DecisionQuery, params models.PaginationParams) ([]models.Decision, int, error) {
	filter := models.DecisionFilter{Status: q.Status, Key: strings.TrimSpace(q.Key), Query: q.Query, Words: q.Words, SpecID: q.SpecID}
	if ref := strings.TrimSpace(q.Ticket); ref != "" {
		// A deleted ticket keeps its decisions, so it is found here too.
		id, err := uuid.Parse(ref)
		if err != nil {
			id, err = s.tickets.ResolveDisplayID(ctx, projectID, strings.ToUpper(ref))
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, &InvalidFieldError{Field: "ticket_id", Message: "no ticket " + ref}
		}
		if err != nil {
			return nil, 0, err
		}
		filter.TicketID = &id
	}
	if ref := strings.TrimSpace(q.Lane); ref != "" {
		id, err := s.laneID(ctx, projectID, ref)
		if err != nil {
			return nil, 0, err
		}
		filter.LaneID = id
	}
	if ref := strings.TrimSpace(q.Benchmark); ref != "" {
		b, err := s.benchmark(ctx, projectID, ref)
		if err != nil {
			return nil, 0, err
		}
		filter.BenchmarkID = &b.ID
	}
	return s.repo.List(ctx, projectID, filter, params)
}

// ListOpen returns the project's open questions, oldest first. Ignite shows
// them.
func (s *DecisionService) ListOpen(ctx context.Context, projectID uuid.UUID) ([]models.Decision, error) {
	return s.repo.ListOpen(ctx, projectID)
}

// CountOpen is how many open questions the project has.
func (s *DecisionService) CountOpen(ctx context.Context, projectID uuid.UUID) (int, error) {
	return s.repo.CountOpen(ctx, projectID)
}

// ListForTicket returns the current decisions that bear on a ticket, open
// and decided, oldest first: those about the ticket, about its spec, and
// about a lane that has the ticket in a wave that was not cancelled. A
// ticket's brief shows them.
func (s *DecisionService) ListForTicket(ctx context.Context, projectID, ticketID uuid.UUID) ([]models.Decision, error) {
	return s.repo.ListForTicket(ctx, projectID, ticketID)
}

// AttachToTicket sets t.Decisions to the decisions ListForTicket returns for
// the ticket, each marked with what it is about, so that reading a ticket
// is enough to know every decision that bears on it.
//
// A schema migrated down past the decisions has none to attach, and the
// ticket stays readable there.
func (s *DecisionService) AttachToTicket(ctx context.Context, projectID uuid.UUID, t *models.Ticket) error {
	decisions, err := s.repo.ListForTicket(ctx, projectID, t.ID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "42P01" || pgErr.Code == "42703") { // undefined_table, undefined_column
		return nil
	}
	if err != nil {
		return err
	}
	t.Decisions = make([]models.TicketDecision, len(decisions))
	for i, d := range decisions {
		about := models.DecisionAboutLane
		switch {
		case d.TicketID != nil:
			about = models.DecisionAboutTicket
		case d.SpecID != nil:
			about = models.DecisionAboutSpec
		}
		t.Decisions[i] = models.TicketDecision{Decision: d, About: about}
	}
	return nil
}

// ListForLane returns a lane's current decisions of one status, or of both
// open and decided when status is nil, newest first.
func (s *DecisionService) ListForLane(ctx context.Context, projectID, laneID uuid.UUID, status *models.DecisionStatus) ([]models.Decision, error) {
	items, _, err := s.repo.List(ctx, projectID, models.DecisionFilter{Status: status, LaneID: &laneID},
		models.PaginationParams{Page: 1, PerPage: 1000})
	return items, err
}

// OpenInLane returns the open questions about a lane or a ticket in one of
// its waves that are not cancelled, oldest first.
func (s *DecisionService) OpenInLane(ctx context.Context, lane *models.LaneDetail) ([]models.Decision, error) {
	open, err := s.repo.ListOpen(ctx, lane.ProjectID)
	if err != nil {
		return nil, err
	}
	held := map[uuid.UUID]bool{}
	for _, w := range lane.Waves {
		for _, t := range w.Tickets {
			held[t.TicketID] = held[t.TicketID] || w.Status != models.WaveStatusCancelled
		}
	}
	var out []models.Decision
	for _, d := range open {
		if (d.LaneID != nil && *d.LaneID == lane.ID) || (d.TicketID != nil && held[*d.TicketID]) {
			out = append(out, d)
		}
	}
	return out, nil
}
