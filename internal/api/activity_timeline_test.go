package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// These tests are HDN-32 for the activity feed: its timeline shows run
// starts and ends with role and model, milestone events, and the lane log
// entries worth a person's attention, each with the ticket or the lane it
// links to; a burst about one ticket is one row; and the stale lanes and
// overdue runs are flagged as they stand. The entries the feed already had
// are unchanged.

type timelineRun struct {
	ID              string `json:"id"`
	Role            string `json:"role"`
	Model           string `json:"model"`
	Label           string `json:"label"`
	Status          string `json:"status"`
	DurationSeconds int64  `json:"duration_seconds"`
	Overdue         bool   `json:"overdue"`
}

type timelineItem struct {
	ID              string         `json:"id"`
	Kind            string         `json:"kind"`
	Event           string         `json:"event"`
	Summary         string         `json:"summary"`
	Detail          string         `json:"detail"`
	Attention       bool           `json:"attention"`
	ProjectSlug     string         `json:"project_slug"`
	TicketID        string         `json:"ticket_id"`
	TicketDisplayID string         `json:"ticket_display_id"`
	TicketTitle     string         `json:"ticket_title"`
	TicketStatus    string         `json:"ticket_status"`
	LaneDisplayID   string         `json:"lane_display_id"`
	LaneName        string         `json:"lane_name"`
	WaveDisplayID   string         `json:"wave_display_id"`
	Actor           string         `json:"actor"`
	Run             *timelineRun   `json:"run"`
	Earlier         []timelineItem `json:"earlier"`
}

type activityView struct {
	Events []struct {
		TicketID  string `json:"ticket_id"`
		EventType string `json:"event_type"`
	} `json:"events"`
	Timeline  []timelineItem `json:"timeline"`
	Attention struct {
		StaleLanes []struct {
			ProjectSlug         string `json:"project_slug"`
			DisplayID           string `json:"display_id"`
			Name                string `json:"name"`
			Coordinator         string `json:"coordinator"`
			HeartbeatAgeSeconds *int64 `json:"heartbeat_age_seconds"`
			StaleAfterSeconds   int64  `json:"stale_after_seconds"`
		} `json:"stale_lanes"`
		OverdueRuns []struct {
			ProjectSlug         string `json:"project_slug"`
			ID                  string `json:"id"`
			Role                string `json:"role"`
			Model               string `json:"model"`
			LaneDisplayID       string `json:"lane_display_id"`
			TicketDisplayID     string `json:"ticket_display_id"`
			TicketTitle         string `json:"ticket_title"`
			RunningSeconds      int64  `json:"running_seconds"`
			OverdueAfterSeconds int64  `json:"overdue_after_seconds"`
			OverdueBySeconds    int64  `json:"overdue_by_seconds"`
		} `json:"overdue_runs"`
	} `json:"attention"`
}

// feed reads the activity feed of the fixture's project alone.
func (f *laneFixture) feed(t *testing.T, query string) activityView {
	t.Helper()
	var feed activityView
	f.ts.do(http.MethodGet, "/api/v1/activity?projects="+f.project.Slug+query, f.project.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeData(t, &feed)
	return feed
}

// flat is a timeline with every burst unfolded, newest first.
func flat(rows []timelineItem) []timelineItem {
	var all []timelineItem
	for _, row := range rows {
		earlier := row.Earlier
		row.Earlier = nil
		all = append(append(all, row), earlier...)
	}
	return all
}

// only returns the entries of a kind, with the event given when it is not "".
func only(items []timelineItem, kind, event string) []timelineItem {
	var found []timelineItem
	for _, it := range items {
		if it.Kind == kind && (event == "" || it.Event == event) {
			found = append(found, it)
		}
	}
	return found
}

// TestActivityTimelineKinds is ac-1: every kind of entry, with what it links
// to, and role and model on whatever a run did.
func TestActivityTimelineKinds(t *testing.T) {
	f := newLaneFixture(t)
	owner := f.ts.newOwnerKey(f.project, unique("owner"))
	var lane laneView
	f.do(http.MethodPost, "/lanes", map[string]any{"name": "Feed lane", "coordinator": "coord-1"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	f.asOwner(http.MethodPatch, "/lanes/"+lane.DisplayID, map[string]any{"agent_cap": 1}).expectStatus(t, http.StatusOK)
	wave := f.wave(t, lane.DisplayID, "One")
	ticket := f.ticket(t, "Feed ticket", map[string]any{"status": "ready"})
	f.setTickets(t, wave.DisplayID, "plan", ticket.DisplayID)
	f.moveLane(t, lane.DisplayID, "active")
	f.moveWave(t, wave.DisplayID, "active")

	// A run on the ticket, a second over the cap with no ticket, events that
	// carry the first run, a log entry, and both runs ended.
	run := f.startRun(t, map[string]any{"role": "implementer", "model": "model-a", "label": "impl-1", "ticket": ticket.DisplayID})
	loose := f.startRun(t, map[string]any{"role": "chore", "lane": lane.DisplayID})
	if loose.Warning == "" {
		t.Fatal("the second run did not exceed the cap")
	}
	report := func(eventType string, data map[string]any) {
		t.Helper()
		f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/events", map[string]any{"type": eventType, "data": data, "run_id": run.ID}).
			expectStatus(t, http.StatusCreated)
	}
	report("pr_opened", map[string]any{"pr_number": 7, "pr_url": "https://example.com/pr/7"})
	report("ci", map[string]any{"result": "fail"})
	f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/log", map[string]any{"event_type": "progress", "message": "Fixing the test"}).
		expectStatus(t, http.StatusCreated)
	report("merged", map[string]any{"pr_number": 7, "commit_sha": "abc1234"})
	f.do(http.MethodPost, "/runs/"+run.ID+"/end", map[string]any{"status": "succeeded", "outcome": "Merged as #7"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/runs/"+loose.ID+"/end", map[string]any{"status": "failed", "outcome": "Out of context"}).expectStatus(t, http.StatusOK)

	// The lane's own events: a coordinator change, a deploy that fails and
	// one that succeeds, and a gate submitted, rejected, submitted, approved.
	f.do(http.MethodPatch, "/lanes/"+lane.DisplayID, map[string]any{"coordinator": "coord-2"}).expectStatus(t, http.StatusOK)
	// Naming the same coordinator again changes nothing and logs nothing.
	f.do(http.MethodPatch, "/lanes/"+lane.DisplayID, map[string]any{"coordinator": "coord-2"}).expectStatus(t, http.StatusOK)
	f.markDone(t, ticket.DisplayID)
	f.moveWave(t, wave.DisplayID, "merged")
	deploy := func(status string, extra map[string]any) {
		t.Helper()
		f.do(http.MethodPost, "/waves/"+wave.DisplayID+"/deploys", map[string]any{"environment": "production", "version": "v1"}).expectStatus(t, http.StatusCreated)
		body := map[string]any{"status": status}
		for k, v := range extra {
			body[k] = v
		}
		f.do(http.MethodPost, "/deploys/"+wave.DisplayID+"/finish", body).expectStatus(t, http.StatusOK)
	}
	deploy("failed", map[string]any{"notes": "Image pull failed"})
	deploy("succeeded", nil)
	f.moveWave(t, wave.DisplayID, "closed")
	gate := f.gate(t, lane.ID, "Feed gate")
	f.submit(t, gate.ID, "evidence")
	f.decide(owner, gate.ID, map[string]any{"decision": "reject", "notes": "Show the failed deploy too."}).expectStatus(t, http.StatusOK)
	f.submit(t, gate.ID, "more evidence")
	f.decide(owner, gate.ID, map[string]any{"decision": "approve"}).expectStatus(t, http.StatusOK)

	feed := f.feed(t, "&limit=200")
	all := flat(feed.Timeline)
	for _, it := range all {
		if it.ProjectSlug != f.project.Slug || it.ID == "" || !strings.HasPrefix(it.ID, it.Kind+":") || it.Summary == "" {
			t.Errorf("an entry of another project, or without id or summary: %+v", it)
		}
	}

	// Runs: a start and an end each, with role, model and label; the run on
	// a ticket links to it, the other to its lane.
	starts, ends := only(all, "run_started", ""), only(all, "run_ended", "")
	if len(starts) != 2 || len(ends) != 2 {
		t.Fatalf("%d run starts and %d run ends, want 2 and 2", len(starts), len(ends))
	}
	for _, it := range append(starts, ends...) {
		switch it.Run.ID {
		case run.ID:
			if it.Run.Role != "implementer" || it.Run.Model != "model-a" || it.Run.Label != "impl-1" || it.TicketDisplayID != ticket.DisplayID ||
				it.TicketTitle != "Feed ticket" || it.LaneDisplayID != lane.DisplayID || it.WaveDisplayID != wave.DisplayID {
				t.Errorf("the run on the ticket: %+v run %+v", it, it.Run)
			}
		case loose.ID:
			if it.Run.Role != "chore" || it.TicketID != "" || it.LaneDisplayID != lane.DisplayID || it.LaneName != "Feed lane" {
				t.Errorf("the run with no ticket: %+v run %+v", it, it.Run)
			}
		default:
			t.Errorf("a run nobody started: %+v", it)
		}
	}
	for _, it := range starts {
		if it.Event != "running" || it.Attention || !strings.HasPrefix(it.Summary, "Run started: ") {
			t.Errorf("a run's start: %+v", it)
		}
	}
	for _, it := range ends {
		switch it.Run.ID {
		case run.ID:
			if it.Event != "succeeded" || it.Attention || it.Summary != "Run succeeded after 0 min: implementer, model-a (impl-1)" || it.Detail != "Merged as #7" {
				t.Errorf("the run that succeeded: %+v", it)
			}
		default:
			if it.Event != "failed" || !it.Attention || it.Summary != "Run failed after 0 min: chore" || it.Detail != "Out of context" {
				t.Errorf("the run that failed: %+v", it)
			}
		}
	}

	// Milestones: each once, with the run that reported it. The log entries
	// that mirror them are not in the timeline, and still in events.
	milestones := only(all, "milestone", "")
	var summaries []string
	for _, it := range milestones {
		summaries = append(summaries, it.Summary)
		if it.TicketDisplayID != ticket.DisplayID {
			t.Errorf("a milestone of another ticket: %+v", it)
		}
		if it.Event != "deployed" && (it.Run == nil || it.Run.ID != run.ID || it.Run.Role != "implementer" || it.Run.Model != "model-a") {
			t.Errorf("a milestone without the run that reported it: %+v", it)
		}
		if it.Attention != (it.Summary == "ci fail") {
			t.Errorf("attention on %q is %v", it.Summary, it.Attention)
		}
	}
	if got := strings.Join(summaries, "; "); got != "deployed v1 to production; merged #7; ci fail; pr_opened #7" {
		t.Errorf("milestones, newest first: %s", got)
	}
	for _, it := range only(all, "log", "milestone") {
		t.Errorf("a mirrored milestone is in the timeline: %+v", it)
	}
	if progress := only(all, "log", "progress"); len(progress) != 1 || progress[0].Summary != "Fixing the test" || progress[0].TicketDisplayID != ticket.DisplayID || progress[0].TicketStatus == "" {
		t.Errorf("the ticket's log entry: %+v", progress)
	}
	mirrors := 0
	for _, e := range feed.Events {
		if e.EventType == "milestone" && e.TicketID == ticket.ID {
			mirrors++
		}
	}
	if mirrors != 4 {
		t.Errorf("%d mirrored milestones in events, want the 4 it always had", mirrors)
	}

	// Lane entries: each links to the lane, and says who and why.
	laneEvents := only(all, "lane", "")
	var events []string
	for _, it := range laneEvents {
		events = append(events, it.Event)
		if it.LaneDisplayID != lane.DisplayID || it.LaneName != "Feed lane" || it.TicketID != "" {
			t.Errorf("a lane entry that does not link to its lane: %+v", it)
		}
		wantAttention := map[string]bool{"gate_submitted": true, "gate_rejected": true, "deploy_failed": true, "cap_exceeded": true}[it.Event]
		if it.Attention != wantAttention {
			t.Errorf("attention on %s is %v", it.Event, it.Attention)
		}
	}
	if got := strings.Join(events, " "); got != "gate_approved gate_submitted gate_rejected gate_submitted deploy_succeeded deploy_failed coordinator_changed cap_exceeded" {
		t.Errorf("lane events, newest first: %s", got)
	}
	byEvent := func(event string) timelineItem { return only(laneEvents, "lane", event)[0] }
	if it := byEvent("gate_rejected"); it.Detail != "Show the failed deploy too." || !strings.HasPrefix(it.Actor, "owner") ||
		it.Summary != "Gate "+gate.DisplayID+" rejected (round 1): lane "+lane.DisplayID+" at_gate -> active" {
		t.Errorf("the rejection: %+v", it)
	}
	if it := byEvent("coordinator_changed"); it.Summary != "Coordinator of lane "+lane.DisplayID+" changed from coord-1 to coord-2" {
		t.Errorf("the coordinator change: %+v", it)
	}
	if it := byEvent("deploy_failed"); it.WaveDisplayID != wave.DisplayID || !strings.Contains(it.Summary, wave.DisplayID) {
		t.Errorf("the failed deploy: %+v", it)
	}
	if it := byEvent("cap_exceeded"); !strings.Contains(it.Summary, "over agent cap 2/1") {
		t.Errorf("the cap warning: %+v", it)
	}
	// Other lane log entries (waves moved, next set, the plan) are not in
	// the feed: they are the lane's own log.
	if n := len(laneEvents); n != 8 {
		t.Errorf("%d lane entries, want 8", n)
	}

	// The filter the feed has applies to all of it.
	var other activityView
	f.ts.do(http.MethodGet, "/api/v1/activity?projects=", f.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &other)
	if len(other.Timeline) != 0 || other.Timeline == nil || other.Attention.StaleLanes == nil || len(other.Attention.OverdueRuns) != 0 {
		t.Errorf("the feed of no project: %+v", other)
	}
	var every activityView
	f.ts.do(http.MethodGet, "/api/v1/activity?limit=200", f.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &every)
	if len(every.Timeline) == 0 {
		t.Error("the feed of every project is empty")
	}

	// A deleted ticket takes its entries and its runs out of the feed.
	f.do(http.MethodDelete, "/tickets/"+ticket.DisplayID+"?agent_id=cleaner", nil).expectStatus(t, http.StatusNoContent)
	for _, it := range flat(f.feed(t, "&limit=200").Timeline) {
		if it.TicketDisplayID == ticket.DisplayID || (it.Run != nil && it.Run.ID == run.ID) {
			t.Errorf("an entry of a deleted ticket: %+v", it)
		}
	}
}

// TestActivityTimelineBursts covers how the feed stays readable: entries
// about one ticket that follow each other by no more than two minutes are
// one row, whatever other tickets did in between; a longer pause starts a
// new row; lane entries are never folded; and limit counts rows.
func TestActivityTimelineBursts(t *testing.T) {
	f := newLaneFixture(t)
	busy := f.ticket(t, "Busy ticket", map[string]any{"status": "ready"})
	other := f.ticket(t, "Other ticket", map[string]any{"status": "ready"})
	run := f.startRun(t, map[string]any{"role": "implementer", "model": "model-a", "ticket": busy.DisplayID})

	// Ten entries of one run within a minute, another ticket writing in
	// between, then one entry of the run three minutes before the burst and
	// one exactly two minutes before that.
	logAt := func(ticket createdTicket, message string, secondsAgo int) {
		t.Helper()
		f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/log", map[string]any{"event_type": "progress", "message": message}).expectStatus(t, http.StatusCreated)
		f.exec(t, `UPDATE execution_log SET timestamp = NOW() - $3 * INTERVAL '1 second' WHERE ticket_id = $1 AND message = $2`, ticket.ID, message, secondsAgo)
	}
	f.exec(t, `UPDATE agent_runs SET started_at = NOW() - INTERVAL '50 seconds' WHERE id = $1`, run.ID)
	f.exec(t, `UPDATE execution_log SET timestamp = NOW() - INTERVAL '1 hour' WHERE ticket_id = ANY($1)`, []string{busy.ID, other.ID})
	for i := 0; i < 8; i++ {
		logAt(busy, fmt.Sprintf("step %d", i), 45-5*i)
		logAt(other, fmt.Sprintf("other %d", i), 43-5*i)
	}
	f.do(http.MethodPost, "/tickets/"+busy.DisplayID+"/events", map[string]any{"type": "ci", "data": map[string]any{"result": "fail"}, "run_id": run.ID}).
		expectStatus(t, http.StatusCreated)
	logAt(busy, "before the burst", 50+3*60)
	logAt(busy, "two minutes before that", 50+5*60)

	rows := f.feed(t, "").Timeline
	var shape []string
	for _, row := range rows {
		shape = append(shape, fmt.Sprintf("%s+%d", row.Summary, len(row.Earlier)))
	}
	// The run's start, eight log entries and the CI event are one row of
	// ten, headed by the newest; the entry three minutes earlier is its own
	// row, with the one two minutes before it folded in.
	want := "ci fail+9; other 7+7; before the burst+1"
	if got := strings.Join(shape[:3], "; "); got != want {
		t.Errorf("rows: %s\nwant: %s", strings.Join(shape, "; "), want)
	}
	head := rows[0]
	if !head.Attention || head.Kind != "milestone" || head.Earlier[0].Summary != "step 7" || head.Earlier[8].Kind != "run_started" {
		t.Errorf("the burst's row: %+v", head)
	}
	for _, e := range head.Earlier {
		if e.TicketDisplayID != busy.DisplayID || len(e.Earlier) != 0 {
			t.Errorf("an entry of another ticket in the burst, or a burst in a burst: %+v", e)
		}
	}
	if rows[1].Attention || rows[2].Earlier[0].Summary != "two minutes before that" {
		t.Errorf("the other rows: %+v %+v", rows[1], rows[2])
	}

	// One second more than two minutes apart and they are two rows.
	f.exec(t, `UPDATE execution_log SET timestamp = timestamp - INTERVAL '1 second' WHERE ticket_id = $1 AND message = 'two minutes before that'`, busy.ID)
	rows = f.feed(t, "").Timeline
	if rows[2].Summary != "before the burst" || len(rows[2].Earlier) != 0 || rows[3].Summary != "two minutes before that" {
		t.Errorf("after the pause grew past two minutes: %+v %+v", rows[2], rows[3])
	}

	// limit counts rows, not entries.
	if limited := f.feed(t, "&limit=5").Timeline; len(limited) < 4 || len(limited) > 5 || len(limited[0].Earlier) != 9 || limited[1].Summary != "other 7" {
		t.Errorf("with limit=5: %d rows", len(limited))
	}
	if limited := f.feed(t, "&limit=1").Timeline; len(limited) != 1 || limited[0].Summary != "ci fail" {
		t.Errorf("with limit=1: %+v", limited)
	}

	// Lane entries are rows of their own, however close together.
	lane := f.activeLane(t, "Burst lane")
	for _, who := range []string{"a", "b", "c"} {
		f.do(http.MethodPatch, "/lanes/"+lane.ID, map[string]any{"coordinator": who}).expectStatus(t, http.StatusOK)
	}
	if changes := only(f.feed(t, "").Timeline, "lane", "coordinator_changed"); len(changes) != 3 || len(changes[0].Earlier) != 0 {
		t.Errorf("three coordinator changes in a row are %d rows", len(changes))
	}
}

// TestActivityFlagsStaleAndOverdue is ac-2 for the feed: a lane is flagged
// when it passes its project's lane_stale_minutes and not before, a run when
// it passes its role's run_overdue_minutes and not before, and a run that is
// overdue says so on its start in the timeline.
func TestActivityFlagsStaleAndOverdue(t *testing.T) {
	f := newLaneFixture(t)
	var lane laneView
	f.do(http.MethodPost, "/lanes", map[string]any{"name": "Quiet lane", "coordinator": "coord-1"}).expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	f.moveLane(t, lane.DisplayID, "active")
	ticket := f.ticket(t, "Slow ticket", map[string]any{"status": "ready"})
	run := f.startRun(t, map[string]any{"role": "reviewer", "model": "model-b", "lane": lane.DisplayID, "ticket": ticket.DisplayID})
	planned := f.lane(t, "Not started")

	age := func(laneMinutes, runMinutes int) activityView {
		t.Helper()
		f.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - $2 * INTERVAL '1 minute' + INTERVAL '5 seconds' WHERE id = $1`, lane.ID, laneMinutes)
		f.ageRun(t, run.ID, runMinutes)
		f.exec(t, `UPDATE agent_runs SET started_at = started_at + INTERVAL '5 seconds' WHERE id = $1`, run.ID)
		return f.feed(t, "")
	}
	started := func(feed activityView) timelineItem {
		t.Helper()
		found := only(flat(feed.Timeline), "run_started", "")
		if len(found) != 1 {
			t.Fatalf("%d run starts in the feed", len(found))
		}
		return found[0]
	}

	// Just inside both thresholds (30 minutes for a lane, 45 for a reviewer).
	feed := age(30, 45)
	if len(feed.Attention.StaleLanes) != 0 || len(feed.Attention.OverdueRuns) != 0 {
		t.Errorf("inside the thresholds the feed flags: %+v", feed.Attention)
	}
	if it := started(feed); it.Run.Overdue || it.Attention {
		t.Errorf("a run inside its threshold: %+v %+v", it, it.Run)
	}

	// Just past both.
	feed = age(31, 46)
	if stale := feed.Attention.StaleLanes; len(stale) != 1 || stale[0].DisplayID != lane.DisplayID || stale[0].Name != "Quiet lane" || stale[0].Coordinator != "coord-1" ||
		stale[0].ProjectSlug != f.project.Slug || stale[0].StaleAfterSeconds != 1800 || stale[0].HeartbeatAgeSeconds == nil || *stale[0].HeartbeatAgeSeconds/60 != 30 {
		t.Errorf("stale lanes: %+v", stale)
	}
	if late := feed.Attention.OverdueRuns; len(late) != 1 || late[0].ID != run.ID || late[0].Role != "reviewer" || late[0].Model != "model-b" ||
		late[0].LaneDisplayID != lane.DisplayID || late[0].TicketDisplayID != ticket.DisplayID || late[0].TicketTitle != "Slow ticket" ||
		late[0].OverdueAfterSeconds != 45*60 || late[0].OverdueBySeconds != late[0].RunningSeconds-45*60 || late[0].OverdueBySeconds/60 != 0 {
		t.Errorf("overdue runs: %+v", late)
	}
	if it := started(feed); !it.Run.Overdue || !it.Attention {
		t.Errorf("an overdue run's start: %+v %+v", it, it.Run)
	}

	// The project's own thresholds decide, not the defaults.
	f.do(http.MethodPatch, "", map[string]any{"settings": map[string]any{"lane_stale_minutes": 60, "run_overdue_minutes": map[string]any{"reviewer": 90}}}).
		expectStatus(t, http.StatusOK)
	if feed = age(31, 46); len(feed.Attention.StaleLanes) != 0 || len(feed.Attention.OverdueRuns) != 0 {
		t.Errorf("with thresholds of 60 and 90 minutes the feed flags: %+v", feed.Attention)
	}
	if feed = age(61, 91); len(feed.Attention.StaleLanes) != 1 || len(feed.Attention.OverdueRuns) != 1 || feed.Attention.StaleLanes[0].StaleAfterSeconds != 3600 {
		t.Errorf("past thresholds of 60 and 90 minutes the feed flags: %+v", feed.Attention)
	}

	// A lane never written to is stale, with no age; a planned lane, and a
	// run that has ended, are not flagged.
	f.exec(t, `UPDATE lanes SET last_heartbeat_at = NULL WHERE id = $1`, lane.ID)
	f.do(http.MethodPost, "/runs/"+run.ID+"/end", map[string]any{"status": "abandoned"}).expectStatus(t, http.StatusOK)
	f.exec(t, `UPDATE lanes SET last_heartbeat_at = NULL WHERE id = $1`, lane.ID)
	feed = f.feed(t, "")
	if stale := feed.Attention.StaleLanes; len(stale) != 1 || stale[0].HeartbeatAgeSeconds != nil || stale[0].DisplayID == planned.DisplayID {
		t.Errorf("a lane never written to: %+v", stale)
	}
	if len(feed.Attention.OverdueRuns) != 0 {
		t.Errorf("an ended run is overdue: %+v", feed.Attention.OverdueRuns)
	}
	if ended := only(flat(feed.Timeline), "run_ended", "abandoned"); len(ended) != 1 || !ended[0].Attention || ended[0].Run.Overdue {
		t.Errorf("the abandoned run's end: %+v", ended)
	}
}
