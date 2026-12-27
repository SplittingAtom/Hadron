package api_test

import (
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
		"Coordinator: coord-1, last heartbeat 0 min ago; you asked as fresh-1. " + liveElsewhere,
		"Goal: " + resumeGoal,
		"Waves: " + w1 + " merged, 2/2 finished, 1 of 2 merged tickets deployed (not " + r.merged.DisplayID + "); " + w2 + " planned, 0/4 finished (current); " + w3 + " planned, 0/1 finished",
		w1 + " is merged with nothing unfinished and still open: the coordinator closes it once its deploy is checked and finished (POST " +
			r.base + "/waves/" + w1 + `/transition {"status":"closed"}; hadron wave close ` + w1 + ").",
		"Current wave " + w2 + ` "Briefing", planned, 4 tickets in order:`,
		"- " + r.inReview.DisplayID + " [in_review, in_review] Work in review: ci pass, 0 min ago",
		"- " + r.building.DisplayID + " [in_progress, building] Work being built: no milestone yet",
		"- " + r.ready.DisplayID + " [ready] Work to start: no milestone yet",
		"- " + r.blocked.DisplayID + " [ready] Work that waits: no milestone yet",
		"Unfinished in other waves:",
		"- " + w3 + " (planned): " + r.later.DisplayID + " [backlog]",
		"Running: no runs (agent cap 2)",
		"Next: Merge " + r.inReview.DisplayID + ", deploy, then close wave 1. (said 0 min ago)",
	}, r.laneHints(lane)...), lanesFooter), "\n")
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
	wantLines(t, r.briefing(t), "Waves: "+w1+" merged, 2/2 finished, 1 of 2 merged tickets deployed (not "+r.merged.DisplayID+"); "+
		r.second.DisplayID+" planned, 0/4 finished (current); "+r.third.DisplayID+" planned, 0/1 finished")

	r.event(t, r.merged.DisplayID, "deployed", map[string]any{"deploy_id": "rev-10"})
	r.exec(t, `UPDATE ticket_events SET occurred_at = occurred_at - INTERVAL '30 minutes' WHERE type = 'deployed' AND ticket_id = $1`, r.deployed.ID)
	if got := r.briefing(t); !strings.Contains(got, "Waves: "+w1+" merged, 2/2 finished, deployed rev-10, 0 min ago; ") {
		t.Errorf("a wave whose merged work is all deployed does not say so:\n%s", section(got, "Lanes"))
	}

	// In the current wave: merged and not deployed, then deployed, then
	// deployed with a later event on top.
	ticket := r.inReview.DisplayID
	r.event(t, ticket, "merged", map[string]any{"pr_number": 56, "commit_sha": "def5678"})
	wantLines(t, r.briefing(t), "- "+ticket+" [in_review, merged] Work in review: merged #56, 0 min ago; not deployed")
	if got := r.briefing(t); !strings.Contains(got, r.second.DisplayID+" planned, 0/4 finished, not deployed (current)") {
		t.Errorf("a wave with merged work and no deploy does not say so:\n%s", section(got, "Lanes"))
	}
	r.event(t, ticket, "deployed", map[string]any{"deploy_id": "rev-11"})
	wantLines(t, r.briefing(t), "- "+ticket+" [in_review, deployed] Work in review: deployed rev-11, 0 min ago")
	r.exec(t, `UPDATE ticket_events SET occurred_at = occurred_at - INTERVAL '20 minutes' WHERE ticket_id = $1`, r.inReview.ID)
	r.event(t, ticket, "fix_round", map[string]any{"round": 1, "reason": "review"})
	wantLines(t, r.briefing(t), "- "+ticket+" [in_review, building] Work in review: fix_round 1, 0 min ago; deployed rev-11, 20 min ago")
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
		"Current wave "+w2+` "Briefing", planned, 4 tickets in order:`,
		"Current wave "+w3+` "Documents", active, 1 ticket in order:`)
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
		"Waves: "+w1+" closed; "+w2+" planned, 0/4 finished (current); "+w3+" cancelled",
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
// write is an operation of the API document.
func TestIgniteAddressesWork(t *testing.T) {
	r := newResumeLane(t)
	// Enough of everything that every pointer to "more" is printed.
	var extra []string
	for i := 0; i < 14; i++ {
		extra = append(extra, r.ticket(t, "Filler", map[string]any{"status": "ready"}).DisplayID)
		r.run(t, map[string]any{"lane": r.lane.DisplayID})
		r.ts.ask(r.project, map[string]any{"key": "Q-" + string(rune('A'+i)), "question": "Well?", "lane_id": r.lane.DisplayID})
	}
	r.setTickets(t, r.third.DisplayID, "more", extra...)
	r.setTickets(t, r.second.DisplayID, "more", append([]string{r.inReview.DisplayID}, extra...)...)
	r.setTickets(t, r.third.DisplayID, "more", append([]string{r.later.DisplayID}, extra[:0]...)...)
	// Nobody is coordinating, so the way to take over is printed too.
	r.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '3 hours', goal = $2 WHERE id = $1`, r.lane.ID, strings.Repeat("A long goal. ", 200))

	briefing := r.briefing(t)
	for _, pointer := range []string{"more: GET " + r.base + "/lanes/", "more: GET " + r.base + "/runs?", "more: GET " + r.base + "/decisions?",
		"more: GET " + r.base + "/tickets?", "is cut at a sentence", "To take it over"} {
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
			r.ts.do(method, address, r.project.APIKey, nil).expectStatus(t, http.StatusOK)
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
		"- "+r.building.DisplayID+" [in_progress] Work being built — impl-2 (you), started just now, attempt 1"+mark(r.second))
	wantLines(t, section(briefing, "Blocked"),
		"- "+r.blocked.DisplayID+" Work that waits — blocked by "+r.ready.DisplayID+mark(r.second))
	wantLines(t, section(briefing, "In review"),
		"## In review, awaiting human (1)",
		"- "+r.inReview.DisplayID+" Work in review"+mark(r.second))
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
		"Outside any lane (not the lane's next step):",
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

// TestIgniteCoordinator is fault 6: the briefing tells the session that asks
// whether the lane is its own, whether another coordinator is live, or
// whether nobody is, from the coordinator named and the last heartbeat.
func TestIgniteCoordinator(t *testing.T) {
	r := newResumeLane(t)
	lane := r.lane.DisplayID
	takeOver := "To take it over, name yourself (PATCH " + r.base + "/lanes/" + lane + ` {"coordinator":"<your id>"}; hadron lane edit ` + lane + " --coordinator=<your id>)."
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

	// A recent heartbeat.
	check("coord-1", "Coordinator: coord-1 (you), last heartbeat 0 min ago. This lane is yours to carry on.")
	check("fresh-1", "Coordinator: coord-1, last heartbeat 0 min ago; you asked as fresh-1. "+liveElsewhere)
	check("", "Coordinator: coord-1, last heartbeat 0 min ago; you gave no ?agent=. "+liveElsewhere)
	r.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '29 minutes' WHERE id = $1`, r.lane.ID)
	check("fresh-1", "Coordinator: coord-1, last heartbeat 29 min ago; you asked as fresh-1. "+liveElsewhere)

	// An old one: nobody is live, and the lane can be taken over.
	r.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '31 minutes' WHERE id = $1`, r.lane.ID)
	check("fresh-1", "Coordinator: coord-1, last heartbeat 31 min ago; you asked as fresh-1. No coordinator appears to be live (no heartbeat for over 30 min). "+takeOver)
	check("coord-1", "Coordinator: coord-1 (you), last heartbeat 31 min ago. This lane is yours to carry on.")

	// None at all.
	r.exec(t, `UPDATE lanes SET last_heartbeat_at = NULL WHERE id = $1`, r.lane.ID)
	check("coord-1", "Coordinator: coord-1 (you), no heartbeat yet. This lane is yours to carry on.")
	check("fresh-1", "Coordinator: coord-1, no heartbeat yet; you asked as fresh-1. Nobody appears to be working on it. "+takeOver)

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
