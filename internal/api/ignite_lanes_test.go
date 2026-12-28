package api_test

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// briefing reads the project's ignite briefing as the agent "tester".
func (f *laneFixture) briefing(t *testing.T) string {
	t.Helper()
	return f.briefingFor(t, "tester")
}

// briefingFor reads the briefing as the agent named, or as nobody for "".
func (f *laneFixture) briefingFor(t *testing.T, agent string) string {
	t.Helper()
	var doc struct {
		Content string `json:"content"`
	}
	path := "/ignite"
	if agent != "" {
		path += "?agent=" + agent
	}
	f.do(http.MethodGet, path, nil).expectStatus(t, http.StatusOK).decodeData(t, &doc)
	return doc.Content
}

// laneHints are the lines that close a lane in the briefing: how to read it
// and how to write to it, by address and by command.
func (f *laneFixture) laneHints(lane string) []string {
	addr := f.base + "/lanes/" + lane
	return []string{
		"Read the plan: GET " + addr + " (hadron lane show " + lane + "). Its history: GET " + addr + "/log (hadron lane log " + lane + "). " +
			"Its running runs: GET " + f.base + "/runs?lane=" + lane + "&status=running (hadron run ls --lane=" + lane + " --status=running).",
		"Say what comes next: POST " + addr + `/next {"next":"..."} (hadron lane next ` + lane + ` "..."). While waiting: POST ` + addr + "/heartbeat (hadron hb " + lane + ").",
	}
}

// lanesClose are the lines that close the Lanes section: the coordinator's
// write calls, how to read a ticket and what it has, and what the addresses
// and commands are.
func (f *laneFixture) lanesClose() []string {
	tickets := f.base + "/tickets/{id}"
	return append(f.writeCalls(false),
		"Read a ticket: GET "+tickets+" (hadron ticket {id}); its log: GET "+tickets+"/log; its milestone events: GET "+tickets+
			"/events (hadron event {id}); decisions about it: GET "+f.base+"/decisions?ticket_id={id} (hadron decision ls --ticket={id}).",
		lanesFooter)
}

// writeCalls are the coordinator's write calls as the Lanes section prints
// them, once: a line for each action, the REST call beside the command.
// closesOnMerge is the project's merged_means_done.
func (f *laneFixture) writeCalls(closesOnMerge bool) []string {
	closes := ""
	if closesOnMerge {
		closes = "; merged_means_done is on here, so a merged event has already closed its ticket"
	}
	return []string{
		"Write calls (REST | CLI); {ticket}, {wave} and {lane} are display ids, {run} a run's id from its line, {deploy} the id a deploy's start answers with, or its wave; other values are examples:",
		"- Milestone event (run_id optional; types and data, * required: pr_opened pr_number* pr_url* branch; ci result* minutes attempt pr_number head_sha; " +
			"review run_id verdict* fix_now follow_up dropped; fix_round round* reason pr_number; merge_queued pr_number*; merge_dropped reason* pr_number; merged pr_number* commit_sha*; " +
			"flaky_test test* ticket; deployed deploy_id* environment version commit_sha; a deploy record writes deployed itself): " +
			"POST " + f.base + `/tickets/{ticket}/events {"type":"merged","data":{"pr_number":65,"commit_sha":"abc1234"},"run_id":"{run}"} | ` +
			"hadron event {ticket} merged pr_number=65 commit_sha=abc1234 --run={run}",
		"- Ticket log entry (event_type is any word; what a sub-agent reports, or a note on the ticket): " +
			"POST " + f.base + `/tickets/{ticket}/log {"event_type":"progress","message":"..."} | hadron log {ticket} "..."`,
		"- Plan (a new wave goes to the end of the lane; a wave's tickets are set all at once, in rank order, so send the ones it keeps too, and a ticket is in one open wave at a time): " +
			"POST " + f.base + `/lanes/{lane}/waves {"name":"..."} | hadron wave plan {lane} "..."; ` +
			"PUT " + f.base + `/waves/{wave}/tickets {"tickets":["{ticket}"],"reason":"..."} | hadron wave set {wave} {ticket} --reason=...`,
		"- Start a run (it counts against the agent cap; keep the id it answers with): " +
			"POST " + f.base + `/runs {"ticket":"{ticket}","role":"implementer","model":"...","label":"..."} | ` +
			"hadron run start {ticket} --role=implementer --model=... --label=...",
		"- End a run, over or its agent gone (succeeded, failed or abandoned; the totals come from the agent's own usage report): " +
			"POST " + f.base + `/runs/{run}/end {"status":"succeeded","tokens_in":310000,"tokens_out":21000,"dollars":1.42} | ` +
			"hadron run end {run} succeeded --tokens-in=310000 --tokens-out=21000 --dollars=1.42",
		"- Move a wave (planned, active, merged, closed; cancelled from planned or active; a move the work does not bear out is refused, naming what is in the way), POST " + f.base + "/waves/{wave}/transition with: " +
			`{"status":"active"} | hadron wave start {wave}; {"status":"merged"} | hadron wave merged {wave}; {"status":"closed"} | hadron wave close {wave}; ` +
			`{"status":"cancelled","reason":"..."} | hadron wave cancel {wave} --reason=...`,
		"- Deploy a merged wave (a succeeded finish moves it to deployed and writes its tickets' deployed events; failed, with notes, changes only the record): " +
			"POST " + f.base + `/waves/{wave}/deploys {"environment":"production","version":"..."} | hadron deploy start {wave} --env=production --version=...; ` +
			"POST " + f.base + `/deploys/{deploy}/finish {"status":"succeeded"} | hadron deploy finish {deploy} succeeded`,
		"- Close a ticket whose pull request is merged (the command reads the pull request with gh, then completes the ticket with it as evidence, transitions it to done and logs the close; " +
			"the REST call completes and transitions from the evidence it is sent" + closes + "): " +
			"POST " + f.base + `/tickets/bulk/close {"tickets":["{ticket}"],"pr_url":"https://example.com/pull/65","commit_sha":"abc1234"} | ` +
			"hadron close {ticket} --pr 65",
	}
}

// runsHeading is the line over a lane's running runs.
func runsHeading(n, limit int) string {
	runs := fmt.Sprintf("%d runs", n)
	if n == 1 {
		runs = "1 run"
	}
	return fmt.Sprintf("Running: %s (agent cap %d). Last sign is the newest the server has of a run: an event carrying its id, "+
		"an entry in its ticket's log since it started (anyone's), or an update of the run.", runs, limit)
}

var runID = regexp.MustCompile(`run [0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// noRunIDs writes each run's id in a briefing as "run ID".
func noRunIDs(briefing string) string { return runID.ReplaceAllString(briefing, "run ID") }

const lanesFooter = "(Addresses are paths of the API; `hadron ...` is the CLI. Lanes, waves, runs, events and decisions have no MCP tools. " +
	`Every call with every field: GET /api/v1/agent-api, section "Coordinating a lane".)`

// staleElsewhere closes the Coordinator line of a lane nobody has written to
// for longer than the stale window, asked about by a session that is not its
// coordinator.
func (f *laneFixture) staleElsewhere(lane string) string {
	return "STALE: no write for over 30 min (the project's lane_stale_minutes), so no coordinator counts as live. " +
		"Confirm with the owner, then take it over: " + f.takeOver(lane)
}

// neverWritten is the same for an active lane that was never written to.
func (f *laneFixture) neverWritten(lane string) string {
	return "STALE: the lane is active and nobody has written to it. Confirm with the owner, then take it over: " + f.takeOver(lane)
}

// takeOver is how the Coordinator line says a lane is taken over.
func (f *laneFixture) takeOver(lane string) string {
	return "PATCH " + f.base + "/lanes/" + lane + ` {"coordinator":"<your id>"} (hadron lane edit ` + lane +
		" --coordinator=<your id>); a heartbeat names nobody and never changes the coordinator."
}

// liveElsewhere closes the Coordinator line of a lane written to within the
// stale window by a session that is not its coordinator.
func (f *laneFixture) liveElsewhere(lane string) string {
	return "Any write to a lane is its heartbeat, so a coordinator was here within 30 min and may be gone: " +
		"confirm with the owner before writing to this lane, then take it over: " + f.takeOver(lane)
}

// section returns one "## " section of a briefing, heading included, or ""
// when the briefing has no section whose heading starts with title.
func section(briefing, title string) string {
	start := strings.Index(briefing, "\n## "+title)
	if start < 0 {
		return ""
	}
	rest := briefing[start+1:]
	if end := strings.Index(rest, "\n## "); end >= 0 {
		rest = rest[:end]
	}
	return strings.TrimRight(rest, "\n")
}

func (f *laneFixture) event(t *testing.T, ticket, eventType string, data map[string]any) {
	t.Helper()
	f.do(http.MethodPost, "/tickets/"+ticket+"/events", map[string]any{"type": eventType, "data": data}).
		expectStatus(t, http.StatusCreated)
}

func (f *laneFixture) run(t *testing.T, body map[string]any) {
	t.Helper()
	f.do(http.MethodPost, "/runs", body).expectStatus(t, http.StatusCreated)
}

func (f *laneFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := testPool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func wantLines(t *testing.T, text string, wants ...string) {
	t.Helper()
	lines := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		lines[line] = true
	}
	for _, want := range wants {
		if !lines[want] {
			t.Errorf("no line %q in:\n%s", want, text)
		}
	}
}

// TestIgniteLanesSection is HDN-15 ac-1: ignite lists each active lane with
// its current wave, that wave's tickets with their stage and latest
// milestone, the running runs and next, and leaves out lanes that are not
// active.
func TestIgniteLanesSection(t *testing.T) {
	f := newLaneFixture(t)

	var lane laneView
	f.do(http.MethodPost, "/lanes", map[string]any{
		"name": "Lanes in the briefing", "goal": "A coordinator resumes\nfrom ignite alone.", "coordinator": "coord-1", "agent_cap": 3,
	}).expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	done := f.wave(t, lane.DisplayID, "Schema")
	current := f.wave(t, lane.DisplayID, "REST")
	later := f.wave(t, lane.DisplayID, "CLI")

	merged := f.ticket(t, "Merged ticket", map[string]any{"status": "ready"})
	inCI := f.ticket(t, "Ticket in CI", map[string]any{"status": "ready"})
	untouched := f.ticket(t, "Ticket not started", nil)
	elsewhere := f.ticket(t, "Ticket of a later wave", nil)
	f.setTickets(t, current.DisplayID, "plan", merged.DisplayID, inCI.DisplayID, untouched.DisplayID)
	f.setTickets(t, later.DisplayID, "plan", elsewhere.DisplayID)

	f.moveLane(t, lane.DisplayID, "active")
	for _, status := range []string{"active", "merged", "closed"} {
		f.moveWave(t, done.DisplayID, status)
	}
	f.moveWave(t, current.DisplayID, "active")

	f.event(t, merged.DisplayID, "pr_opened", map[string]any{"pr_number": 41, "pr_url": "https://example.com/pr/41"})
	f.event(t, merged.DisplayID, "merged", map[string]any{"pr_number": 41, "commit_sha": "abc1234"})
	f.event(t, inCI.DisplayID, "pr_opened", map[string]any{"pr_number": 42, "pr_url": "https://example.com/pr/42"})
	f.event(t, inCI.DisplayID, "ci", map[string]any{"result": "fail", "minutes": 4, "attempt": 1})
	f.exec(t, `UPDATE ticket_events SET occurred_at = occurred_at - (CASE type WHEN 'ci' THEN 7 ELSE 9 END) * INTERVAL '1 minute'
	            WHERE ticket_id = $1`, inCI.ID)

	f.do(http.MethodPost, "/tickets/"+inCI.DisplayID+"/claim", map[string]any{"agent_id": "impl-1"}).expectStatus(t, http.StatusOK)
	f.run(t, map[string]any{"role": "implementer", "model": "model-a", "label": "first try", "lane": lane.DisplayID, "ticket": inCI.DisplayID})
	f.run(t, map[string]any{"role": "reviewer", "wave": current.DisplayID})
	f.exec(t, `UPDATE agent_runs SET started_at = NOW() - INTERVAL '42 minutes' WHERE ticket_id = $1`, inCI.ID)
	// An ended run is not running.
	var ended struct {
		ID string `json:"id"`
	}
	f.do(http.MethodPost, "/runs", map[string]any{"role": "chore", "lane": lane.DisplayID}).expectStatus(t, http.StatusCreated).decodeData(t, &ended)
	f.do(http.MethodPost, "/runs/"+ended.ID+"/end", map[string]any{"status": "succeeded"}).expectStatus(t, http.StatusOK)

	f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/next", map[string]any{"next": "Fix CI on " + inCI.DisplayID + ",\nthen start the CLI wave."}).
		expectStatus(t, http.StatusOK)
	// Asking about the lane is a heartbeat of it, so the clock is set back after.
	f.ts.ask(f.project, map[string]any{"key": "LQ-1", "question": "Ship the CLI wave this week?", "lane_id": lane.DisplayID})
	f.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '13 minutes', next_updated_at = NOW() - INTERVAL '13 minutes' WHERE id = $1`, lane.ID)

	// Lanes that are not active are not listed.
	planned := f.lane(t, "A planned lane")
	closed := f.lane(t, "A closed lane")
	f.moveLane(t, closed.DisplayID, "active")
	f.moveLane(t, closed.DisplayID, "closed")

	got := noRunIDs(section(f.briefing(t), "Lanes"))
	want := strings.Join(append(append([]string{
		"## Lanes (1 active)",
		"### " + lane.DisplayID + " Lanes in the briefing (active)",
		"Coordinator: coord-1, last write to the lane 13 min ago (it set Next); you asked as tester. " + f.liveElsewhere(lane.DisplayID),
		"Goal: A coordinator resumes from ignite alone.",
		"Waves: " + done.DisplayID + " closed; " + current.DisplayID + " active, 0/3 done, 0 of 1 merged ticket carries a deployed event, 2 not merged yet; " + later.DisplayID + " planned, 0/1 done",
		"Wave " + current.DisplayID + ` "REST", active. 3 tickets, in order:`,
		"- " + merged.DisplayID + " [status ready, stage merged] Merged ticket: merged #41, 0 min ago; not deployed",
		"- " + inCI.DisplayID + " [status in_progress, stage building] Ticket in CI: ci fail, 7 min ago; PR #42 https://example.com/pr/42; running: implementer (first try), 42 min",
		"- " + untouched.DisplayID + " [status backlog] Ticket not started: no milestone yet",
		"Unfinished in other waves:",
		"- " + later.DisplayID + " (planned): " + elsewhere.DisplayID + " [backlog]",
		runsHeading(2, 3),
		// The test's own change of the run's start is the newest the server
		// has of the first run; nothing was ever heard of the second.
		"- implementer, model-a, " + inCI.DisplayID + ", running 42 min (first try), PR #42, last sign 0 min ago: run updated, run ID",
		"- reviewer, model not recorded, no ticket, running 0 min, no sign since it started, run ID",
		"Next: Fix CI on " + inCI.DisplayID + ", then start the CLI wave. (said 13 min ago)",
		"Waiting on open decisions: LQ-1 (below)",
	}, f.laneHints(lane.DisplayID)...), f.lanesClose()...), "\n")
	if got != want {
		t.Errorf("Lanes section:\n%s\n\nwant:\n%s", got, want)
	}
	for _, absent := range []string{planned.DisplayID + " ", closed.DisplayID + " "} {
		if strings.Contains(got, absent) {
			t.Errorf("the Lanes section names %q:\n%s", absent, got)
		}
	}
}

// TestIgniteLanesCurrentWave covers which wave a lane is shown at, and a
// lane with nothing recorded yet.
func TestIgniteLanesCurrentWave(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Bare lane")
	f.moveLane(t, lane.DisplayID, "active")
	// Two active lanes are both listed, in number order.
	second := f.lane(t, "Second lane")
	f.moveLane(t, second.DisplayID, "active")

	lanes := section(f.briefing(t), "Lanes")
	wantLines(t, lanes,
		"## Lanes (2 active)",
		"### "+lane.DisplayID+" Bare lane (active)",
		"Coordinator: none named, last write to the lane 0 min ago (a status entry in the lane log); you asked as tester. "+f.liveElsewhere(lane.DisplayID),
		"Waves: none planned yet.",
		"Running: no runs (agent cap 3)",
		"Next: not set",
		"### "+second.DisplayID+" Second lane (active)",
	)
	if strings.Contains(lanes, "Goal:") || strings.Contains(lanes, "open decisions") {
		t.Errorf("a lane without a goal or decisions has lines for them:\n%s", lanes)
	}
	f.exec(t, `UPDATE lanes SET last_heartbeat_at = NULL WHERE id = $1`, second.ID)
	wantLines(t, f.briefing(t),
		"## Lanes (2 active; 1 STALE)",
		"### "+second.DisplayID+" Second lane (active, STALE)",
		"Coordinator: none named, no write to the lane yet; you asked as tester. "+f.neverWritten(second.DisplayID))

	// With no active wave, the first planned wave is where the lane is.
	w1 := f.wave(t, lane.DisplayID, "")
	w2 := f.wave(t, lane.DisplayID, "")
	wantLines(t, f.briefing(t),
		"Waves: "+w1.DisplayID+" planned; "+w2.DisplayID+" planned",
		"Wave "+w1.DisplayID+", planned, not started. 0 tickets, in order:")

	// A merged wave is still to be deployed or closed, and comes before a
	// planned one; an active one comes before both.
	f.moveWave(t, w1.DisplayID, "active")
	f.moveWave(t, w1.DisplayID, "merged")
	wantLines(t, f.briefing(t), "Waves: "+w1.DisplayID+" merged; "+w2.DisplayID+" planned",
		"Wave "+w1.DisplayID+", merged, awaiting close. 0 tickets, in order:")
	f.moveWave(t, w2.DisplayID, "active")
	wantLines(t, f.briefing(t), "Waves: "+w1.DisplayID+" merged; "+w2.DisplayID+" active",
		"Wave "+w2.DisplayID+", active. 0 tickets, in order:")
	if strings.Contains(f.briefing(t), "Wave "+w1.DisplayID+",") {
		t.Error("a merged wave with nothing in it is shown ticket by ticket beside an active one")
	}

	// Every wave finished.
	f.moveWave(t, w1.DisplayID, "closed")
	f.moveWave(t, w2.DisplayID, "cancelled")
	wantLines(t, f.briefing(t),
		"Waves: "+w1.DisplayID+" closed; "+w2.DisplayID+" cancelled",
		"Every wave is closed or cancelled: plan another wave, or end the lane. A lane with a gate ends by submitting the gate; "+
			"one without is closed by hand, once no run or deploy is running and no decision about it is open.")
}

// TestIgniteLanesMilestones covers how each event type reads as a ticket's
// stage and latest milestone.
func TestIgniteLanesMilestones(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Milestones")
	wave := f.wave(t, lane.DisplayID, "")
	f.moveLane(t, lane.DisplayID, "active")
	f.moveWave(t, wave.DisplayID, "active")

	cases := []struct {
		eventType string
		data      map[string]any
		want      string
	}{
		{"pr_opened", map[string]any{"pr_number": 7, "pr_url": "https://example.com/pr/7"}, "[status backlog, stage in_ci] Ticket pr_opened: pr_opened #7, 0 min ago; PR #7 https://example.com/pr/7"},
		{"ci", map[string]any{"result": "pass", "minutes": 3, "attempt": 1}, "[status backlog, stage in_review] Ticket ci: ci pass, 0 min ago"},
		{"fix_round", map[string]any{"round": 2, "reason": "review"}, "[status backlog, stage building] Ticket fix_round: fix_round 2, 0 min ago"},
		{"merge_queued", map[string]any{"pr_number": 7}, "[status backlog, stage in_merge_queue] Ticket merge_queued: merge_queued #7, 0 min ago"},
		{"merge_dropped", map[string]any{"reason": "flaky"}, "[status backlog, stage building] Ticket merge_dropped: merge_dropped flaky, 0 min ago"},
		{"merged", map[string]any{"pr_number": 7, "commit_sha": "abc1234"}, "[status backlog, stage merged] Ticket merged: merged #7, 0 min ago; not deployed"},
		{"deployed", map[string]any{"deploy_id": "d-1"}, "[status backlog, stage deployed] Ticket deployed: deployed d-1, 0 min ago"},
		// A flaky test is an observation and moves nothing.
		{"flaky_test", map[string]any{"test": "TestSometimes"}, "[status backlog] Ticket flaky_test: no milestone yet"},
	}
	var ids []string
	for _, c := range cases {
		ticket := f.ticket(t, "Ticket "+c.eventType, nil)
		ids = append(ids, ticket.DisplayID)
		f.setTickets(t, wave.DisplayID, "plan", ids...)
		f.event(t, ticket.DisplayID, c.eventType, c.data)
	}
	// A ticket with an open decision about it is waiting on the owner, and
	// one that is claimed with nothing reported is being built.
	asked := f.ticket(t, "Ticket with a question", nil)
	claimed := f.ticket(t, "Ticket claimed", map[string]any{"status": "ready"})
	f.setTickets(t, wave.DisplayID, "plan", append(ids, asked.DisplayID, claimed.DisplayID)...)
	f.event(t, asked.DisplayID, "merge_queued", map[string]any{"pr_number": 8})
	f.ts.ask(f.project, map[string]any{"key": "MQ-1", "question": "Merge it?", "ticket_id": asked.DisplayID})
	f.do(http.MethodPost, "/tickets/"+claimed.DisplayID+"/claim", map[string]any{"agent_id": "impl-1"}).expectStatus(t, http.StatusOK)

	lanes := section(f.briefing(t), "Lanes")
	for i, c := range cases {
		wantLines(t, lanes, "- "+ids[i]+" "+c.want)
	}
	wantLines(t, lanes,
		"- "+asked.DisplayID+" [status backlog, stage waiting_on_owner] Ticket with a question: merge_queued #8, 0 min ago",
		"- "+claimed.DisplayID+" [status in_progress, stage building] Ticket claimed: no milestone yet")

	// The stage in the briefing is the stage the ticket's own read gives.
	for _, id := range append(ids, asked.DisplayID, claimed.DisplayID) {
		var ticket struct {
			Status string `json:"status"`
			Stage  string `json:"stage"`
		}
		f.do(http.MethodGet, "/tickets/"+id, nil).expectStatus(t, http.StatusOK).decodeData(t, &ticket)
		state := "status " + ticket.Status
		if ticket.Stage != "" {
			state += ", stage " + ticket.Stage
		}
		if !strings.Contains(lanes, "- "+id+" ["+state+"] ") {
			t.Errorf("%s is [%s] by its own read, and the briefing differs:\n%s", id, state, lanes)
		}
	}
}

// TestIgniteWithoutActiveLanesIsUnchanged is HDN-15 ac-2: a project with no
// active lane gets the briefing of a project that has never had a lane, byte
// for byte.
func TestIgniteWithoutActiveLanesIsUnchanged(t *testing.T) {
	f := newLaneFixture(t)
	f.ticket(t, "Ready work", map[string]any{"status": "ready"})
	inWave := f.ticket(t, "More ready work", map[string]any{"status": "ready", "priority": "high"})
	f.do(http.MethodPost, "/memories", map[string]any{"body": "A note"}).expectStatus(t, http.StatusCreated)

	before := f.briefing(t)
	if strings.Contains(before, "Lanes") || strings.Contains(before, "decisions") {
		t.Fatalf("the briefing of a project without lanes or decisions mentions them:\n%s", before)
	}

	// Lanes in every status but active and at_gate, with waves, tickets and
	// a run. (A lane at its gate is shown: TestIgniteLaneAtItsGate.)
	planned := f.lane(t, "Planned")
	wave := f.wave(t, planned.DisplayID, "W")
	f.setTickets(t, wave.DisplayID, "plan", inWave.DisplayID)
	f.run(t, map[string]any{"lane": planned.DisplayID, "ticket": inWave.DisplayID})
	closed := f.lane(t, "Closed")
	f.moveLane(t, closed.DisplayID, "active")
	f.moveLane(t, closed.DisplayID, "closed")
	abandoned := f.lane(t, "Abandoned")
	f.moveLane(t, abandoned.DisplayID, "abandoned")

	if after := f.briefing(t); after != before {
		t.Errorf("the briefing changed though no lane is active:\n%s\n\nbefore:\n%s", after, before)
	}

	// The section appears when a lane becomes active and goes when it closes.
	f.moveLane(t, planned.DisplayID, "active")
	if section(f.briefing(t), "Lanes") == "" {
		t.Error("an active lane is not in the briefing")
	}
	// A wave is not cancelled, nor a lane abandoned, over a run that has not
	// ended.
	refusedWith(t, f.do(http.MethodPost, "/waves/"+wave.DisplayID+"/transition", map[string]any{"status": "cancelled", "reason": "Dropped"}),
		"cannot be cancelled while it has runs that have not ended", "end each run with POST /runs/{id}/end first")
	f.exec(t, `UPDATE agent_runs SET status = 'abandoned', ended_at = NOW() WHERE lane_id = $1 AND status = 'running'`, planned.ID)
	f.moveWave(t, wave.DisplayID, "cancelled")
	f.moveLane(t, planned.DisplayID, "abandoned")
	if after := f.briefing(t); after != before {
		t.Errorf("the briefing did not return to what it was:\n%s\n\nbefore:\n%s", after, before)
	}
}

// TestIgniteLanesSectionIsCompact is HDN-15 ac-3: a lane with three waves
// and six running runs takes fewer than 40 lines, and a wave or a lane with
// more than the section shows is cut with a pointer to the rest.
func TestIgniteLanesSectionIsCompact(t *testing.T) {
	f := newLaneFixture(t)
	var lane laneView
	f.do(http.MethodPost, "/lanes", map[string]any{"name": "Busy lane", "goal": "Stay readable."}).
		expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	waves := []waveView{f.wave(t, lane.DisplayID, "One"), f.wave(t, lane.DisplayID, "Two"), f.wave(t, lane.DisplayID, "Three")}
	var current []string
	for i, w := range waves {
		var ids []string
		for n := 0; n < 6; n++ {
			ids = append(ids, f.ticket(t, fmt.Sprintf("Ticket %d of wave %d", n+1, i+1), nil).DisplayID)
		}
		f.setTickets(t, w.DisplayID, "plan", ids...)
		if i == 1 {
			current = ids
		}
	}
	f.moveLane(t, lane.DisplayID, "active")
	f.finishWave(t, waves[0].DisplayID)
	for _, status := range []string{"active", "merged", "closed"} {
		f.moveWave(t, waves[0].DisplayID, status)
	}
	// The closed wave's tickets were reopened: unfinished work it left behind.
	f.exec(t, `UPDATE tickets SET status = 'backlog' WHERE id IN (SELECT ticket_id FROM wave_tickets WHERE wave_id = $1)`, waves[0].ID)
	f.moveWave(t, waves[1].DisplayID, "active")
	for _, ticket := range current {
		f.event(t, ticket, "pr_opened", map[string]any{"pr_number": 9, "pr_url": "https://example.com/pr/9"})
		f.run(t, map[string]any{"model": "model-a", "wave": waves[1].DisplayID, "ticket": ticket})
	}
	f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/next", map[string]any{"next": "Review wave two."}).expectStatus(t, http.StatusOK)
	f.ts.ask(f.project, map[string]any{"key": "BL-1", "question": "Deploy on Friday?", "lane_id": lane.DisplayID})

	lanes := section(f.briefing(t), "Lanes")
	lines := strings.Split(lanes, "\n")
	// Heading, lane, coordinator, goal, waves, current wave and 6 tickets,
	// the other waves' unfinished tickets (a heading and two waves), running
	// and 6 runs, next, decisions, two lines of the lane's addresses, the
	// nine lines of the write calls, the tickets' addresses, the footer.
	if len(lines) != 37 {
		t.Errorf("the Lanes section has %d lines, want 37:\n%s", len(lines), lanes)
	}
	if len(lines) >= 40 {
		t.Errorf("the Lanes section has %d lines, want fewer than 40", len(lines))
	}
	for _, line := range lines {
		// The longest are the lines of addresses, each written whole, and of
		// those the milestone event's, which names every type's data fields.
		if len(line) > 680 {
			t.Errorf("a line of %d characters: %s", len(line), line)
		}
	}

	// Past the limits the section stops growing.
	var ids []string
	for n := 0; n < 15; n++ {
		ids = append(ids, f.ticket(t, strings.Repeat("A long title ", 14), nil).DisplayID)
	}
	f.setTickets(t, waves[1].DisplayID, "more", ids...)
	for n := 0; n < 6; n++ {
		f.run(t, map[string]any{"lane": lane.DisplayID})
	}
	lanes = section(f.briefing(t), "Lanes")
	wantLines(t, lanes,
		"Wave "+waves[1].DisplayID+` "Two", active. 15 tickets, in order:`,
		"(3 more: GET "+f.base+"/lanes/"+lane.DisplayID+")",
		runsHeading(12, 3),
		"(2 more: GET "+f.base+"/runs?status=running&lane="+lane.DisplayID+")",
	)
	// 12 tickets and 10 runs, each with its pointer to the rest, and the 25
	// lines a lane has whatever its size.
	if n := len(strings.Split(lanes, "\n")); n != 49 {
		t.Errorf("the Lanes section of an oversized lane has %d lines, want 49:\n%s", n, lanes)
	}
	if !strings.Contains(lanes, " [status backlog] "+strings.Repeat("A long title ", 12)+"A lo...: no milestone yet\n") {
		t.Errorf("a long title is not cut:\n%s", lanes)
	}
}
