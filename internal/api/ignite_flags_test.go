package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// These tests are HDN-32 for the briefing: a stale lane and an overdue run
// are flagged, each on both sides of its threshold; a lane at its gate is in
// the Lanes section, compactly; a rejected gate leads its lane with what the
// owner asked for; and a wave's count of deployed tickets says which deploy
// it reflects when that is not the last one.

// lineStarting returns the first line of text that starts with prefix.
func lineStarting(t *testing.T, text, prefix string) string {
	t.Helper()
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	t.Fatalf("no line starting %q in:\n%s", prefix, text)
	return ""
}

// TestIgniteFlagsStaleLane: the heading of the section and of the lane say
// STALE once the lane is past the project's lane_stale_minutes, with what to
// do, and nothing of it before.
func TestIgniteFlagsStaleLane(t *testing.T) {
	r := newResumeLane(t)
	lane := r.lane.DisplayID
	age := func(minutes int) string {
		t.Helper()
		r.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - $2 * INTERVAL '1 minute' + INTERVAL '5 seconds' WHERE id = $1`, r.lane.ID, minutes)
		return r.briefingFor(t, "fresh-1")
	}

	fresh := age(30)
	wantLines(t, fresh, "## Lanes (1 active)", "### "+lane+" Phase two (active)")
	if strings.Contains(fresh, "STALE") || strings.Contains(fresh, "OVERDUE") {
		t.Errorf("a lane inside its threshold is flagged:\n%s", section(fresh, "Lanes"))
	}

	stale := age(31)
	wantLines(t, stale, "## Lanes (1 active; 1 STALE)", "### "+lane+" Phase two (active, STALE)")
	coordinator := lineStarting(t, stale, "Coordinator: ")
	if !strings.HasSuffix(coordinator, "you asked as fresh-1. "+r.staleElsewhere(lane)) {
		t.Errorf("the stale lane's coordinator line: %s", coordinator)
	}
	// Its own coordinator is told too, and that a write clears it.
	if own := lineStarting(t, r.briefingFor(t, "coord-1"), "Coordinator: "); !strings.Contains(own, "(you)") || !strings.Contains(own, "STALE: no write for over 30 min") ||
		!strings.HasSuffix(own, "This lane is yours to carry on.") {
		t.Errorf("the stale lane, asked by its coordinator: %s", own)
	}
	// A write clears it.
	r.do(http.MethodPost, "/lanes/"+lane+"/heartbeat", nil).expectStatus(t, http.StatusOK)
	if got := r.briefingFor(t, "fresh-1"); strings.Contains(got, "STALE") {
		t.Errorf("after a heartbeat the lane is still flagged:\n%s", section(got, "Lanes"))
	}
}

// TestIgniteFlagsOverdueRuns: a run past its role's run_overdue_minutes says
// by how much on its line, between how long it has run and its last sign,
// and is counted over the runs and in the section's heading; a run inside
// its threshold has none of that.
func TestIgniteFlagsOverdueRuns(t *testing.T) {
	r := newResumeLane(t)
	lane := r.lane.DisplayID
	slow := r.startRun(t, map[string]any{"role": "reviewer", "model": "model-b", "label": "rev-1", "ticket": r.ready.DisplayID})
	quick := r.startRun(t, map[string]any{"role": "implementer", "model": "model-a", "lane": lane})
	age := func(minutes int) string {
		t.Helper()
		r.ageRun(t, slow.ID, minutes)
		r.exec(t, `UPDATE agent_runs SET started_at = started_at + INTERVAL '5 seconds', created_at = clock_timestamp() WHERE id = $1`, slow.ID)
		// The test's own writes are not the lane's.
		r.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() WHERE id = $1`, r.lane.ID)
		return r.briefingFor(t, "fresh-1")
	}

	// A reviewer is due within 45 minutes.
	inside := age(45)
	wantLines(t, inside, "## Lanes (1 active)", runsHeading(2, 3))
	if strings.Contains(inside, "OVERDUE") || strings.Contains(inside, "STALE") {
		t.Errorf("a run inside its threshold is flagged:\n%s", section(inside, "Lanes"))
	}

	past := age(56)
	lanes := section(past, "Lanes")
	wantLines(t, lanes,
		"## Lanes (1 active; 1 run OVERDUE)",
		"Running: 2 runs, 1 OVERDUE (agent cap 3). Last sign is the newest the server has of a run: an event carrying its id, "+
			"an entry in its ticket's log since it started (anyone's), or an update of the run. "+
			"An OVERDUE run has run longer than the project allows its role (run_overdue_minutes): "+
			"its last sign says whether it is still at work, and one whose agent is gone is ended as abandoned (End a run, below).",
		"- reviewer, model-b, "+r.ready.DisplayID+", running 55 min (rev-1), OVERDUE by 10 min (a run of role reviewer is due within 45 min), "+
			"last sign 0 min ago: ticket log entry (progress), run "+slow.ID,
		"- implementer, model-a, no ticket, running 0 min, no sign since it started, run "+quick.ID,
	)
	// Its ticket's line says so too.
	if line := lineStarting(t, lanes, "- "+r.ready.DisplayID+" ["); !strings.Contains(line, "reviewer (rev-1), 55 min, OVERDUE by 10 min") {
		t.Errorf("the overdue run's ticket: %s", line)
	}

	// The project's own threshold decides.
	r.do(http.MethodPatch, "", map[string]any{"settings": map[string]any{"run_overdue_minutes": map[string]any{"reviewer": 20, "implementer": 5}}}).
		expectStatus(t, http.StatusOK)
	r.ageRun(t, quick.ID, 7)
	wantLines(t, section(age(56), "Lanes"),
		"## Lanes (1 active; 2 runs OVERDUE)",
		"- reviewer, model-b, "+r.ready.DisplayID+", running 55 min (rev-1), OVERDUE by 35 min (a run of role reviewer is due within 20 min), "+
			"last sign 0 min ago: ticket log entry (progress), run "+slow.ID,
		"- implementer, model-a, no ticket, running 7 min, OVERDUE by 2 min (a run of role implementer is due within 5 min), no sign since it started, run "+quick.ID)

	// Stale and overdue together, each counted.
	r.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '2 hours' WHERE id = $1`, r.lane.ID)
	both := r.briefingFor(t, "fresh-1")
	wantLines(t, both, "## Lanes (1 active; 1 STALE, 2 runs OVERDUE)", "### "+lane+" Phase two (active, STALE)")
	t.Logf("a stale lane with overdue runs:\n%s", section(both, "Lanes"))
}

// TestIgniteLaneAtItsGate: a lane whose gate is submitted is in the Lanes
// section with its goal, its next line, what the gate waits for and that
// there is nothing to do but wait or withdraw, and without its waves ticket
// by ticket. Every address it prints works, and the call that takes the
// submission back returns the lane to active.
func TestIgniteLaneAtItsGate(t *testing.T) {
	f := newLaneFixture(t)
	owner := f.ts.newOwnerKey(f.project, unique("owner"))
	f.ticket(t, "Ready work", map[string]any{"status": "ready"})
	without := f.briefing(t)

	var lane laneView
	f.do(http.MethodPost, "/lanes", map[string]any{"name": "Rate limits", "goal": "Limits per account,\nlive in production.", "coordinator": "coord-1"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	first, second, dropped := f.wave(t, lane.DisplayID, "One"), f.wave(t, lane.DisplayID, "Two"), f.wave(t, lane.DisplayID, "Dropped")
	work := f.ticket(t, "Limit per account", map[string]any{"status": "ready"})
	f.setTickets(t, first.DisplayID, "plan", work.DisplayID)
	f.moveLane(t, lane.DisplayID, "active")
	f.closeWave(t, first.DisplayID)
	f.closeWave(t, second.DisplayID)
	f.moveWave(t, dropped.DisplayID, "cancelled")
	gate := f.gate(t, lane.ID, "Rate limits\nare ready")
	f.patchItem(t, f.item(t, gate.ID, map[string]any{"text": "Load test"}).ID, map[string]any{"state": "done"})
	f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/next", map[string]any{"next": "Wait for the owner at the gate."}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/gates/"+gate.ID+"/submit", map[string]any{"evidence": "e", "agent_id": "coord-1"}).expectStatus(t, http.StatusOK)
	f.exec(t, `UPDATE gates SET submitted_at = $1 WHERE id = $2`, time.Now().Add(-3*time.Hour-10*time.Minute), gate.ID)
	f.exec(t, `UPDATE lanes SET next_updated_at = $1, last_heartbeat_at = $1 WHERE id = $2`, time.Now().Add(-4*time.Hour-10*time.Minute), lane.ID)

	laneAddr, gateAddr := f.base+"/lanes/"+lane.DisplayID, f.base+"/gates/"+gate.DisplayID
	briefing := f.briefing(t)
	lanes := section(briefing, "Lanes")
	want := strings.Join([]string{
		"## Lanes (0 active, 1 at the gate)",
		"### " + lane.DisplayID + " Rate limits (at_gate)",
		"Goal: Limits per account, live in production.",
		"Next: Wait for the owner at the gate. (said 4h ago)",
		"At its gate: " + gate.DisplayID + ` "Rate limits are ready" waits for the owner's decision, submitted by coord-1 3h ago, round 1, 0 open items ` +
			"(coordinator coord-1; waves: 2 closed, 1 cancelled).",
		"Nothing is to be done on this lane but wait: the owner approves, which closes it, or rejects, which returns it to active with notes. " +
			"To change what was submitted, take it back first: POST " + gateAddr + `/withdraw {"reason":"..."} (hadron gate withdraw ` + gate.DisplayID + " --reason=...). " +
			"Read the gate: GET " + gateAddr + " (hadron gate show " + gate.DisplayID + "); the lane: GET " + laneAddr + " (hadron lane show " + lane.DisplayID + ").",
	}, "\n")
	if lanes != want {
		t.Errorf("the Lanes section:\n%s\n\nwant:\n%s", lanes, want)
	}
	t.Logf("a lane at its gate:\n%s", lanes)
	// A lane at its gate is never stale, however long it waits.
	if strings.Contains(lanes, "STALE") {
		t.Errorf("a lane at its gate is flagged stale:\n%s", lanes)
	}
	// The gate is still listed for the owner, and the rest of the briefing is
	// that of a project with no active lane: nothing here is work to pick up
	// through a lane.
	if awaiting := section(briefing, "Gates awaiting the owner"); !strings.Contains(awaiting, "- "+gate.DisplayID+" (lane "+lane.DisplayID+")") {
		t.Errorf("the gate is not awaiting the owner:\n%s", awaiting)
	}
	for _, heading := range []string{"Ready now", "Workflow reminders"} {
		if got, was := section(briefing, heading), section(without, heading); got != was {
			t.Errorf("%s changed though no lane is active:\n%s\n\nwas:\n%s", heading, got, was)
		}
	}

	// Every address works as printed: the reads, then the withdrawal.
	for _, m := range briefingAddress.FindAllStringSubmatch(lanes, -1) {
		if address := strings.TrimRight(m[2], ".,;:"); m[1] == http.MethodGet {
			f.ts.do(m[1], address, f.project.APIKey, nil).expectStatus(t, http.StatusOK)
		}
	}
	calls := printedWriteCalls(t, lanes)
	if len(calls) != 1 || calls[0].address != gateAddr+"/withdraw" {
		t.Fatalf("the write calls of a lane at its gate: %+v", calls)
	}
	f.send(t, calls[0], strings.NewReplacer())
	if got := f.getLane(t, lane.DisplayID).Status; got != "active" {
		t.Errorf("after the printed withdrawal the lane is %s", got)
	}
	back := section(f.briefing(t), "Lanes")
	wantLines(t, back, "## Lanes (1 active)", "### "+lane.DisplayID+" Rate limits (active)")
	if strings.Contains(back, "At its gate") {
		t.Errorf("a withdrawn gate still shows its lane at the gate:\n%s", back)
	}

	// Beside an active lane the heading counts both, and the write calls are
	// printed once, after the lanes.
	f.submit(t, gate.ID, "e")
	other := f.activeLane(t, "Still building")
	both := section(f.briefing(t), "Lanes")
	wantLines(t, both, "## Lanes (1 active, 1 at the gate)", "### "+other.DisplayID+" Still building (active)", "### "+lane.DisplayID+" Rate limits (at_gate)")
	if at, calls := strings.Index(both, "\nAt its gate: "), strings.Index(both, "\nWrite calls "); at < 0 || calls < at || strings.Count(both, "\nWrite calls ") != 1 {
		t.Errorf("the lane at its gate and the write calls, at %d and %d:\n%s", at, calls, both)
	}

	// Rejected, the lane is active again and what the owner asked for leads
	// it: before its goal, and in its heading.
	f.decide(owner, gate.ID, map[string]any{"decision": "reject", "notes": "Limit the\nburst too."}).expectStatus(t, http.StatusOK)
	rejected := strings.Split(section(f.briefing(t), "Lanes"), "\n")
	at := -1
	for i, line := range rejected {
		if line == "### "+lane.DisplayID+" Rate limits (active, gate REJECTED)" {
			at = i
		}
	}
	if at < 0 || !strings.HasPrefix(rejected[at+1], "Coordinator: ") ||
		!strings.HasPrefix(rejected[at+2], "GATE REJECTED: "+gate.DisplayID+", by ") || !strings.HasSuffix(rejected[at+2], " 0 min ago (round 1). The owner asks: Limit the burst too.") ||
		!strings.HasPrefix(rejected[at+3], "Do what the notes ask, then submit the same gate again: GET "+gateAddr+" ") ||
		rejected[at+4] != "Goal: Limits per account, live in production." {
		t.Errorf("the lane of a rejected gate:\n%s", strings.Join(rejected, "\n"))
	}
	if n := strings.Count(strings.Join(rejected, "\n"), "GATE REJECTED"); n != 1 {
		t.Errorf("the rejection is printed %d times", n)
	}

	// A lane moved to at_gate by hand has no gate submitted, and says so and
	// how it returns to active; that call works as printed.
	byHand := f.lane(t, "Moved by hand")
	f.moveLane(t, byHand.DisplayID, "active")
	f.moveLane(t, byHand.DisplayID, "at_gate")
	handAddr := f.base + "/lanes/" + byHand.DisplayID
	lanes = section(f.briefing(t), "Lanes")
	wantLines(t, lanes,
		"### "+byHand.DisplayID+" Moved by hand (at_gate)",
		"Next: not set",
		"At its gate with no gate submitted: the lane was moved to at_gate by hand, so nothing here waits on the owner (no coordinator named; no waves). "+
			"It takes no new wave or run as it is; to work on it, return it to active: POST "+handAddr+`/transition {"status":"active"}. `+
			"Read the lane: GET "+handAddr+" (hadron lane show "+byHand.DisplayID+").")
	for _, call := range printedWriteCalls(t, lanes) {
		if call.address == handAddr+"/transition" {
			f.send(t, call, strings.NewReplacer())
		}
	}
	if got := f.getLane(t, byHand.DisplayID).Status; got != "active" {
		t.Errorf("after the printed transition the lane moved by hand is %s", got)
	}
}

// TestIgniteDeployCountAgainstTheRecord: a wave counts the tickets that carry
// a deployed event in the same words whether or not it has a deploy record,
// and when the last deploy on record is not the one those events came from
// (a redeploy that is running, failed or was rolled back) it says which
// deploy the count reflects, so the wave and Last deploys do not contradict
// each other.
func TestIgniteDeployCountAgainstTheRecord(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.activeLane(t, "Deploys")
	wave := f.wave(t, lane.DisplayID, "One")
	ticket := f.ticket(t, "Shipped", map[string]any{"status": "ready"})
	f.setTickets(t, wave.DisplayID, "plan", ticket.DisplayID)
	f.moveWave(t, wave.DisplayID, "active")
	f.event(t, ticket.DisplayID, "pr_opened", map[string]any{"pr_number": 12, "pr_url": "https://example.com/pr/12"})
	f.event(t, ticket.DisplayID, "merged", map[string]any{"pr_number": 12, "commit_sha": "abc1234"})
	f.moveWave(t, wave.DisplayID, "merged")
	waves := func() string {
		t.Helper()
		line := lineStarting(t, section(f.briefing(t), "Lanes"), "Waves: ")
		return strings.TrimPrefix(line, "Waves: "+wave.DisplayID+" ")
	}
	start := func(version string) {
		t.Helper()
		f.do(http.MethodPost, "/waves/"+wave.DisplayID+"/deploys", map[string]any{"environment": "production", "version": version}).expectStatus(t, http.StatusCreated)
	}
	finish := func(status string) {
		t.Helper()
		f.do(http.MethodPost, "/deploys/"+wave.DisplayID+"/finish", map[string]any{"status": status, "notes": "as " + status}).expectStatus(t, http.StatusOK)
	}
	check := func(when, want string) {
		t.Helper()
		if got := waves(); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", when, got, want)
		}
	}

	check("merged, never deployed", "merged, 0/1 done, 0 of 1 merged ticket carries a deployed event")
	// A first deploy that fails wrote no event, and the wave says why its
	// count is 0.
	start("v1")
	check("the first deploy running", "merged, 0/1 done, 0 of 1 merged ticket carries a deployed event (the last deploy is still running: see Last deploys)")
	finish("failed")
	check("the first deploy failed", "merged, 0/1 done, 0 of 1 merged ticket carries a deployed event (the last deploy FAILED: see Last deploys)")
	// One that succeeds: the count is the last deploy's, and nothing is added.
	start("v2")
	finish("succeeded")
	check("deployed", "deployed, 0/1 done, 1 of 1 merged ticket carries a deployed event")
	// A redeploy: while it runs, and after it fails, the event is the earlier
	// deploy's and the wave says so.
	start("v3")
	check("a redeploy running", "deployed, 0/1 done, 1 of 1 merged ticket carries a deployed event "+
		"(by an earlier deploy, last deployed v2 to production, 0 min ago; the last deploy is still running and is not what this counts: see Last deploys)")
	finish("failed")
	check("a redeploy failed", "deployed, 0/1 done, 1 of 1 merged ticket carries a deployed event "+
		"(by an earlier deploy, last deployed v2 to production, 0 min ago; the last deploy FAILED and is not what this counts: see Last deploys)")
	wantLines(t, section(f.briefing(t), "Lanes"),
		"Last deploys (open waves, and waves closed in the last 24h): "+wave.DisplayID+" v3 to production FAILED 0 min ago (wave still deployed): as failed",
		// The merged ticket names its pull request by number once its
		// milestone no longer does.
		"- "+ticket.DisplayID+" [status ready, stage deployed] Shipped: deployed v2 to production, 0 min ago; PR #12")
	// A redeploy that succeeds is what the count reflects again; rolled back
	// afterwards, its events stay and the wave says what became of it.
	start("v4")
	finish("succeeded")
	check("redeployed", "deployed, 0/1 done, 1 of 1 merged ticket carries a deployed event")
	var last []deployView
	f.do(http.MethodGet, "/waves/"+wave.DisplayID+"/deploys", nil).expectStatus(t, http.StatusOK).decodeItems(t, &last)
	f.do(http.MethodPost, "/deploys/"+last[0].ID+"/finish", map[string]any{"status": "rolled_back", "notes": "Error rate doubled"}).expectStatus(t, http.StatusOK)
	check("rolled back", "deployed, 0/1 done, 1 of 1 merged ticket carries a deployed event (by the last deploy, which was ROLLED BACK: see Last deploys)")
}
