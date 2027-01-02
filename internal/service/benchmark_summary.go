package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// Summary says whether the project's benchmarks need somebody.
func (s *BenchmarkService) Summary(ctx context.Context, project *models.Project) (*models.BenchmarkSummary, error) {
	out := &models.BenchmarkSummary{Environment: project.Settings.GateEnvironment(),
		NotNeeded: project.Settings != nil && project.Settings.BenchmarksNotNeeded != nil && *project.Settings.BenchmarksNotNeeded}
	var err error
	if out.Total, out.Active, out.Proposed, err = s.repo.Counts(ctx, project.ID); err != nil || out.Total == 0 {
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
	ids := make([]uuid.UUID, len(active))
	for i, b := range active {
		ids[i] = b.ID
	}
	open, err := s.repo.OpenFlags(ctx, ids)
	if err != nil || len(open) == 0 {
		return out, err
	}
	places := make([]repository.BenchmarkPlace, 0, len(open))
	for place := range open {
		places = append(places, place)
	}
	standing, err := s.standing(ctx, active, places)
	if err != nil {
		return nil, err
	}
	flags, err := s.openFlags(ctx, active, standing)
	if err != nil {
		return nil, err
	}
	for _, of := range flags {
		for _, f := range of {
			if !f.Accepted && f.TicketID == nil {
				out.Flagged++
			}
		}
	}
	return out, nil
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
		if d.AskedBy == hadronItself && d.BenchmarkProposal != nil {
			asked = &open[i]
		}
	}
	if b.Active && b.Target != nil && !b.TargetApproved {
		return s.askTarget(ctx, b, asked)
	}
	if asked == nil {
		return nil
	}
	answer, by := "No longer asked: the benchmark was switched off", c.approval.ApprovedBy
	if b.TargetApproved {
		answer = "No longer asked: a target of " + measure(*b.Target, b.Unit) + " was approved"
		if *b.Target == asked.BenchmarkProposal.Value {
			answer = approval(asked.BenchmarkProposal, b.Unit)
		}
	}
	_, err = s.decisions.repo.Answer(ctx, b.ProjectID, asked.ID, answer, c.approval.Reason, by, time.Now(), c.by, nil)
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
