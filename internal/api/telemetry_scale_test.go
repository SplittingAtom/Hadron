package api_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
)

// seedBusyLane fills a wave with n tickets that each went the whole way
// through the pipeline the hard way: 13 milestone events (a failed CI run,
// two fix rounds, a review that asked for changes, a drop from the merge
// queue, a flaky test, the merge and the deploy) and three agent runs. The
// tickets were claimed an hour apart from start; three in five are done.
// The lane's log gets a plan_change entry per ticket.
func (f *telemetryFixture) seedBusyLane(lane laneView, wave waveView, n int, start time.Time) {
	f.t.Helper()
	f.exec(`UPDATE lanes SET status = 'active', started_at = $2, last_heartbeat_at = NOW() WHERE id = $1`, lane.ID, start)
	f.exec(`UPDATE waves SET status = 'active', started_at = $2 WHERE id = $1`, wave.ID, start)
	f.exec(`
		WITH new AS (
			INSERT INTO tickets (project_id, title, description, status, started_at, closed_at)
			SELECT $1, 'Seeded ' || n, 'seeded for the telemetry bound',
			       (CASE WHEN n % 5 < 3 THEN 'done' ELSE 'in_progress' END)::ticket_status,
			       $4::timestamptz + n * interval '1 hour',
			       CASE WHEN n % 5 < 3 THEN $4::timestamptz + n * interval '1 hour' + interval '5 hours' END
			  FROM generate_series(1, $5::int) n
			RETURNING id, started_at),
		members AS (
			INSERT INTO wave_tickets (wave_id, ticket_id, position, added_at)
			SELECT $3, id, row_number() OVER (ORDER BY started_at), started_at - interval '2 hours' FROM new),
		events AS (
			INSERT INTO ticket_events (ticket_id, lane_id, wave_id, type, occurred_at, data)
			SELECT new.id, $2, $3, e.type, new.started_at + e.after * interval '1 minute', e.data::jsonb
			  FROM new CROSS JOIN (VALUES
				('pr_opened', 60, '{"pr_number":1,"pr_url":"https://example.com/pull/1"}'),
				('ci', 70, '{"result":"fail","attempt":1}'),
				('fix_round', 75, '{"round":1,"reason":"lint"}'),
				('ci', 90, '{"result":"pass","attempt":2}'),
				('review', 100, '{"verdict":"changes_requested","fix_now":1,"follow_up":1,"dropped":0}'),
				('fix_round', 110, '{"round":2}'),
				('ci', 120, '{"result":"pass","attempt":3}'),
				('review', 130, '{"verdict":"approved","fix_now":0,"follow_up":0,"dropped":0}'),
				('merge_queued', 135, '{"pr_number":1}'),
				('merge_dropped', 140, '{"reason":"flaky"}'),
				('flaky_test', 141, '{"test":"TestSometimes"}'),
				('merged', 180, '{"pr_number":1,"commit_sha":"abc1234"}'),
				('deployed', 240, '{"deploy_id":"d1"}')
			  ) e(type, after, data)),
		runs AS (
			INSERT INTO agent_runs (project_id, lane_id, wave_id, ticket_id, role, model, status,
			                        started_at, ended_at, tokens_in, tokens_out, dollars, estimated)
			SELECT $1, $2, $3, new.id, r.role, r.model, 'succeeded',
			       new.started_at + r.began * interval '1 minute', new.started_at + r.ended * interval '1 minute',
			       40000, 9000, 1.25, r.estimated
			  FROM new CROSS JOIN (VALUES
				('implementer', 'opus', 0, 60, true),
				('reviewer', 'sonnet', 90, 100, false),
				('implementer', 'opus', 100, 120, true)
			  ) r(role, model, began, ended, estimated))
		INSERT INTO lane_log (lane_id, wave_id, at, kind, message, reason, metadata)
		SELECT $2, $3, new.started_at - interval '2 hours', 'plan_change', 'added a ticket', 'seeded',
		       jsonb_build_object('added', jsonb_build_array(jsonb_build_object('ticket', new.id::text)),
		                          'removed', '[]'::jsonb, 'moved', '[]'::jsonb)
		  FROM new`, f.project.ID, lane.ID, wave.ID, start, n)
}

// timed asks for the path a few times and returns the fastest and the median
// answer. It times the server alone: the requests do not go through the
// fixture, which checks every answer against the OpenAPI document.
func (f *telemetryFixture) timed(path string) (fastest, median time.Duration) {
	f.t.Helper()
	get := func() time.Duration {
		req, err := http.NewRequest(http.MethodGet, f.ts.URL+f.base+path, nil)
		if err != nil {
			f.t.Fatalf("build request: %v", err)
		}
		req.Header.Set("X-API-Key", f.project.APIKey)
		began := time.Now()
		resp, err := f.ts.client.Do(req)
		if err != nil {
			f.t.Fatalf("GET %s: %v", path, err)
		}
		_, err = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		took := time.Since(began)
		if err != nil || resp.StatusCode != http.StatusOK {
			f.t.Fatalf("GET %s: status %d, %v", path, resp.StatusCode, err)
		}
		return took
	}
	get()
	var took []time.Duration
	for i := 0; i < 7; i++ {
		took = append(took, get())
	}
	sort.Slice(took, func(i, j int) bool { return took[i] < took[j] })
	return took[0], took[len(took)/2]
}

// A lane with 50 tickets answers in under 300 ms (ac-4). The lane here has
// 50 tickets, 650 milestone events, 150 runs and 50 plan changes, in a
// project with four more lanes like it. The whole request through the
// router is held to the bound, and the queries alone to a third of it: room
// for a slow machine, and little enough that a query which reads a table
// once per point of a series fails the test (one did, at 270 ms).
func TestLaneTelemetryAnswersInTime(t *testing.T) {
	f := newTelemetryFixture(t)
	start := time.Now().UTC().Add(-72 * time.Hour).Truncate(time.Second)
	f.seedBusyLane(f.lane, f.wave, 50, start)
	for i := 0; i < 4; i++ {
		lane := f.laneFixture.lane(t, fmt.Sprintf("Other %d", i))
		f.seedBusyLane(lane, f.laneFixture.wave(t, lane.DisplayID, "one"), 50, start)
	}

	got := f.laneTelemetry()
	// Every ticket gives every stage a sample, and all took the same time.
	//   build 60, pr_to_ci_pass 30, review 90 -> 130 = 40, merge_queue 45,
	//   merged_to_deployed 60, lead_time 180.
	assertLines(t, "stages of the seeded lane", stageLines(got.Stages), []string{
		"build n=50 p50=60 p90=60", "pr_to_ci_pass n=50 p50=30 p90=30", "review n=50 p50=40 p90=40",
		"merge_queue n=50 p50=45 p90=45", "merged_to_deployed n=50 p50=60 p90=60", "lead_time n=50 p50=180 p90=180",
	})
	if got.Progress.Tickets != 50 || got.Progress.Done != 30 || got.Progress.Merged != 50 ||
		got.Rework.CI.Runs != 150 || got.Rework.FixRounds.Total != 100 || got.Cost.Total.Count != 150 ||
		got.Cost.Total.Dollars != 187.5 || got.Plan.Planned+got.Plan.Added != 50 || got.Plan.PlanChanges != 50 {
		t.Errorf("seeded lane: progress %+v, ci %+v, fix rounds %+v, cost %+v, plan %+v",
			got.Progress, got.Rework.CI, got.Rework.FixRounds, got.Cost.Total, got.Plan)
	}
	// Runs of tickets an hour apart: the implementer's first hour ends as
	// the next ticket's begins, and the second run of a ticket (100 to 120)
	// overlaps the first of the ticket after next. Two at once at most.
	if got.Concurrency.Peak != 2 {
		t.Errorf("peak = %d, want 2", got.Concurrency.Peak)
	}

	// The whole request, through the router. About 50 ms of any keyed
	// request is the check of the API key, which the baseline shows.
	const bound = 300 * time.Millisecond
	_, baseline := f.timed("/lanes/" + f.lane.DisplayID + "/log?per_page=1")
	fastest, median := f.timed("/lanes/" + f.lane.DisplayID + "/telemetry")
	t.Logf("GET /lanes/{id}/telemetry, 50 tickets, 650 events, 150 runs: fastest %s, median %s (bound %s; GET /lanes/{id}/log?per_page=1 takes %s)",
		fastest, median, bound, baseline)
	if median > bound {
		t.Errorf("lane telemetry took %s (median of 7), want under %s", median, bound)
	}

	// The queries alone, without the router: held to a third of the bound.
	svc := service.NewTelemetryService(repository.NewTelemetryRepo(testPool))
	projectID := uuid.MustParse(f.project.ID)
	lane, err := repository.NewLaneRepo(testPool).GetByID(context.Background(), projectID, uuid.MustParse(f.lane.ID))
	if err != nil {
		t.Fatalf("read lane: %v", err)
	}
	var queries []time.Duration
	for i := 0; i < 7; i++ {
		began := time.Now()
		if _, err := svc.ForLane(context.Background(), &models.Project{ID: projectID}, lane); err != nil {
			t.Fatalf("lane telemetry: %v", err)
		}
		queries = append(queries, time.Since(began))
	}
	sort.Slice(queries, func(i, j int) bool { return queries[i] < queries[j] })
	t.Logf("the lane's telemetry queries alone: fastest %s, median %s", queries[0], queries[3])
	if queries[3] > bound/3 {
		t.Errorf("the lane's telemetry queries took %s (median of 7), want under %s, a third of the %s bound", queries[3], bound/3, bound)
	}

	pFastest, pMedian := f.timed("/telemetry?days=30")
	t.Logf("GET /telemetry?days=30, 5 lanes, 250 tickets, 3250 events, 750 runs: fastest %s, median %s", pFastest, pMedian)
	if pMedian > bound {
		t.Errorf("project telemetry took %s (median of 7), want under %s", pMedian, bound)
	}

	// The scrape reads every project of the database: this one and whatever
	// the other tests of the package have left.
	repo := repository.NewTelemetryRepo(testPool)
	var took []time.Duration
	for i := 0; i < 5; i++ {
		began := time.Now()
		if _, err := repo.Scrape(context.Background(), time.Now(), 7*24*time.Hour); err != nil {
			t.Fatalf("scrape: %v", err)
		}
		took = append(took, time.Since(began))
	}
	sort.Slice(took, func(i, j int) bool { return took[i] < took[j] })
	t.Logf("Scrape of every project (this one has 5 active lanes): fastest %s, median %s", took[0], took[2])
	if took[2] > 500*time.Millisecond {
		t.Errorf("scrape took %s (median of 5), want under 500 ms", took[2])
	}
}

func scrapeOf[T any](rows []T, slug string, slugOf func(T) string) []T {
	var out []T
	for _, row := range rows {
		if slugOf(row) == slug {
			out = append(out, row)
		}
	}
	return out
}

// What one read of /metrics is built from, for the story's project.
func TestTelemetryScrape(t *testing.T) {
	f := newTelemetryFixture(t)
	f.seedStory()
	slug := f.project.Slug
	repo := repository.NewTelemetryRepo(testPool)
	scrape := func() *models.TelemetryScrape {
		t.Helper()
		s, err := repo.Scrape(context.Background(), time.Now(), 7*24*time.Hour)
		if err != nil {
			t.Fatalf("scrape: %v", err)
		}
		return s
	}
	project := func(s *models.TelemetryScrape) models.ProjectHealth {
		t.Helper()
		found := scrapeOf(s.Projects, slug, func(p models.ProjectHealth) string { return p.ProjectSlug })
		if len(found) != 1 {
			t.Fatalf("the scrape has %d entries for project %s", len(found), slug)
		}
		return found[0]
	}

	s := scrape()
	p := project(s)
	wantLanes := map[models.LaneStatus]int{"planned": 0, "active": 1, "at_gate": 0, "closed": 0, "abandoned": 0}
	if fmt.Sprint(p.LanesByStatus) != fmt.Sprint(wantLanes) || p.StaleLanes != 0 || p.RunningRuns != 1 || p.OverdueRuns != 1 ||
		p.GatesAwaitingOwner != 0 || p.OpenDecisions != 0 {
		t.Errorf("project = %+v, want one active lane, one running and overdue run", p)
	}

	lanes := scrapeOf(s.Lanes, slug, func(l models.LaneHealth) string { return l.ProjectSlug })
	if len(lanes) != 1 || lanes[0].DisplayID != f.lane.DisplayID || lanes[0].AgentCap != 2 || lanes[0].Stale ||
		lanes[0].RunningRuns != 1 || lanes[0].OverdueRuns != 1 || lanes[0].Tickets != 5 || lanes[0].Done != 2 {
		t.Errorf("lanes = %+v", lanes)
	}

	var lines []string
	for _, r := range scrapeOf(s.Runs, slug, func(r models.RunningCount) string { return r.ProjectSlug }) {
		lines = append(lines, fmt.Sprintf("%s %s running=%d overdue=%d", r.LaneDisplayID, r.Role, r.Running, r.Overdue))
	}
	assertLines(t, "running runs", lines, []string{f.lane.DisplayID + " implementer running=1 overdue=1"})

	// B's run and E's running one are both estimated opus implementer runs.
	lines = nil
	for _, r := range scrapeOf(s.RunTotals, slug, func(r models.RunTotal) string { return r.ProjectSlug }) {
		lines = append(lines, fmt.Sprintf("%s %s estimated=%v runs=%d in=%d out=%d $%v", r.Role, r.Model, r.Estimated, r.Runs, r.TokensIn, r.TokensOut, r.Dollars))
	}
	assertLines(t, "run totals", lines, []string{
		"implementer opus estimated=false runs=1 in=1000 out=500 $3",
		"implementer opus estimated=true runs=2 in=2000 out=1000 $6",
		"implementer sonnet estimated=true runs=1 in=400 out=200 $1",
		"reviewer sonnet estimated=false runs=1 in=300 out=100 $0.5",
	})

	// A fix round's reason is free text ("lint") and is not a result.
	lines = nil
	for _, e := range scrapeOf(s.Events, slug, func(e models.EventCount) string { return e.ProjectSlug }) {
		lines = append(lines, fmt.Sprintf("%s/%s=%d", e.Type, e.Result, e.Count))
	}
	assertLines(t, "event counts", lines, []string{
		"ci/fail=2", "ci/pass=3", "deployed/=2", "fix_round/=3", "flaky_test/=1",
		"merged/=3", "merge_dropped/flaky=1", "merge_queued/=2", "pr_opened/=4", "review/approved=2", "review/changes_requested=1",
	})

	var stages []models.StageDuration
	for _, st := range scrapeOf(s.Stages, slug, func(st models.ProjectStageDuration) string { return st.ProjectSlug }) {
		stages = append(stages, st.StageDuration)
	}
	assertLines(t, "stages over seven days", stageLines(stages), []string{
		"build n=4 p50=90 p90=162", "pr_to_ci_pass n=3 p50=20 p90=28", "review n=2 p50=45 p90=57",
		"merge_queue n=2 p50=20 p90=28", "merged_to_deployed n=2 p50=90 p90=114", "lead_time n=3 p50=230 p90=238",
	})

	// An open decision about the lane and a submitted gate are counted, for
	// the lane and for the project. So is a lane that has gone stale.
	f.do(http.MethodPost, "/decisions", map[string]any{"key": "Q-1", "question": "Ship it?", "lane_id": f.lane.ID}).
		expectStatus(t, http.StatusCreated)
	f.exec(`INSERT INTO gates (project_id, lane_id, seq, title, status, round, submitted_by, submitted_at)
	        VALUES ($1, $2, 1, 'Ship', 'submitted', 1, 'coord', NOW())`, f.project.ID, f.lane.ID)
	f.exec(`UPDATE lanes SET last_heartbeat_at = NOW() - interval '2 hours' WHERE id = $1`, f.lane.ID)
	planned := f.laneFixture.lane(t, "Later")

	for name, h := range map[string]models.TelemetryHealth{"lane": f.laneTelemetry().Health, "project": f.projectTelemetry("").Health} {
		if h.GatesAwaitingOwner != 1 || h.OpenDecisions != 1 || h.StaleLanes != 1 {
			t.Errorf("%s health = %+v, want one gate awaiting the owner, one open decision and one stale lane", name, h)
		}
	}
	s = scrape()
	p = project(s)
	wantLanes["planned"] = 1
	if fmt.Sprint(p.LanesByStatus) != fmt.Sprint(wantLanes) || p.StaleLanes != 1 || p.GatesAwaitingOwner != 1 || p.OpenDecisions != 1 {
		t.Errorf("project = %+v, want a planned lane beside the active one, which is stale, a gate and a decision", p)
	}
	lanes = scrapeOf(s.Lanes, slug, func(l models.LaneHealth) string { return l.ProjectSlug })
	if len(lanes) != 2 || !lanes[0].Stale || lanes[1].DisplayID != planned.DisplayID || lanes[1].Stale || lanes[1].Tickets != 0 {
		t.Errorf("lanes = %+v, want the stale active lane and the planned one", lanes)
	}

	// A closed lane has no series of its own, and still counts by status.
	f.exec(`UPDATE lanes SET status = 'closed', closed_at = NOW() WHERE id = $1`, f.lane.ID)
	s = scrape()
	if p = project(s); p.LanesByStatus["closed"] != 1 || p.LanesByStatus["active"] != 0 || p.StaleLanes != 0 {
		t.Errorf("project after the lane closed = %+v", p)
	}
	if lanes = scrapeOf(s.Lanes, slug, func(l models.LaneHealth) string { return l.ProjectSlug }); len(lanes) != 1 || lanes[0].DisplayID != planned.DisplayID {
		t.Errorf("lanes after the lane closed = %+v, want only the planned one", lanes)
	}
}
