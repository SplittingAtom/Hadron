package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/promtext"
)

// fakeScrape stands in for the database: it counts the reads, can hold one
// until told to go on, and can fail.
type fakeScrape struct {
	reads   atomic.Int64
	started chan struct{}
	release chan struct{}
	err     error
	scrape  *models.TelemetryScrape
}

func (f *fakeScrape) Scrape(ctx context.Context, now time.Time, window time.Duration) (*models.TelemetryScrape, error) {
	n := f.reads.Add(1)
	if f.started != nil {
		f.started <- struct{}{}
	}
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	if f.scrape != nil {
		return f.scrape, nil
	}
	// Each read differs, so a test can tell which one it was given.
	return &models.TelemetryScrape{Projects: []models.ProjectHealth{{ProjectSlug: "p", OpenDecisions: int(n)}}}, nil
}

func openDecisions(t *testing.T, text []byte) float64 {
	t.Helper()
	families, err := promtext.Parse(text)
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, text)
	}
	for _, f := range families {
		if f.Name == MetricDecisionsOpen && len(f.Samples) == 1 {
			return f.Samples[0].Value
		}
	}
	t.Fatalf("no %s in\n%s", MetricDecisionsOpen, text)
	return 0
}

// One read answers every scrape for the cache time, and no longer.
func TestMetricsAreCachedForTheCacheTime(t *testing.T) {
	repo := &fakeScrape{}
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	svc := NewMetricsService(repo).WithClock(func() time.Time { return now })

	text := func() []byte {
		t.Helper()
		out, err := svc.Text(context.Background())
		if err != nil {
			t.Fatalf("Text: %v", err)
		}
		return out
	}
	if got := openDecisions(t, text()); got != 1 {
		t.Fatalf("first scrape read %v, want the first read", got)
	}
	now = now.Add(MetricsCacheFor - time.Millisecond)
	if got := openDecisions(t, text()); got != 1 || repo.reads.Load() != 1 {
		t.Errorf("a scrape within the cache time: read %v after %d reads, want the first read again", got, repo.reads.Load())
	}
	now = now.Add(time.Millisecond)
	if got := openDecisions(t, text()); got != 2 || repo.reads.Load() != 2 {
		t.Errorf("a scrape after the cache time: read %v after %d reads, want a second read", got, repo.reads.Load())
	}

	// With no cache time every scrape reads.
	uncached := NewMetricsService(repo).WithLimits(0, time.Second)
	for i := 0; i < 2; i++ {
		if _, err := uncached.Text(context.Background()); err != nil {
			t.Fatalf("Text: %v", err)
		}
	}
	if repo.reads.Load() != 4 {
		t.Errorf("%d reads, want 4: two more for the service without a cache", repo.reads.Load())
	}
}

// Scrapes that arrive while a read is under way wait for it: twenty at once
// are one read.
func TestConcurrentScrapesShareOneRead(t *testing.T) {
	repo := &fakeScrape{started: make(chan struct{}, 20), release: make(chan struct{})}
	svc := NewMetricsService(repo)

	var wg sync.WaitGroup
	results := make([]float64, 20)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			text, err := svc.Text(context.Background())
			if err != nil {
				t.Errorf("Text: %v", err)
				return
			}
			results[i] = openDecisions(t, text)
		}()
	}
	<-repo.started
	// Give the others time to arrive and find the read under way.
	time.Sleep(50 * time.Millisecond)
	close(repo.release)
	wg.Wait()

	if repo.reads.Load() != 1 {
		t.Errorf("%d reads for 20 scrapes at once, want 1", repo.reads.Load())
	}
	for i, got := range results {
		if got != 1 {
			t.Errorf("scrape %d read %v, want the one read", i, got)
		}
	}
}

// A read that does not finish in time is given up: the scrape gets
// ErrMetricsUnavailable, nothing is cached and the next scrape reads again.
func TestMetricsReadTimesOut(t *testing.T) {
	repo := &fakeScrape{release: make(chan struct{})}
	svc := NewMetricsService(repo).WithLimits(time.Minute, 30*time.Millisecond)

	began := time.Now()
	_, err := svc.Text(context.Background())
	if !errors.Is(err, ErrMetricsUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Text = %v, want ErrMetricsUnavailable wrapping the deadline", err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("the scrape waited %s for a read bounded at 30 ms", took)
	}

	close(repo.release)
	text, err := svc.Text(context.Background())
	if err != nil || openDecisions(t, text) != 2 {
		t.Errorf("the scrape after a timeout = %v, want a second read", err)
	}
}

// A failed read is not cached either.
func TestMetricsReadFails(t *testing.T) {
	repo := &fakeScrape{err: errors.New("connection refused")}
	svc := NewMetricsService(repo)
	if _, err := svc.Text(context.Background()); !errors.Is(err, ErrMetricsUnavailable) {
		t.Fatalf("Text = %v, want ErrMetricsUnavailable", err)
	}
	repo.err = nil
	if _, err := svc.Text(context.Background()); err != nil || repo.reads.Load() != 2 {
		t.Errorf("the scrape after a failure = %v after %d reads, want a second read", err, repo.reads.Load())
	}
}

// A scraper that goes away stops waiting; the read goes on for the others.
func TestScraperThatLeavesStopsWaiting(t *testing.T) {
	repo := &fakeScrape{started: make(chan struct{}, 1), release: make(chan struct{})}
	svc := NewMetricsService(repo)

	ctx, cancel := context.WithCancel(context.Background())
	gone := make(chan error, 1)
	go func() {
		_, err := svc.Text(ctx)
		gone <- err
	}()
	<-repo.started
	cancel()
	if err := <-gone; !errors.Is(err, context.Canceled) {
		t.Errorf("Text for a scraper that left = %v, want context.Canceled", err)
	}

	close(repo.release)
	text, err := svc.Text(context.Background())
	if err != nil || openDecisions(t, text) != 1 || repo.reads.Load() != 1 {
		t.Errorf("the next scrape = %v after %d reads, want the read the first scraper started", err, repo.reads.Load())
	}
}

func seconds(v float64) *float64 { return &v }

// The families of a read worked out by hand, as text.
func TestMetricFamilies(t *testing.T) {
	scrape := &models.TelemetryScrape{
		Projects: []models.ProjectHealth{
			{ProjectSlug: "alpha", LanesByStatus: map[models.LaneStatus]int{"active": 1, "closed": 4}, GatesAwaitingOwner: 1, OpenDecisions: 2},
			{ProjectSlug: "beta"},
		},
		Lanes: []models.LaneHealth{
			{ProjectSlug: "alpha", DisplayID: "AL-L5", AgentCap: 3, Stale: true},
		},
		Runs: []models.RunningCount{
			{ProjectSlug: "alpha", LaneDisplayID: "", Role: models.RunRoleChore, Running: 1},
			{ProjectSlug: "alpha", LaneDisplayID: "AL-L5", Role: models.RunRoleImplementer, Running: 2, Overdue: 1},
			// A run still running in a lane that has closed keeps its series.
			{ProjectSlug: "alpha", LaneDisplayID: "AL-L2", Role: models.RunRoleReviewer, Running: 1, Overdue: 1},
		},
		RunTotals: []models.RunTotal{
			{ProjectSlug: "alpha", Role: models.RunRoleImplementer, Model: "opus", Estimated: false, TokensIn: 100, TokensOut: 20, Dollars: 1.25},
			{ProjectSlug: "alpha", Role: models.RunRoleImplementer, Model: "opus", Estimated: true, TokensIn: 1000, TokensOut: 200, Dollars: 2.5},
			{ProjectSlug: "alpha", Role: models.RunRoleReviewer, Model: `odd "model"`, TokensIn: 7},
		},
		Events: []models.EventCount{
			{ProjectSlug: "alpha", Type: models.EventTypeCI, Result: "fail", Count: 2},
			{ProjectSlug: "alpha", Type: models.EventTypeCI, Result: "", Count: 1},
			{ProjectSlug: "alpha", Type: models.EventTypeMerged, Count: 5},
		},
		Stages: []models.ProjectStageDuration{
			{ProjectSlug: "alpha", StageDuration: models.StageDuration{Stage: models.TelemetryStageLeadTime, Count: 3, P50Seconds: seconds(13800), P90Seconds: seconds(14280.5)}},
			{ProjectSlug: "alpha", StageDuration: models.StageDuration{Stage: models.TelemetryStageBuild}},
		},
	}
	text := string(promtext.Encode(MetricFamilies(scrape)))
	if _, err := promtext.Parse([]byte(text)); err != nil {
		t.Fatalf("the output is not valid: %v\n%s", err, text)
	}

	var samples []string
	for _, line := range strings.Split(text, "\n") {
		if line != "" && !strings.HasPrefix(line, "#") && !strings.Contains(line, `project="beta"`) &&
			!strings.HasPrefix(line, MetricTicketEventsTotal) {
			samples = append(samples, line)
		}
	}
	want := []string{
		`hadron_lanes{project="alpha",status="planned"} 0`,
		`hadron_lanes{project="alpha",status="active"} 1`,
		`hadron_lanes{project="alpha",status="at_gate"} 0`,
		`hadron_lanes{project="alpha",status="closed"} 4`,
		`hadron_lanes{project="alpha",status="abandoned"} 0`,
		`hadron_lane_stale{project="alpha",lane="AL-L5"} 1`,
		`hadron_agent_runs_running{project="alpha",lane="",role="chore"} 1`,
		`hadron_agent_runs_running{project="alpha",lane="AL-L2",role="reviewer"} 1`,
		`hadron_agent_runs_running{project="alpha",lane="AL-L5",role="chore"} 0`,
		`hadron_agent_runs_running{project="alpha",lane="AL-L5",role="implementer"} 2`,
		`hadron_agent_runs_running{project="alpha",lane="AL-L5",role="other"} 0`,
		`hadron_agent_runs_running{project="alpha",lane="AL-L5",role="reviewer"} 0`,
		`hadron_agent_runs_overdue{project="alpha",lane="",role="chore"} 0`,
		`hadron_agent_runs_overdue{project="alpha",lane="AL-L2",role="reviewer"} 1`,
		`hadron_agent_runs_overdue{project="alpha",lane="AL-L5",role="chore"} 0`,
		`hadron_agent_runs_overdue{project="alpha",lane="AL-L5",role="implementer"} 1`,
		`hadron_agent_runs_overdue{project="alpha",lane="AL-L5",role="other"} 0`,
		`hadron_agent_runs_overdue{project="alpha",lane="AL-L5",role="reviewer"} 0`,
		`hadron_lane_agent_cap{project="alpha",lane="AL-L5"} 3`,
		`hadron_gates_awaiting_owner{project="alpha"} 1`,
		`hadron_decisions_open{project="alpha"} 2`,
		`hadron_agent_run_tokens_total{project="alpha",role="implementer",model="opus"} 1320`,
		`hadron_agent_run_tokens_total{project="alpha",role="reviewer",model="odd \"model\""} 7`,
		`hadron_agent_run_dollars_total{project="alpha",role="implementer",model="opus"} 3.75`,
		`hadron_agent_run_dollars_total{project="alpha",role="reviewer",model="odd \"model\""} 0`,
		`hadron_stage_seconds{project="alpha",stage="lead_time",quantile="0.5"} 13800`,
		`hadron_stage_seconds{project="alpha",stage="lead_time",quantile="0.9"} 14280.5`,
		`hadron_stage_seconds_count{project="alpha",stage="lead_time"} 3`,
	}
	if strings.Join(samples, "\n") != strings.Join(want, "\n") {
		t.Errorf("samples of alpha:\n%s\nwant:\n%s", strings.Join(samples, "\n"), strings.Join(want, "\n"))
	}

	// Events: every type and result from zero, and a result outside the
	// list (a ci event without one, from older data) is kept as it is.
	var events []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, MetricTicketEventsTotal+`{project="alpha"`) {
			events = append(events, strings.TrimPrefix(line, MetricTicketEventsTotal+`{project="alpha",`))
		}
	}
	wantEvents := []string{
		`type="ci",result=""} 1`, `type="ci",result="fail"} 2`, `type="ci",result="pass"} 0`,
		`type="deployed",result=""} 0`, `type="fix_round",result=""} 0`, `type="flaky_test",result=""} 0`,
		`type="merge_dropped",result="conflict"} 0`, `type="merge_dropped",result="failure"} 0`, `type="merge_dropped",result="flaky"} 0`,
		`type="merge_queued",result=""} 0`, `type="merged",result=""} 5`, `type="pr_opened",result=""} 0`,
		`type="review",result="approved"} 0`, `type="review",result="changes_requested"} 0`, `type="review",result="rejected"} 0`,
	}
	if strings.Join(events, "\n") != strings.Join(wantEvents, "\n") {
		t.Errorf("events of alpha:\n%s\nwant:\n%s", strings.Join(events, "\n"), strings.Join(wantEvents, "\n"))
	}

	// A project with nothing has its project-wide series and no others.
	var beta []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, `project="beta"`) && !strings.HasPrefix(line, MetricTicketEventsTotal) && !strings.HasPrefix(line, MetricLanes+"{") {
			beta = append(beta, line)
		}
	}
	if strings.Join(beta, "\n") != `hadron_gates_awaiting_owner{project="beta"} 0`+"\n"+`hadron_decisions_open{project="beta"} 0` {
		t.Errorf("series of beta beyond lanes and events:\n%s", strings.Join(beta, "\n"))
	}

	// With nothing at all, every family is still announced.
	families, err := promtext.Parse(promtext.Encode(MetricFamilies(&models.TelemetryScrape{})))
	if err != nil || len(families) != 11 {
		t.Fatalf("families of an empty read = %d, %v; want 11", len(families), err)
	}
}
