package service

import (
	"context"
	"time"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// TelemetryService puts together the telemetry of a lane or of a project.
// It decides what the answer covers (the window and the width of a bucket)
// and leaves every figure to the repository, which computes it in SQL.
type TelemetryService struct {
	repo *repository.TelemetryRepo
}

func NewTelemetryService(repo *repository.TelemetryRepo) *TelemetryService {
	return &TelemetryService{repo: repo}
}

// The window of GET /telemetry, in days.
const (
	DefaultTelemetryDays = 30
	MaxTelemetryDays     = 365
)

// MaxSeriesPoints is the most buckets a series has.
const MaxSeriesPoints = 60

// telemetryBuckets are the widths a bucket may have, narrowest first.
var telemetryBuckets = []time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour,
	12 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour,
}

// TelemetryBucket is the width of one point of a series that spans span: the
// narrowest of telemetryBuckets that keeps the series to MaxSeriesPoints
// buckets. A lane half an hour old is drawn minute by minute, one a few
// hours old in five-minute steps, a month in days. A span too long for the
// widest is split into MaxSeriesPoints equal buckets.
func TelemetryBucket(span time.Duration) time.Duration {
	for _, bucket := range telemetryBuckets {
		if span <= MaxSeriesPoints*bucket {
			return bucket
		}
	}
	return (span/MaxSeriesPoints + time.Second).Truncate(time.Second)
}

// ForLane returns a lane's telemetry over its whole life: from when it
// started (when it was created, if it has not) to when it closed (now, if it
// has not).
func (s *TelemetryService) ForLane(ctx context.Context, project *models.Project, lane *models.Lane) (*models.Telemetry, error) {
	now := telemetryNow()
	from, to := lane.CreatedAt, now
	if lane.StartedAt != nil {
		from = *lane.StartedAt
	}
	if lane.ClosedAt != nil {
		to = *lane.ClosedAt
	}
	if to.Before(from) {
		to = from
	}
	sc := repository.TelemetryScope{ProjectID: project.ID, Lane: lane, From: from.UTC(), To: to.UTC()}
	sc.Bucket = TelemetryBucket(sc.To.Sub(sc.From))

	t, err := s.build(ctx, project, sc, now)
	if err != nil {
		return nil, err
	}
	t.Scope = models.TelemetryScopeLane
	t.Lane = &models.LaneSummary{ID: lane.ID, DisplayID: lane.DisplayID, Name: lane.Name, Status: lane.Status}
	return t, nil
}

// ForProject returns the project's telemetry over the last days days.
func (s *TelemetryService) ForProject(ctx context.Context, project *models.Project, days int) (*models.Telemetry, error) {
	now := telemetryNow()
	sc := repository.TelemetryScope{ProjectID: project.ID, From: now.AddDate(0, 0, -days), To: now}
	sc.Bucket = TelemetryBucket(sc.To.Sub(sc.From))

	t, err := s.build(ctx, project, sc, now)
	if err != nil {
		return nil, err
	}
	t.Scope = models.TelemetryScopeProject
	t.Window.Days = days
	return t, nil
}

func (s *TelemetryService) build(ctx context.Context, project *models.Project, sc repository.TelemetryScope, now time.Time) (*models.Telemetry, error) {
	t := &models.Telemetry{Window: models.TelemetryWindow{From: sc.From, To: sc.To, BucketSeconds: int64(sc.Bucket / time.Second)}}

	progress, err := s.repo.Progress(ctx, sc)
	if err != nil {
		return nil, err
	}
	t.Progress = *progress

	plan, err := s.repo.Plan(ctx, sc)
	if err != nil {
		return nil, err
	}
	t.Plan = *plan

	if t.Stages, err = s.repo.StageDurations(ctx, sc); err != nil {
		return nil, err
	}

	rework, err := s.repo.Rework(ctx, sc)
	if err != nil {
		return nil, err
	}
	t.Rework = *rework

	// A lane's cost is divided by the lane's done tickets; the project's, by
	// the tickets done within the window, in a lane or not.
	done := progress.Done
	if sc.Lane == nil {
		if done, err = s.repo.DoneTickets(ctx, sc); err != nil {
			return nil, err
		}
	}
	cost, err := s.repo.Cost(ctx, sc, done)
	if err != nil {
		return nil, err
	}
	t.Cost = *cost

	concurrency, err := s.repo.Concurrency(ctx, sc)
	if err != nil {
		return nil, err
	}
	t.Concurrency = *concurrency

	health, err := s.health(ctx, project, sc, now)
	if err != nil {
		return nil, err
	}
	t.Health = *health
	return t, nil
}

// health reads what needs attention now, with the project's thresholds.
func (s *TelemetryService) health(ctx context.Context, project *models.Project, sc repository.TelemetryScope, now time.Time) (*models.TelemetryHealth, error) {
	thresholds := []models.HealthThresholds{models.HealthThresholdsOf(project)}
	h := &models.TelemetryHealth{}
	var err error

	if sc.Lane != nil {
		if h.Lanes, err = s.repo.LaneHealth(ctx, thresholds, repository.LaneHealthFilter{LaneID: &sc.Lane.ID}, now); err != nil {
			return nil, err
		}
		if h.Overdue, err = s.repo.OverdueRuns(ctx, thresholds, &sc.Lane.ID, now); err != nil {
			return nil, err
		}
		if h.GatesAwaitingOwner, h.OpenDecisions, err = s.repo.LaneAttention(ctx, sc.Lane.ID); err != nil {
			return nil, err
		}
		for _, lane := range h.Lanes {
			if lane.Stale {
				h.StaleLanes++
			}
			h.RunningRuns += lane.RunningRuns
		}
		h.OverdueRuns = len(h.Overdue)
		return h, nil
	}

	if h.Lanes, err = s.repo.LaneHealth(ctx, thresholds, repository.LaneHealthFilter{ClosedSince: &sc.From}, now); err != nil {
		return nil, err
	}
	if h.Overdue, err = s.repo.OverdueRuns(ctx, thresholds, nil, now); err != nil {
		return nil, err
	}
	counts, err := s.repo.ProjectHealth(ctx, thresholds, now)
	if err != nil {
		return nil, err
	}
	for _, c := range counts {
		h.StaleLanes, h.RunningRuns, h.OverdueRuns = c.StaleLanes, c.RunningRuns, c.OverdueRuns
		h.GatesAwaitingOwner, h.OpenDecisions = c.GatesAwaitingOwner, c.OpenDecisions
	}
	return h, nil
}

// telemetryNow is now as the database keeps a time: in UTC, to the
// microsecond. The last point of a series is then exactly window.to.
func telemetryNow() time.Time {
	return time.Now().UTC().Truncate(time.Microsecond)
}
