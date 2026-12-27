package api_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// The tests of HDN-98: a lane's and a wave's transitions are tied to the
// work. Each rule has its refusal, which names what is in the way, and the
// path that is allowed once that is dealt with.

func (f *laneFixture) transitionWave(wave string, body map[string]any) *apiResponse {
	return f.do(http.MethodPost, "/waves/"+wave+"/transition", body)
}

func (f *laneFixture) transitionLane(lane string, body map[string]any) *apiResponse {
	return f.do(http.MethodPost, "/lanes/"+lane+"/transition", body)
}

func (f *laneFixture) endRun(t *testing.T, run string) {
	t.Helper()
	f.do(http.MethodPost, "/runs/"+run+"/end", map[string]any{"status": "succeeded"}).expectStatus(t, http.StatusOK)
}

func (f *laneFixture) answer(t *testing.T, key string) {
	t.Helper()
	f.do(http.MethodPost, "/decisions/"+key+"/answer", map[string]any{"chosen": "yes", "decided_by": "owner"}).expectStatus(t, http.StatusOK)
}

// LT-1: a wave starts only in an active lane.
func TestWaveStartsOnlyInAnActiveLane(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Not started")
	wave := f.wave(t, lane.DisplayID, "first")
	start := func() *apiResponse { return f.transitionWave(wave.DisplayID, map[string]any{"status": "active"}) }

	refusedWith(t, start(), "wave "+wave.DisplayID+" cannot start while its lane "+lane.DisplayID+" is planned",
		"POST /lanes/"+lane.DisplayID+`/transition {"status":"active"}`, "hadron lane start "+lane.DisplayID)
	if got := f.getWave(t, wave).Status; got != "planned" {
		t.Errorf("the refused wave is %s", got)
	}
	// A planned wave is cancelled in a planned lane all the same.
	spare := f.wave(t, lane.DisplayID, "spare")
	f.moveWave(t, spare.DisplayID, "cancelled")

	f.moveLane(t, lane.DisplayID, "active")
	start().expectStatus(t, http.StatusOK)

	// A lane that waits at its gate starts no wave.
	waiting := f.wave(t, lane.DisplayID, "second")
	f.exec(t, `UPDATE lanes SET status = 'at_gate' WHERE id = $1`, lane.ID)
	refusedWith(t, f.transitionWave(waiting.DisplayID, map[string]any{"status": "active"}),
		"cannot start while its lane "+lane.DisplayID+" is at_gate")

	// A wave left planned in a lane that closed, as the earlier rules let
	// one be: it does not start, and it is cancelled with a reason.
	f.exec(t, `UPDATE lanes SET status = 'closed' WHERE id = $1`, lane.ID)
	refusedWith(t, f.transitionWave(waiting.DisplayID, map[string]any{"status": "active"}),
		"its lane "+lane.DisplayID+" is closed", "cancel the wave with a reason")
	f.moveWave(t, waiting.DisplayID, "cancelled")
}

// LT-2: a wave is marked merged only when each ticket that is not cancelled
// is done or has a merged event; deployed by hand asks the same.
func TestWaveMergedNeedsEveryTicketLanded(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.startedLane(t, "Landing")
	wave := f.wave(t, lane.DisplayID, "first")
	withEvent := f.ticket(t, "Has its merged event", map[string]any{"status": "ready"})
	done := f.ticket(t, "Done without an event", nil)
	cancelled := f.ticket(t, "Cancelled", nil)
	open := f.ticket(t, "Still being built", map[string]any{"status": "ready"})
	late := f.ticket(t, "Will not land here", nil)
	f.setTickets(t, wave.DisplayID, "plan", withEvent.DisplayID, done.DisplayID, cancelled.DisplayID, open.DisplayID, late.DisplayID)
	f.moveWave(t, wave.DisplayID, "active")
	f.landed(t, withEvent.DisplayID)
	f.markDone(t, done.ID)
	f.do(http.MethodPost, "/tickets/"+cancelled.DisplayID+"/transition", map[string]any{"status": "cancelled", "reason": "dropped"}).expectStatus(t, http.StatusOK)

	merge := func() *apiResponse {
		return f.transitionWave(wave.DisplayID, map[string]any{"status": "merged", "reason": "all on main"})
	}
	refusedWith(t, merge(),
		"wave "+wave.DisplayID+" cannot be marked merged while it has tickets that are not cancelled and have no merged event: "+
			open.DisplayID+" (ready), "+late.DisplayID+" (backlog);",
		"post each ticket's merged event", "PUT /waves/"+wave.DisplayID+"/tickets")
	if got := f.getWave(t, wave).Status; got != "active" {
		t.Errorf("the refused wave is %s", got)
	}

	// One lands, the other is taken out of the wave with a reason.
	f.landed(t, open.DisplayID)
	msg := merge().errorMessage(t)
	if strings.Contains(msg, open.DisplayID+" ") || !strings.Contains(msg, late.DisplayID+" (backlog)") {
		t.Errorf("with one ticket left: %q", msg)
	}
	f.setTickets(t, wave.DisplayID, "moved to the next lane", withEvent.DisplayID, done.DisplayID, cancelled.DisplayID, open.DisplayID)
	merge().expectStatus(t, http.StatusOK)

	// Deployed by hand, for a project that keeps no deploy records.
	f.transitionWave(wave.DisplayID, map[string]any{"status": "deployed"}).expectStatus(t, http.StatusOK)

	// Closed: every ticket is done or cancelled.
	refusedWith(t, f.transitionWave(wave.DisplayID, map[string]any{"status": "closed"}),
		"wave "+wave.DisplayID+" cannot be closed while it has tickets that are neither done nor cancelled: "+
			withEvent.DisplayID+" (ready), "+open.DisplayID+" (ready);", "POST /tickets/bulk/close")
	f.markDone(t, withEvent.ID, open.ID)
	f.moveWave(t, wave.DisplayID, "closed")

	// An empty wave has nothing to wait for.
	empty := f.wave(t, lane.DisplayID, "empty")
	for _, status := range []string{"active", "merged", "closed"} {
		f.moveWave(t, empty.DisplayID, status)
	}
}

// A wave merged before LT-2 may hold a ticket that never landed: it is read,
// it is not marked deployed or closed over that ticket, and moving the
// ticket out lets it on.
func TestWaveMergedUnderTheEarlierRules(t *testing.T) {
	f, made := newDeployFixture(t, "Landed", "Never landed")
	wave := f.wave.DisplayID
	f.landed(t, made[0].DisplayID)
	f.forceWave(t, wave, "merged")

	if got := f.getWave(t, f.wave).Status; got != "merged" {
		t.Fatalf("the wave reads as %s", got)
	}
	refusedWith(t, f.transitionWave(wave, map[string]any{"status": "deployed"}),
		"cannot be marked deployed while it has tickets that are not cancelled and have no merged event: "+made[1].DisplayID)
	refusedWith(t, f.transitionWave(wave, map[string]any{"status": "closed"}), "neither done nor cancelled: "+made[0].DisplayID+" (backlog), "+made[1].DisplayID+" (backlog)")

	// Deployed by hand is refused while a deploy of the wave runs, and when
	// the wave has deploy records of which none succeeded.
	f.setTickets(t, wave, "did not land", made[0].DisplayID)
	d := f.start(t, map[string]any{"environment": "production"})
	refusedWith(t, f.transitionWave(wave, map[string]any{"status": "deployed"}),
		"cannot be marked deployed while it has deploys that are still running: "+d.ID, "POST /deploys/{id}/finish")
	f.finish(t, d.ID, map[string]any{"status": "failed", "notes": "timed out"})
	refusedWith(t, f.transitionWave(wave, map[string]any{"status": "deployed"}),
		"cannot be marked deployed by hand: it has deploy records and none succeeded", d.ID, "POST /waves/"+wave+"/deploys")
	// Closing is not held up by a failed deploy.
	f.markDone(t, made[0].ID)
	f.moveWave(t, wave, "closed")
}

// LT-4: cancelling a wave needs a reason, and no run of the wave running.
func TestWaveCancelNeedsAReason(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.startedLane(t, "Cancelling")
	wave := f.wave(t, lane.DisplayID, "first")
	ticket := f.ticket(t, "In the wave", map[string]any{"status": "ready"})
	f.setTickets(t, wave.DisplayID, "plan", ticket.DisplayID)
	f.moveWave(t, wave.DisplayID, "active")

	for _, body := range []map[string]any{{"status": "cancelled"}, {"status": "cancelled", "reason": "  "}} {
		refusedWith(t, f.transitionWave(wave.DisplayID, body), "reason: ")
	}
	run := f.startRun(t, map[string]any{"ticket": ticket.DisplayID, "label": "builder"})
	refusedWith(t, f.transitionWave(wave.DisplayID, map[string]any{"status": "cancelled", "reason": "not needed"}),
		"wave "+wave.DisplayID+" cannot be cancelled while it has runs that have not ended: "+run.ID+" (implementer, "+ticket.DisplayID+", builder)",
		"end each run with POST /runs/{id}/end first")
	if got := f.getWave(t, wave).Status; got != "active" {
		t.Errorf("the refused wave is %s", got)
	}
	f.endRun(t, run.ID)
	f.transitionWave(wave.DisplayID, map[string]any{"status": "cancelled", "reason": "not needed"}).expectStatus(t, http.StatusOK)

	log := f.log(t, lane.DisplayID, "kind=status")
	if len(log) == 0 || log[0].Reason != "not needed" || !strings.Contains(log[0].Message, "cancelled") {
		t.Errorf("the cancellation in the lane log = %+v", log)
	}
}

// LT-3: a lane does not close while a run of it runs or a decision about it
// or one of its tickets is open. Each is named.
func TestLaneCloseNeedsNothingOpen(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.startedLane(t, "Closing")
	wave := f.wave(t, lane.DisplayID, "first")
	dropped := f.wave(t, lane.DisplayID, "dropped")
	ticket := f.ticket(t, "Built here", nil)
	elsewhere := f.ticket(t, "Planned, then dropped", nil)
	f.setTickets(t, wave.DisplayID, "plan", ticket.DisplayID)
	f.setTickets(t, dropped.DisplayID, "plan", elsewhere.DisplayID)
	f.markDone(t, ticket.ID)
	for _, status := range []string{"active", "merged"} {
		f.moveWave(t, wave.DisplayID, status)
	}
	closeLane := func() *apiResponse {
		return f.transitionLane(lane.DisplayID, map[string]any{"status": "closed", "reason": "shipped"})
	}

	refusedWith(t, closeLane(), "lane "+lane.DisplayID+" cannot be closed while it has waves that are neither closed nor cancelled: "+
		wave.DisplayID+" (merged), "+dropped.DisplayID+" (planned)", "close or cancel each wave with POST /waves/{id}/transition first")
	f.moveWave(t, wave.DisplayID, "closed")
	f.moveWave(t, dropped.DisplayID, "cancelled")

	// A run of a wave, a run of the lane alone, and three decisions: about
	// the lane, about a ticket of it, and about a ticket of a cancelled wave,
	// which is not the lane's work.
	review := f.startRun(t, map[string]any{"ticket": ticket.DisplayID, "wave": wave.DisplayID, "role": "reviewer"})
	chore := f.startRun(t, map[string]any{"lane": lane.DisplayID, "role": "chore", "label": "tidy"})
	f.ts.ask(f.project, map[string]any{"key": "LANE-1", "question": "Ship on Friday?", "lane_id": lane.DisplayID})
	f.ts.ask(f.project, map[string]any{"key": "TKT-1", "question": "Keep the flag?", "ticket_id": ticket.DisplayID})
	f.ts.ask(f.project, map[string]any{"key": "OUT-1", "question": "Not this lane's", "ticket_id": elsewhere.DisplayID})

	msg := closeLane().errorMessage(t)
	for _, want := range []string{
		"lane " + lane.DisplayID + " cannot be closed while it has runs that have not ended: ",
		review.ID + " (reviewer, " + ticket.DisplayID + ")", chore.ID + " (chore, tidy)",
		"open decisions: ", "LANE-1 (about the lane)", "TKT-1 (about " + ticket.DisplayID + ")",
		"end each run with POST /runs/{id}/end", "have each decision answered (POST /decisions/{id}/answer) first",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message = %q, want it to contain %q", msg, want)
		}
	}
	if strings.Contains(msg, "OUT-1") {
		t.Errorf("a decision about a ticket of a cancelled wave holds the lane: %q", msg)
	}
	if got := f.getLane(t, lane.DisplayID).Status; got != "active" {
		t.Errorf("the refused lane is %s", got)
	}

	f.endRun(t, review.ID)
	f.endRun(t, chore.ID)
	f.answer(t, "LANE-1")
	if msg := closeLane().errorMessage(t); strings.Contains(msg, "runs") || strings.Contains(msg, "LANE-1") || !strings.Contains(msg, "TKT-1") {
		t.Errorf("with one decision left: %q", msg)
	}
	f.answer(t, "TKT-1")
	closeLane().expectStatus(t, http.StatusOK)
}

// LT-5 and what HDN-22 left: a lane with a gate is not closed by hand, and
// is abandoned only with a reason, which leaves in the log what it left.
func TestLaneWithAGateIsNotClosedByHand(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.activeLane(t, "Gated")
	gate := f.gate(t, lane.DisplayID, "Phase one")
	waiting := f.lane(t, "Waits on the gate")
	require := func(value any) *apiResponse {
		return f.do(http.MethodPatch, "/lanes/"+waiting.DisplayID, map[string]any{"requires_gate_id": value})
	}
	require(gate.DisplayID).expectStatus(t, http.StatusOK)

	refusedWith(t, f.transitionLane(lane.DisplayID, map[string]any{"status": "closed", "reason": "done"}),
		"lane "+lane.DisplayID+" has gate "+gate.DisplayID+" (open) and is not closed by hand",
		"POST /gates/"+gate.DisplayID+"/submit", "abandoned instead, with a reason")

	// Abandoning says why, whether or not the lane has a gate.
	for _, body := range []map[string]any{{"status": "abandoned"}, {"status": "abandoned", "reason": " "}} {
		refusedWith(t, f.transitionLane(lane.DisplayID, body), "reason: a lane is abandoned with a reason")
	}
	// Its gate would never be approved, and a lane waits on it.
	abandon := func() *apiResponse {
		return f.transitionLane(lane.DisplayID, map[string]any{"status": "abandoned", "reason": "Scope moved", "agent_id": "coord-1"})
	}
	refusedWith(t, abandon(), "lane "+lane.DisplayID+" cannot be abandoned while its gate "+gate.DisplayID+
		", which will then never be approved, is required by "+waiting.DisplayID, "PATCH /lanes/{id}")
	if got := f.getLane(t, lane.DisplayID).Status; got != "active" {
		t.Errorf("the refused lane is %s", got)
	}
	require(nil).expectStatus(t, http.StatusOK)

	// A run holds an abandonment; an open decision does not, and is named in
	// the log with the gate.
	run := f.startRun(t, map[string]any{"lane": lane.DisplayID})
	refusedWith(t, abandon(), "lane "+lane.DisplayID+" cannot be abandoned while it has runs that have not ended: "+run.ID)
	f.endRun(t, run.ID)
	f.ts.ask(f.project, map[string]any{"key": "GATED-1", "question": "Still wanted?", "lane_id": lane.DisplayID})
	abandon().expectStatus(t, http.StatusOK)

	log := f.gateLog(t, lane.DisplayID)
	want := "Lane " + lane.DisplayID + ": active -> abandoned; gate " + gate.DisplayID + " left open; open decisions left: GATED-1 (about the lane)"
	if len(log) == 0 || log[0].Message != want || log[0].Reason != "Scope moved" {
		t.Errorf("the abandonment in the lane log = %+v, want %q", log, want)
	}
	if got := f.getGate(t, gate.DisplayID).Status; got != "open" {
		t.Errorf("the abandoned lane's gate is %s, want it left open", got)
	}
	// The gate of an abandoned lane is not one to wait on.
	refusedWith(t, require(gate.DisplayID), "requires_gate_id: ")

	// A rejected gate is a gate all the same.
	second := f.activeLane(t, "Rejected")
	rejected := f.gate(t, second.DisplayID, "Phase two")
	f.submit(t, rejected.DisplayID, "Evidence")
	owner := f.ts.newOwnerKey(f.project, unique("owner"))
	f.decide(owner, rejected.DisplayID, map[string]any{"decision": "reject", "notes": "Not yet"}).expectStatus(t, http.StatusOK)
	refusedWith(t, f.transitionLane(second.DisplayID, map[string]any{"status": "closed"}),
		"has gate "+rejected.DisplayID+" (rejected) and is not closed by hand")
	f.transitionLane(second.DisplayID, map[string]any{"status": "abandoned", "reason": "Dropped"}).expectStatus(t, http.StatusOK)
	if log := f.gateLog(t, second.DisplayID); !strings.Contains(log[0].Message, "gate "+rejected.DisplayID+" left rejected") {
		t.Errorf("the abandonment in the lane log = %+v", log[0])
	}

	// A lane with no gate closes by hand, from active and from at_gate.
	plain := f.activeLane(t, "No gate")
	f.moveLane(t, plain.DisplayID, "at_gate")
	f.moveLane(t, plain.DisplayID, "closed")
	direct := f.activeLane(t, "No gate, no stop")
	f.moveLane(t, direct.DisplayID, "closed")
}

// A gate is neither submitted nor approved over unfinished work of its lane,
// and a lane whose gate is submitted takes no new wave and no new run.
func TestGateWaitsForTheLanesWork(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.activeLane(t, "At its gate")
	gate := f.gate(t, lane.DisplayID, "Phase one")
	owner := f.ts.newOwnerKey(f.project, unique("owner"))
	submit := func() *apiResponse {
		return f.do(http.MethodPost, "/gates/"+gate.DisplayID+"/submit", map[string]any{"evidence": "All done"})
	}

	f.ts.ask(f.project, map[string]any{"key": "GW-1", "question": "Ship?", "lane_id": lane.DisplayID})
	refusedWith(t, submit(), "gate "+gate.DisplayID+" cannot be submitted while lane "+lane.DisplayID+" has open decisions: GW-1 (about the lane)",
		"approving the gate closes the lane", "have each decision answered (POST /decisions/{id}/answer) first")
	f.answer(t, "GW-1")
	submit().expectStatus(t, http.StatusOK)

	// Submitted: the owner decides on the lane as it stands.
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/waves", map[string]any{"name": "late"}),
		"lane "+lane.DisplayID+" takes no new wave while its gate "+gate.DisplayID+" is submitted", "POST /gates/"+gate.DisplayID+"/withdraw")
	conflict(t, f.do(http.MethodPost, "/runs", map[string]any{"lane": lane.DisplayID}), "GATE_SUBMITTED",
		gate.DisplayID, "POST /gates/"+gate.DisplayID+"/withdraw")
	// A run in no lane, or in another, starts as before.
	f.startRun(t, map[string]any{"role": "chore"})

	// A run that was going when the gate was submitted, as one could be: the
	// approval names it, and passes once it has ended.
	var runID string
	if err := testPool.QueryRow(t.Context(),
		`INSERT INTO agent_runs (project_id, lane_id, role, status, label) VALUES ($1, $2, 'reviewer', 'running', 'late review') RETURNING id`,
		f.project.ID, lane.ID).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	approve := func() *apiResponse { return f.decide(owner, gate.DisplayID, map[string]any{"decision": "approve"}) }
	refusedWith(t, approve(), "gate "+gate.DisplayID+" cannot be approved while lane "+lane.DisplayID+" has runs that have not ended: "+runID+" (reviewer, late review)",
		"or reject the gate with notes")
	if got := f.getGate(t, gate.DisplayID).Status; got != "submitted" {
		t.Errorf("the gate whose approval was refused is %s", got)
	}
	f.endRun(t, runID)
	approve().expectStatus(t, http.StatusOK)
	if got := f.getLane(t, lane.DisplayID).Status; got != "closed" {
		t.Errorf("the lane of the approved gate is %s", got)
	}

	// Withdrawn, the lane takes waves and runs again.
	other := f.activeLane(t, "Withdrawn")
	second := f.gate(t, other.DisplayID, "Phase two")
	f.submit(t, second.DisplayID, "Evidence")
	f.do(http.MethodPost, "/gates/"+second.DisplayID+"/withdraw", map[string]any{}).expectStatus(t, http.StatusOK)
	f.wave(t, other.DisplayID, "after all")
	f.startRun(t, map[string]any{"lane": other.DisplayID})
}

// A ticket moved to done by hand says so in its log, as complete does.
func TestManualDoneWritesALogEntry(t *testing.T) {
	f := newLaneFixture(t)
	ticket := f.ticket(t, "Closed by hand", map[string]any{"status": "ready"})
	f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/claim", map[string]any{"agent_id": "impl"}).expectStatus(t, http.StatusOK)
	for _, body := range []map[string]any{
		{"status": "in_review"},
		{"status": "done", "reason": "Merged in pull request 7", "agent_id": "coord-1"},
	} {
		f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/transition", body).expectStatus(t, http.StatusOK)
	}
	var entries []struct {
		EventType string            `json:"event_type"`
		Message   string            `json:"message"`
		Metadata  map[string]string `json:"metadata"`
	}
	f.do(http.MethodGet, "/tickets/"+ticket.DisplayID+"/log", nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	found := 0
	for _, e := range entries {
		if e.EventType != "completed" {
			continue
		}
		found++
		if e.Message != "Marked done by coord-1: Merged in pull request 7" || e.Metadata["closed_by"] != "coord-1" ||
			e.Metadata["from_status"] != "in_review" || e.Metadata["reason"] != "Merged in pull request 7" {
			t.Errorf("the done entry = %+v", e)
		}
	}
	if found != 1 {
		t.Errorf("the ticket's log has %d completed entries, want 1: %+v", found, entries)
	}
}

var offsetTimestamp = regexp.MustCompile(`"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?[+-]\d{2}:\d{2}"`)
var utcTimestamp = regexp.MustCompile(`"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z"`)

// Every timestamp of a record is returned in UTC, whatever the zone of the
// server's process (coordinator's decision g).
func TestTimestampsAreUTC(t *testing.T) {
	saved := time.Local
	time.Local = time.FixedZone("UTC-6", -6*60*60)
	t.Cleanup(func() { time.Local = saved })

	f, made := newDeployFixture(t, "Timed")
	ticket := made[0]
	gate := f.gate(t, f.lane.DisplayID, "Phase one")
	f.item(t, gate.DisplayID, map[string]any{"text": "Check the clock"})
	run := f.startRun(t, map[string]any{"ticket": ticket.DisplayID})
	f.endRun(t, run.ID)
	f.landed(t, ticket.DisplayID)
	f.ts.ask(f.project, map[string]any{"key": "UTC-1", "question": "Which zone?", "ticket_id": ticket.DisplayID})
	f.answer(t, "UTC-1")
	f.merged(t)
	d := f.start(t, map[string]any{"environment": "production"})
	f.finish(t, d.ID, map[string]any{"status": "succeeded"})
	f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/notes", map[string]any{"content": "A note"})

	for _, path := range []string{
		"", "/tickets", "/tickets/" + ticket.DisplayID, "/tickets/" + ticket.DisplayID + "/events", "/tickets/" + ticket.DisplayID + "/log",
		"/lanes", "/lanes/" + f.lane.DisplayID, "/lanes/" + f.lane.DisplayID + "/log", "/lanes/" + f.lane.DisplayID + "/deploys",
		"/gates/" + gate.DisplayID, "/runs", "/decisions", "/decisions/UTC-1", "/deploys/" + d.ID, "/keys",
	} {
		resp := f.do(http.MethodGet, path, nil)
		if resp.Status != http.StatusOK {
			t.Errorf("GET %s = %d", path, resp.Status)
			continue
		}
		body := string(resp.Body)
		if found := offsetTimestamp.FindString(body); found != "" {
			t.Errorf("GET %s returns %s, which is not in UTC", path, found)
		}
		if !utcTimestamp.MatchString(body) {
			t.Errorf("GET %s returns no timestamp ending in Z: %s", path, body)
		}
	}
}

// race runs two requests at once, n times over, each time on what setup
// made, and hands both answers to check.
func race(t *testing.T, n int, setup func(i int) (a, b func() *apiResponse, check func(a, b *apiResponse))) {
	t.Helper()
	for i := 0; i < n; i++ {
		a, b, check := setup(i)
		var ra, rb *apiResponse
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); ra = a() }()
		go func() { defer wg.Done(); rb = b() }()
		wg.Wait()
		for _, r := range []*apiResponse{ra, rb} {
			if r.Status >= 500 {
				t.Fatalf("a request of a race answered %d: %s", r.Status, r.Body)
			}
		}
		check(ra, rb)
	}
}

func (f *laneFixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// The checks of a transition are made under the lane's lock, in the
// transaction of the change: a request that arrives at the same moment is
// either seen by the check or is refused itself.
func TestTransitionRulesHoldUnderConcurrentRequests(t *testing.T) {
	f := newLaneFixture(t)
	ok := func(r *apiResponse) bool { return r.Status < 300 }

	t.Run("a lane closes while a wave is planned in it", func(t *testing.T) {
		race(t, 12, func(i int) (a, b func() *apiResponse, check func(a, b *apiResponse)) {
			lane := f.startedLane(t, fmt.Sprintf("Close and plan %d", i))
			a = func() *apiResponse { return f.transitionLane(lane.ID, map[string]any{"status": "closed"}) }
			b = func() *apiResponse { return f.do(http.MethodPost, "/lanes/"+lane.ID+"/waves", map[string]any{}) }
			return a, b, func(ra, rb *apiResponse) {
				if ok(ra) == ok(rb) {
					t.Errorf("the close answered %d and the new wave %d: exactly one is to succeed", ra.Status, rb.Status)
				}
				if n := f.count(t, `SELECT count(*) FROM lanes l JOIN waves w ON w.lane_id = l.id WHERE l.id = $1 AND l.status = 'closed'`, lane.ID); n != 0 {
					t.Errorf("a closed lane holds %d open waves", n)
				}
			}
		})
	})

	t.Run("a wave starts while its lane leaves active", func(t *testing.T) {
		race(t, 12, func(i int) (a, b func() *apiResponse, check func(a, b *apiResponse)) {
			lane := f.startedLane(t, fmt.Sprintf("Start and stop %d", i))
			wave := f.wave(t, lane.ID, "")
			a = func() *apiResponse { return f.transitionWave(wave.ID, map[string]any{"status": "active"}) }
			b = func() *apiResponse { return f.transitionLane(lane.ID, map[string]any{"status": "at_gate"}) }
			return a, b, func(ra, rb *apiResponse) {
				n := f.count(t, `SELECT count(*) FROM lanes l JOIN waves w ON w.lane_id = l.id
				                  WHERE l.id = $1 AND l.status = 'at_gate' AND w.status = 'active'`, lane.ID)
				// The wave may start first and the lane then stop at its gate
				// with it; a wave never starts in a lane that already has.
				if n != 0 && !(ok(ra) && ok(rb)) {
					t.Errorf("a wave is active in a lane at its gate, and the answers were %d and %d", ra.Status, rb.Status)
				}
				if !ok(ra) && !strings.Contains(ra.errorMessage(t), "is at_gate") {
					t.Errorf("the wave was refused with %s", ra.Body)
				}
			}
		})
	})

	t.Run("a gate is submitted while a wave is planned in its lane", func(t *testing.T) {
		race(t, 12, func(i int) (a, b func() *apiResponse, check func(a, b *apiResponse)) {
			lane := f.activeLane(t, fmt.Sprintf("Submit and plan %d", i))
			gate := f.gate(t, lane.DisplayID, "Gate")
			a = func() *apiResponse {
				return f.do(http.MethodPost, "/gates/"+gate.DisplayID+"/submit", map[string]any{"evidence": "Done"})
			}
			b = func() *apiResponse { return f.do(http.MethodPost, "/lanes/"+lane.ID+"/waves", map[string]any{}) }
			return a, b, func(ra, rb *apiResponse) {
				if ok(ra) == ok(rb) {
					t.Errorf("the submission answered %d and the new wave %d: exactly one is to succeed", ra.Status, rb.Status)
				}
			}
		})
	})

	t.Run("a gate is submitted while a run starts in its lane", func(t *testing.T) {
		race(t, 12, func(i int) (a, b func() *apiResponse, check func(a, b *apiResponse)) {
			lane := f.activeLane(t, fmt.Sprintf("Submit and run %d", i))
			gate := f.gate(t, lane.DisplayID, "Gate")
			a = func() *apiResponse {
				return f.do(http.MethodPost, "/gates/"+gate.DisplayID+"/submit", map[string]any{"evidence": "Done"})
			}
			b = func() *apiResponse { return f.do(http.MethodPost, "/runs", map[string]any{"lane": lane.DisplayID}) }
			return a, b, func(ra, rb *apiResponse) {
				if ok(ra) == ok(rb) {
					t.Errorf("the submission answered %d and the run %d: exactly one is to succeed", ra.Status, rb.Status)
				}
			}
		})
	})

	t.Run("a wave closes while a deploy of it starts", func(t *testing.T) {
		race(t, 12, func(i int) (a, b func() *apiResponse, check func(a, b *apiResponse)) {
			lane := f.startedLane(t, fmt.Sprintf("Close and deploy %d", i))
			wave := f.wave(t, lane.ID, "")
			for _, status := range []string{"active", "merged"} {
				f.moveWave(t, wave.ID, status)
			}
			a = func() *apiResponse { return f.transitionWave(wave.ID, map[string]any{"status": "closed"}) }
			b = func() *apiResponse {
				return f.do(http.MethodPost, "/waves/"+wave.ID+"/deploys", map[string]any{"environment": "production"})
			}
			return a, b, func(ra, rb *apiResponse) {
				if ok(ra) == ok(rb) {
					t.Errorf("the close answered %d and the deploy %d: exactly one is to succeed", ra.Status, rb.Status)
				}
			}
		})
	})

	t.Run("two lanes are told to require each other's gates", func(t *testing.T) {
		race(t, 12, func(i int) (a, b func() *apiResponse, check func(a, b *apiResponse)) {
			one, two := f.lane(t, fmt.Sprintf("One %d", i)), f.lane(t, fmt.Sprintf("Two %d", i))
			gateOne, gateTwo := f.gate(t, one.DisplayID, "Gate"), f.gate(t, two.DisplayID, "Gate")
			a = func() *apiResponse {
				return f.do(http.MethodPatch, "/lanes/"+one.ID, map[string]any{"requires_gate_id": gateTwo.DisplayID})
			}
			b = func() *apiResponse {
				return f.do(http.MethodPatch, "/lanes/"+two.ID, map[string]any{"requires_gate_id": gateOne.DisplayID})
			}
			return a, b, func(ra, rb *apiResponse) {
				if ok(ra) == ok(rb) {
					t.Errorf("the requirements answered %d and %d: exactly one is to succeed", ra.Status, rb.Status)
				}
				if n := f.count(t, `SELECT count(*) FROM lanes WHERE id IN ($1, $2) AND requires_gate_id IS NOT NULL`, one.ID, two.ID); n != 1 {
					t.Errorf("%d of the two lanes require a gate, want 1", n)
				}
			}
		})
	})

	t.Run("a lane is abandoned while another is told to require its gate", func(t *testing.T) {
		race(t, 12, func(i int) (a, b func() *apiResponse, check func(a, b *apiResponse)) {
			lane, waiting := f.activeLane(t, fmt.Sprintf("Abandoned %d", i)), f.lane(t, fmt.Sprintf("Waiting %d", i))
			gate := f.gate(t, lane.DisplayID, "Gate")
			a = func() *apiResponse {
				return f.transitionLane(lane.ID, map[string]any{"status": "abandoned", "reason": "Dropped"})
			}
			b = func() *apiResponse {
				return f.do(http.MethodPatch, "/lanes/"+waiting.ID, map[string]any{"requires_gate_id": gate.DisplayID})
			}
			return a, b, func(ra, rb *apiResponse) {
				if ok(ra) == ok(rb) {
					t.Errorf("the abandonment answered %d and the requirement %d: exactly one is to succeed", ra.Status, rb.Status)
				}
			}
		})
	})
}
