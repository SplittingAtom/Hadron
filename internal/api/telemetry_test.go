package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

// telemetryFixture is a lane whose history is written at chosen times, so
// that every figure of its telemetry can be worked out by hand. The lane,
// its wave, its tickets, its events and its runs are made through the API;
// the times the API stamps with "now" (when the lane started, when a ticket
// was claimed, when a run started) are then set in the database.
type telemetryFixture struct {
	*laneFixture
	t *testing.T
	// t0 is when the lane started: ten hours ago. Times below are minutes
	// after it.
	t0   time.Time
	lane laneView
	wave waveView
}

func newTelemetryFixture(t *testing.T) *telemetryFixture {
	t.Helper()
	f := &telemetryFixture{laneFixture: newLaneFixture(t), t: t}
	f.t0 = time.Now().UTC().Add(-10 * time.Hour).Truncate(time.Second)
	f.lane = f.laneFixture.lane(t, "Telemetry")
	f.wave = f.laneFixture.wave(t, f.lane.DisplayID, "one")
	return f
}

// at is the instant the given number of minutes after the lane started.
func (f *telemetryFixture) at(minutes int) time.Time {
	return f.t0.Add(time.Duration(minutes) * time.Minute)
}

func (f *telemetryFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := testPool.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// start makes the lane and its wave active, as of t0.
func (f *telemetryFixture) start() {
	f.t.Helper()
	f.moveLane(f.t, f.lane.DisplayID, "active")
	f.moveWave(f.t, f.wave.DisplayID, "active")
	f.exec(`UPDATE lanes SET started_at = $2, agent_cap = 2 WHERE id = $1`, f.lane.ID, f.t0)
}

// event reports a milestone event that occurred at the given minute.
func (f *telemetryFixture) event(ticket createdTicket, minute int, eventType string, data map[string]any) {
	f.t.Helper()
	resp := f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/events", map[string]any{
		"type": eventType, "data": data, "occurred_at": f.at(minute),
	})
	if resp.Status != http.StatusCreated {
		f.t.Fatalf("%s %s at +%d: status %d, body %s", ticket.DisplayID, eventType, minute, resp.Status, resp.Body)
	}
}

func (f *telemetryFixture) prOpened(ticket createdTicket, minute, pr int) {
	f.event(ticket, minute, "pr_opened", map[string]any{"pr_number": pr, "pr_url": fmt.Sprintf("https://example.com/pull/%d", pr)})
}

func (f *telemetryFixture) ci(ticket createdTicket, minute, attempt int, result string) {
	f.event(ticket, minute, "ci", map[string]any{"result": result, "attempt": attempt})
}

func (f *telemetryFixture) merged(ticket createdTicket, minute, pr int) {
	f.event(ticket, minute, "merged", map[string]any{"pr_number": pr, "commit_sha": "abc1234"})
}

// claimed sets when the ticket was claimed.
func (f *telemetryFixture) claimed(ticket createdTicket, minute int) {
	f.exec(`UPDATE tickets SET started_at = $2 WHERE id = $1`, ticket.ID, f.at(minute))
}

// closed closes the ticket as done or cancelled at the given minute.
func (f *telemetryFixture) closed(ticket createdTicket, minute int, status string) {
	f.exec(`UPDATE tickets SET status = $2::ticket_status, closed_at = $3 WHERE id = $1`, ticket.ID, status, f.at(minute))
}

// run records a run of the ticket from one minute to another, with its
// figures. With running set it is left running, and to is not read.
func (f *telemetryFixture) run(ticket createdTicket, role, model string, from, to int, tokensIn, tokensOut int64, dollars float64, estimated bool) string {
	return f.startRun(ticket, role, model, from, estimated, &runEnd{to, tokensIn, tokensOut, dollars})
}

type runEnd struct {
	to                  int
	tokensIn, tokensOut int64
	dollars             float64
}

// startRun records a run of the ticket that started at the given minute, and
// ends it when end says how.
func (f *telemetryFixture) startRun(ticket createdTicket, role, model string, from int, estimated bool, end *runEnd) string {
	f.t.Helper()
	var run struct {
		ID      string `json:"id"`
		Overdue bool   `json:"overdue"`
	}
	f.do(http.MethodPost, "/runs", map[string]any{"role": role, "model": model, "ticket": ticket.DisplayID, "estimated": estimated}).
		expectStatus(f.t, http.StatusCreated).decodeData(f.t, &run)
	if run.Overdue {
		f.t.Errorf("a run that has just started is overdue")
	}
	f.exec(`UPDATE agent_runs SET started_at = $2 WHERE id = $1`, run.ID, f.at(from))
	if end != nil {
		f.endRun(run.ID, *end)
	}
	return run.ID
}

func (f *telemetryFixture) endRun(id string, end runEnd) {
	f.t.Helper()
	f.do(http.MethodPost, "/runs/"+id+"/end", map[string]any{
		"status": "succeeded", "tokens_in": end.tokensIn, "tokens_out": end.tokensOut, "dollars": end.dollars,
	}).expectStatus(f.t, http.StatusOK)
	f.exec(`UPDATE agent_runs SET ended_at = $2 WHERE id = $1`, id, f.at(end.to))
}

func (f *telemetryFixture) laneTelemetry() models.Telemetry {
	f.t.Helper()
	var out models.Telemetry
	f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID+"/telemetry", nil).expectStatus(f.t, http.StatusOK).decodeData(f.t, &out)
	return out
}

func (f *telemetryFixture) projectTelemetry(query string) models.Telemetry {
	f.t.Helper()
	var out models.Telemetry
	f.do(http.MethodGet, "/telemetry"+query, nil).expectStatus(f.t, http.StatusOK).decodeData(f.t, &out)
	return out
}

// stageLine writes a stage's durations the way the comments of these tests
// do: "build n=4 p50=90 p90=162", in minutes.
func stageLine(s models.StageDuration) string {
	if s.Count == 0 {
		if s.P50Seconds != nil || s.P90Seconds != nil {
			return fmt.Sprintf("%s n=0 with quantiles", s.Stage)
		}
		return fmt.Sprintf("%s n=0", s.Stage)
	}
	if s.P50Seconds == nil || s.P90Seconds == nil {
		return fmt.Sprintf("%s n=%d without quantiles", s.Stage, s.Count)
	}
	round := func(seconds float64) float64 { return math.Round(seconds/60*100) / 100 }
	return fmt.Sprintf("%s n=%d p50=%v p90=%v", s.Stage, s.Count, round(*s.P50Seconds), round(*s.P90Seconds))
}

func stageLines(stages []models.StageDuration) []string {
	out := make([]string, len(stages))
	for i, s := range stages {
		out[i] = stageLine(s)
	}
	return out
}

func assertLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %s\n want %s", what, strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
}

func costLine(b models.CostBreakdown) string {
	return fmt.Sprintf("%s runs=%d $%v (measured $%v, estimated $%v) tokens=%d (measured %d, estimated %d)",
		b.Label, b.Count, b.Dollars, b.Measured, b.Estimated, b.Tokens, b.MeasuredTokens, b.EstimatedTokens)
}

func costLines(rows []models.CostBreakdown) []string {
	out := make([]string, len(rows))
	for i, b := range rows {
		out[i] = costLine(b)
	}
	return out
}

// burnUpAt returns the burn-up point at the given instant.
func burnUpAt(t *testing.T, points []models.BurnUpPoint, at time.Time) string {
	t.Helper()
	for _, p := range points {
		if p.At.Equal(at) {
			return fmt.Sprintf("scope=%d merged=%d done=%d", p.Scope, p.Merged, p.Done)
		}
	}
	t.Fatalf("no burn-up point at %s", at.Format(time.RFC3339))
	return ""
}

func runningAt(t *testing.T, points []models.ConcurrencyPoint, at time.Time) int {
	t.Helper()
	for _, p := range points {
		if p.At.Equal(at) {
			return p.Running
		}
	}
	t.Fatalf("no concurrency point at %s", at.Format(time.RFC3339))
	return 0
}

// seedStory writes the lane every figure below is worked out from. Minutes
// are after t0, when the lane started.
//
//	ticket  claim  pr_opened  ci               review                 queue   merged  deployed  ends as
//	A       0      60         fail 70, pass 90 approved 120           125     135     195       done 140
//	B       0      120        pass 130         changes 140, appr 190  200     230     -         done 235
//	C       60     240        pass 260         -                      -       300     420       in review
//	D       0      30         fail 40          -                      -       -       -         cancelled 300
//	E       120    -          -                -                      -       -       -         in progress
//
// A has one fix round (75), B two (150, 160). B was dropped from the merge
// queue as flaky at 205 and its flaky test was reported at 206. A to D were
// planned an hour before the lane started; E was added at 120, and F was
// added and taken out again after the start.
//
// Runs: A implementer opus 0-60, B implementer opus 0-120, A reviewer sonnet
// 100-120, C implementer sonnet 60-240, E implementer opus 120 and still
// running.
func (f *telemetryFixture) seedStory() (a, b, c, d, e createdTicket) {
	t := f.t
	a, b, c, d = f.ticket(t, "A", nil), f.ticket(t, "B", nil), f.ticket(t, "C", nil), f.ticket(t, "D", nil)
	e, extra := f.ticket(t, "E", nil), f.ticket(t, "F", nil)

	f.setTickets(t, f.wave.DisplayID, "the plan", a.DisplayID, b.DisplayID, c.DisplayID, d.DisplayID)
	f.exec(`UPDATE lane_log SET at = $2 WHERE lane_id = $1`, f.lane.ID, f.at(-60))
	f.start()
	f.exec(`UPDATE lane_log SET at = $2 WHERE lane_id = $1 AND kind = 'status'`, f.lane.ID, f.t0)
	f.setTickets(t, f.wave.DisplayID, "two more", a.DisplayID, b.DisplayID, c.DisplayID, d.DisplayID, e.DisplayID, extra.DisplayID)
	f.setTickets(t, f.wave.DisplayID, "not F after all", a.DisplayID, b.DisplayID, c.DisplayID, d.DisplayID, e.DisplayID)
	f.exec(`UPDATE wave_tickets SET added_at = $2 WHERE wave_id = $1`, f.wave.ID, f.at(-60))
	f.exec(`UPDATE wave_tickets SET added_at = $3 WHERE wave_id = $1 AND ticket_id = $2`, f.wave.ID, e.ID, f.at(120))

	f.claimed(a, 0)
	f.prOpened(a, 60, 1)
	f.ci(a, 70, 1, "fail")
	f.event(a, 75, "fix_round", map[string]any{"round": 1, "reason": "lint"})
	f.ci(a, 90, 2, "pass")
	f.event(a, 120, "review", map[string]any{"verdict": "approved", "fix_now": 1, "follow_up": 2, "dropped": 0})
	f.event(a, 125, "merge_queued", map[string]any{"pr_number": 1})
	f.merged(a, 135, 1)
	f.event(a, 195, "deployed", map[string]any{"deploy_id": "d1"})

	f.claimed(b, 0)
	f.prOpened(b, 120, 2)
	f.ci(b, 130, 1, "pass")
	f.event(b, 140, "review", map[string]any{"verdict": "changes_requested", "fix_now": 2, "follow_up": 1, "dropped": 1})
	f.event(b, 150, "fix_round", map[string]any{"round": 1})
	f.event(b, 160, "fix_round", map[string]any{"round": 2})
	f.event(b, 190, "review", map[string]any{"verdict": "approved", "fix_now": 0, "follow_up": 0, "dropped": 0})
	f.event(b, 200, "merge_queued", map[string]any{"pr_number": 2})
	f.event(b, 205, "merge_dropped", map[string]any{"reason": "flaky"})
	f.event(b, 206, "flaky_test", map[string]any{"test": "TestFlaky"})
	f.merged(b, 230, 2)

	f.claimed(c, 60)
	f.prOpened(c, 240, 3)
	f.ci(c, 260, 1, "pass")
	f.merged(c, 300, 3)
	f.event(c, 420, "deployed", map[string]any{"deploy_id": "d2"})

	f.claimed(d, 0)
	f.prOpened(d, 30, 4)
	f.ci(d, 40, 1, "fail")

	f.claimed(e, 120)

	// The third and fourth runs are started while two are running, at a cap
	// of two: each writes a cap_exceeded entry.
	r1 := f.startRun(a, "implementer", "opus", 0, false, nil)
	r2 := f.startRun(b, "implementer", "opus", 0, true, nil)
	r3 := f.startRun(a, "reviewer", "sonnet", 100, false, nil)
	r4 := f.startRun(c, "implementer", "sonnet", 60, true, nil)
	f.endRun(r1, runEnd{60, 1000, 500, 3.00})
	f.endRun(r2, runEnd{120, 2000, 1000, 6.00})
	f.endRun(r3, runEnd{120, 300, 100, 0.50})
	f.endRun(r4, runEnd{240, 400, 200, 1.00})
	f.startRun(e, "implementer", "opus", 120, true, nil)

	f.closed(a, 140, "done")
	f.closed(b, 235, "done")
	f.closed(d, 300, "cancelled")
	f.exec(`UPDATE tickets SET status = 'in_review' WHERE id = $1`, c.ID)
	f.exec(`UPDATE tickets SET status = 'in_progress' WHERE id = $1`, e.ID)
	return a, b, c, d, e
}

// Every group of a lane's telemetry, against figures worked out by hand from
// the story above.
func TestLaneTelemetry(t *testing.T) {
	f := newTelemetryFixture(t)
	_, _, _, _, e := f.seedStory()
	got := f.laneTelemetry()

	if got.Scope != models.TelemetryScopeLane || got.Lane == nil || got.Lane.DisplayID != f.lane.DisplayID || got.Lane.Status != "active" {
		t.Errorf("scope = %s, lane = %+v", got.Scope, got.Lane)
	}
	// Ten hours in buckets that keep it to 60 points: 15 minutes.
	if !got.Window.From.Equal(f.t0) || got.Window.BucketSeconds != 900 || got.Window.Days != 0 {
		t.Errorf("window = %+v, want from %s in 900 s buckets", got.Window, f.t0)
	}
	if time.Since(got.Window.To) > time.Minute {
		t.Errorf("window.to = %s, want now", got.Window.To)
	}

	// Progress: five tickets, A and B done, D cancelled, so 2 of 4 = 50%.
	p := got.Progress
	if p.Tickets != 5 || p.Done != 2 || p.Cancelled != 1 || p.Merged != 3 || p.PercentDone != 50 {
		t.Errorf("progress = %+v, want 5 tickets, 2 done, 1 cancelled, 3 merged, 50%%", p)
	}
	wantStatus := []models.StatusCount{{Status: "cancelled", Count: 1}, {Status: "done", Count: 2}, {Status: "in_progress", Count: 1}, {Status: "in_review", Count: 1}}
	byStatus := append([]models.StatusCount{}, p.ByStatus...)
	if len(byStatus) != 4 {
		t.Errorf("by_status = %+v, want %+v", p.ByStatus, wantStatus)
	}
	for _, want := range wantStatus {
		found := false
		for _, s := range byStatus {
			found = found || s == want
		}
		if !found {
			t.Errorf("by_status = %+v, lacks %+v", p.ByStatus, want)
		}
	}
	// The burn-up: A to D at the start; E joins at 120; by 300 D is
	// cancelled, A, B and C are merged and A and B done.
	for minute, want := range map[int]string{
		0:   "scope=4 merged=0 done=0",
		120: "scope=5 merged=0 done=0",
		135: "scope=5 merged=1 done=0",
		150: "scope=5 merged=1 done=1",
		240: "scope=5 merged=2 done=2",
		300: "scope=4 merged=3 done=2",
	} {
		if line := burnUpAt(t, p.BurnUp, f.at(minute)); line != want {
			t.Errorf("burn-up at +%d = %s, want %s", minute, line, want)
		}
	}
	last := p.BurnUp[len(p.BurnUp)-1]
	if !last.At.Equal(got.Window.To) || last.Scope != 4 || last.Merged != 3 || last.Done != 2 {
		t.Errorf("last burn-up point = %+v, want scope 4, merged 3, done 2 at window.to", last)
	}
	if len(p.BurnUp) < 41 || len(p.BurnUp) > 42 {
		t.Errorf("burn-up has %d points, want 41 or 42", len(p.BurnUp))
	}

	// Plan: four planned, E added, F added and removed. Three plan changes,
	// two of them after the start.
	wantPlan := models.TelemetryPlan{Planned: 4, Added: 1, Removed: 1, PlanChanges: 3, PlanChangesMidLane: 2, AddedTickets: []string{e.DisplayID}}
	if !reflect.DeepEqual(got.Plan, wantPlan) {
		t.Errorf("plan = %+v, want %+v", got.Plan, wantPlan)
	}

	// Stage durations, in minutes.
	//   build              A 60, B 120, C 180, D 30      p50 (60+120)/2 = 90, p90 120 + 0.7*60 = 162
	//   pr_to_ci_pass      A 30, B 10, C 20              p50 20, p90 20 + 0.8*10 = 28
	//   review             A 30, B 60                    p50 45, p90 30 + 0.9*30 = 57
	//   merge_queue        A 10, B 30                    p50 20, p90 10 + 0.9*20 = 28
	//   merged_to_deployed A 60, C 120                   p50 90, p90 60 + 0.9*60 = 114
	//   lead_time          A 135, B 230, C 240           p50 230, p90 230 + 0.8*10 = 238
	assertLines(t, "stages", stageLines(got.Stages), []string{
		"build n=4 p50=90 p90=162",
		"pr_to_ci_pass n=3 p50=20 p90=28",
		"review n=2 p50=45 p90=57",
		"merge_queue n=2 p50=20 p90=28",
		"merged_to_deployed n=2 p50=90 p90=114",
		"lead_time n=3 p50=230 p90=238",
	})

	// Rework.
	rate := 0.4
	wantRework := models.TelemetryRework{
		FixRounds: models.ReworkFixRounds{Total: 3, Tickets: 2, MaxPerTicket: 2},
		CI:        models.ReworkCI{Runs: 5, Passed: 3, Failed: 2, FailRate: &rate},
		QueueDrops: models.ReworkQueueDrops{Total: 1, ByReason: []models.QueueDropReason{
			{Reason: "conflict", Count: 0}, {Reason: "flaky", Count: 1}, {Reason: "failure", Count: 0}}},
		FlakyTests: models.ReworkFlakyTests{Total: 1, DistinctTests: 1, Tests: []models.FlakyTest{{Test: "TestFlaky", Count: 1}}},
		Reviews:    models.ReworkReviews{Total: 3, Approved: 2, ChangesRequested: 1, Rejected: 0, FixNow: 3, FollowUp: 3, Dropped: 1},
	}
	if !reflect.DeepEqual(got.Rework, wantRework) {
		a, _ := json.Marshal(got.Rework)
		b, _ := json.Marshal(wantRework)
		t.Errorf("rework:\n got  %s\n want %s", a, b)
	}

	// Cost: $3 measured + $6 estimated + $0.50 measured + $1 estimated, and a
	// running run with no figures yet.
	laneID, waveID := f.lane.DisplayID, f.wave.DisplayID
	assertLines(t, "cost.total", costLines([]models.CostBreakdown{got.Cost.Total}),
		[]string{"total runs=5 $10.5 (measured $3.5, estimated $7) tokens=5500 (measured 1900, estimated 3600)"})
	assertLines(t, "cost.by_lane", costLines(got.Cost.ByLane),
		[]string{laneID + " runs=5 $10.5 (measured $3.5, estimated $7) tokens=5500 (measured 1900, estimated 3600)"})
	assertLines(t, "cost.by_wave", costLines(got.Cost.ByWave),
		[]string{waveID + " runs=5 $10.5 (measured $3.5, estimated $7) tokens=5500 (measured 1900, estimated 3600)"})
	assertLines(t, "cost.by_role", costLines(got.Cost.ByRole), []string{
		"implementer runs=4 $10 (measured $3, estimated $7) tokens=5100 (measured 1500, estimated 3600)",
		"reviewer runs=1 $0.5 (measured $0.5, estimated $0) tokens=400 (measured 400, estimated 0)",
	})
	assertLines(t, "cost.by_model", costLines(got.Cost.ByModel), []string{
		"opus runs=3 $9 (measured $3, estimated $6) tokens=4500 (measured 1500, estimated 3000)",
		"sonnet runs=2 $1.5 (measured $0.5, estimated $1) tokens=1000 (measured 400, estimated 600)",
	})
	per := got.Cost.PerDoneTicket
	if per.DoneTickets != 2 || per.Dollars == nil || *per.Dollars != 5.25 || per.Tokens == nil || *per.Tokens != 2750 {
		t.Errorf("per_done_ticket = %+v, want 2 done, $5.25 and 2750 tokens each", per)
	}

	// Concurrency: two run from 0; a third from 100 to 120; two again until
	// 240; one since.
	c := got.Concurrency
	if c.Cap != 2 || c.Running != 1 || c.Peak != 3 || c.CapExceeded != 2 {
		t.Errorf("concurrency = cap %d, running %d, peak %d, cap_exceeded %d; want 2, 1, 3, 2", c.Cap, c.Running, c.Peak, c.CapExceeded)
	}
	for minute, want := range map[int]int{0: 2, 45: 2, 60: 2, 90: 3, 105: 3, 120: 2, 225: 2, 240: 1, 585: 1} {
		if n := runningAt(t, c.Series, f.at(minute)); n != want {
			t.Errorf("running in the bucket at +%d = %d, want %d", minute, n, want)
		}
	}

	// Health: the lane was written to a moment ago; E's run has been running
	// for eight hours, six past an implementer's two.
	h := got.Health
	if h.StaleLanes != 0 || h.RunningRuns != 1 || h.OverdueRuns != 1 || h.GatesAwaitingOwner != 0 || h.OpenDecisions != 0 {
		t.Errorf("health = %+v, want 1 running and 1 overdue run and nothing else", h)
	}
	if len(h.Lanes) != 1 {
		t.Fatalf("health.lanes = %+v, want the lane", h.Lanes)
	}
	l := h.Lanes[0]
	if l.DisplayID != laneID || l.Status != "active" || l.Stale || l.AgentCap != 2 || l.RunningRuns != 1 || l.OverdueRuns != 1 ||
		l.Tickets != 5 || l.Done != 2 || l.Cancelled != 1 || l.HeartbeatAgeSeconds == nil || *l.HeartbeatAgeSeconds > 60 {
		t.Errorf("health.lanes[0] = %+v", l)
	}
	if len(h.Overdue) != 1 {
		t.Fatalf("health.overdue = %+v, want E's run", h.Overdue)
	}
	o := h.Overdue[0]
	if o.Role != "implementer" || o.Model != "opus" || o.TicketDisplayID != e.DisplayID || o.LaneDisplayID != laneID ||
		o.OverdueAfterSeconds != 7200 || o.RunningSeconds < 8*3600 || o.RunningSeconds > 8*3600+60 || !o.StartedAt.Equal(f.at(120)) {
		t.Errorf("health.overdue[0] = %+v", o)
	}
}

// The project's telemetry counts what happened within the window, in a lane
// or not.
func TestProjectTelemetry(t *testing.T) {
	f := newTelemetryFixture(t)
	f.seedStory()

	// A ticket outside any lane, worked on within the last day: claimed 100
	// minutes before its pull request, merged 20 minutes after it.
	loose := f.ticket(t, "Loose", nil)
	f.claimed(loose, 400)
	f.prOpened(loose, 500, 9)
	f.merged(loose, 520, 9)
	f.closed(loose, 525, "done")
	// And one whose history is older than a day: it counts only in a longer
	// window.
	old := f.ticket(t, "Old", nil)
	f.claimed(old, -3000)
	f.prOpened(old, -2990, 10)
	f.merged(old, -2980, 10)
	f.run(old, "chore", "haiku", -3000, -2990, 10, 10, 2, true)

	got := f.projectTelemetry("?days=1")
	if got.Scope != models.TelemetryScopeProject || got.Lane != nil || got.Window.Days != 1 || got.Window.BucketSeconds != 3600 {
		t.Errorf("scope = %s, lane = %v, window = %+v; want the project over 1 day in hourly buckets", got.Scope, got.Lane, got.Window)
	}
	if got.Window.To.Sub(got.Window.From) != 24*time.Hour {
		t.Errorf("window = %s to %s, want 24 hours", got.Window.From, got.Window.To)
	}
	// Progress and plan are those of the lanes' tickets: the story's.
	if p := got.Progress; p.Tickets != 5 || p.Done != 2 || p.Cancelled != 1 || p.Merged != 3 || p.PercentDone != 50 {
		t.Errorf("progress = %+v, want the lane's", p)
	}
	if got.Plan.Planned != 4 || got.Plan.Added != 1 || got.Plan.Removed != 1 {
		t.Errorf("plan = %+v, want the lane's", got.Plan)
	}
	// Stages gain the loose ticket: build 100, lead time 120.
	//   build      30, 60, 100, 120, 180   p50 100, p90 120 + 0.6*60 = 156
	//   lead_time  120, 135, 230, 240      p50 (135+230)/2 = 182.5, p90 230 + 0.7*10 = 237
	assertLines(t, "stages over a day", stageLines(got.Stages), []string{
		"build n=5 p50=100 p90=156",
		"pr_to_ci_pass n=3 p50=20 p90=28",
		"review n=2 p50=45 p90=57",
		"merge_queue n=2 p50=20 p90=28",
		"merged_to_deployed n=2 p50=90 p90=114",
		"lead_time n=4 p50=182.5 p90=237",
	})
	if got.Rework.CI.Runs != 5 || got.Rework.FixRounds.Total != 3 {
		t.Errorf("rework = %+v, want the lane's", got.Rework)
	}
	// Cost per done ticket divides by the three tickets done in the window.
	if got.Cost.Total.Count != 5 || got.Cost.Total.Dollars != 10.5 || got.Cost.PerDoneTicket.DoneTickets != 3 || *got.Cost.PerDoneTicket.Dollars != 3.5 {
		t.Errorf("cost = %+v, want 5 runs, $10.5, $3.50 for each of 3 done tickets", got.Cost)
	}
	if got.Concurrency.Cap != 2 || got.Concurrency.Running != 1 || got.Concurrency.Peak != 3 {
		t.Errorf("concurrency = %+v, want cap 2 (the one active lane), 1 running, peak 3", got.Concurrency)
	}
	if h := got.Health; len(h.Lanes) != 1 || h.Lanes[0].DisplayID != f.lane.DisplayID || h.Lanes[0].Tickets != 5 ||
		h.OverdueRuns != 1 || len(h.Overdue) != 1 || h.RunningRuns != 1 || h.StaleLanes != 0 {
		t.Errorf("health = %+v", h)
	}

	// Three days back the old ticket's ten-minute build and twenty-minute
	// lead time are in, and so is its run.
	wider := f.projectTelemetry("?days=3")
	assertLines(t, "build and lead time over three days",
		[]string{stageLine(wider.Stages[0]), stageLine(wider.Stages[5])},
		[]string{"build n=6 p50=80 p90=150", "lead_time n=5 p50=135 p90=236"})
	if wider.Cost.Total.Count != 6 || wider.Cost.Total.Dollars != 12.5 {
		t.Errorf("cost over three days = %+v, want 6 runs and $12.5", wider.Cost.Total)
	}
	// The run outside a lane has an empty lane and wave label.
	assertLines(t, "cost.by_lane over three days", costLines(wider.Cost.ByLane), []string{
		f.lane.DisplayID + " runs=5 $10.5 (measured $3.5, estimated $7) tokens=5500 (measured 1900, estimated 3600)",
		" runs=1 $2 (measured $0, estimated $2) tokens=20 (measured 0, estimated 20)",
	})

	// The default window is 30 days; one out of range is refused.
	if d := f.projectTelemetry(""); d.Window.Days != 30 || d.Window.BucketSeconds != 43200 {
		t.Errorf("default window = %+v, want 30 days in 12-hour buckets", d.Window)
	}
	for _, query := range []string{"?days=0", "?days=366", "?days=x", "?since=1"} {
		f.do(http.MethodGet, "/telemetry"+query, nil).expectStatus(t, http.StatusBadRequest)
	}
	f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID+"/telemetry?days=1", nil).expectStatus(t, http.StatusBadRequest)
	f.do(http.MethodGet, "/lanes/"+f.code+"-L99/telemetry", nil).expectStatus(t, http.StatusNotFound)
}

// What an interval does when its events are missing, repeated or out of
// order, and when a ticket has two pull requests.
func TestStageDurationEdges(t *testing.T) {
	f := newTelemetryFixture(t)
	two, early, late, bare := f.ticket(t, "Two PRs", nil), f.ticket(t, "Run first", nil), f.ticket(t, "Out of order", nil), f.ticket(t, "No events", nil)
	f.setTickets(t, f.wave.DisplayID, "plan", two.DisplayID, early.DisplayID, late.DisplayID, bare.DisplayID)
	f.start()

	// Two pull requests: every interval is counted once, from the first.
	// build 0 -> 10. CI passed on the first at 20 (10 minutes). The second
	// pull request at 50 and its CI pass at 55 add nothing. Approved twice:
	// the first, at 30, counts (10 minutes). Queued at 60, dropped, merged
	// at 100 (40 minutes in the queue, lead time 100).
	f.claimed(two, 0)
	f.prOpened(two, 10, 21)
	f.ci(two, 20, 1, "pass")
	f.event(two, 30, "review", map[string]any{"verdict": "approved"})
	f.prOpened(two, 50, 22)
	f.ci(two, 55, 2, "pass")
	f.event(two, 58, "review", map[string]any{"verdict": "approved"})
	f.event(two, 60, "merge_queued", map[string]any{"pr_number": 22})
	f.event(two, 70, "merge_dropped", map[string]any{"reason": "conflict"})
	f.merged(two, 100, 22)

	// The implementer run started ten minutes before the claim was recorded:
	// the build runs from the run's start, -10 -> 30 = 40 minutes.
	f.claimed(early, 0)
	f.run(early, "implementer", "opus", -10, 20, 0, 0, 0, true)
	// A reviewer's run that started earlier still is not the build's start.
	f.run(early, "reviewer", "opus", -30, -20, 0, 0, 0, true)
	f.prOpened(early, 30, 23)

	// Out of order: the claim is recorded after the pull request (the ticket
	// was claimed again), so there is no pr_opened at or after it and no
	// build; CI passed before the pull request was reported, so there is no
	// pass at or after it; merged before it was queued, so no time in the
	// queue. Merged at 90, after the claim at 80: a lead time of 10.
	f.prOpened(late, 40, 24)
	f.ci(late, 35, 1, "pass")
	f.merged(late, 90, 24)
	f.event(late, 95, "merge_queued", map[string]any{"pr_number": 24})
	f.claimed(late, 80)

	got := f.laneTelemetry()
	//   build          two 10, early 40           p50 25, p90 10 + 0.9*30 = 37
	//   pr_to_ci_pass  two 10
	//   review         two 10
	//   merge_queue    two 40
	//   lead_time      two 100, late 10           p50 55, p90 10 + 0.9*90 = 91
	assertLines(t, "stages", stageLines(got.Stages), []string{
		"build n=2 p50=25 p90=37",
		"pr_to_ci_pass n=1 p50=10 p90=10",
		"review n=1 p50=10 p90=10",
		"merge_queue n=1 p50=40 p90=40",
		"merged_to_deployed n=0",
		"lead_time n=2 p50=55 p90=91",
	})
	if got.Rework.QueueDrops.Total != 1 || got.Rework.QueueDrops.ByReason[0].Count != 1 || got.Rework.CI.Runs != 3 || *got.Rework.CI.FailRate != 0 {
		t.Errorf("rework = %+v", got.Rework)
	}
}

func assertEmptyTelemetry(t *testing.T, got models.Telemetry, wantLanes int) {
	t.Helper()
	if p := got.Progress; p.Tickets != 0 || p.PercentDone != 0 || p.ByStatus == nil || len(p.ByStatus) != 0 || len(p.BurnUp) == 0 {
		t.Errorf("progress = %+v, want no tickets and a burn-up of zeros", p)
	}
	for _, point := range got.Progress.BurnUp {
		if point.Scope != 0 || point.Merged != 0 || point.Done != 0 {
			t.Errorf("burn-up point = %+v, want zeros", point)
		}
	}
	if !reflect.DeepEqual(got.Plan, models.TelemetryPlan{AddedTickets: []string{}}) {
		t.Errorf("plan = %+v, want zeros", got.Plan)
	}
	assertLines(t, "stages", stageLines(got.Stages), []string{
		"build n=0", "pr_to_ci_pass n=0", "review n=0", "merge_queue n=0", "merged_to_deployed n=0", "lead_time n=0"})
	r := got.Rework
	if r.FixRounds != (models.ReworkFixRounds{}) || r.CI.Runs != 0 || r.CI.FailRate != nil || r.QueueDrops.Total != 0 ||
		len(r.QueueDrops.ByReason) != 3 || r.FlakyTests.Total != 0 || r.FlakyTests.Tests == nil || r.Reviews != (models.ReworkReviews{}) {
		t.Errorf("rework = %+v, want zeros, every drop reason and a null fail rate", r)
	}
	c := got.Cost
	if c.Total != (models.CostBreakdown{Label: "total"}) || c.ByLane == nil || c.ByWave == nil || c.ByRole == nil || c.ByModel == nil ||
		len(c.ByLane)+len(c.ByWave)+len(c.ByRole)+len(c.ByModel) != 0 || c.PerDoneTicket.Dollars != nil || c.PerDoneTicket.Tokens != nil {
		t.Errorf("cost = %+v, want zeros, empty lists and null per done ticket", c)
	}
	if got.Concurrency.Running != 0 || got.Concurrency.Peak != 0 || len(got.Concurrency.Series) == 0 {
		t.Errorf("concurrency = %+v, want nothing running and a series of zeros", got.Concurrency)
	}
	h := got.Health
	if h.StaleLanes != 0 || h.RunningRuns != 0 || h.OverdueRuns != 0 || h.Overdue == nil || len(h.Overdue) != 0 || len(h.Lanes) != wantLanes {
		t.Errorf("health = %+v, want nothing to attend to and %d lanes", h, wantLanes)
	}
}

// An empty lane, a lane whose tickets have no events, and a project with no
// lane at all answer with every group, at zero.
func TestTelemetryOfNothing(t *testing.T) {
	f := newTelemetryFixture(t)

	// No lane has a ticket yet.
	assertEmptyTelemetry(t, f.projectTelemetry(""), 1)

	// A planned lane with no tickets, a minute old: one bucket a minute, and
	// a point at each end.
	empty := f.laneTelemetry()
	assertEmptyTelemetry(t, empty, 1)
	if empty.Window.BucketSeconds != 60 || len(empty.Progress.BurnUp) > 3 || empty.Concurrency.Cap < 1 {
		t.Errorf("window = %+v with %d burn-up points and cap %d, want minute buckets and a cap",
			empty.Window, len(empty.Progress.BurnUp), empty.Concurrency.Cap)
	}
	if empty.Health.Lanes[0].Stale || empty.Health.Lanes[0].Status != "planned" {
		t.Errorf("a planned lane is stale: %+v", empty.Health.Lanes[0])
	}

	// Tickets, but nothing reported about them: progress and plan count
	// them, and nothing else has anything.
	one, two := f.ticket(t, "One", nil), f.ticket(t, "Two", nil)
	f.setTickets(t, f.wave.DisplayID, "plan", one.DisplayID, two.DisplayID)
	quiet := f.laneTelemetry()
	if quiet.Progress.Tickets != 2 || quiet.Progress.Done != 0 || quiet.Plan.Planned != 2 || quiet.Plan.Added != 0 || quiet.Plan.PlanChanges != 1 {
		t.Errorf("progress = %+v, plan = %+v; want 2 tickets, all planned", quiet.Progress, quiet.Plan)
	}
	if last := quiet.Progress.BurnUp[len(quiet.Progress.BurnUp)-1]; last.Scope != 2 {
		t.Errorf("last burn-up point = %+v, want a scope of 2", last)
	}
	quiet.Progress, quiet.Plan = models.TelemetryProgress{ByStatus: []models.StatusCount{}, BurnUp: empty.Progress.BurnUp}, models.TelemetryPlan{AddedTickets: []string{}}
	assertEmptyTelemetry(t, quiet, 1)

	// A project that has never had a lane.
	bare := laneFixtureFor(t, f.ts, f.ts.newProject())
	var none models.Telemetry
	bare.do(http.MethodGet, "/telemetry", nil).expectStatus(t, http.StatusOK).decodeData(t, &none)
	assertEmptyTelemetry(t, none, 0)
	if none.Concurrency.Cap != 0 {
		t.Errorf("cap = %d for a project without an active lane, want 0", none.Concurrency.Cap)
	}
}

// laneHealthView is what the stale tests read off a lane, wherever it is
// returned.
type laneHealthView struct {
	ID                  string `json:"id"`
	Status              string `json:"status"`
	Stale               *bool  `json:"stale"`
	HeartbeatAgeSeconds *int64 `json:"heartbeat_age_seconds"`
}

// staleEverywhere reads the lane from GET /lanes/{id}, from GET /lanes and
// from both telemetry endpoints, checks that they agree, and returns what
// they say: the first two are computed in Go and the telemetry in SQL.
func (f *telemetryFixture) staleEverywhere() (stale bool, age *int64) {
	t := f.t
	t.Helper()
	var one laneHealthView
	f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &one)
	if one.Stale == nil {
		t.Fatalf("GET /lanes/{id} has no stale field")
	}

	var listed []laneHealthView
	f.do(http.MethodGet, "/lanes", nil).expectStatus(t, http.StatusOK).decodeItems(t, &listed)
	if len(listed) != 1 || listed[0].Stale == nil || *listed[0].Stale != *one.Stale ||
		(listed[0].HeartbeatAgeSeconds == nil) != (one.HeartbeatAgeSeconds == nil) {
		t.Errorf("GET /lanes says %+v, GET /lanes/{id} says %+v", listed, one)
	}

	for name, telemetry := range map[string]models.Telemetry{"lane": f.laneTelemetry(), "project": f.projectTelemetry("")} {
		h := telemetry.Health
		if len(h.Lanes) != 1 {
			// A closed lane is in the project's health only within the window.
			t.Fatalf("%s telemetry: health.lanes = %+v", name, h.Lanes)
		}
		want := 0
		if *one.Stale {
			want = 1
		}
		if h.Lanes[0].Stale != *one.Stale || h.StaleLanes != want || (h.Lanes[0].HeartbeatAgeSeconds == nil) != (one.HeartbeatAgeSeconds == nil) {
			t.Errorf("%s telemetry says stale=%v (%d stale lanes, age %v), the lane says stale=%v (age %v)",
				name, h.Lanes[0].Stale, h.StaleLanes, h.Lanes[0].HeartbeatAgeSeconds, *one.Stale, one.HeartbeatAgeSeconds)
		}
	}
	return *one.Stale, one.HeartbeatAgeSeconds
}

func (f *telemetryFixture) settings(settings map[string]any) {
	f.t.Helper()
	f.ts.do(http.MethodPatch, f.base, f.project.APIKey, map[string]any{"settings": settings}).expectStatus(f.t, http.StatusOK)
}

// A lane is stale once lane_stale_minutes have passed since its heartbeat,
// while it is active, on each side of the threshold and with the threshold
// changed.
func TestLaneStale(t *testing.T) {
	f := newTelemetryFixture(t)
	beat := func(minutesAgo int) {
		f.exec(`UPDATE lanes SET last_heartbeat_at = NOW() - make_interval(mins => $2) WHERE id = $1`, f.lane.ID, minutesAgo)
	}
	status := func(s string) { f.exec(`UPDATE lanes SET status = $2 WHERE id = $1`, f.lane.ID, s) }
	expect := func(what string, want bool, wantAge int64) {
		t.Helper()
		stale, age := f.staleEverywhere()
		if stale != want {
			t.Errorf("%s: stale = %v, want %v", what, stale, want)
		}
		switch {
		case wantAge < 0 && age != nil:
			t.Errorf("%s: heartbeat_age_seconds = %d, want none", what, *age)
		case wantAge >= 0 && (age == nil || *age < wantAge || *age > wantAge+30):
			t.Errorf("%s: heartbeat_age_seconds = %v, want about %d", what, age, wantAge)
		}
	}

	// A planned lane has not started: never stale, however old its heartbeat.
	beat(500)
	expect("planned, heartbeat 500 min ago", false, 500*60)

	f.moveLane(t, f.lane.DisplayID, "active")
	expect("active, just started", false, 0)

	// The default threshold is 30 minutes.
	beat(29)
	expect("active, 29 min, default 30", false, 29*60)
	beat(31)
	expect("active, 31 min, default 30", true, 31*60)

	// The project's own threshold.
	f.settings(map[string]any{"lane_stale_minutes": 60})
	expect("active, 31 min, threshold 60", false, 31*60)
	beat(61)
	expect("active, 61 min, threshold 60", true, 61*60)
	f.settings(map[string]any{"lane_stale_minutes": 5})
	beat(4)
	expect("active, 4 min, threshold 5", false, 4*60)
	beat(6)
	expect("active, 6 min, threshold 5", true, 6*60)

	// A heartbeat makes it live again, and the answer to the heartbeat says so.
	var touched laneHealthView
	f.do(http.MethodPost, "/lanes/"+f.lane.DisplayID+"/heartbeat", nil).expectStatus(t, http.StatusOK).decodeData(t, &touched)
	if touched.Stale == nil || *touched.Stale || touched.HeartbeatAgeSeconds == nil || *touched.HeartbeatAgeSeconds > 5 {
		t.Errorf("after a heartbeat: %+v, want stale false and an age of 0", touched)
	}
	expect("active, after a heartbeat", false, 0)

	// An active lane with no heartbeat at all has nobody behind it.
	f.exec(`UPDATE lanes SET last_heartbeat_at = NULL WHERE id = $1`, f.lane.ID)
	expect("active, no heartbeat", true, -1)

	// At its gate, closed or abandoned, a lane is not stale: nobody is
	// expected to write to it.
	beat(600)
	for _, s := range []string{"at_gate", "closed", "abandoned"} {
		status(s)
		if s != "at_gate" {
			f.exec(`UPDATE lanes SET closed_at = NOW() WHERE id = $1`, f.lane.ID)
		}
		expect(s+", heartbeat 600 min ago", false, 600*60)
	}
}

type runHealthView struct {
	ID                  string `json:"id"`
	Status              string `json:"status"`
	Overdue             *bool  `json:"overdue"`
	OverdueAfterSeconds *int64 `json:"overdue_after_seconds"`
}

// A run is overdue once it has been running for longer than its role's
// threshold, on each side of the threshold and with the threshold changed.
func TestRunOverdue(t *testing.T) {
	f := newTelemetryFixture(t)
	ticket := f.ticket(t, "T", nil)
	f.setTickets(t, f.wave.DisplayID, "plan", ticket.DisplayID)
	f.start()

	start := func(role string) string {
		t.Helper()
		var run runHealthView
		f.do(http.MethodPost, "/runs", map[string]any{"role": role, "ticket": ticket.DisplayID}).expectStatus(t, http.StatusCreated).decodeData(t, &run)
		if run.Overdue == nil || *run.Overdue || run.OverdueAfterSeconds == nil {
			t.Errorf("a run just started: %+v, want overdue false and its threshold", run)
		}
		return run.ID
	}
	began := func(id string, minutesAgo int) {
		f.exec(`UPDATE agent_runs SET started_at = NOW() - make_interval(mins => $2) WHERE id = $1`, id, minutesAgo)
	}
	// expect reads the run from GET /runs (computed in Go) and counts the
	// overdue runs in both telemetry endpoints (computed in SQL).
	expect := func(what, id string, want bool, wantAfter int64, wantOverdueRuns int) {
		t.Helper()
		var runs []runHealthView
		f.do(http.MethodGet, "/runs?lane="+f.lane.DisplayID, nil).expectStatus(t, http.StatusOK).decodeItems(t, &runs)
		found := false
		for _, run := range runs {
			if run.ID != id {
				continue
			}
			found = true
			if run.Overdue == nil || *run.Overdue != want {
				t.Errorf("%s: overdue = %v, want %v", what, run.Overdue, want)
			}
			switch {
			case wantAfter == 0 && run.OverdueAfterSeconds != nil:
				t.Errorf("%s: overdue_after_seconds = %d on a run that has ended", what, *run.OverdueAfterSeconds)
			case wantAfter != 0 && (run.OverdueAfterSeconds == nil || *run.OverdueAfterSeconds != wantAfter):
				t.Errorf("%s: overdue_after_seconds = %v, want %d", what, run.OverdueAfterSeconds, wantAfter)
			}
		}
		if !found {
			t.Fatalf("%s: GET /runs does not list run %s", what, id)
		}
		for name, telemetry := range map[string]models.Telemetry{"lane": f.laneTelemetry(), "project": f.projectTelemetry("")} {
			h := telemetry.Health
			if h.OverdueRuns != wantOverdueRuns || len(h.Overdue) != wantOverdueRuns || h.Lanes[0].OverdueRuns != wantOverdueRuns {
				t.Errorf("%s: %s telemetry counts %d overdue runs (%d listed, %d on the lane), want %d",
					what, name, h.OverdueRuns, len(h.Overdue), h.Lanes[0].OverdueRuns, wantOverdueRuns)
			}
		}
	}

	// An implementer has 120 minutes by default.
	impl := start("implementer")
	began(impl, 119)
	expect("implementer, 119 min, default 120", impl, false, 7200, 0)
	began(impl, 121)
	expect("implementer, 121 min, default 120", impl, true, 7200, 1)

	// A reviewer has 45, so the same age is overdue for one role and not
	// for the other.
	review := start("reviewer")
	began(review, 44)
	expect("reviewer, 44 min, default 45", review, false, 2700, 1)
	began(review, 46)
	expect("reviewer, 46 min, default 45", review, true, 2700, 2)

	// The project's own thresholds, role by role.
	f.settings(map[string]any{"run_overdue_minutes": map[string]any{"implementer": 180}})
	expect("implementer, 121 min, threshold 180", impl, false, 10800, 1)
	expect("reviewer, 46 min, still 45", review, true, 2700, 1)
	f.settings(map[string]any{"run_overdue_minutes": map[string]any{"reviewer": 60, "implementer": 100}})
	expect("implementer, 121 min, threshold 100", impl, true, 6000, 1)
	expect("reviewer, 46 min, threshold 60", review, false, 3600, 1)

	// A run that has ended is never overdue, however long it ran.
	var ended runHealthView
	f.do(http.MethodPost, "/runs/"+impl+"/end", map[string]any{"status": "succeeded"}).expectStatus(t, http.StatusOK).decodeData(t, &ended)
	if ended.Overdue == nil || *ended.Overdue || ended.OverdueAfterSeconds != nil {
		t.Errorf("the answer to ending an overdue run: %+v, want overdue false and no threshold", ended)
	}
	expect("implementer, ended", impl, false, 0, 0)

	// A run outside any lane is overdue for the project, and is no lane's.
	var loose runHealthView
	f.do(http.MethodPost, "/runs", map[string]any{"role": "chore"}).expectStatus(t, http.StatusCreated).decodeData(t, &loose)
	began(loose.ID, 31)
	project := f.projectTelemetry("").Health
	if project.OverdueRuns != 1 || len(project.Overdue) != 1 || project.Overdue[0].ID.String() != loose.ID ||
		project.Overdue[0].LaneDisplayID != "" || project.Overdue[0].OverdueAfterSeconds != 1800 || project.Lanes[0].OverdueRuns != 0 {
		t.Errorf("project health with a chore run of 31 min outside a lane: %+v", project)
	}
	if lane := f.laneTelemetry().Health; lane.OverdueRuns != 0 {
		t.Errorf("the lane counts a run outside it as overdue: %+v", lane)
	}
	var patched runHealthView
	f.do(http.MethodPatch, "/runs/"+loose.ID, map[string]any{"label": "tidy"}).expectStatus(t, http.StatusOK).decodeData(t, &patched)
	if patched.Overdue == nil || !*patched.Overdue {
		t.Errorf("the answer to changing an overdue run: %+v, want overdue true", patched)
	}
}
