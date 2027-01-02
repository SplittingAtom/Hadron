package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// Flags. One is open exactly while an active benchmark is worse or over target
// in an environment. followUp keeps that so, in the transaction of every write
// that can change how a benchmark stands. Nothing runs by itself: that the last
// day of an acceptance has passed is seen by whoever reads it, and the next run
// or change asks the question again.

// hadronItself is who asks about a flag, and who decided when a recovery did.
const hadronItself = "Hadron"

// WithDecisions lets flags ask for a decision and file the ticket an answer
// asks for.
func (s *BenchmarkService) WithDecisions(decisions *DecisionService, tickets *TicketService) *BenchmarkService {
	s.decisions, s.tickets = decisions, tickets
	decisions.benchmarks = s
	return s
}

// cause is what made followUp look: a run that arrived, or a change.
type cause struct {
	by        string
	decidedBy string
	what      string     // ends the sentence "no longer worse or over target: "
	runID     *uuid.UUID // of a run that arrived
}

// followUp opens, updates and closes the flags of the places. The caller holds
// the project's lock.
func (s *BenchmarkService) followUp(ctx context.Context, projectID uuid.UUID, places []repository.BenchmarkPlace, why cause) error {
	ids := make([]uuid.UUID, len(places))
	for i, place := range places {
		ids[i] = place.BenchmarkID
	}
	list, err := s.repo.ByIDs(ctx, ids)
	if err != nil {
		return err
	}
	byID := make(map[uuid.UUID]*models.Benchmark, len(list))
	for i := range list {
		byID[list[i].ID] = &list[i]
	}
	standing, err := s.standing(ctx, list, places)
	if err != nil {
		return err
	}
	flags, err := s.repo.OpenFlags(ctx, ids)
	if err != nil {
		return err
	}
	done := map[repository.BenchmarkPlace]bool{}
	for _, place := range places {
		if done[place] {
			continue
		}
		done[place] = true
		b, flag := byID[place.BenchmarkID], flags[place]
		bad := b.Active && standing[place].verdict.Bad()
		switch {
		case bad:
			err = s.keepFlag(ctx, b, place, flag, standing[place], why)
		case flag != nil:
			err = s.closeFlag(ctx, b, flag, standing[place], why)
		}
		if err != nil {
			return fmt.Errorf("the flag of %s in %s: %w", b.Key, place.Environment, err)
		}
	}
	return nil
}

// keepFlag sees to it that a benchmark that is bad has a flag, and that
// somebody is asked about it unless it was answered and the answer still holds.
func (s *BenchmarkService) keepFlag(ctx context.Context, b *models.Benchmark, place repository.BenchmarkPlace, flag *models.BenchmarkFlag, is stand, why cause) error {
	if flag == nil {
		// One whose acceptance has days left carries on: a good run in between
		// does not end it.
		last, err := s.repo.LastFlag(ctx, place)
		if err != nil {
			return err
		}
		if last != nil && acceptanceLeft(last) {
			if err := s.repo.ReopenFlag(ctx, last.ID); err != nil {
				return err
			}
			flag = last
		}
	}
	if flag == nil {
		id, number, err := s.repo.OpenFlag(ctx, place)
		if err != nil {
			return err
		}
		return s.ask(ctx, b, &models.BenchmarkFlag{ID: id, Environment: place.Environment}, is, nil, number)
	}
	if flag.AcceptedUntil != "" {
		ended := flag.AcceptanceEnded(b, is.baseline, *is.result.Value, time.Now())
		if ended == "" {
			return s.offer(ctx, b, flag, is)
		}
		flag.AskedAgain = fmt.Sprintf("%s was accepted until %s by %s. That has ended: %s.",
			measure(*flag.AcceptedValue, b.Unit), flag.AcceptedUntil, flag.AcceptedBy, ended)
		flag.AcceptedUntil = ""
		if err := s.repo.EndAcceptance(ctx, flag.ID, flag.AskedAgain); err != nil {
			return err
		}
	}
	d, err := s.decisions.repo.GetCurrentByKey(ctx, b.ProjectID, flag.DecisionKey)
	if err != nil {
		return err
	}
	if flag.TicketID != nil && why.runID != nil && is.result.Run.ID == *why.runID {
		if err := s.logOnFlagTicket(ctx, flag, fmt.Sprintf("%s is still %s in %s: %s, measured on version %s.",
			b.DisplayID, badness(is.verdict), flag.Environment, measure(*is.result.Value, b.Unit), is.result.Run.Version)); err != nil {
			return err
		}
	}
	if d.Status == models.DecisionStatusOpen {
		question, err := s.question(ctx, b, flag, is)
		if err != nil {
			return err
		}
		return s.decisions.repo.Reword(ctx, d.ID, question, models.BenchmarkOptions(is.verdict, *is.result.Value, b.Unit, false))
	}
	if answer, _ := models.ParseBenchmarkAnswer(d.Chosen, time.Now()); answer.Kind == models.AnswerFileTicket {
		return s.offer(ctx, b, flag, is) // the ticket is the answer, until the benchmark recovers
	}
	return s.ask(ctx, b, flag, is, d, 0)
}

// acceptanceLeft reports whether the flag's acceptance has days left.
func acceptanceLeft(flag *models.BenchmarkFlag) bool {
	return flag.AcceptedUntil != "" && flag.AcceptedUntil >= time.Now().UTC().Format(time.DateOnly)
}

// offer brings the answers that a flag's decision offers up to date.
func (s *BenchmarkService) offer(ctx context.Context, b *models.Benchmark, flag *models.BenchmarkFlag, is stand) error {
	return s.decisions.repo.Offer(ctx, flag.ID, models.BenchmarkOptions(is.verdict, *is.result.Value, b.Unit, flag.AcceptedUntil != ""))
}

// ask puts the question about a flag, in place of its earlier one when there is
// one. number is the flag's among the benchmark's, for a first question.
func (s *BenchmarkService) ask(ctx context.Context, b *models.Benchmark, flag *models.BenchmarkFlag, is stand, old *models.Decision, number int) error {
	question, err := s.question(ctx, b, flag, is)
	if err != nil {
		return err
	}
	d := &models.Decision{ProjectID: b.ProjectID, Question: question, Options: models.BenchmarkOptions(is.verdict, *is.result.Value, b.Unit, false), AskedBy: hadronItself,
		BenchmarkID: &b.ID, BenchmarkEnvironment: flag.Environment, BenchmarkFlagID: &flag.ID}
	if old != nil {
		d.Key, d.SupersedesID = old.Key, &old.ID
		_, err = s.decisions.repo.Create(ctx, d, nil)
		return err
	}
	for ; ; number++ {
		// Somebody may have given a decision of their own this key.
		d.Key = fmt.Sprintf("%s-F%d", b.DisplayID, number)
		if _, err = s.decisions.repo.Create(ctx, d, nil); !errors.Is(err, repository.ErrDecisionKeyTaken) {
			return err
		}
	}
}

// closeFlag closes the flag of a benchmark that is no longer bad, says so on its
// ticket, and answers its question when nobody has.
func (s *BenchmarkService) closeFlag(ctx context.Context, b *models.Benchmark, flag *models.BenchmarkFlag, is stand, why cause) error {
	reason := why.what
	if why.runID != nil && is.result != nil {
		reason = fmt.Sprintf("%s, measured on version %s", measure(*is.result.Value, b.Unit), is.result.Run.Version)
	}
	if err := s.repo.CloseFlag(ctx, flag.ID, reason); err != nil {
		return err
	}
	d, err := s.decisions.repo.GetCurrentByKey(ctx, b.ProjectID, flag.DecisionKey)
	if err != nil {
		return err
	}
	if d.Status == models.DecisionStatusOpen {
		if _, err := s.decisions.repo.Answer(ctx, b.ProjectID, d.ID, "No longer worse or over target: "+reason, "", why.decidedBy, time.Now(), why.by, nil); err != nil {
			return err
		}
	}
	if flag.TicketID == nil {
		return nil
	}
	return s.logOnFlagTicket(ctx, flag, fmt.Sprintf("%s is no longer worse or over target in %s: %s. Its flag is closed. Hadron does not close this ticket.",
		b.DisplayID, flag.Environment, reason))
}

func (s *BenchmarkService) logOnFlagTicket(ctx context.Context, flag *models.BenchmarkFlag, message string) error {
	return s.decisions.logRepo.Append(ctx, &models.ExecutionLogEntry{TicketID: *flag.TicketID, EventType: "progress", Kind: models.LogKindInfo,
		Message: message, Metadata: map[string]any{"benchmark_flag_id": flag.ID}})
}

func measure(value float64, unit string) string { return amount(value) + " " + unit }

// badness is how a benchmark that is bad stands, in words.
func badness(v models.BenchmarkVerdict) string {
	switch {
	case v.State == models.BenchmarkWorse && v.OverTarget:
		return "worse and over target"
	case v.OverTarget:
		return "over target"
	}
	return "worse"
}

// How much of its past a question shows.
const (
	flagResultsRead   = 200
	flagResultsShown  = 10
	flagVersionsShown = 10
)

// figures says how a benchmark that is bad stands: its result, baseline, target
// and data size, its results since the last good one, and what ran since then.
func (s *BenchmarkService) figures(ctx context.Context, b *models.Benchmark, environment string, is stand) (string, error) {
	place := repository.BenchmarkPlace{BenchmarkID: b.ID, Environment: environment}
	baselines, err := s.repo.BaselinesInForce(ctx, []repository.BenchmarkPlace{place})
	if err != nil {
		return "", err
	}
	baseline := baselineValue(baselines[place])

	var text strings.Builder
	fmt.Fprintf(&text, "%s (%s) is %s in %s: %s, measured on version %s on %s (UTC).", b.Name, b.DisplayID, badness(is.verdict), environment,
		measure(*is.result.Value, b.Unit), shortVersion(is.result.Run.Version), is.result.Run.MeasuredAt.UTC().Format(time.DateOnly))
	if baseline != nil {
		fmt.Fprintf(&text, "\n- Baseline: %s", measure(*baseline, b.Unit))
		if change := is.verdict.ChangePercent; change != nil {
			fmt.Fprintf(&text, ", and the result is %.1f %% %s", math.Abs(*change), map[bool]string{true: "higher", false: "lower"}[*change >= 0])
		}
		fmt.Fprintf(&text, ". The limit is %s %% worse.", amount(b.LimitPercent))
	}
	if b.Target != nil && b.TargetApproved {
		fmt.Fprintf(&text, "\n- Target: %s.", measure(*b.Target, b.Unit))
	}
	if size := is.result.DataSize; size != nil {
		fmt.Fprintf(&text, "\n- Data size: %d %s.", size.Count, size.Of)
	}

	results, err := s.repo.Results(ctx, b.ID, environment, flagResultsRead)
	if err != nil {
		return "", err
	}
	var bad []string
	var good *models.BenchmarkResult
	since := is.result.Run.MeasuredAt
	for i, res := range results {
		if !res.Compared || res.Method != b.Method {
			continue
		}
		if !models.JudgeBenchmark(b, baseline, &res).Bad() {
			good = &results[i]
			break
		}
		since = res.Run.MeasuredAt
		bad = append(bad, fmt.Sprintf("%s on %s (%s)", measure(*res.Value, b.Unit), res.Run.MeasuredAt.UTC().Format(time.DateOnly), shortVersion(res.Run.Version)))
	}
	if len(bad) > 1 {
		fmt.Fprintf(&text, "\n- Results since it went wrong, the newest first, by UTC date: %s.", firstOf(bad, flagResultsShown))
	}
	if good == nil {
		text.WriteString("\n- No good result is on record.")
		since = since.Add(-time.Microsecond) // so that the versions have its own
	} else {
		since = good.Run.MeasuredAt
		fmt.Fprintf(&text, "\n- Last good result: %s on %s UTC (%s).", measure(*good.Value, b.Unit), since.UTC().Format(time.DateOnly), shortVersion(good.Run.Version))
	}
	versions, err := s.repo.VersionsSince(ctx, b.ProjectID, environment, since)
	if err != nil {
		return "", err
	}
	if len(versions) > 0 {
		for i := range versions {
			versions[i] = shortVersion(versions[i])
		}
		fmt.Fprintf(&text, "\n- Versions since then, the newest first: %s.", firstOf(versions, flagVersionsShown))
	}
	return text.String(), nil
}

// firstOf joins the first n of a list, and says how many more there are.
func firstOf(list []string, n int) string {
	if len(list) <= n {
		return strings.Join(list, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(list[:n], ", "), len(list)-n)
}

func (s *BenchmarkService) question(ctx context.Context, b *models.Benchmark, flag *models.BenchmarkFlag, is stand) (string, error) {
	text, err := s.figures(ctx, b, flag.Environment, is)
	if err != nil {
		return "", err
	}
	if flag.AskedAgain != "" {
		text = flag.AskedAgain + "\n\n" + text
	}
	if flag.TicketDisplayID != "" {
		text += "\n- Its ticket: " + flag.TicketDisplayID + "."
	}
	return text + "\n\nWhat should happen? Hadron carries out the answer. You can name another date or number: \"Accept " + measure(*is.result.Value, b.Unit) + " until YYYY-MM-DD\", \"Change the " +
		map[bool]string{true: "baseline", false: "target"}[is.verdict.State == models.BenchmarkWorse] + " to N\".", nil
}

// ApprovalRefusedError says that the caller may not give the approval that an
// answer takes. Err says why.
type ApprovalRefusedError struct{ Err error }

func (e *ApprovalRefusedError) Error() string { return e.Err.Error() }
func (e *ApprovalRefusedError) Unwrap() error { return e.Err }

// outOfDate refuses an answer about another number than the decision is about
// now, so that nobody answers for one they did not read.
func outOfDate(d *models.Decision, why string) error {
	return &DecisionConflictError{Conflict: DecisionOutOfDate, Message: fmt.Sprintf("decision %s: %s. Nothing was recorded", d.Key, why)}
}

func settled(d *models.Decision, why string) error {
	return &DecisionConflictError{Conflict: DecisionSettled, Message: fmt.Sprintf("decision %s: %s", d.Key, why)}
}

// answer records an answer to a decision that Hadron carries out, and carries it
// out, all or nothing. approval is why the caller may not approve, nil when it
// may. It is the one way such an answer comes in, whoever sends it and however.
func (s *BenchmarkService) answer(ctx context.Context, d *models.Decision, answer *decisionAnswer, supersede bool, actor string, approval error) (recorded *models.Decision, replaced bool, err error) {
	err = s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.repo.LockProject(ctx, d.ProjectID); err != nil {
			return err
		}
		if d, err = s.decisions.repo.GetByID(ctx, d.ProjectID, d.ID); err != nil {
			return err
		}
		if d.SupersededAt != nil {
			return supersededError(d)
		}
		carryOut := s.proposalAnswer
		if d.BenchmarkFlagID != nil {
			carryOut = s.flagAnswer
		}
		loosens, do, err := carryOut(ctx, d, answer, actor)
		if err != nil {
			return err
		}
		if loosens && approval != nil {
			return &ApprovalRefusedError{approval}
		}
		if recorded, replaced, err = s.decisions.record(ctx, d, answer, supersede, actor); err != nil {
			return err
		}
		if err := do(ctx); err != nil {
			return err
		}
		if d.BenchmarkFlagID != nil {
			if err := s.offerAgain(ctx, d); err != nil {
				return err
			}
		}
		// With the ticket that was filed.
		recorded, err = s.decisions.repo.GetByID(ctx, d.ProjectID, recorded.ID)
		return err
	})
	return recorded, replaced, err
}

// offerAgain is offer for the flag of a decision that was just answered, unless
// that closed it.
func (s *BenchmarkService) offerAgain(ctx context.Context, d *models.Decision) error {
	place := repository.BenchmarkPlace{BenchmarkID: *d.BenchmarkID, Environment: d.BenchmarkEnvironment}
	flags, err := s.repo.OpenFlags(ctx, []uuid.UUID{place.BenchmarkID})
	if err != nil || flags[place] == nil {
		return err
	}
	b, err := s.repo.Find(ctx, d.ProjectID, d.BenchmarkID, "")
	if err != nil {
		return err
	}
	all, err := s.standing(ctx, []models.Benchmark{*b}, []repository.BenchmarkPlace{place})
	if err != nil {
		return err
	}
	return s.offer(ctx, b, flags[place], all[place])
}

func (answer *decisionAnswer) approval(d *models.Decision) models.BenchmarkApproval {
	reason := noteText(answer.Note)
	if reason == "" {
		reason = "The answer to decision " + d.Key
	}
	return models.BenchmarkApproval{Reason: clipRunes(reason, 2000), ApprovedBy: answer.DecidedBy}
}

func clipRunes(text string, n int) string {
	if runes := []rune(text); len(runes) > n {
		return string(runes[:n])
	}
	return text
}

// flagAnswer checks an answer about a flag, and returns what carries it out.
func (s *BenchmarkService) flagAnswer(ctx context.Context, d *models.Decision, answer *decisionAnswer, actor string) (loosens bool, do func(context.Context) error, err error) {
	place := repository.BenchmarkPlace{BenchmarkID: *d.BenchmarkID, Environment: d.BenchmarkEnvironment}
	b, err := s.repo.Find(ctx, d.ProjectID, d.BenchmarkID, "")
	if err != nil {
		return false, nil, err
	}
	flags, err := s.repo.OpenFlags(ctx, []uuid.UUID{b.ID})
	if err != nil {
		return false, nil, err
	}
	flag := flags[place]
	project, approved := &models.Project{ID: d.ProjectID}, answer.approval(d)
	// The other answers take the place of an acceptance.
	endAcceptance := func(ctx context.Context) error {
		if flag.AcceptedUntil == "" {
			return nil
		}
		if err := s.repo.EndAcceptance(ctx, flag.ID, ""); err != nil {
			return err
		}
		return s.repo.AddChange(ctx, b.ID, models.BenchmarkChange{Field: models.BenchmarkFieldAcceptance, Environment: flag.Environment,
			OldValue: flag.AcceptedUntil, Reason: approved.Reason, ApprovedBy: approved.ApprovedBy, EnteredBy: actor})
	}
	if flag == nil || flag.ID != *d.BenchmarkFlagID {
		last, err := s.repo.LastFlag(ctx, place)
		if err != nil {
			return false, nil, err
		}
		if last != nil && last.ID == *d.BenchmarkFlagID && acceptanceLeft(last) {
			if what, _ := models.ParseBenchmarkAnswer(answer.Chosen, time.Now()); what.Kind != models.AnswerEndAcceptance {
				return false, nil, settled(d, "the flag it was about is closed. Its acceptance until "+last.AcceptedUntil+" counts again when the benchmark gets worse again; End the acceptance takes that away")
			}
			answer.Chosen, flag = models.BenchmarkAnswer{Kind: models.AnswerEndAcceptance}.Text(), last
			return false, endAcceptance, nil
		}
		return false, nil, settled(d, "the flag it was about is closed. What the benchmark is held to changes with PATCH /benchmarks/"+b.DisplayID)
	}
	all, err := s.standing(ctx, []models.Benchmark{*b}, []repository.BenchmarkPlace{place})
	if err != nil {
		return false, nil, err
	}
	is, now := all[place], time.Now()
	result := measure(*is.result.Value, b.Unit)
	what, ok := models.ParseBenchmarkAnswer(answer.Chosen, now)
	if !ok {
		return false, nil, &InvalidFieldError{Field: "chosen", Message: fmt.Sprintf("Hadron carries out the answer to %s, so it has to be one of: %s; Accept %s until a date, as 2027-04-30, from today on; "+
			"Change the baseline to a number, or the target. Accepting names the result that was read", d.Key,
			strings.Join(models.BenchmarkOptions(is.verdict, *is.result.Value, b.Unit, flag.AcceptedUntil != ""), "; "), result)}
	}
	if what.Kind == models.AnswerAccept {
		unit := strings.Join(strings.Fields(b.Unit), " ")
		if what.Unit != "" && !strings.EqualFold(what.Unit, unit) {
			return false, nil, &InvalidFieldError{Field: "chosen", Message: fmt.Sprintf("the result is in %s, not %s: it is %s", b.Unit, what.Unit, result)}
		}
		if what.Unit = unit; what.Value != *is.result.Value {
			return false, nil, outOfDate(d, fmt.Sprintf("the result is %s now, measured on version %s on %s (UTC), and not the %s that the answer accepts. Read the question again, and have it decided again",
				result, shortVersion(is.result.Run.Version), is.result.Run.MeasuredAt.UTC().Format(time.DateOnly), measure(what.Value, b.Unit)))
		}
	}
	answer.Chosen = what.Text()

	switch what.Kind {
	case models.AnswerFileTicket:
		if flag.TicketID != nil && !flag.TicketClosed {
			if flag.AcceptedUntil == "" {
				return false, nil, settled(d, fmt.Sprintf("ticket %s is filed for it already", flag.TicketDisplayID))
			}
			return false, endAcceptance, nil
		}
		return false, func(ctx context.Context) error {
			if err := endAcceptance(ctx); err != nil {
				return err
			}
			return s.fileTicket(ctx, b, flag, is, d)
		}, nil

	case models.AnswerAccept:
		return true, func(ctx context.Context) error {
			if err := s.repo.Accept(ctx, flag.ID, what.Until, *is.result.Value, is.result.Run.ID, approved.ApprovedBy); err != nil {
				return err
			}
			var old any
			if flag.AcceptedUntil != "" {
				old = flag.AcceptedUntil
			}
			return s.repo.AddChange(ctx, b.ID, models.BenchmarkChange{Field: models.BenchmarkFieldAcceptance, Environment: flag.Environment,
				OldValue: old, NewValue: what.Until, Reason: approved.Reason, ApprovedBy: approved.ApprovedBy, EnteredBy: actor})
		}, nil

	case models.AnswerEndAcceptance:
		if flag.AcceptedUntil == "" {
			return false, nil, settled(d, "there is no acceptance to end")
		}
		return false, func(ctx context.Context) error {
			if err := endAcceptance(ctx); err != nil {
				return err
			}
			return s.followUp(ctx, d.ProjectID, []repository.BenchmarkPlace{place}, cause{by: actor})
		}, nil
	}

	// A number that leaves things as they are is a slip, and the question would
	// come straight back.
	refuse := func(what string) error {
		return &InvalidFieldError{Field: "chosen", Message: fmt.Sprintf("with that %s the benchmark would still be %s: its result is %s", what, badness(is.verdict), measure(*is.result.Value, b.Unit))}
	}
	if what.Kind == models.AnswerTarget {
		if !is.verdict.OverTarget {
			return false, nil, &InvalidFieldError{Field: "chosen", Message: "the benchmark is not over target"}
		}
		changed := *b
		changed.Target = &what.Value
		if models.JudgeBenchmark(&changed, nil, is.result).OverTarget {
			return false, nil, refuse("target")
		}
	} else {
		if is.verdict.State != models.BenchmarkWorse {
			return false, nil, &InvalidFieldError{Field: "chosen", Message: "the benchmark is not worse than its baseline"}
		}
		if models.JudgeBenchmark(b, &what.Value, is.result).State == models.BenchmarkWorse {
			return false, nil, refuse("baseline")
		}
	}
	return true, func(ctx context.Context) error {
		if err := endAcceptance(ctx); err != nil {
			return err
		}
		if what.Kind == models.AnswerTarget {
			_, err := s.Update(ctx, project, b.ID.String(), models.UpdateBenchmarkRequest{Target: &what.Value, BenchmarkApproval: approved}, actor)
			return err
		}
		_, err := s.SetBaseline(ctx, project, b.ID.String(), models.SetBenchmarkBaselineRequest{Value: &what.Value, Environment: flag.Environment,
			Reason: approved.Reason, ApprovedBy: approved.ApprovedBy}, actor)
		return err
	}, nil
}

// fileTicket files the ticket that an answer asks for.
func (s *BenchmarkService) fileTicket(ctx context.Context, b *models.Benchmark, flag *models.BenchmarkFlag, is stand, d *models.Decision) error {
	figures, err := s.figures(ctx, b, flag.Environment, is)
	if err != nil {
		return err
	}
	t, _, err := s.tickets.Create(ctx, d.ProjectID, models.CreateTicketRequest{
		Title:       clipRunes(fmt.Sprintf("%s is %s in %s: %s", b.Name, badness(is.verdict), flag.Environment, measure(*is.result.Value, b.Unit)), 500),
		Description: figures + "\n\nHow it is measured: " + b.How + "\n\nFiled by the answer to decision " + d.Key + ". The flag stays open until a run shows that the benchmark has recovered, or the result is accepted.",
		AcceptanceCriteria: []models.AcceptanceCriterion{{ID: "1", Description: fmt.Sprintf(
			"A new run in %s shows that %s is neither worse nor over target", flag.Environment, b.DisplayID)}},
		TicketType: models.TicketTypeOptimization,
		Priority:   models.PriorityHigh,
	})
	if err != nil {
		return err
	}
	return s.repo.SetFlagTicket(ctx, flag.ID, t.ID)
}

// propose checks a proposed number, and puts what it is at the head of the
// question, so that nobody approves another number than they read.
func (s *BenchmarkService) propose(ctx context.Context, d *models.Decision, b *models.Benchmark) error {
	p := d.BenchmarkProposal
	if !b.Active {
		return &InvalidFieldError{Field: "benchmark_id", Message: fmt.Sprintf("%s is switched off, and is held to no number. Switch it on again first, with PATCH /benchmarks/%s and active true", b.DisplayID, b.DisplayID)}
	}
	if p.Method != 0 {
		return &InvalidFieldError{Field: "benchmark_proposal.method", Message: "leave it out: Hadron sets it"}
	}
	field := "benchmark_proposal.value"
	name := fmt.Sprintf("%s (%s)", b.DisplayID, b.Name)
	var head string
	switch p.Field {
	case models.BenchmarkFieldTarget:
		if err := benchmarkAmount(field, p.Value, models.MaxBenchmarkValue); err != nil {
			return err
		}
		head = fmt.Sprintf("Approve a target of %s for %s.", measure(p.Value, b.Unit), name)
		if b.TargetApproved {
			head += fmt.Sprintf(" It is %s now.", measure(*b.Target, b.Unit))
		}
	case models.BenchmarkFieldLimit:
		if err := benchmarkAmount(field, p.Value, models.MaxBenchmarkLimit); err != nil {
			return err
		}
		head = fmt.Sprintf("Change the limit of %s from %s %% to %s %%.", name, amount(b.LimitPercent), amount(p.Value))
	case models.BenchmarkFieldBaseline:
		if err := benchmarkAmount(field, p.Value, models.MaxBenchmarkValue); err != nil {
			return err
		}
		if d.BenchmarkEnvironment == "" {
			return &InvalidFieldError{Field: "benchmark_environment", Message: "is required to propose a baseline"}
		}
		place := repository.BenchmarkPlace{BenchmarkID: b.ID, Environment: d.BenchmarkEnvironment}
		baselines, err := s.repo.BaselinesInForce(ctx, []repository.BenchmarkPlace{place})
		if err != nil {
			return err
		}
		p.Method = b.Method
		head = fmt.Sprintf("Set the baseline of %s in %s to %s.", name, d.BenchmarkEnvironment, measure(p.Value, b.Unit))
		if now := baselines[place]; now != nil {
			head += fmt.Sprintf(" It is %s now.", measure(now.Value, b.Unit))
		}
	default:
		return &InvalidFieldError{Field: "benchmark_proposal.field", Message: "takes target, limit or baseline"}
	}
	d.Question = head + "\n\n" + d.Question
	d.Options = []string{approval(p, b.Unit), models.AnswerReject}
	return nil
}

// approval is the answer that puts a proposed number in force. It names the
// number: another proposal can take the place of the one that was read, with its
// key.
func approval(p *models.BenchmarkProposal, unit string) string {
	return models.AnswerApprove + " " + measure(p.Value, proposedUnit(p, unit))
}

func proposedUnit(p *models.BenchmarkProposal, unit string) string {
	if p.Field == models.BenchmarkFieldLimit {
		return "%"
	}
	return unit
}

// proposalAnswer checks an answer to a proposed number, and returns what carries
// it out.
func (s *BenchmarkService) proposalAnswer(ctx context.Context, d *models.Decision, answer *decisionAnswer, actor string) (loosens bool, do func(context.Context) error, err error) {
	if strings.HasPrefix(d.Chosen, models.AnswerApprove) {
		return false, nil, settled(d, "it was approved and carried out. Change the number of "+d.BenchmarkDisplayID+" itself with PATCH /benchmarks/"+d.BenchmarkDisplayID)
	}
	b, err := s.repo.Find(ctx, d.ProjectID, d.BenchmarkID, "")
	if err != nil {
		return false, nil, err
	}
	p, said := d.BenchmarkProposal, strings.Join(strings.Fields(answer.Chosen), " ")
	if strings.EqualFold(said, models.AnswerReject) {
		answer.Chosen = models.AnswerReject
		return false, func(context.Context) error { return nil }, nil
	}
	number, unit := p.Value, strings.Join(strings.Fields(proposedUnit(p, b.Unit)), " ")
	approve := approval(p, b.Unit)
	word, rest, _ := strings.Cut(said, " ")
	named, namedUnit, _ := strings.Cut(rest, " ")
	value, err := strconv.ParseFloat(named, 64)
	switch {
	case !strings.EqualFold(word, models.AnswerApprove) || err != nil || namedUnit != "" && !strings.EqualFold(namedUnit, unit):
		return false, nil, &InvalidFieldError{Field: "chosen", Message: "takes " + approve + ", or Reject: Hadron puts the number in force when it is approved, and the answer names the number that was read. For another number, reject it and ask again"}
	case value != number:
		return false, nil, outOfDate(d, fmt.Sprintf("it proposes %s, and not the %s that the answer approves. Read the question again, and have it decided again",
			measure(number, unit), measure(value, unit)))
	}
	if !b.Active {
		return false, nil, settled(d, b.DisplayID+" is switched off, and is held to no number")
	}
	if method := p.Method; method != 0 && method != b.Method {
		return false, nil, settled(d, fmt.Sprintf("the baseline was proposed for method %d, and the benchmark is at method %d, which measures something else. Reject it, and propose another", method, b.Method))
	}
	answer.Chosen = approve
	return true, func(ctx context.Context) error {
		project, ref, approved := &models.Project{ID: d.ProjectID}, d.BenchmarkID.String(), answer.approval(d)
		var err error
		switch p.Field {
		case models.BenchmarkFieldTarget:
			_, err = s.Update(ctx, project, ref, models.UpdateBenchmarkRequest{Target: &p.Value, BenchmarkApproval: approved}, actor)
		case models.BenchmarkFieldLimit:
			_, err = s.Update(ctx, project, ref, models.UpdateBenchmarkRequest{LimitPercent: &p.Value, BenchmarkApproval: approved}, actor)
		default:
			_, err = s.SetBaseline(ctx, project, ref, models.SetBenchmarkBaselineRequest{Value: &p.Value, Environment: d.BenchmarkEnvironment,
				Reason: approved.Reason, ApprovedBy: approved.ApprovedBy}, actor)
		}
		return err
	}, nil
}

// openFlags returns the open flags of the benchmarks by benchmark, in the order
// of the environments' names, and whether each is accepted now.
func (s *BenchmarkService) openFlags(ctx context.Context, list []models.Benchmark, standing map[repository.BenchmarkPlace]stand) (map[uuid.UUID][]models.BenchmarkFlag, error) {
	byID := make(map[uuid.UUID]*models.Benchmark, len(list))
	for i := range list {
		byID[list[i].ID] = &list[i]
	}
	flags, err := s.repo.OpenFlags(ctx, slices.Collect(maps.Keys(byID)))
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID][]models.BenchmarkFlag, len(list))
	for place, f := range flags {
		accepted(f, byID[place.BenchmarkID], standing[place])
		out[place.BenchmarkID] = append(out[place.BenchmarkID], *f)
	}
	for _, of := range out {
		slices.SortFunc(of, func(a, b models.BenchmarkFlag) int { return strings.Compare(a.Environment, b.Environment) })
	}
	return out, nil
}

// accepted sets whether the flag's acceptance counts now.
func accepted(f *models.BenchmarkFlag, b *models.Benchmark, is stand) {
	f.Accepted = f.AcceptedUntil != "" && is.result != nil && f.AcceptanceEnded(b, is.baseline, *is.result.Value, time.Now()) == ""
}

// ForGate says what a gate needs of the project's benchmarks, or nil in a
// project without active ones. given is the version of the gate's submission.
func (s *BenchmarkService) ForGate(ctx context.Context, projectID, laneID uuid.UUID, given string) (*models.GateBenchmarks, error) {
	active, err := s.repo.Active(ctx, projectID)
	if err != nil || len(active) == 0 {
		return nil, err
	}
	need := &models.GateBenchmarks{Flagged: []models.GateBenchmarkFlag{}}
	if need.Environment, err = s.repo.GateEnvironment(ctx, projectID); err != nil {
		return nil, err
	}
	version, deployID, err := s.repo.DeployedVersion(ctx, laneID, need.Environment)
	if err != nil {
		return nil, err
	}
	if need.Version = version; version == "" {
		need.Version = given
	}
	ids := make([]uuid.UUID, len(active))
	for i, b := range active {
		ids[i] = b.ID
	}
	environments, err := s.repo.Environments(ctx, ids)
	if err != nil {
		return nil, err
	}
	if need.Missing, err = s.unmeasured(ctx, projectID, active, environments, need, deployID); err != nil {
		return nil, err
	}

	places := make([]repository.BenchmarkPlace, len(environments))
	for i, e := range environments {
		places[i] = repository.BenchmarkPlace{BenchmarkID: e.BenchmarkID, Environment: e.Environment}
	}
	standing, err := s.standing(ctx, active, places)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]*models.Benchmark, len(active))
	for i, b := range active {
		byID[b.ID] = &active[i]
	}
	flags, err := s.openFlags(ctx, active, standing)
	if err != nil {
		return nil, err
	}
	for _, place := range places {
		verdict, b := standing[place].verdict, byID[place.BenchmarkID]
		// Another environment counts only for one that has no result here to be
		// held to, such as a size that CI measures.
		here := repository.BenchmarkPlace{BenchmarkID: place.BenchmarkID, Environment: need.Environment}
		if !verdict.Bad() || place != here && standing[here].result != nil {
			continue
		}
		flagged := models.GateBenchmarkFlag{DisplayID: b.DisplayID, Name: b.Name, Environment: place.Environment,
			Worse: verdict.State == models.BenchmarkWorse, OverTarget: verdict.OverTarget}
		accepted := false
		for _, f := range flags[place.BenchmarkID] {
			if f.Environment == place.Environment {
				accepted, flagged.DecisionKey, flagged.TicketDisplayID = f.Accepted, f.DecisionKey, f.TicketDisplayID
			}
		}
		if !accepted {
			need.Flagged = append(need.Flagged, flagged)
		}
	}
	return need, nil
}

// unmeasured returns the benchmarks without a result for the version that a gate
// approves. One that was only ever measured elsewhere, such as a size that CI
// measures, is not expected here. When that is so of every one, the project
// measures under another name than gates look at, and all are missing.
func (s *BenchmarkService) unmeasured(ctx context.Context, projectID uuid.UUID, active []models.Benchmark, environments []repository.BenchmarkEnvironment,
	need *models.GateBenchmarks, deployID *uuid.UUID) ([]models.GateBenchmarkMissing, error) {
	here, elsewhere := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	for _, e := range environments {
		if e.Environment == need.Environment {
			here[e.BenchmarkID] = true
		} else {
			elsewhere[e.BenchmarkID] = true
		}
	}
	tried := map[uuid.UUID]repository.BenchmarkAttempt{}
	if need.Version != "" {
		attempts, err := s.repo.AttemptsOn(ctx, projectID, need.Environment, need.Version, deployID)
		if err != nil {
			return nil, err
		}
		for _, a := range attempts {
			tried[a.BenchmarkID] = a
		}
	}
	missing := []models.GateBenchmarkMissing{}
	for _, b := range active {
		onlyElsewhere := len(here) > 0 && elsewhere[b.ID] && !here[b.ID]
		if !onlyElsewhere && !tried[b.ID].Measured {
			missing = append(missing, models.GateBenchmarkMissing{DisplayID: b.DisplayID, Name: b.Name, Error: tried[b.ID].Error})
		}
	}
	return missing, nil
}

// A question names many versions, each a commit as a rule.
var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// shortVersion is the version as a question says it: twelve characters of a
// full commit, which still find it, and any other version whole.
func shortVersion(version string) string {
	if fullCommit.MatchString(version) {
		return version[:12]
	}
	return version
}
