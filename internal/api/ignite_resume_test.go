package api_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// These tests are HDN-101: what a fresh session could not tell from the
// briefing when it resumed a lane. They share one lane in the shape of the
// one that showed the faults: a first wave that is merged with every ticket
// done, a second that nobody has started and that holds the unfinished work
// (one ticket in review among it), a coordinator whose heartbeat is recent,
// and ready tickets outside the lane, one of them a gate.

const resumeGoal = "Build phase two of the briefing work: fix the lane section first, then the schema, " +
	"then deploy records, then gates, then settings and thresholds, then the cap rules, then the " +
	"transition rules once the owner has decided them, then the sync job, and then the documents. " +
	"The lane is done when a fresh session resumes it from the briefing alone and the owner has approved the gate."

type resumeLane struct {
	*laneFixture
	lane                       laneView
	first, second, third       waveView
	deployed, merged           createdTicket // the first wave's tickets, both done
	inReview, building, ready  createdTicket // the second wave's
	later                      createdTicket // the third wave's
	outside, gate, blocked     createdTicket // in no wave
	recentlyClosed, inProgress string
}

// finish takes a ticket from ready to done, or to in_review with review.
func (f *laneFixture) finish(t *testing.T, ticket string, review bool) {
	t.Helper()
	f.do(http.MethodPost, "/tickets/"+ticket+"/claim", map[string]any{"agent_id": "impl-1"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/tickets/"+ticket+"/complete", map[string]any{"summary": "Built", "branch": "b"}).expectStatus(t, http.StatusOK)
	if !review {
		f.do(http.MethodPost, "/tickets/"+ticket+"/transition", map[string]any{"status": "done"}).expectStatus(t, http.StatusOK)
	}
}

func newResumeLane(t *testing.T) *resumeLane {
	t.Helper()
	r := &resumeLane{laneFixture: newLaneFixture(t)}
	f := r.laneFixture
	f.do(http.MethodPost, "/lanes", map[string]any{"name": "Phase two", "goal": resumeGoal, "coordinator": "coord-1"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &r.lane)
	r.first = f.wave(t, r.lane.DisplayID, "Schema")
	r.second = f.wave(t, r.lane.DisplayID, "Briefing")
	r.third = f.wave(t, r.lane.DisplayID, "Documents")

	ready := map[string]any{"status": "ready"}
	r.deployed = f.ticket(t, "Deployed work", ready)
	r.merged = f.ticket(t, "Merged work", ready)
	r.inReview = f.ticket(t, "Work in review", ready)
	r.building = f.ticket(t, "Work being built", ready)
	r.ready = f.ticket(t, "Work to start", ready)
	r.later = f.ticket(t, "Work of the last wave", nil)
	r.outside = f.ticket(t, "Work outside the lane", map[string]any{"status": "ready", "priority": "high"})
	r.gate = f.ticket(t, "Gate: phase one", map[string]any{"status": "ready", "labels": []string{"gate"}})
	r.blocked = f.ticket(t, "Work that waits", ready)
	f.do(http.MethodPost, "/tickets/"+r.blocked.DisplayID+"/dependencies", map[string]any{"blocked_by": []string{r.ready.DisplayID}}).
		expectStatus(t, http.StatusOK)

	f.setTickets(t, r.first.DisplayID, "plan", r.deployed.DisplayID, r.merged.DisplayID)
	f.setTickets(t, r.second.DisplayID, "plan", r.inReview.DisplayID, r.building.DisplayID, r.ready.DisplayID, r.blocked.DisplayID)
	f.setTickets(t, r.third.DisplayID, "plan", r.later.DisplayID)
	f.moveLane(t, r.lane.DisplayID, "active")
	f.moveWave(t, r.first.DisplayID, "active")

	for i, ticket := range []createdTicket{r.deployed, r.merged} {
		f.event(t, ticket.DisplayID, "merged", map[string]any{"pr_number": 50 + i, "commit_sha": "abc1234"})
		f.finish(t, ticket.DisplayID, false)
	}
	f.event(t, r.deployed.DisplayID, "deployed", map[string]any{"deploy_id": "rev-9"})
	f.moveWave(t, r.first.DisplayID, "merged")

	f.event(t, r.inReview.DisplayID, "pr_opened", map[string]any{"pr_number": 56, "pr_url": "https://example.com/pr/56"})
	f.event(t, r.inReview.DisplayID, "ci", map[string]any{"result": "pass", "minutes": 4, "attempt": 1})
	f.finish(t, r.inReview.DisplayID, true)
	f.do(http.MethodPost, "/tickets/"+r.building.DisplayID+"/claim", map[string]any{"agent_id": "impl-2"}).expectStatus(t, http.StatusOK)

	f.do(http.MethodPost, "/lanes/"+r.lane.DisplayID+"/next", map[string]any{"next": "Merge " + r.inReview.DisplayID + ", deploy, then close wave 1."}).
		expectStatus(t, http.StatusOK)
	return r
}

// TestIgniteResumeLanesSection is the lane section of the failing case, whole.
// Fault 1: the current wave is the one that holds the unfinished work, though
// it was never started, and every unfinished ticket of the lane is there with
// its wave. Fault 2: the goal is whole. Fault 3: the addresses are real.
// Fault 6: another coordinator is live. Fault 8: what is deployed.
func TestIgniteResumeLanesSection(t *testing.T) {
	r := newResumeLane(t)
	lane, w1, w2, w3 := r.lane.DisplayID, r.first.DisplayID, r.second.DisplayID, r.third.DisplayID

	got := section(r.briefingFor(t, "fresh-1"), "Lanes")
	want := strings.Join(append(append([]string{
		"## Lanes (1 active)",
		"### " + lane + " Phase two (active)",
		"Coordinator: coord-1, last write to the lane 0 min ago (it set Next); you asked as fresh-1. " + r.liveElsewhere(lane),
		"Goal: " + resumeGoal,
		"Waves: " + w1 + " merged, 2/2 done, 1 of 2 merged tickets carry a deployed event (not " + r.merged.DisplayID + "; last deployed rev-9, 0 min ago; the wave has no deploy record); " + w2 + " planned, 0/4 done; " + w3 + " planned, 0/1 done",
		w1 + " is merged with nothing unfinished and still open: the coordinator closes it once its deploy is checked and finished (POST " +
			r.base + "/waves/" + w1 + `/transition {"status":"closed"}; hadron wave close ` + w1 + ").",
		"Wave " + w2 + ` "Briefing", planned, not started. 4 tickets, in order:`,
		"- " + r.inReview.DisplayID + " [status in_review, stage in_review] Work in review: ci pass, 0 min ago; PR #56 https://example.com/pr/56",
		"- " + r.building.DisplayID + " [status in_progress, stage building] Work being built: no milestone yet",
		"- " + r.ready.DisplayID + " [status ready] Work to start: no milestone yet",
		"- " + r.blocked.DisplayID + " [status ready] Work that waits: no milestone yet; blocked by " + r.ready.DisplayID,
		"Unfinished in other waves:",
		"- " + w3 + " (planned): " + r.later.DisplayID + " [backlog]",
		"Running: no runs (agent cap 3)",
		"Next: Merge " + r.inReview.DisplayID + ", deploy, then close wave 1. (said 0 min ago)",
	}, r.laneHints(lane)...), r.lanesClose()...), "\n")
	if got != want {
		t.Errorf("Lanes section:\n%s\n\nwant:\n%s", got, want)
	}
	if len(resumeGoal) <= 300 {
		t.Fatal("the goal of the test is no longer than the old limit")
	}
}

// TestIgniteResumeDeployState is fault 8: a wave whose merged work is all
// deployed says when and by which deploy, one with none says "not deployed",
// and a ticket of the current wave says the same for itself.
func TestIgniteResumeDeployState(t *testing.T) {
	r := newResumeLane(t)
	w1 := r.first.DisplayID
	wantLines(t, r.briefing(t), "Waves: "+w1+" merged, 2/2 done, 1 of 2 merged tickets carry a deployed event (not "+r.merged.DisplayID+"; last deployed rev-9, 0 min ago; the wave has no deploy record); "+
		r.second.DisplayID+" planned, 0/4 done; "+r.third.DisplayID+" planned, 0/1 done")

	r.event(t, r.merged.DisplayID, "deployed", map[string]any{"deploy_id": "rev-10"})
	r.exec(t, `UPDATE ticket_events SET occurred_at = occurred_at - INTERVAL '30 minutes' WHERE type = 'deployed' AND ticket_id = $1`, r.deployed.ID)
	if got := r.briefing(t); !strings.Contains(got, "Waves: "+w1+" merged, 2/2 done, 2 of 2 merged tickets carry a deployed event (last deployed rev-10, 0 min ago; the wave has no deploy record); ") {
		t.Errorf("a wave whose merged work is all deployed does not say so:\n%s", section(got, "Lanes"))
	}

	// In the current wave: merged and not deployed, then deployed, then
	// deployed with a later event on top.
	ticket := r.inReview.DisplayID
	r.event(t, ticket, "merged", map[string]any{"pr_number": 56, "commit_sha": "def5678"})
	wantLines(t, r.briefing(t), "- "+ticket+" [status in_review, stage merged] Work in review: merged #56, 0 min ago; not deployed")
	if got := r.briefing(t); !strings.Contains(got, r.second.DisplayID+" planned, 0/4 done, 0 of 1 merged ticket carries a deployed event, 3 not merged yet; ") {
		t.Errorf("a wave with merged work and no deploy does not say so:\n%s", section(got, "Lanes"))
	}
	r.event(t, ticket, "deployed", map[string]any{"deploy_id": "rev-11"})
	wantLines(t, r.briefing(t), "- "+ticket+" [status in_review, stage deployed] Work in review: deployed rev-11, 0 min ago; PR #56")
	r.exec(t, `UPDATE ticket_events SET occurred_at = occurred_at - INTERVAL '20 minutes' WHERE ticket_id = $1`, r.inReview.ID)
	r.event(t, ticket, "fix_round", map[string]any{"round": 1, "reason": "review"})
	wantLines(t, r.briefing(t), "- "+ticket+" [status in_review, stage building] Work in review: fix_round 1, 0 min ago; deployed rev-11, 20 min ago; PR #56")
}

// TestIgniteResumeCurrentWave is fault 1 past the failing case: which waves
// are current as the work moves, and that a wave with every ticket finished
// is said to need moving on.
func TestIgniteResumeCurrentWave(t *testing.T) {
	r := newResumeLane(t)
	w1, w2, w3 := r.first.DisplayID, r.second.DisplayID, r.third.DisplayID

	// An active wave is current along with the earliest wave that holds
	// unfinished work.
	r.moveWave(t, w3, "active")
	lanes := section(r.briefing(t), "Lanes")
	wantLines(t, lanes,
		"Wave "+w2+` "Briefing", planned, not started. 4 tickets, in order:`,
		"Wave "+w3+` "Documents", active. 1 ticket, in order:`)
	if strings.Contains(lanes, "Unfinished in other waves") {
		t.Errorf("every unfinished ticket is in a current wave, and others are listed:\n%s", lanes)
	}

	// An active wave whose tickets are all finished waits for its coordinator.
	r.do(http.MethodPost, "/tickets/"+r.later.DisplayID+"/transition", map[string]any{"status": "cancelled", "reason": "not needed"}).expectStatus(t, http.StatusOK)
	wantLines(t, r.briefing(t), w3+" is active with every ticket finished: the coordinator moves it on (POST "+
		r.base+"/waves/"+w3+`/transition {"status":"merged"}; hadron wave merged `+w3+").")

	// A closed wave's unfinished ticket that no open wave took is still shown
	// (here a done ticket that was reopened).
	r.moveWave(t, w1, "closed")
	r.moveWave(t, w3, "cancelled")
	r.exec(t, `UPDATE tickets SET status = 'ready' WHERE id = $1`, r.merged.ID)
	lanes = section(r.briefing(t), "Lanes")
	wantLines(t, lanes,
		// A closed wave says how many done tickets it holds.
		"Waves: "+w1+" closed, 1/2 done; "+w2+" planned, 0/4 done; "+w3+" cancelled",
		"Unfinished in other waves:",
		"- "+w1+" (closed): "+r.merged.DisplayID+" [ready]")
	// Once an open wave takes it, it is listed there and nowhere else.
	r.setTickets(t, w2, "took it", r.inReview.DisplayID, r.merged.DisplayID)
	lanes = section(r.briefing(t), "Lanes")
	if strings.Contains(lanes, "("+"closed): ") || strings.Count(lanes, r.merged.DisplayID+" [") != 1 {
		t.Errorf("a ticket an open wave took is still listed under its closed wave:\n%s", lanes)
	}
}

// TestIgniteResumeGoal is fault 2: a goal is printed whole up to 2000
// characters, and a longer one is cut at the end of a sentence with a line
// that says so and where the rest is.
func TestIgniteResumeGoal(t *testing.T) {
	f := newLaneFixture(t)
	sentence := "Each sentence of this goal says one more thing the lane has to do. "
	long := strings.Repeat(sentence, 40) // 2680 characters
	var lane laneView
	f.do(http.MethodPost, "/lanes", map[string]any{"name": "Long goal", "goal": long + "The end is the definition of done."}).
		expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	f.moveLane(t, lane.DisplayID, "active")

	kept := strings.TrimSpace(strings.Repeat(sentence, 2000/len(sentence)))
	wantLines(t, f.briefing(t),
		"Goal: "+kept,
		"(The goal is longer than 2000 characters and is cut at a sentence: the whole of it is in GET "+f.base+"/lanes/"+lane.DisplayID+")")

	short := strings.TrimSpace(strings.Repeat(sentence, 29)) // under the limit
	f.do(http.MethodPatch, "/lanes/"+lane.DisplayID, map[string]any{"goal": short}).expectStatus(t, http.StatusOK)
	got := f.briefing(t)
	wantLines(t, got, "Goal: "+short)
	if strings.Contains(got, "is cut at") {
		t.Errorf("a goal under the limit is said to be cut:\n%s", got)
	}
}

var (
	briefingAddress = regexp.MustCompile(`\b(GET|POST|PATCH|PUT|DELETE) (/api/v1/[^\s)]+)`)
	reminderCall    = regexp.MustCompile(`\b(GET|POST|PATCH|PUT|DELETE) (/[a-z][^\s|?]*)`)
)

// TestIgniteAddressesWork is fault 3: every address the briefing prints is
// one the API serves. Each GET is requested as printed and answers 200; each
// write is an operation of the API document, and TestIgniteWriteCallsRun
// sends those of the Lanes section.
func TestIgniteAddressesWork(t *testing.T) {
	r := newResumeLane(t)
	// Enough of everything that every pointer to "more" is printed.
	var extra []string
	for i := 0; i < 14; i++ {
		extra = append(extra, r.ticket(t, "Filler", map[string]any{"status": "ready"}).DisplayID)
		r.run(t, map[string]any{"lane": r.lane.DisplayID})
		r.ts.ask(r.project, map[string]any{"key": "Q-" + string(rune('A'+i)), "question": "Well?", "lane_id": r.lane.DisplayID})
		// And more answered since next was said than the lane lists.
		key := "D-" + string(rune('A'+i))
		r.ts.ask(r.project, map[string]any{"key": key, "question": "Well?", "ticket_id": r.inReview.DisplayID})
		r.do(http.MethodPost, "/decisions/"+key+"/answer", map[string]any{"chosen": "yes", "decided_by": "owner"}).expectStatus(t, http.StatusOK)
	}
	// More blocked tickets outside the lane than the Blocked section lists.
	for i := 0; i < 7; i++ {
		waits := r.ticket(t, "Waits", map[string]any{"status": "ready"})
		r.do(http.MethodPost, "/tickets/"+waits.DisplayID+"/dependencies", map[string]any{"blocked_by": []string{r.outside.DisplayID}}).expectStatus(t, http.StatusOK)
	}
	r.setTickets(t, r.third.DisplayID, "more", extra...)
	r.setTickets(t, r.second.DisplayID, "more", append([]string{r.inReview.DisplayID}, extra...)...)
	r.setTickets(t, r.third.DisplayID, "more", append([]string{r.later.DisplayID}, extra[:0]...)...)
	// Nobody is coordinating, so the way to take over is printed too.
	r.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '3 hours', goal = $2 WHERE id = $1`, r.lane.ID, strings.Repeat("A long goal. ", 200))

	briefing := r.briefing(t)
	for _, pointer := range []string{"more: GET " + r.base + "/lanes/", "more: GET " + r.base + "/runs?", "more: GET " + r.base + "/decisions?",
		"more: GET " + r.base + "/tickets?", "more: GET " + r.base + "/decisions?status=decided)", "is cut at a sentence", "then take it over",
		// The read addresses of round 2, and how a run is ended.
		"GET " + r.base + "/tickets/{id} ", "GET " + r.base + "/tickets/{id}/log;", "GET " + r.base + "/tickets/{id}/events ",
		"GET " + r.base + "/decisions?ticket_id={id} ", "GET " + r.base + "/runs?lane=" + r.lane.DisplayID + "&status=running ",
		"POST " + r.base + "/runs/{run}/end ",
		// Round 3: the blocked tickets left out, the write calls, and the
		// reference.
		"more blocked: GET " + r.base + "/tickets?status=ready ", "GET " + r.base + "/tickets/{id} names",
		"POST " + r.base + "/tickets/{ticket}/events ", "POST " + r.base + "/runs {", "POST " + r.base + "/waves/{wave}/transition ",
		"POST " + r.base + "/waves/{wave}/deploys ", "POST " + r.base + "/deploys/{deploy}/finish ", "POST " + r.base + "/tickets/bulk/close ",
		"GET /api/v1/agent-api,"} {
		if !strings.Contains(briefing, pointer) {
			t.Fatalf("the briefing has no %q, so its address is not checked:\n%s", pointer, briefing)
		}
	}
	doc := apiDocument()
	seen := map[string]bool{}
	for _, m := range briefingAddress.FindAllStringSubmatch(briefing, -1) {
		method, address := m[1], strings.TrimRight(m[2], ".,;:")
		seen[method] = true
		if method == http.MethodGet {
			// {id} is the one placeholder a reader fills in: a ticket.
			r.ts.do(method, strings.ReplaceAll(address, "{id}", r.inReview.DisplayID), r.project.APIKey, nil).expectStatus(t, http.StatusOK)
			continue
		}
		path, _, _ := strings.Cut(address, "?")
		if _, op := doc.Find(method, path); op == nil {
			t.Errorf("the briefing prints %s %s, which is not an operation of the API", method, address)
		}
	}
	if !seen["GET"] || !seen["POST"] || !seen["PATCH"] {
		t.Errorf("addresses found by method: %v", seen)
	}
	if strings.Contains(briefing, "/lanes/{id}") || strings.Contains(briefing, " /decisions") || strings.Contains(briefing, " /runs") {
		t.Errorf("the briefing still prints an address without its project:\n%s", briefing)
	}

	// The reminders give paths under the project's address, which they name.
	reminders := section(briefing, "Workflow reminders")
	if !strings.Contains(reminders, "REST paths are under "+r.base+")") {
		t.Fatalf("the reminders do not say where their paths are:\n%s", reminders)
	}
	_, calls, _ := strings.Cut(reminders, "\n")
	found := 0
	for _, m := range reminderCall.FindAllStringSubmatch(calls, -1) {
		found++
		if _, op := doc.Find(m[1], r.base+strings.ReplaceAll(m[2], "{id}", r.ready.DisplayID)); op == nil {
			t.Errorf("the reminders name %s %s, which is not an operation of the API", m[1], m[2])
		}
	}
	if found != 5 {
		t.Errorf("%d calls found in the reminders, want 5:\n%s", found, reminders)
	}
}

// TestIgniteMarksLaneTickets is fault 4: a ticket of an active lane says so,
// with its wave, in every list of the briefing it appears in, and a ticket
// outside the lanes does not.
func TestIgniteMarksLaneTickets(t *testing.T) {
	r := newResumeLane(t)
	briefing := r.briefingFor(t, "impl-2")
	mark := func(w waveView) string { return " (lane " + r.lane.DisplayID + ", wave " + w.DisplayID + ")" }

	wantLines(t, section(briefing, "In progress"),
		"- "+r.building.DisplayID+" [in_progress] Work being built — impl-2 (you), claimed 0 min ago, attempt 1"+mark(r.second))
	wantLines(t, section(briefing, "Blocked"),
		"- "+r.blocked.DisplayID+" Work that waits — blocked by "+r.ready.DisplayID+mark(r.second))
	wantLines(t, section(briefing, "In review"),
		"## In review (1)",
		"- "+r.inReview.DisplayID+" Work in review — in review (lane "+r.lane.DisplayID+", wave "+r.second.DisplayID+"): the lane's coordinator closes it")
	closed := section(briefing, "Recently closed")
	for _, ticket := range []createdTicket{r.deployed, r.merged} {
		if !strings.Contains(closed, "- "+ticket.DisplayID+" "+ticket.Title+` — "Built"`+mark(r.first)) {
			t.Errorf("%s is not marked with its lane in:\n%s", ticket.DisplayID, closed)
		}
	}
	for _, line := range strings.Split(briefing, "\n") {
		if strings.Contains(line, r.outside.DisplayID+" ") && strings.Contains(line, "(lane ") {
			t.Errorf("a ticket outside the lanes is marked: %s", line)
		}
	}
}

// TestIgniteReadyWithLane is fault 5: with a lane active the ready queue
// says the lane's next step is the lane's to say, lists the lane's tickets
// first and marked, the rest as outside any lane, and gates as the owner's.
func TestIgniteReadyWithLane(t *testing.T) {
	r := newResumeLane(t)
	got := section(r.briefing(t), "Ready now")
	want := strings.Join([]string{
		"## Ready now (unblocked)",
		"A lane is active: what to do next is its `Next:` line above, not the top of this list.",
		"In a lane's waves, in wave order:",
		"- " + r.ready.DisplayID + " [medium/feature] Work to start (lane " + r.lane.DisplayID + ", wave " + r.second.DisplayID + ")",
		"Not yet planned into a wave (a lane's goal may name them):",
		"- " + r.outside.DisplayID + " [high/feature] Work outside the lane",
		"Gates (label `gate`): the owner's to approve, not work to claim:",
		"- " + r.gate.DisplayID + " Gate: phase one",
	}, "\n")
	if got != want {
		t.Errorf("Ready now:\n%s\n\nwant:\n%s", got, want)
	}

	// Nothing of the lane ready, and more ready than is shown.
	r.do(http.MethodPost, "/tickets/"+r.ready.DisplayID+"/claim", map[string]any{"agent_id": "impl-3"}).expectStatus(t, http.StatusOK)
	for i := 0; i < 6; i++ {
		r.ticket(t, "More outside work", map[string]any{"status": "ready", "priority": "low"})
	}
	got = section(r.briefing(t), "Ready now")
	wantLines(t, got,
		"In a lane's waves: nothing is ready.",
		"(2 more: GET "+r.base+"/tickets?status=ready)")
	if n := strings.Count(got, "\n- "); n != 6 {
		t.Errorf("%d ready tickets shown, want 5 outside the lane and the gate:\n%s", n, got)
	}
}

// TestIgniteCoordinator is fault 6, and round 3's finding 1: the briefing
// tells the session that asks whether the lane is its own, whether another
// coordinator was there lately, or whether nobody is, from the coordinator
// named and the lane's last write. It says what that write was, because any
// write is the lane's heartbeat: a coordinator that set next and stopped is
// not shown as one that is still sending heartbeats. And it says how the lane
// is taken over.
func TestIgniteCoordinator(t *testing.T) {
	r := newResumeLane(t)
	lane := r.lane.DisplayID
	line := func(agent string) string {
		for _, l := range strings.Split(section(r.briefingFor(t, agent), "Lanes"), "\n") {
			if strings.HasPrefix(l, "Coordinator: ") {
				return l
			}
		}
		t.Fatal("the lane has no Coordinator line")
		return ""
	}
	check := func(agent, want string) {
		t.Helper()
		if got := line(agent); got != want {
			t.Errorf("asked as %q:\n%s\nwant:\n%s", agent, got, want)
		}
	}
	age := func(minutes int) {
		t.Helper()
		r.exec(t, `UPDATE lanes SET last_heartbeat_at = last_heartbeat_at - $2 * INTERVAL '1 minute',
		                            next_updated_at = next_updated_at - $2 * INTERVAL '1 minute' WHERE id = $1`, r.lane.ID, minutes)
	}

	// The lane's last write set next: the fixture ends with it.
	check("coord-1", "Coordinator: coord-1 (you), last write to the lane 0 min ago (it set Next). This lane is yours to carry on.")
	check("fresh-1", "Coordinator: coord-1, last write to the lane 0 min ago (it set Next); you asked as fresh-1. "+r.liveElsewhere(lane))
	check("", "Coordinator: coord-1, last write to the lane 0 min ago (it set Next); you gave no ?agent=. "+r.liveElsewhere(lane))
	age(29)
	check("fresh-1", "Coordinator: coord-1, last write to the lane 29 min ago (it set Next); you asked as fresh-1. "+r.liveElsewhere(lane))

	// An old one: nobody is live, and the lane can be taken over.
	age(2)
	check("fresh-1", "Coordinator: coord-1, last write to the lane 31 min ago (it set Next); you asked as fresh-1. "+r.staleElsewhere(lane))
	check("coord-1", "Coordinator: coord-1 (you), last write to the lane 31 min ago (it set Next). STALE: no write for over 30 min, so the lane shows as stale to everyone else until its next write, which any write to it is. This lane is yours to carry on.")

	// A heartbeat call after next was set is told apart from it. So is a
	// run or an event of the lane, which the lane log does not hold either,
	// and those three read alike.
	r.do(http.MethodPost, "/lanes/"+lane+"/heartbeat", nil).expectStatus(t, http.StatusOK)
	beat := "Coordinator: coord-1, last write to the lane 0 min ago (a heartbeat call, or a run or ticket-event write); you asked as fresh-1. " + r.liveElsewhere(lane)
	check("fresh-1", beat)
	r.event(t, r.inReview.DisplayID, "fix_round", map[string]any{"round": 1})
	check("fresh-1", beat)
	r.run(t, map[string]any{"lane": lane})
	check("fresh-1", beat)

	// A write that leaves an entry in the lane log names the entry's kind: a
	// wave moved, a note, the plan changed.
	r.moveWave(t, r.third.DisplayID, "active")
	check("fresh-1", "Coordinator: coord-1, last write to the lane 0 min ago (a status entry in the lane log); you asked as fresh-1. "+r.liveElsewhere(lane))
	r.do(http.MethodPost, "/lanes/"+lane+"/log", map[string]any{"message": "CI is slow today"}).expectStatus(t, http.StatusCreated)
	check("fresh-1", "Coordinator: coord-1, last write to the lane 0 min ago (a note entry in the lane log); you asked as fresh-1. "+r.liveElsewhere(lane))
	r.setTickets(t, r.third.DisplayID, "replanned", r.later.DisplayID, r.outside.DisplayID)
	check("fresh-1", "Coordinator: coord-1, last write to the lane 0 min ago (a plan_change entry in the lane log); you asked as fresh-1. "+r.liveElsewhere(lane))

	// Taking over is the call the line prints, and a heartbeat is not: it
	// names nobody, so the coordinator stays who it was.
	var after laneView
	r.do(http.MethodPost, "/lanes/"+lane+"/heartbeat", nil).expectStatus(t, http.StatusOK).decodeData(t, &after)
	if after.Coordinator != "coord-1" {
		t.Errorf("a heartbeat changed the coordinator to %q", after.Coordinator)
	}
	r.do(http.MethodPatch, "/lanes/"+lane, map[string]any{"coordinator": "fresh-1"}).expectStatus(t, http.StatusOK).decodeData(t, &after)
	if after.Coordinator != "fresh-1" {
		t.Errorf("naming a coordinator left it %q", after.Coordinator)
	}
	if got := line("fresh-1"); !strings.HasPrefix(got, "Coordinator: fresh-1 (you), last write to the lane 0 min ago (") || !strings.HasSuffix(got, "This lane is yours to carry on.") {
		t.Errorf("after taking over: %s", got)
	}

	// None at all.
	r.exec(t, `UPDATE lanes SET last_heartbeat_at = NULL WHERE id = $1`, r.lane.ID)
	check("fresh-1", "Coordinator: fresh-1 (you), no write to the lane yet. STALE until its first write, which any write to the lane is. This lane is yours to carry on.")
	check("fresh-2", "Coordinator: fresh-1, no write to the lane yet; you asked as fresh-2. "+r.neverWritten(lane))

	// Reading the briefing is not a heartbeat.
	var lanes laneView
	r.do(http.MethodGet, "/lanes/"+lane, nil).expectStatus(t, http.StatusOK).decodeData(t, &lanes)
	if lanes.LastHeartbeatAt != nil {
		t.Errorf("reading the briefing set the lane's heartbeat to %v", lanes.LastHeartbeatAt)
	}
}

// TestIgniteRemindersWithLane is fault 7: with a lane active the reminders
// give each call as REST, CLI and MCP tool, and say lanes have no MCP tools.
func TestIgniteRemindersWithLane(t *testing.T) {
	r := newResumeLane(t)
	got := section(r.briefing(t), "Workflow reminders")
	want := strings.Join([]string{
		"## Workflow reminders (each as REST | CLI | MCP tool; REST paths are under " + r.base + ")",
		`- Search before creating: GET /tickets/search?q=... | hadron search "query" | hadron_search_tickets (avoid duplicates; link overlaps: POST /tickets/{id}/links | hadron link | hadron_link_tickets)`,
		"- Claim before working: POST /tickets/{id}/claim | hadron claim <ticket> | hadron_claim_ticket (blocked tickets cannot be claimed)",
		"- Complete with evidence: POST /tickets/{id}/complete | hadron done <ticket> --summary=... | hadron_complete_ticket (a summary is required; include commit_sha and verification)",
		`- Learned something durable (a convention, gotcha, or decision)? POST /memories | hadron remember "insight" | hadron_remember`,
		"- Lanes, waves, runs, milestone events and decisions: REST or CLI only (hadron lane, wave, run, event, hb, decision); they have no MCP tools",
	}, "\n")
	if got != want {
		t.Errorf("Workflow reminders:\n%s\n\nwant:\n%s", got, want)
	}
}

// TestIgniteWithoutLanesIsPinned pins the briefing of a project that has
// never had a lane: HDN-101 changes nothing in it, a gate ticket included.
func TestIgniteWithoutLanesIsPinned(t *testing.T) {
	f := newLaneFixture(t)
	first := f.ticket(t, "Ready work", map[string]any{"status": "ready"})
	gate := f.ticket(t, "Gate: phase one", map[string]any{"status": "ready", "labels": []string{"gate"}})
	claimed := f.ticket(t, "Claimed work", map[string]any{"status": "ready"})
	review := f.ticket(t, "Reviewed work", map[string]any{"status": "ready"})
	closed := f.ticket(t, "Closed work", map[string]any{"status": "ready"})
	waits := f.ticket(t, "Work that waits", map[string]any{"status": "ready"})
	f.do(http.MethodPost, "/tickets/"+waits.DisplayID+"/dependencies", map[string]any{"blocked_by": []string{first.DisplayID}}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/tickets/"+claimed.DisplayID+"/claim", map[string]any{"agent_id": "tester"}).expectStatus(t, http.StatusOK)
	f.finish(t, review.DisplayID, true)
	f.finish(t, closed.DisplayID, false)
	f.do(http.MethodPost, "/memories", map[string]any{"body": "A note"}).expectStatus(t, http.StatusCreated)

	var project struct {
		Name string `json:"name"`
	}
	f.do(http.MethodGet, "", nil).expectStatus(t, http.StatusOK).decodeData(t, &project)
	want := strings.Join([]string{
		"# Hadron: " + project.Name + " (" + f.code + ")",
		"",
		"## Project notes (remembered)",
		"- A note",
		"",
		"## In progress",
		"- " + claimed.DisplayID + " [in_progress] Claimed work — tester (you), started just now, attempt 1",
		"",
		"## Ready now (unblocked; active wave first, then by priority)",
		"- " + first.DisplayID + " [medium/feature] Ready work",
		"- " + gate.DisplayID + " [medium/feature] Gate: phase one",
		"",
		"## Blocked (finish the blockers first)",
		"- " + waits.DisplayID + " Work that waits — blocked by " + first.DisplayID,
		"",
		"## Recently closed",
		"- " + closed.DisplayID + ` Closed work — "Built"`,
		"",
		"## In review, awaiting human (1)",
		"- " + review.DisplayID + " Reviewed work",
		"",
		"## Workflow reminders",
		"- Search before creating: hadron_search_tickets (avoid duplicates; link overlaps with hadron_link_tickets)",
		"- Claim before working: hadron_claim_ticket (blocked tickets cannot be claimed)",
		"- Complete with evidence: hadron_complete_ticket requires a summary; include commit_sha and verification",
		"- Learned something durable (a convention, gotcha, or decision)? Store it with hadron_remember",
		"",
	}, "\n")
	if got := f.briefing(t); got != want {
		t.Errorf("the briefing of a project without lanes:\n%s\n\nwant:\n%s", got, want)
	}

	// More ready than fit: the pointer of old.
	for i := 0; i < 5; i++ {
		f.ticket(t, "More ready work", map[string]any{"status": "ready"})
	}
	wantLines(t, f.briefing(t), "(2 more — use hadron_next_ticket to claim the top one)")
}

// threeWaveNext is a next line of the length the live lane had: about 600
// characters, twice the old limit, with the step that matters last.
const threeWaveNext = "Deployed main at the last merge. Now repeat the fresh-session resume test on the briefing, then close its ticket and wave 1. " +
	"Three runs are building: the lane gates and the deploy records in wave 3, and the backups in wave 2. " +
	"As each pull request goes green: merge it, post the merged event, end the run, and close the ticket from its pull request. " +
	"Then start the settings ticket, and after it the cap rules, one run each, never more than the cap. " +
	"The transition rules wait for the owner's answers to the five questions about them: do not start that ticket on a guess. " +
	"When wave 3 is merged, deploy it, record the deploy, and plan the documents wave."

// liveLane is the lane of TestIgniteResumeThreeOpenWaves, for the tests that
// read other things off the same shape.
type liveLane struct {
	*laneFixture
	lane                                      laneView
	w0, w1, w2, w3, w4                        waveView
	restore, ignite, schema, buttons, backups createdTicket
	deploys, gates, settings, rules, final    createdTicket
	outside, waits, reviewed                  createdTicket
	telemetry                                 []createdTicket
	runs                                      []string // backups, deploys, gates
}

// ageRun sets a run's start back without that reading as an update of the
// run: the update trigger stamps updated_at, so created_at is moved past it.
func (f *laneFixture) ageRun(t *testing.T, run string, minutes int) {
	t.Helper()
	f.exec(t, `UPDATE agent_runs SET started_at = NOW() - $2 * INTERVAL '1 minute', created_at = clock_timestamp() WHERE id = $1`, run, minutes)
}

// newLiveLane builds the shape of the live lane at the third resume test
// (round 3 of HDN-101), which is round 2's with what that test tripped on
// added. Round 2: three open waves at once (one merged whose only ticket is
// in review and deployed, two active), a ticket nobody claimed that has a
// running run and is blocked by another ticket of its wave, the lane at its
// agent cap, a next line of about 600 characters, and decisions about a lane
// ticket answered after next was set. Round 3: a wave closed moments ago
// that has a deploy record, eight blocked tickets in the lane's waves (one
// of them blocked by four) and one outside, a ticket the goal names that is
// in no wave yet, a run that started a minute before its ticket was claimed,
// and runs whose last sign of life is an event, a log entry, and long ago.
func newLiveLane(t *testing.T) *liveLane {
	t.Helper()
	f := newLaneFixture(t)
	l := &liveLane{laneFixture: f}
	f.do(http.MethodPost, "/lanes", map[string]any{"name": "Phase three", "goal": "Deploys, gates and roles.", "coordinator": "coord-1"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &l.lane)
	lane := l.lane
	f.exec(t, `UPDATE lanes SET agent_cap = 3 WHERE id = $1`, lane.ID)
	l.w0, l.w1, l.w2 = f.wave(t, lane.DisplayID, "Restore"), f.wave(t, lane.DisplayID, "Ignite briefing"), f.wave(t, lane.DisplayID, "Schema")
	l.w3, l.w4 = f.wave(t, lane.DisplayID, "Deploys and gates"), f.wave(t, lane.DisplayID, "Telemetry")

	ready := map[string]any{"status": "ready"}
	l.restore = f.ticket(t, "Restore from a backup", ready)
	l.ignite = f.ticket(t, "The briefing's lane section", ready)
	l.schema = f.ticket(t, "Schema for deploys", ready)
	l.buttons = f.ticket(t, "Status buttons", ready)
	l.backups = f.ticket(t, "Backups through the plugin", ready)
	l.deploys = f.ticket(t, "Deploy records", ready)
	l.gates = f.ticket(t, "Lane gates", ready)
	l.settings = f.ticket(t, "Settings and thresholds", ready)
	l.rules = f.ticket(t, "Transition rules, once the owner has decided them and the five questions about them are answered", ready)
	l.outside = f.ticket(t, "Telemetry", ready)
	l.reviewed = f.ticket(t, "Reviewed outside the lane", ready)
	blockedBy := func(ticket createdTicket, blockers ...createdTicket) {
		t.Helper()
		ids := make([]string, len(blockers))
		for i, b := range blockers {
			ids[i] = b.DisplayID
		}
		f.do(http.MethodPost, "/tickets/"+ticket.DisplayID+"/dependencies", map[string]any{"blocked_by": ids}).expectStatus(t, http.StatusOK)
	}
	blockedBy(l.gates, l.deploys)
	// The last wave: six tickets that wait on the transition rules, and the
	// final gate, which waits on four.
	w4 := []string{}
	for i := 1; i <= 6; i++ {
		ticket := f.ticket(t, fmt.Sprintf("Telemetry part %d", i), ready)
		blockedBy(ticket, l.rules)
		l.telemetry = append(l.telemetry, ticket)
		w4 = append(w4, ticket.DisplayID)
	}
	l.final = f.ticket(t, "Final check of the phase", ready)
	blockedBy(l.final, l.deploys, l.gates, l.settings, l.rules)
	l.waits = f.ticket(t, "Waits outside the lane", ready)
	blockedBy(l.waits, l.outside)
	// The goal names a ticket that is in no wave yet.
	f.do(http.MethodPatch, "/lanes/"+lane.DisplayID, map[string]any{"goal": "Deploys, gates and roles, then " + l.outside.DisplayID + "."}).expectStatus(t, http.StatusOK)

	f.setTickets(t, l.w0.DisplayID, "plan", l.restore.DisplayID)
	f.setTickets(t, l.w1.DisplayID, "plan", l.ignite.DisplayID)
	f.setTickets(t, l.w2.DisplayID, "plan", l.schema.DisplayID, l.buttons.DisplayID, l.backups.DisplayID)
	f.setTickets(t, l.w3.DisplayID, "plan", l.deploys.DisplayID, l.gates.DisplayID, l.settings.DisplayID, l.rules.DisplayID)
	f.setTickets(t, l.w4.DisplayID, "plan", append(w4, l.final.DisplayID)...)
	f.moveLane(t, lane.DisplayID, "active")
	for _, w := range []waveView{l.w0, l.w1, l.w2, l.w3} {
		f.moveWave(t, w.DisplayID, "active")
	}

	// Wave 0: merged, deployed with a deploy record, and closed a moment ago.
	f.event(t, l.restore.DisplayID, "merged", map[string]any{"pr_number": 58, "commit_sha": "abc1234"})
	f.finish(t, l.restore.DisplayID, false)
	f.moveWave(t, l.w0.DisplayID, "merged")
	f.do(http.MethodPost, "/waves/"+l.w0.DisplayID+"/deploys", map[string]any{"environment": "production", "version": "rev-11"}).expectStatus(t, http.StatusCreated)
	f.do(http.MethodPost, "/deploys/"+l.w0.DisplayID+"/finish", map[string]any{"status": "succeeded"}).expectStatus(t, http.StatusOK)
	f.moveWave(t, l.w0.DisplayID, "closed")
	// Wave 1: merged, its one ticket still in review, with a deployed event
	// posted by hand and no deploy record.
	f.event(t, l.ignite.DisplayID, "pr_opened", map[string]any{"pr_number": 61, "pr_url": "https://example.com/pr/61"})
	f.finish(t, l.ignite.DisplayID, true)
	f.event(t, l.ignite.DisplayID, "merged", map[string]any{"pr_number": 61, "commit_sha": "abc1234"})
	f.moveWave(t, l.w1.DisplayID, "merged")
	// Wave 2: two tickets done and deployed the same way, the third being built.
	for i, ticket := range []createdTicket{l.schema, l.buttons} {
		f.event(t, ticket.DisplayID, "merged", map[string]any{"pr_number": 59 + i, "commit_sha": "abc1234"})
		f.finish(t, ticket.DisplayID, false)
	}
	for _, ticket := range []createdTicket{l.ignite, l.schema, l.buttons} {
		f.event(t, ticket.DisplayID, "deployed", map[string]any{"deploy_id": "rev-10"})
	}
	f.finish(t, l.reviewed.DisplayID, true)

	// Three runs, the lane's cap. The first started a minute before its
	// ticket was claimed and was last heard of when it was: 43 minutes ago.
	// The second wrote to its ticket's log. The third is on a ticket nobody
	// claimed, which waits on another ticket of its wave: its pull request
	// event carries the run.
	for _, r := range []struct{ ticket, label string }{{l.backups.DisplayID, "impl-c"}, {l.deploys.DisplayID, "impl-a"}, {l.gates.DisplayID, "impl-b"}} {
		run := f.startRun(t, map[string]any{"role": "implementer", "model": "model-a", "label": r.label, "ticket": r.ticket})
		l.runs = append(l.runs, run.ID)
	}
	f.do(http.MethodPost, "/tickets/"+l.backups.DisplayID+"/claim", map[string]any{"agent_id": "impl-c"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/tickets/"+l.deploys.DisplayID+"/claim", map[string]any{"agent_id": "impl-a"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/tickets/"+l.deploys.DisplayID+"/log", map[string]any{"event_type": "progress", "message": "Schema read; writing the repository"}).expectStatus(t, http.StatusCreated)
	f.do(http.MethodPost, "/tickets/"+l.gates.DisplayID+"/events", map[string]any{
		"type": "pr_opened", "data": map[string]any{"pr_number": 63, "pr_url": "https://example.com/pr/63"}, "run_id": l.runs[2],
	}).expectStatus(t, http.StatusCreated)
	f.ageRun(t, l.runs[0], 44)
	f.exec(t, `UPDATE tickets SET started_at = NOW() - INTERVAL '43 minutes' WHERE id = $1`, l.backups.ID)
	f.exec(t, `UPDATE execution_log SET timestamp = NOW() - INTERVAL '43 minutes' WHERE ticket_id = $1`, l.backups.ID)

	// One question answered before next was said, two after, and one about
	// a ticket outside the lane.
	answer := func(key, ticket, chosen string) {
		t.Helper()
		f.ts.ask(f.project, map[string]any{"key": key, "question": "Which rule?", "ticket_id": ticket})
		f.do(http.MethodPost, "/decisions/"+key+"/answer", map[string]any{"chosen": chosen, "decided_by": "owner"}).expectStatus(t, http.StatusOK)
	}
	answer("LT-0", l.rules.DisplayID, "known when next was said")
	f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/next", map[string]any{"next": threeWaveNext}).expectStatus(t, http.StatusOK)
	answer("LT-1", l.rules.DisplayID, "a wave closes only when its tickets are done")
	answer("LT-2", l.rules.DisplayID, "a lane closes only at its gate")
	answer("OT-1", l.outside.DisplayID, "not the lane's")
	if n := len(threeWaveNext); n < 550 || n > 700 {
		t.Fatalf("the next line of the test has %d characters, want about 600", n)
	}
	return l
}

// TestIgniteResumeThreeOpenWaves is rounds 2 and 3 of HDN-101: the whole
// Lanes section, and the lists around it, of a lane in the shape the live
// one had when a fresh session could not resume it without a guess. See
// newLiveLane for the shape.
func TestIgniteResumeThreeOpenWaves(t *testing.T) {
	f := newLiveLane(t)
	lane, w0, w1, w2, w3, w4 := f.lane, f.w0, f.w1, f.w2, f.w3, f.w4
	briefing, schema, buttons, backups := f.ignite, f.schema, f.buttons, f.backups
	deploys, gates, settings, rules, outside, reviewed := f.deploys, f.gates, f.settings, f.rules, f.outside, f.reviewed
	runs := f.runs

	got := f.briefingFor(t, "fresh-2")
	mark := func(w waveView) string { return " (lane " + lane.DisplayID + ", wave " + w.DisplayID + ")" }
	byHand := "(last deployed rev-10, 0 min ago; the wave has no deploy record)"
	var waiting []string
	for _, ticket := range f.telemetry {
		waiting = append(waiting, ticket.DisplayID+" [ready, blocked by "+rules.DisplayID+"]")
	}
	four := strings.Join([]string{deploys.DisplayID, gates.DisplayID, settings.DisplayID, rules.DisplayID}, ", ")
	waiting = append(waiting, f.final.DisplayID+" [ready, blocked by "+four+"]")
	wantLanes := strings.Join(append(append([]string{
		"## Lanes (1 active)",
		"### " + lane.DisplayID + " Phase three (active)",
		// What the last write was: a coordinator that set next and stopped
		// is not said to be live.
		"Coordinator: coord-1, last write to the lane 0 min ago (it set Next); you asked as fresh-2. " + f.liveElsewhere(lane.DisplayID),
		"Goal: Deploys, gates and roles, then " + outside.DisplayID + ".",
		// No wave is "current"; each count is of tickets done; a deploy is
		// of the merged tickets only, and one read off ticket events with no
		// deploy record says so.
		"Waves: " + w0.DisplayID + " closed, 1/1 done; " +
			w1.DisplayID + " merged, 0/1 done, 1 of 1 merged ticket carries a deployed event " + byHand + "; " +
			w2.DisplayID + " active, 2/3 done, 2 of 2 merged tickets carry a deployed event " + byHand + ", 1 not merged yet; " +
			w3.DisplayID + " active, 0/4 done; " + w4.DisplayID + " planned, 0/7 done",
		// The wave closed a moment ago is still here, with its deploy record.
		"Last deploys (open waves, and waves closed in the last 24h): " + w0.DisplayID + " (closed 0 min ago) rev-11 to production succeeded 0 min ago",
		"Wave " + w1.DisplayID + ` "Ignite briefing", merged, awaiting close (1 ticket not done yet). 1 ticket, in order:`,
		// Status and stage are labelled: in_review is a word of both.
		"- " + briefing.DisplayID + " [status in_review, stage deployed] The briefing's lane section: deployed rev-10, 0 min ago; PR #61",
		"Wave " + w2.DisplayID + ` "Schema", active. 3 tickets, in order:`,
		"- " + schema.DisplayID + " [status done, stage deployed] Schema for deploys: deployed rev-10, 0 min ago",
		"- " + buttons.DisplayID + " [status done, stage deployed] Status buttons: deployed rev-10, 0 min ago",
		"- " + backups.DisplayID + " [status in_progress, stage building] Backups through the plugin: no milestone yet; running: implementer (impl-c), 44 min",
		"Wave " + w3.DisplayID + ` "Deploys and gates", active. 4 tickets, in order:`,
		"- " + deploys.DisplayID + " [status in_progress, stage building] Deploy records: no milestone yet; running: implementer (impl-a), 0 min",
		"- " + gates.DisplayID + " [status ready, stage in_ci] Lane gates: pr_opened #63, 0 min ago; PR #63 https://example.com/pr/63; running, ticket not claimed (a run does not claim): implementer (impl-b), 0 min; blocked by " + deploys.DisplayID,
		"- " + settings.DisplayID + " [status ready] Settings and thresholds: no milestone yet",
		"- " + rules.DisplayID + " [status ready] " + rules.Title + ": no milestone yet",
		// Every blocked ticket of the lane is here with what blocks it.
		"Unfinished in other waves:",
		"- " + w4.DisplayID + " (planned): " + strings.Join(waiting, ", "),
		runsHeading(3, 3),
		"- implementer, model-a, " + backups.DisplayID + ", running 44 min (impl-c), last sign 43 min ago: ticket log entry (started), run " + runs[0],
		"- implementer, model-a, " + deploys.DisplayID + ", running 0 min (impl-a), last sign 0 min ago: ticket log entry (progress), run " + runs[1],
		"- implementer, model-a, " + gates.DisplayID + ", running 0 min (impl-b), PR #63, last sign 0 min ago: pr_opened #63, run " + runs[2],
		"Next: " + threeWaveNext + " (said 0 min ago)",
		"Decided since `Next:` was said (2, newest first):",
		"- LT-2 (ticket " + rules.DisplayID + `): "a lane closes only at its gate", by owner, recorded 0 min ago`,
		"- LT-1 (ticket " + rules.DisplayID + `): "a wave closes only when its tickets are done", by owner, recorded 0 min ago`,
	}, f.laneHints(lane.DisplayID)...), f.lanesClose()...), "\n")
	lanes := section(got, "Lanes")
	if lanes != wantLanes {
		t.Errorf("Lanes section:\n%s\n\nwant:\n%s", lanes, wantLanes)
	}
	// The section's length is held. Round 2's build printed 31 lines for
	// this lane; round 3 adds the seven of the write calls and the last
	// deploys of the wave just closed, and drops the line that ended a run.
	// HDN-32 adds two write calls (a ticket log entry, and planning a wave);
	// nothing of stale, overdue or a gate is printed for a lane that has
	// none of them.
	t.Logf("the Lanes section of the live shape: %d lines, %d characters", len(strings.Split(lanes, "\n")), len(lanes))
	if n := len(strings.Split(lanes, "\n")); n != 40 {
		t.Errorf("the Lanes section of the live shape has %d lines, want 40", n)
	}
	if len(rules.Title) <= 70 {
		t.Fatal("the long title of the test is no longer than the old limit")
	}

	wantReady := strings.Join([]string{
		"## Ready now (unblocked)",
		"A lane is active: what to do next is its `Next:` line above, not the top of this list.",
		lane.DisplayID + " is at its agent cap (3 running, cap 3): start none of its ready tickets until a run ends. The cap is the owner's to change, with an owner key.",
		"In a lane's waves, in wave order:",
		"- " + settings.DisplayID + " [medium/feature] Settings and thresholds" + mark(w3),
		"- " + rules.DisplayID + " [medium/feature] " + rules.Title + mark(w3),
		// The goal names it, and it is in no wave: not "outside the lane".
		"Not yet planned into a wave (a lane's goal may name them):",
		"- " + outside.DisplayID + " [medium/feature] Telemetry",
	}, "\n")
	if ready := section(got, "Ready now"); ready != wantReady {
		t.Errorf("Ready now:\n%s\n\nwant:\n%s", ready, wantReady)
	}
	// One clock for a ticket that has a run: the run's, as on its line in
	// the Lanes section. The claim came a minute later and is not shown; a
	// ticket without a run says when it was claimed.
	wantLines(t, section(got, "In progress"),
		"- "+backups.DisplayID+" [in_progress] Backups through the plugin — impl-c, running: implementer (impl-c), 44 min, attempt 1"+mark(w2))
	// Nine tickets are blocked: every one is listed, the lane's eight first
	// and in the order of the plan.
	wantBlocked := []string{
		"## Blocked (finish the blockers first)",
		"- " + gates.DisplayID + " Lane gates — blocked by " + deploys.DisplayID + mark(w3) + "; running, ticket not claimed (a run does not claim): implementer (impl-b), 0 min",
	}
	for _, ticket := range f.telemetry {
		wantBlocked = append(wantBlocked, "- "+ticket.DisplayID+" "+ticket.Title+" — blocked by "+rules.DisplayID+mark(w4))
	}
	wantBlocked = append(wantBlocked,
		"- "+f.final.DisplayID+" Final check of the phase — blocked by "+four+mark(w4),
		"- "+f.waits.DisplayID+" Waits outside the lane — blocked by "+outside.DisplayID)
	if blocked, want := section(got, "Blocked"), strings.Join(wantBlocked, "\n"); blocked != want {
		t.Errorf("Blocked:\n%s\n\nwant:\n%s", blocked, want)
	}
	wantLines(t, section(got, "In review"),
		"## In review (2)",
		"- "+briefing.DisplayID+" The briefing's lane section — in review (lane "+lane.DisplayID+", wave "+w1.DisplayID+"): the lane's coordinator closes it",
		"- "+reviewed.DisplayID+" Reviewed outside the lane — awaiting human")
	for _, gone := range []string{"(current)", "Current wave", "finished,", "awaiting human (", "Outside any lane", "In no wave of", "LT-0", "OT-1", "started just now",
		"last heartbeat", "appears to be live", "[in_review, ", ", started "} {
		if strings.Contains(got, gone) {
			t.Errorf("the briefing still says %q:\n%s", gone, got)
		}
	}
	// Every open ticket of the lane's waves is in the Lanes section by name.
	for _, ticket := range append([]createdTicket{briefing, backups, deploys, gates, settings, rules, f.final}, f.telemetry...) {
		if !strings.Contains(lanes, ticket.DisplayID+" [") {
			t.Errorf("%s is an open ticket of the lane and is not in its section:\n%s", ticket.DisplayID, lanes)
		}
	}

	// A ready, unblocked ticket that has a running run is being worked on:
	// its wave says so, Ready now does not offer it, and the lane is over
	// its cap. Run and claim then count in the same unit, past an hour too.
	over := f.startRun(t, map[string]any{"role": "reviewer", "ticket": settings.DisplayID})
	f.startRun(t, map[string]any{"role": "implementer", "label": "impl-d", "ticket": settings.DisplayID})
	f.ageRun(t, over.ID, 150)
	f.exec(t, `UPDATE tickets SET started_at = NOW() - INTERVAL '150 minutes' WHERE id = $1`, backups.ID)
	got = f.briefingFor(t, "fresh-2")
	wantLines(t, got,
		"- "+settings.DisplayID+" [status ready] Settings and thresholds: no milestone yet; running, ticket not claimed (a run does not claim): reviewer, 2h, OVERDUE by 1h, and 1 more run",
		// The ticket's log has an entry younger than the run, whoever wrote
		// it: here the server, when the ticket was named as a blocker.
		"- reviewer, model not recorded, "+settings.DisplayID+", running 2h, OVERDUE by 1h (a run of role reviewer is due within 45 min), last sign 0 min ago: ticket log entry (progress), run "+over.ID,
		lane.DisplayID+" is at its agent cap (5 running, cap 3): start none of its ready tickets until a run ends. The cap is the owner's to change, with an owner key.",
		"- "+backups.DisplayID+" [in_progress] Backups through the plugin — impl-c, running: implementer (impl-c), 44 min, attempt 1"+mark(w2))
	if ready := section(got, "Ready now"); strings.Contains(ready, settings.DisplayID+" ") || !strings.Contains(ready, rules.DisplayID+" ") || strings.Contains(ready, "more: GET") {
		t.Errorf("Ready now with a run on a ready ticket:\n%s", ready)
	}

	// A decision about the lane itself counts as one about its tickets does.
	f.ts.ask(f.project, map[string]any{"key": "LQ-9", "question": "Stop at a gate?", "lane_id": lane.DisplayID})
	f.do(http.MethodPost, "/decisions/LQ-9/answer", map[string]any{"chosen": "no gate", "decided_by": "owner"}).expectStatus(t, http.StatusOK)
	wantLines(t, f.briefing(t),
		"Decided since `Next:` was said (3, newest first):",
		"- LQ-9 (lane "+lane.DisplayID+`): "no gate", by owner, recorded 0 min ago`)

	// A deploy record of wave 1, with the revision of wave 0's: the server
	// writes the deployed events, which read as what went where, the wave's
	// own line says "deployed" and leaves which deploy and when to Last
	// deploys, and that line has both waves, the closed one too.
	f.do(http.MethodPost, "/waves/"+w1.DisplayID+"/deploys", map[string]any{"environment": "production", "version": "rev-11"}).expectStatus(t, http.StatusCreated)
	f.do(http.MethodPost, "/deploys/"+w1.DisplayID+"/finish", map[string]any{"status": "succeeded"}).expectStatus(t, http.StatusOK)
	lanes = section(f.briefing(t), "Lanes")
	wantLines(t, lanes,
		"Last deploys (open waves, and waves closed in the last 24h): "+w0.DisplayID+" (closed 0 min ago) rev-11 to production succeeded 0 min ago; "+
			w1.DisplayID+" rev-11 to production succeeded 0 min ago",
		"Wave "+w1.DisplayID+` "Ignite briefing", deployed, awaiting close (1 ticket not done yet). 1 ticket, in order:`,
		"- "+briefing.DisplayID+" [status in_review, stage deployed] The briefing's lane section: deployed rev-11 to production, 0 min ago; PR #61")
	if !strings.Contains(lanes, "; "+w1.DisplayID+" deployed, 0/1 done, 1 of 1 merged ticket carries a deployed event; "+w2.DisplayID+" active, 2/3 done, 2 of 2 merged tickets carry a deployed event "+byHand+", 1 not merged yet; ") {
		t.Errorf("a wave with a deploy record says which deploy twice, or one without does not say where its count comes from:\n%s", lanes)
	}
	// A wave that closed more than a day ago leaves the line, and a
	// cancelled one is never on it.
	f.exec(t, `UPDATE waves SET closed_at = NOW() - INTERVAL '25 hours' WHERE id = $1`, w0.ID)
	wantLines(t, section(f.briefing(t), "Lanes"),
		"Last deploys (open waves, and waves closed in the last 24h): "+w1.DisplayID+" rev-11 to production succeeded 0 min ago")

	// Every ticket of wave 2 finished, one of them cancelled.
	f.do(http.MethodPost, "/tickets/"+backups.DisplayID+"/transition", map[string]any{"status": "cancelled", "reason": "not needed"}).expectStatus(t, http.StatusOK)
	wantLines(t, f.briefing(t), "Wave "+w2.DisplayID+` "Schema", active, every ticket finished: awaiting merged. 3 tickets, in order:`)
	if lanes = section(f.briefing(t), "Lanes"); !strings.Contains(lanes, w2.DisplayID+" active, 2/3 done, 1 cancelled, 2 of 2 merged tickets carry a deployed event "+byHand+"; ") {
		t.Errorf("a wave with a cancelled ticket does not count it apart:\n%s", lanes)
	}
}

// TestIgniteResumeNext is round 2, fault 1: next is printed whole up to 2000
// characters, and a longer one is cut at the end of a sentence with a line
// that says so and where the rest is.
func TestIgniteResumeNext(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Long next")
	f.moveLane(t, lane.DisplayID, "active")
	sentence := "Each sentence of this next line is one more step. "
	// Next is stored as sent; the briefing is what cuts it.
	f.exec(t, `UPDATE lanes SET next = $2, next_updated_at = NOW() WHERE id = $1`, lane.ID, strings.Repeat(sentence, 50)+"The last step.")
	kept := strings.TrimSpace(strings.Repeat(sentence, 2000/len(sentence)))
	wantLines(t, f.briefing(t),
		"Next: "+kept+" (said 0 min ago)",
		"(Next is longer than 2000 characters and is cut at a sentence: the whole of it is in GET "+f.base+"/lanes/"+lane.DisplayID+")")
}
