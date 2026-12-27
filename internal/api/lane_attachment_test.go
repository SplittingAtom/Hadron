package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// HDN-97: runs, events and decisions stay attached to the lane they belong
// to.

type attachedRun struct {
	ID              string `json:"id"`
	LaneID          string `json:"lane_id"`
	WaveID          string `json:"wave_id"`
	LaneDisplayID   string `json:"lane_display_id"`
	WaveDisplayID   string `json:"wave_display_id"`
	TicketDisplayID string `json:"ticket_display_id"`
	Warning         string `json:"warning"`
}

func (f *laneFixture) startRun(t *testing.T, body map[string]any) attachedRun {
	t.Helper()
	var run attachedRun
	f.do(http.MethodPost, "/runs", body).expectStatus(t, http.StatusCreated).decodeData(t, &run)
	return run
}

// closeWave takes a wave from planned to closed, with its tickets done: a
// wave closes only when they are.
func (f *laneFixture) closeWave(t *testing.T, wave string) {
	t.Helper()
	f.finishWave(t, wave)
	for _, status := range []string{"active", "merged", "closed"} {
		f.moveWave(t, wave, status)
	}
}

// ac-1, first half: a run started with only a ticket is in that ticket's
// open wave and lane, counts against the agent cap and is listed by lane.
func TestRunWithOnlyATicketJoinsTheTicketsWave(t *testing.T) {
	f := newLaneFixture(t)
	var lane laneView
	f.asOwner(http.MethodPost, "/lanes", map[string]any{"name": "Runs by ticket", "agent_cap": 1}).
		expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	wave := f.wave(t, lane.DisplayID, "first")
	ticket := f.ticket(t, "In the wave", nil)
	loose := f.ticket(t, "In no wave", nil)
	f.setTickets(t, wave.DisplayID, "plan", ticket.DisplayID)
	f.moveLane(t, lane.DisplayID, "active")
	f.moveWave(t, wave.DisplayID, "active")
	f.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '1 hour' WHERE id = $1`, lane.ID)

	first := f.startRun(t, map[string]any{"ticket": ticket.DisplayID})
	if first.LaneID != lane.ID || first.WaveID != wave.ID || first.LaneDisplayID != lane.DisplayID || first.WaveDisplayID != wave.DisplayID {
		t.Fatalf("a run with only a ticket = %+v, want lane %s and wave %s", first, lane.DisplayID, wave.DisplayID)
	}
	if first.Warning != "" {
		t.Errorf("the first run of a lane capped at 1 was warned about: %q", first.Warning)
	}
	if beat := f.getLane(t, lane.DisplayID).LastHeartbeatAt; beat == nil || time.Since(*beat) > time.Minute {
		t.Errorf("the run was not a heartbeat of its lane: %v", beat)
	}

	// It counts against the cap: the next one, by UUID this time, is over it.
	second := f.startRun(t, map[string]any{"ticket": ticket.ID, "role": "reviewer"})
	if second.LaneID != lane.ID || !strings.Contains(second.Warning, "over agent cap 2/1") {
		t.Errorf("the second run = %+v, want it in the lane with the cap warning", second)
	}
	if entries := f.log(t, lane.DisplayID, "kind=cap_exceeded"); len(entries) != 1 || entries[0].WaveID != wave.ID {
		t.Errorf("cap_exceeded entries = %+v, want one in the wave", entries)
	}

	// And it is listed by lane and by wave.
	for _, query := range []string{"lane=" + lane.DisplayID, "wave=" + wave.DisplayID} {
		var runs []attachedRun
		f.do(http.MethodGet, "/runs?"+query, nil).expectStatus(t, http.StatusOK).decodeItems(t, &runs)
		if len(runs) != 2 {
			t.Errorf("GET /runs?%s lists %d runs, want 2", query, len(runs))
		}
	}

	// The lane named as well, when it is the wave's lane, changes nothing.
	if run := f.startRun(t, map[string]any{"ticket": ticket.DisplayID, "lane": lane.DisplayID}); run.WaveID != wave.ID {
		t.Errorf("a run with the ticket and its lane = %+v, want wave %s", run, wave.DisplayID)
	}

	// A ticket in no wave leaves the run where the request puts it.
	if run := f.startRun(t, map[string]any{"ticket": loose.DisplayID}); run.LaneID != "" || run.WaveID != "" {
		t.Errorf("a run for a ticket in no wave = %+v, want no lane and no wave", run)
	}
	if run := f.startRun(t, map[string]any{"ticket": loose.DisplayID, "lane": lane.DisplayID}); run.LaneID != lane.ID || run.WaveID != "" {
		t.Errorf("a run in a lane for a ticket in no wave = %+v, want the lane and no wave", run)
	}

	// A closed wave is not where a run goes unasked: the lane has moved on.
	f.finishWave(t, wave.DisplayID)
	f.moveWave(t, wave.DisplayID, "merged")
	f.moveWave(t, wave.DisplayID, "closed")
	if run := f.startRun(t, map[string]any{"ticket": ticket.DisplayID}); run.LaneID != "" || run.WaveID != "" {
		t.Errorf("a run for a ticket whose wave closed = %+v, want no lane and no wave", run)
	}
}

// ac-1, second half: a ticket and a wave, or a ticket and a lane, that
// disagree are refused with the field named. A closed wave still takes a run
// for one of its tickets when it is named.
func TestRunTicketAndWaveMustAgree(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.startedLane(t, "One lane")
	other := f.startedLane(t, "Another lane")
	wave := f.wave(t, lane.DisplayID, "first")
	second := f.wave(t, lane.DisplayID, "second")
	elsewhere := f.wave(t, other.DisplayID, "elsewhere")
	ticket := f.ticket(t, "In the first wave", nil)
	loose := f.ticket(t, "In no wave", nil)
	f.setTickets(t, wave.DisplayID, "plan", ticket.DisplayID)

	count := func() int {
		var runs []attachedRun
		return f.do(http.MethodGet, "/runs", nil).expectStatus(t, http.StatusOK).decodeItems(t, &runs)
	}
	for _, tc := range []struct {
		name  string
		body  map[string]any
		wants []string
	}{
		{"a ticket in no wave, with a wave",
			map[string]any{"ticket": loose.DisplayID, "wave": wave.DisplayID},
			[]string{"wave: " + loose.DisplayID + " is not a ticket of wave " + wave.DisplayID, "it is in no open wave"}},
		{"a ticket in another wave of the lane",
			map[string]any{"ticket": ticket.DisplayID, "wave": second.DisplayID},
			[]string{"wave: " + ticket.DisplayID + " is not a ticket of wave " + second.DisplayID, "it is in " + wave.DisplayID}},
		{"a ticket in a wave of another lane",
			map[string]any{"ticket": ticket.ID, "wave": elsewhere.ID},
			[]string{"wave: " + ticket.DisplayID + " is not a ticket of wave " + elsewhere.DisplayID, "it is in " + wave.DisplayID}},
		{"the same, with that wave's lane",
			map[string]any{"ticket": ticket.DisplayID, "wave": elsewhere.DisplayID, "lane": other.DisplayID},
			[]string{"wave: " + ticket.DisplayID + " is not a ticket of wave " + elsewhere.DisplayID}},
		{"a lane that is not the lane of the ticket's wave",
			map[string]any{"ticket": ticket.DisplayID, "lane": other.DisplayID},
			[]string{"lane: " + ticket.DisplayID + " is in wave " + wave.DisplayID + ", which is not a wave of lane " + other.DisplayID}},
		{"a wave that is not the lane's, as before",
			map[string]any{"ticket": ticket.DisplayID, "wave": wave.DisplayID, "lane": other.DisplayID},
			[]string{"wave: " + wave.DisplayID + " is not a wave of lane " + other.DisplayID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := count()
			refusedWith(t, f.do(http.MethodPost, "/runs", tc.body), tc.wants...)
			if after := count(); after != before {
				t.Errorf("a refused run was stored: %d runs, then %d", before, after)
			}
		})
	}

	// They agree: the wave named is the ticket's.
	if run := f.startRun(t, map[string]any{"ticket": ticket.DisplayID, "wave": wave.DisplayID}); run.WaveID != wave.ID || run.LaneID != lane.ID {
		t.Errorf("a run with the ticket and its wave = %+v", run)
	}

	// The wave closes and the ticket goes on to another: a review after the
	// merge is a run of the closed wave when the wave is named, and a run
	// with the ticket alone follows the ticket to its open wave.
	f.closeWave(t, wave.DisplayID)
	if run := f.startRun(t, map[string]any{"ticket": ticket.DisplayID, "wave": wave.DisplayID, "role": "reviewer"}); run.WaveID != wave.ID || run.LaneID != lane.ID {
		t.Errorf("a run in the closed wave of its ticket = %+v, want wave %s", run, wave.DisplayID)
	}
	f.setTickets(t, elsewhere.DisplayID, "rework", ticket.DisplayID)
	if run := f.startRun(t, map[string]any{"ticket": ticket.DisplayID}); run.WaveID != elsewhere.ID || run.LaneID != other.ID {
		t.Errorf("a run for a ticket that moved on = %+v, want wave %s", run, elsewhere.DisplayID)
	}
	if run := f.startRun(t, map[string]any{"ticket": ticket.DisplayID, "wave": wave.DisplayID}); run.WaveID != wave.ID {
		t.Errorf("a run in the earlier, closed wave of its ticket = %+v, want wave %s", run, wave.DisplayID)
	}
	refusedWith(t, f.do(http.MethodPost, "/runs", map[string]any{"ticket": ticket.DisplayID, "lane": lane.DisplayID}),
		"lane: "+ticket.DisplayID+" is in wave "+elsewhere.DisplayID)
}

type attachedEvent struct {
	Type   string `json:"type"`
	LaneID string `json:"lane_id"`
	WaveID string `json:"wave_id"`
}

func (f *laneFixture) report(t *testing.T, ticket, eventType string, data map[string]any) attachedEvent {
	t.Helper()
	var event attachedEvent
	f.do(http.MethodPost, "/tickets/"+ticket+"/events", map[string]any{"type": eventType, "data": data}).
		expectStatus(t, http.StatusCreated).decodeData(t, &event)
	return event
}

// ac-2: an event reported after the ticket's wave closed carries that wave
// and lane: the closed wave the ticket was put in last. The derived stage
// and the briefing's Lanes section read the event as any other.
func TestEventAfterItsWaveClosedKeepsTheWave(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Late events")
	first := f.wave(t, lane.DisplayID, "first")
	current := f.wave(t, lane.DisplayID, "current")
	ticket := f.ticket(t, "Merged, then fixed", map[string]any{"status": "ready"})
	staying := f.ticket(t, "Still going", map[string]any{"status": "ready"})
	f.setTickets(t, first.DisplayID, "plan", ticket.DisplayID)
	f.setTickets(t, current.DisplayID, "plan", staying.DisplayID)
	f.moveLane(t, lane.DisplayID, "active")
	f.moveWave(t, first.DisplayID, "active")

	stage := func(id string) string {
		var got struct {
			Stage string `json:"stage"`
		}
		f.do(http.MethodGet, "/tickets/"+id, nil).expectStatus(t, http.StatusOK).decodeData(t, &got)
		return got.Stage
	}
	in := func(when string, event attachedEvent, wave waveView) {
		t.Helper()
		if event.LaneID != wave.LaneID || event.WaveID != wave.ID {
			t.Errorf("%s: the %s event has lane %q and wave %q, want wave %s", when, event.Type, event.LaneID, event.WaveID, wave.DisplayID)
		}
	}

	in("in its open wave", f.report(t, ticket.DisplayID, "pr_opened", map[string]any{"pr_number": 7, "pr_url": "https://example.com/pr/7"}), first)
	in("in its open wave", f.report(t, ticket.DisplayID, "merged", map[string]any{"pr_number": 7, "commit_sha": "abc1234"}), first)
	f.moveWave(t, first.DisplayID, "merged")
	f.finishWave(t, first.DisplayID)
	f.moveWave(t, first.DisplayID, "closed")
	// Reopened after its wave closed: the fix that follows is late.
	f.exec(t, `UPDATE tickets SET status = 'ready' WHERE id = $1`, ticket.ID)
	f.moveWave(t, current.DisplayID, "active")
	before := section(f.briefing(t), "Lanes")
	f.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '1 hour' WHERE id = $1`, lane.ID)

	// Reported late: the wave closed, and the events still belong to it.
	in("after its wave closed", f.report(t, ticket.DisplayID, "fix_round", map[string]any{"round": 1, "reason": "A late fix"}), first)
	if got := stage(ticket.DisplayID); got != "building" {
		t.Errorf("stage after a late fix_round = %q, want building", got)
	}
	in("after its wave closed", f.report(t, ticket.DisplayID, "deployed", map[string]any{"deploy_id": "d-1"}), first)
	if got := stage(ticket.DisplayID); got != "deployed" {
		t.Errorf("stage after a late deployed = %q, want deployed", got)
	}
	if beat := f.getLane(t, lane.DisplayID).LastHeartbeatAt; beat == nil || time.Since(*beat) > time.Minute {
		t.Errorf("a late event was not a heartbeat of its lane: %v", beat)
	}

	// The Lanes section shows the current wave's tickets, and a late event
	// on a ticket of a closed wave changes none of its lines. That ticket is
	// named once, as unfinished work its closed wave left behind (HDN-101).
	// The coordinator's line does change: it says what the lane's last
	// write was, and the late events are that now.
	plain := func(s string) string {
		lines := strings.Split(s, "\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "### ") || strings.HasPrefix(line, "Coordinator: ") {
				lines[i], _, _ = strings.Cut(line, " (")
			}
		}
		return strings.Join(lines, "\n")
	}
	after := section(f.briefing(t), "Lanes")
	if plain(after) != plain(before) || strings.Count(after, ticket.DisplayID+" ") != 1 {
		t.Errorf("late events changed the Lanes section:\n%s\nbefore:\n%s", after, before)
	}

	// The events read back with the wave, for telemetry.
	var events []attachedEvent
	f.do(http.MethodGet, "/tickets/"+ticket.DisplayID+"/events", nil).expectStatus(t, http.StatusOK).decodeItems(t, &events)
	if len(events) != 4 {
		t.Fatalf("the ticket has %d events, want 4", len(events))
	}
	for _, e := range events {
		in("read back", e, first)
	}

	// Put in a later wave, the ticket's events go there; when that one
	// closes too, it is the most recent, by when the ticket was added.
	rework := f.wave(t, lane.DisplayID, "rework")
	f.setTickets(t, rework.DisplayID, "reopened", ticket.DisplayID)
	in("in a later wave", f.report(t, ticket.DisplayID, "fix_round", map[string]any{"round": 2, "reason": "Rework"}), rework)
	f.closeWave(t, rework.DisplayID)
	in("after both waves closed", f.report(t, ticket.DisplayID, "fix_round", map[string]any{"round": 3, "reason": "Again"}), rework)

	// A cancelled wave is not one the ticket's work belongs to.
	called := f.wave(t, lane.DisplayID, "called off")
	f.setTickets(t, called.DisplayID, "plan", ticket.DisplayID)
	f.moveWave(t, called.DisplayID, "cancelled")
	in("after a later wave was cancelled", f.report(t, ticket.DisplayID, "fix_round", map[string]any{"round": 4, "reason": "Once more"}), rework)

	// A ticket that was never in a wave has an event without one.
	loose := f.ticket(t, "In no wave", nil)
	if e := f.report(t, loose.DisplayID, "fix_round", map[string]any{"round": 1, "reason": "No lane"}); e.LaneID != "" || e.WaveID != "" {
		t.Errorf("an event on a ticket in no wave = %+v, want no lane and no wave", e)
	}
}

// ac-3: asking, answering and superseding a decision about a lane each write
// an entry of kind decision to the lane's log, with the record's id, and
// count as a heartbeat of the lane. Decisions about a ticket or a spec write
// none, and a client may still post its own.
func TestLaneDecisionsAreWrittenToTheLaneLog(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Decisions in the log")
	quiet := f.lane(t, "A lane nobody asks about")
	ticket := f.ticket(t, "A ticket", nil)
	answerPath := func(key string) string { return "/decisions/" + key + "/answer" }
	idle := func() {
		t.Helper()
		f.exec(t, `UPDATE lanes SET last_heartbeat_at = NOW() - INTERVAL '1 hour' WHERE id = $1`, lane.ID)
	}
	beat := func(what string) {
		t.Helper()
		if at := f.getLane(t, lane.DisplayID).LastHeartbeatAt; at == nil || time.Since(*at) > time.Minute {
			t.Errorf("%s was not a heartbeat of the lane: %v", what, at)
		}
	}
	entries := func(n int) []laneLogView {
		t.Helper()
		got := f.log(t, lane.DisplayID, "kind=decision")
		if len(got) != n {
			t.Fatalf("the lane log has %d decision entries, want %d: %+v", len(got), n, got)
		}
		return got
	}

	// Asked.
	idle()
	asked := f.ts.ask(f.project, map[string]any{"key": "LD-1", "question": "Ship wave 2 this week?", "options": []string{"yes", "no"},
		"lane_id": lane.DisplayID, "agent_id": "coord-1"})
	log := entries(1)
	if e := log[0]; e.DecisionID != asked.ID || e.Metadata.Actor != "coord-1" ||
		e.Message != "Decision LD-1 asked by coord-1: Ship wave 2 this week?" {
		t.Errorf("the entry for asking = %+v", e)
	}
	beat("asking")

	// Answered.
	idle()
	var answered decisionView
	f.do(http.MethodPost, answerPath("LD-1"), map[string]any{"chosen": "yes", "decided_by": "owner", "agent_id": "coord-2"}).
		expectStatus(t, http.StatusOK).decodeData(t, &answered)
	log = entries(2)
	if e := log[0]; e.DecisionID != asked.ID || e.Metadata.Actor != "coord-2" ||
		e.Message != "Decision LD-1: Ship wave 2 this week? Decided by owner (recorded by coord-2): yes" {
		t.Errorf("the entry for answering = %+v", e)
	}
	beat("answering")

	// An answer that is refused writes nothing.
	f.do(http.MethodPost, answerPath("LD-1"), map[string]any{"chosen": "no", "decided_by": "owner"}).expectStatus(t, http.StatusConflict)
	entries(2)

	// Superseded by a new answer: the entry names the new record.
	idle()
	var replaced decisionView
	f.do(http.MethodPost, answerPath("LD-1"), map[string]any{"chosen": "no", "decided_by": "owner", "supersede": true, "agent_id": "coord-1"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &replaced)
	log = entries(3)
	if e := log[0]; replaced.ID == asked.ID || e.DecisionID != replaced.ID ||
		!strings.Contains(e.Message, "Decided by owner (recorded by coord-1): no") || !strings.HasSuffix(e.Message, "This supersedes the earlier record of LD-1.") {
		t.Errorf("the entry for superseding with an answer = %+v, want decision %s", e, replaced.ID)
	}
	beat("superseding")

	// Superseded by a new record, asked again.
	again := f.ts.ask(f.project, map[string]any{"key": "LD-1", "question": "Ship wave 2 next week?", "lane_id": lane.DisplayID, "supersedes": "LD-1"})
	log = entries(4)
	if e := log[0]; e.DecisionID != again.ID || !strings.Contains(e.Message, "Ship wave 2 next week?") || !strings.Contains(e.Message, "supersedes") {
		t.Errorf("the entry for superseding with a question = %+v", e)
	}

	// Recorded with its answer: one entry.
	made := f.ts.ask(f.project, map[string]any{"key": "LD-2", "question": "Cap at two agents?", "lane_id": lane.ID, "chosen": "yes", "decided_by": "owner"})
	log = entries(5)
	if e := log[0]; e.DecisionID != made.ID || !strings.Contains(e.Message, "Decided by owner") {
		t.Errorf("the entry for a decision recorded with its answer = %+v", e)
	}

	// A decision that is refused writes nothing: the key is taken.
	f.do(http.MethodPost, "/decisions", map[string]any{"key": "LD-2", "question": "Again?", "lane_id": lane.DisplayID}).expectStatus(t, http.StatusConflict)
	entries(5)

	// A decision about a ticket is the ticket's, not the lane's.
	f.ts.ask(f.project, map[string]any{"key": "TD-1", "question": "Per account?", "ticket_id": ticket.DisplayID})
	f.do(http.MethodPost, answerPath("TD-1"), map[string]any{"chosen": "yes", "decided_by": "owner"}).expectStatus(t, http.StatusOK)
	entries(5)
	if other := f.log(t, quiet.DisplayID, ""); len(other) != 0 {
		t.Errorf("a lane no decision is about has log entries: %+v", other)
	}

	// A client's own decision entry is still taken, for a decision of
	// another target that matters to the lane.
	f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/log", map[string]any{"kind": "decision", "message": "Per account, says the owner", "decision_id": "TD-1"}).
		expectStatus(t, http.StatusCreated)
	if e := entries(6)[0]; e.Message != "Per account, says the owner" {
		t.Errorf("the client's entry = %+v", e)
	}
}

// Point 5: a count of one is singular in the briefing.
func TestIgniteCountsOfOneAreSingular(t *testing.T) {
	f := newLaneFixture(t)
	var specID struct {
		ID string `json:"id"`
	}
	f.do(http.MethodPost, "/specs", map[string]any{"title": "A spec of one ticket", "description": "d", "author": "test"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &specID)
	for _, status := range []string{"review", "approved"} {
		f.do(http.MethodPost, "/specs/"+specID.ID+"/transition", map[string]any{"status": status, "approved_by": "test"}).
			expectStatus(t, http.StatusOK)
	}

	lane := f.lane(t, "One of each")
	wave := f.wave(t, lane.DisplayID, "only")
	ticket := f.ticket(t, "The only ticket", map[string]any{"spec_id": specID.ID})
	f.setTickets(t, wave.DisplayID, "plan", ticket.DisplayID)
	f.moveLane(t, lane.DisplayID, "active")
	f.moveWave(t, wave.DisplayID, "active")
	f.startRun(t, map[string]any{"ticket": ticket.DisplayID})

	briefing := f.briefing(t)
	wantLines(t, section(briefing, "Lanes"),
		"Wave "+wave.DisplayID+` "only", active. 1 ticket, in order:`,
		runsHeading(1, 3),
	)
	wantLines(t, section(briefing, "Active specs"), `- "A spec of one ticket" (approved) — 0/1 ticket done`)

	// More than one stays plural.
	more := f.ticket(t, "A second ticket", map[string]any{"spec_id": specID.ID})
	f.setTickets(t, wave.DisplayID, "more", ticket.DisplayID, more.DisplayID)
	f.startRun(t, map[string]any{"ticket": more.DisplayID})
	briefing = f.briefing(t)
	wantLines(t, section(briefing, "Lanes"),
		"Wave "+wave.DisplayID+` "only", active. 2 tickets, in order:`,
		runsHeading(2, 3),
	)
	wantLines(t, section(briefing, "Active specs"), `- "A spec of one ticket" (approved) — 0/2 tickets done`)
}
