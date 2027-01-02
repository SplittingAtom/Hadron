package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// Summary says whether the project's benchmarks need somebody.
func (s *BenchmarkService) Summary(ctx context.Context, project *models.Project) (*models.BenchmarkSummary, error) {
	out := &models.BenchmarkSummary{Waiting: []models.BenchmarkWaiting{}, Environment: project.Settings.GateEnvironment(),
		NotNeeded: project.Settings != nil && project.Settings.BenchmarksNotNeeded != nil && *project.Settings.BenchmarksNotNeeded}
	var err error
	if out.Total, out.Active, err = s.repo.Counts(ctx, project.ID); err != nil || out.Active == 0 {
		return out, err
	}
	var deployed *time.Time
	if out.NewestRunAt, deployed, err = s.repo.NewestRunAndDeploy(ctx, project.ID, out.Environment); err != nil {
		return nil, err
	}
	out.Due(deployed, time.Now())

	active, err := s.repo.Active(ctx, project.ID)
	if err != nil {
		return nil, err
	}
	out.Waiting, err = s.waiting(ctx, active)
	for _, w := range out.Waiting {
		switch w.Kind {
		case models.BenchmarkWaitsFlagged:
			out.Flagged++
		case models.BenchmarkWaitsProposed:
			out.Proposed++
		}
	}
	return out, err
}

// waiting is the one rule for what needs the owner: every open question about a
// benchmark that is switched on, and every flag whose acceptance no longer
// counts and that has no ticket, which Hadron asks about with the next run. What
// is wrong comes first, then the proposals, each the oldest first.
func (s *BenchmarkService) waiting(ctx context.Context, active []models.Benchmark) ([]models.BenchmarkWaiting, error) {
	byID := make(map[uuid.UUID]*models.Benchmark, len(active))
	ids := make([]uuid.UUID, len(active))
	for i, b := range active {
		byID[b.ID], ids[i] = &active[i], b.ID
	}
	open, err := s.repo.OpenQuestions(ctx, ids)
	if err != nil {
		return nil, err
	}
	asked := make(map[string]bool, len(open))
	for i := range open {
		asked[open[i].DecisionKey] = true
		open[i].BenchmarkDisplayID = byID[open[i].BenchmarkID].DisplayID
	}
	found, err := s.repo.OpenFlags(ctx, ids)
	if err != nil {
		return nil, err
	}
	places := slices.Collect(maps.Keys(found))
	standing, err := s.standing(ctx, active, places)
	if err != nil {
		return nil, err
	}
	for place, f := range found {
		accepted(f, byID[place.BenchmarkID], standing[place])
		if !f.Accepted && f.TicketID == nil && !asked[f.DecisionKey] {
			open = append(open, models.BenchmarkWaiting{Kind: models.BenchmarkWaitsFlagged, DecisionKey: f.DecisionKey, BenchmarkID: place.BenchmarkID,
				BenchmarkDisplayID: byID[place.BenchmarkID].DisplayID, Environment: f.Environment, Since: f.OpenedAt})
		}
	}
	order := []models.BenchmarkWaits{models.BenchmarkWaitsFlagged, models.BenchmarkWaitsProposed, models.BenchmarkWaitsAsked}
	slices.SortFunc(open, func(a, b models.BenchmarkWaiting) int {
		return cmp.Or(cmp.Compare(slices.Index(order, a.Kind), slices.Index(order, b.Kind)), a.Since.Compare(b.Since), strings.Compare(a.DecisionKey, b.DecisionKey))
	})
	return open, nil
}

// trends gives each of the statuses its newest n values.
func (s *BenchmarkService) trends(ctx context.Context, list []models.BenchmarkStatus, n int) error {
	places := make([]repository.BenchmarkPlace, len(list))
	for i, b := range list {
		places[i] = repository.BenchmarkPlace{BenchmarkID: b.ID, Environment: b.Environment}
	}
	found, err := s.repo.Trends(ctx, places, n)
	for i := range list {
		list[i].Trend = found[list[i].ID]
	}
	return err
}

// followTarget keeps the question about a proposed target: one is open while an
// active benchmark has a target that nobody approved or rejected. It follows a
// change of the target or of the active state.
func (s *BenchmarkService) followTarget(ctx context.Context, b *models.Benchmark, c *changeSet) error {
	changed := false
	for _, change := range c.changes {
		changed = changed || change.Field == models.BenchmarkFieldTarget || change.Field == models.BenchmarkFieldActive
	}
	if !changed {
		return nil
	}
	status := models.DecisionStatusOpen
	open, _, err := s.decisions.repo.List(ctx, b.ProjectID, models.DecisionFilter{BenchmarkID: &b.ID, Status: &status}, models.PaginationParams{Page: 1, PerPage: 200})
	if err != nil {
		return err
	}
	var asked *models.Decision
	for i, d := range open {
		switch {
		case d.BenchmarkProposal == nil:
		case !b.Active: // nothing is held to a number any more, whoever proposed it
			if _, err := s.decisions.repo.Answer(ctx, b.ProjectID, d.ID, "No longer asked: the benchmark was switched off", c.approval.Reason,
				c.approval.ApprovedBy, time.Now(), c.by, nil); err != nil {
				return err
			}
		case d.AskedBy == hadronItself:
			asked = &open[i]
		}
	}
	if b.Active && b.Target != nil && !b.TargetApproved {
		return s.askTarget(ctx, b, asked)
	}
	if asked == nil {
		return nil
	}
	// It was approved some other way: nothing else takes a proposed target away.
	answer := "No longer asked: a target of " + measure(*b.Target, b.Unit) + " was approved"
	if *b.Target == asked.BenchmarkProposal.Value {
		answer = approval(asked.BenchmarkProposal, b.Unit)
	}
	_, err = s.decisions.repo.Answer(ctx, b.ProjectID, asked.ID, answer, c.approval.Reason, c.approval.ApprovedBy, time.Now(), c.by, nil)
	return err
}

// askTarget asks about b's proposed target, in place of what was asked before.
func (s *BenchmarkService) askTarget(ctx context.Context, b *models.Benchmark, old *models.Decision) error {
	d := &models.Decision{ProjectID: b.ProjectID, Question: "Why: " + b.TargetReason, AskedBy: hadronItself, BenchmarkID: &b.ID,
		BenchmarkProposal: &models.BenchmarkProposal{Field: models.BenchmarkFieldTarget, Value: *b.Target}}
	if err := s.propose(ctx, d, b); err != nil {
		return err
	}
	if old != nil {
		d.Key, d.SupersedesID = old.Key, &old.ID
		_, err := s.decisions.repo.Create(ctx, d, nil)
		return err
	}
	for number := 1; ; number++ {
		d.Key = fmt.Sprintf("%s-T%d", b.DisplayID, number)
		if _, err := s.decisions.repo.Create(ctx, d, nil); !errors.Is(err, repository.ErrDecisionKeyTaken) {
			return err
		}
	}
}

// WithBenchmarks gives the briefing its line about benchmarks.
func (s *IgniteService) WithBenchmarks(benchmarks *BenchmarkService) *IgniteService {
	s.benchmarks = benchmarks
	return s
}

// benchmarkLine is the briefing's line about the project's benchmarks, empty
// when nothing is due or flagged.
func (s *IgniteService) benchmarkLine(ctx context.Context, project *models.Project) (string, error) {
	if s.benchmarks == nil {
		return "", nil
	}
	summary, err := s.benchmarks.Summary(ctx, project)
	if err != nil {
		return "", fmt.Errorf("benchmarks: %w", err)
	}
	return summary.BriefingLine(), nil
}
