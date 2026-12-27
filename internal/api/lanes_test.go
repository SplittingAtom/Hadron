package api_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// What the lane tests read back.
type laneView struct {
	ID              string     `json:"id"`
	Number          int        `json:"number"`
	DisplayID       string     `json:"display_id"`
	Name            string     `json:"name"`
	Goal            string     `json:"goal"`
	SpecID          string     `json:"spec_id"`
	Status          string     `json:"status"`
	AgentCap        int        `json:"agent_cap"`
	Next            string     `json:"next"`
	NextUpdatedAt   *time.Time `json:"next_updated_at"`
	Coordinator     string     `json:"coordinator"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at"`
	StartedAt       *time.Time `json:"started_at"`
	ClosedAt        *time.Time `json:"closed_at"`
	Waves           []waveView `json:"waves"`
}

type waveView struct {
	ID        string     `json:"id"`
	LaneID    string     `json:"lane_id"`
	Seq       int        `json:"seq"`
	DisplayID string     `json:"display_id"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	StartedAt *time.Time `json:"started_at"`
	MergedAt  *time.Time `json:"merged_at"`
	ClosedAt  *time.Time `json:"closed_at"`
	Tickets   []struct {
		TicketID  string `json:"ticket_id"`
		DisplayID string `json:"display_id"`
		Title     string `json:"title"`
		Status    string `json:"status"`
		Position  int    `json:"position"`
		Stage     string `json:"stage"`
		LastEvent *struct {
			Type       string         `json:"type"`
			OccurredAt time.Time      `json:"occurred_at"`
			Data       map[string]any `json:"data"`
		} `json:"last_event"`
		PullRequest *struct {
			Number int    `json:"number"`
			URL    string `json:"url"`
		} `json:"pull_request"`
	} `json:"tickets"`
}

// order is the wave's tickets as display ids, in rank order.
func (w waveView) order() string {
	ids := make([]string, len(w.Tickets))
	for i, t := range w.Tickets {
		ids[i] = t.DisplayID
		if t.Position != i+1 {
			ids[i] += fmt.Sprintf("@%d", t.Position)
		}
	}
	return strings.Join(ids, ",")
}

type plannedTicket struct {
	Ticket       string `json:"ticket"`
	Position     int    `json:"position"`
	FromPosition int    `json:"from_position"`
	FromWave     string `json:"from_wave"`
	ToWave       string `json:"to_wave"`
}

type laneLogView struct {
	ID         string `json:"id"`
	LaneID     string `json:"lane_id"`
	WaveID     string `json:"wave_id"`
	Kind       string `json:"kind"`
	Message    string `json:"message"`
	Reason     string `json:"reason"`
	DecisionID string `json:"decision_id"`
	Metadata   struct {
		Actor   string          `json:"actor"`
		Wave    string          `json:"wave"`
		From    string          `json:"from"`
		To      string          `json:"to"`
		Added   []plannedTicket `json:"added"`
		Removed []plannedTicket `json:"removed"`
		Moved   []plannedTicket `json:"moved"`
		Note    string          `json:"note"`
	} `json:"metadata"`
}

// laneFixture drives the lane and wave endpoints of one project.
type laneFixture struct {
	ts      *testServer
	project testProject
	base    string
	code    string
	owner   string
}

func newLaneFixture(t *testing.T) *laneFixture {
	t.Helper()
	ts := newTestServer(t)
	return laneFixtureFor(t, ts, ts.newProject())
}

func laneFixtureFor(t *testing.T, ts *testServer, project testProject) *laneFixture {
	t.Helper()
	f := &laneFixture{ts: ts, project: project, base: "/api/v1/projects/" + project.Slug}
	var p struct {
		Code string `json:"code"`
	}
	ts.do(http.MethodGet, f.base, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &p)
	f.code = p.Code
	return f
}

func (f *laneFixture) do(method, path string, body any) *apiResponse {
	return f.ts.do(method, f.base+path, f.project.APIKey, body)
}

// asOwner asks with an owner key of the project, which setting an agent cap
// takes.
func (f *laneFixture) asOwner(method, path string, body any) *apiResponse {
	if f.owner == "" {
		f.owner = f.ts.newOwnerKey(f.project, unique("owner"))
	}
	return f.ts.do(method, f.base+path, f.owner, body)
}

func (f *laneFixture) lane(t *testing.T, name string) laneView {
	t.Helper()
	var lane laneView
	f.do(http.MethodPost, "/lanes", map[string]any{"name": name}).expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	return lane
}

func (f *laneFixture) getLane(t *testing.T, id string) laneView {
	t.Helper()
	var lane laneView
	f.do(http.MethodGet, "/lanes/"+id, nil).expectStatus(t, http.StatusOK).decodeData(t, &lane)
	return lane
}

func (f *laneFixture) wave(t *testing.T, lane, name string) waveView {
	t.Helper()
	var wave waveView
	f.do(http.MethodPost, "/lanes/"+lane+"/waves", map[string]any{"name": name}).expectStatus(t, http.StatusCreated).decodeData(t, &wave)
	return wave
}

// getWave reads a wave off its lane: there is no GET for one wave.
func (f *laneFixture) getWave(t *testing.T, wave waveView) waveView {
	t.Helper()
	for _, w := range f.getLane(t, wave.LaneID).Waves {
		if w.ID == wave.ID {
			return w
		}
	}
	t.Fatalf("lane %s has no wave %s", wave.LaneID, wave.DisplayID)
	return waveView{}
}

// moveLane moves a lane. Abandoning needs a reason, so it gets one.
func (f *laneFixture) moveLane(t *testing.T, lane, status string) laneView {
	t.Helper()
	body := map[string]any{"status": status}
	if status == "abandoned" {
		body["reason"] = "Will not be finished"
	}
	var moved laneView
	f.do(http.MethodPost, "/lanes/"+lane+"/transition", body).expectStatus(t, http.StatusOK).decodeData(t, &moved)
	return moved
}

// moveWave moves a wave. Cancelling needs a reason, so it gets one.
func (f *laneFixture) moveWave(t *testing.T, wave, status string) waveView {
	t.Helper()
	body := map[string]any{"status": status}
	if status == "cancelled" {
		body["reason"] = "Will not run"
	}
	var moved waveView
	f.do(http.MethodPost, "/waves/"+wave+"/transition", body).expectStatus(t, http.StatusOK).decodeData(t, &moved)
	return moved
}

// startedLane creates a lane and starts it: a wave starts only in an active
// lane.
func (f *laneFixture) startedLane(t *testing.T, name string) laneView {
	t.Helper()
	return f.moveLane(t, f.lane(t, name).ID, "active")
}

// landed posts a merged event on each ticket, which is what a wave needs of
// its tickets to be marked merged. The tickets' statuses stay as they are.
func (f *laneFixture) landed(t *testing.T, tickets ...string) {
	t.Helper()
	for i, ticket := range tickets {
		f.do(http.MethodPost, "/tickets/"+ticket+"/events", map[string]any{
			"type": "merged", "data": map[string]any{"pr_number": 900 + i, "commit_sha": "abc1234"},
		}).expectStatus(t, http.StatusCreated)
	}
}

// landWave posts a merged event on each ticket of a wave.
func (f *laneFixture) landWave(t *testing.T, wave waveView) {
	t.Helper()
	for _, ticket := range f.getWave(t, wave).Tickets {
		f.landed(t, ticket.TicketID)
	}
}

// finishWave makes every ticket of a wave done, as markDone does: what the
// wave needs to be marked merged and to be closed. The wave is named by its
// display id or its UUID.
func (f *laneFixture) finishWave(t *testing.T, wave string) {
	t.Helper()
	if _, err := testPool.Exec(context.Background(),
		`UPDATE tickets SET status = 'done' WHERE id IN (
		   SELECT wt.ticket_id FROM wave_tickets wt JOIN waves w ON w.id = wt.wave_id
		     JOIN lanes l ON l.id = w.lane_id JOIN projects p ON p.id = l.project_id
		    WHERE w.id::text = $1 OR p.code || '-L' || l.number || '-W' || w.seq = $1)`, wave); err != nil {
		t.Fatalf("finish the wave's tickets: %v", err)
	}
}

// markDone makes tickets done without the claim, the evidence and the review
// a ticket takes to get there, which is what a wave needs of its tickets to
// be closed.
func (f *laneFixture) markDone(t *testing.T, tickets ...string) {
	t.Helper()
	if _, err := testPool.Exec(context.Background(),
		`UPDATE tickets SET status = 'done' WHERE display_id = ANY($1) OR id::text = ANY($1)`, tickets); err != nil {
		t.Fatalf("mark done: %v", err)
	}
}

// ticket creates a ticket and returns its display id.
func (f *laneFixture) ticket(t *testing.T, title string, extra map[string]any) createdTicket {
	t.Helper()
	body := map[string]any{"title": title, "description": "d"}
	for k, v := range extra {
		body[k] = v
	}
	var ticket createdTicket
	f.do(http.MethodPost, "/tickets", body).expectStatus(t, http.StatusCreated).decodeData(t, &ticket)
	return ticket
}

func (f *laneFixture) setTickets(t *testing.T, wave, reason string, tickets ...string) waveView {
	t.Helper()
	if tickets == nil {
		tickets = []string{}
	}
	var out waveView
	f.do(http.MethodPut, "/waves/"+wave+"/tickets", map[string]any{"tickets": tickets, "reason": reason}).
		expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

// log returns the lane's log, newest first.
func (f *laneFixture) log(t *testing.T, lane, query string) []laneLogView {
	t.Helper()
	var entries []laneLogView
	f.do(http.MethodGet, "/lanes/"+lane+"/log?"+query, nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	return entries
}

// refused checks a 400 whose message contains every one of wants.
func refusedWith(t *testing.T, resp *apiResponse, wants ...string) {
	t.Helper()
	msg := refusal(t, "request", resp)
	for _, want := range wants {
		if !strings.Contains(msg, want) {
			t.Errorf("message = %q, want it to contain %q", msg, want)
		}
	}
}

func tickets(entries []plannedTicket) string {
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = e.Ticket
		if e.FromWave != "" {
			parts[i] += "<" + e.FromWave
		}
		if e.ToWave != "" {
			parts[i] += ">" + e.ToWave
		}
		if e.FromPosition != 0 {
			parts[i] += fmt.Sprintf(":%d", e.FromPosition)
		}
		if e.Position != 0 {
			parts[i] += fmt.Sprintf("@%d", e.Position)
		}
	}
	return strings.Join(parts, ",")
}

// A lane is created planned, numbered within its project, listed, read by
// display id or UUID, and changed field by field.
func TestLaneCreateListGetUpdate(t *testing.T) {
	f := newLaneFixture(t)

	var spec struct {
		ID string `json:"id"`
	}
	f.do(http.MethodPost, "/specs", map[string]any{"title": "S", "description": "d", "author": "test"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &spec)

	var first laneView
	f.asOwner(http.MethodPost, "/lanes", map[string]any{
		"name": "  Record  ", "goal": "Lanes recorded end to end", "spec_id": spec.ID, "agent_cap": 4, "coordinator": "claude-coordinator",
	}).expectStatus(t, http.StatusCreated).decodeData(t, &first)
	if first.DisplayID != f.code+"-L1" || first.Number != 1 || first.Name != "Record" || first.Status != "planned" ||
		first.AgentCap != 4 || first.SpecID != spec.ID || first.Coordinator != "claude-coordinator" || first.Goal == "" {
		t.Errorf("created lane = %+v", first)
	}
	if first.LastHeartbeatAt == nil {
		t.Errorf("a new lane has no heartbeat")
	}
	second := f.lane(t, "Deploys")
	if second.DisplayID != f.code+"-L2" || second.AgentCap != 3 {
		t.Errorf("second lane = %+v, want %s-L2 with the default cap of 3", second, f.code)
	}

	t.Run("list", func(t *testing.T) {
		var lanes []laneView
		total := f.do(http.MethodGet, "/lanes", nil).expectStatus(t, http.StatusOK).decodeItems(t, &lanes)
		if total != 2 || len(lanes) != 2 || lanes[0].DisplayID != first.DisplayID || lanes[1].DisplayID != second.DisplayID {
			t.Errorf("lanes = %+v (total %d), want the two in number order", lanes, total)
		}
		if lanes[0].Waves != nil {
			t.Errorf("the list carries waves: %+v", lanes[0])
		}
		f.moveLane(t, second.ID, "active")
		for query, want := range map[string]string{
			"status=active":            second.DisplayID,
			"status=planned,active":    first.DisplayID + "," + second.DisplayID,
			"status=closed":            "",
			"per_page=1&page=2":        second.DisplayID,
			"status=":                  first.DisplayID + "," + second.DisplayID,
			"status=planned&page=1":    first.DisplayID,
			"status=active&per_page=5": second.DisplayID,
		} {
			var got []laneView
			f.do(http.MethodGet, "/lanes?"+query, nil).expectStatus(t, http.StatusOK).decodeItems(t, &got)
			ids := make([]string, len(got))
			for i, l := range got {
				ids[i] = l.DisplayID
			}
			if strings.Join(ids, ",") != want {
				t.Errorf("GET /lanes?%s = %v, want %s", query, ids, want)
			}
		}
		refusedWith(t, f.do(http.MethodGet, "/lanes?status=open", nil), "status: ", "at_gate")
	})

	t.Run("get by display id, in any case, and by UUID", func(t *testing.T) {
		for _, id := range []string{first.DisplayID, strings.ToLower(first.DisplayID), first.ID} {
			if got := f.getLane(t, id); got.ID != first.ID || got.Waves == nil || len(got.Waves) != 0 {
				t.Errorf("GET /lanes/%s = %+v, want the lane with an empty list of waves", id, got)
			}
		}
		for _, id := range []string{f.code + "-L9", "ZZZZ-L1", "L1", "00000000-0000-4000-8000-000000000000", f.code + "-L1-W1"} {
			f.do(http.MethodGet, "/lanes/"+id, nil).expectStatus(t, http.StatusNotFound)
		}
	})

	t.Run("another project's lane is not found", func(t *testing.T) {
		other := laneFixtureFor(t, f.ts, f.ts.newProject())
		foreign := other.lane(t, "Theirs")
		f.do(http.MethodGet, "/lanes/"+foreign.ID, nil).expectStatus(t, http.StatusNotFound)
		f.do(http.MethodGet, "/lanes/"+foreign.DisplayID, nil).expectStatus(t, http.StatusNotFound)
		f.do(http.MethodPost, "/lanes/"+foreign.ID+"/heartbeat", nil).expectStatus(t, http.StatusNotFound)
		wave := other.wave(t, foreign.ID, "")
		f.do(http.MethodPatch, "/waves/"+wave.ID, map[string]any{"name": "x"}).expectStatus(t, http.StatusNotFound)
		f.do(http.MethodPut, "/waves/"+wave.DisplayID+"/tickets", map[string]any{"tickets": []string{}, "reason": "r"}).expectStatus(t, http.StatusNotFound)
	})

	t.Run("update", func(t *testing.T) {
		var got laneView
		f.asOwner(http.MethodPatch, "/lanes/"+first.DisplayID, map[string]any{
			"name": "Record, renamed", "goal": "", "agent_cap": 3, "coordinator": "claude-other",
		}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.Name != "Record, renamed" || got.Goal != "" || got.AgentCap != 3 || got.Coordinator != "claude-other" || got.SpecID != spec.ID {
			t.Errorf("updated lane = %+v", got)
		}
		// Only the fields sent change; null takes the lane out of its spec.
		got = laneView{}
		f.do(http.MethodPatch, "/lanes/"+first.ID, map[string]any{"spec_id": nil}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.SpecID != "" || got.Name != "Record, renamed" || got.AgentCap != 3 {
			t.Errorf("after spec_id null: %+v", got)
		}
		f.do(http.MethodPatch, "/lanes/"+first.ID, map[string]any{"spec_id": spec.ID}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.SpecID != spec.ID {
			t.Errorf("after spec_id set: %+v", got)
		}
		f.do(http.MethodPatch, "/lanes/"+f.code+"-L9", map[string]any{"name": "x"}).expectStatus(t, http.StatusNotFound)
	})

	t.Run("refused", func(t *testing.T) {
		long := strings.Repeat("n", 256)
		unknown := "00000000-0000-4000-8000-000000000000"
		for _, tc := range []struct {
			method, path string
			body         map[string]any
			want         string
		}{
			{http.MethodPost, "/lanes", map[string]any{"goal": "no name"}, "name: a lane needs a name"},
			{http.MethodPost, "/lanes", map[string]any{"name": "   "}, "name: a lane needs a name"},
			{http.MethodPost, "/lanes", map[string]any{"name": long}, "name: expected 255 characters or fewer"},
			{http.MethodPost, "/lanes", map[string]any{"name": "L", "agent_cap": 0}, "agent_cap: expected a whole number of agents from 1 to 100, got 0"},
			{http.MethodPost, "/lanes", map[string]any{"name": "L", "coordinator": long}, "coordinator: expected 255 characters or fewer"},
			{http.MethodPost, "/lanes", map[string]any{"name": "L", "spec_id": unknown}, "spec_id: no spec " + unknown},
			{http.MethodPost, "/lanes", map[string]any{"name": "L", "status": "active"}, "status: unknown field"},
			{http.MethodPatch, "/lanes/" + first.ID, map[string]any{"name": ""}, "name: a lane needs a name"},
			{http.MethodPatch, "/lanes/" + first.ID, map[string]any{"agent_cap": -1}, "agent_cap: expected a whole number of agents from 1 to 100, got -1"},
			{http.MethodPatch, "/lanes/" + first.ID, map[string]any{"coordinator": long}, "coordinator: expected 255"},
			{http.MethodPatch, "/lanes/" + first.ID, map[string]any{"spec_id": unknown}, "spec_id: no spec"},
			{http.MethodPatch, "/lanes/" + first.ID, map[string]any{"next": "x"}, "next: next cannot be changed via PATCH"},
		} {
			refusedWith(t, f.do(tc.method, tc.path, tc.body), tc.want)
		}

		// A deleted spec takes no lane.
		f.ts.do(http.MethodDelete, f.base+"/specs/"+spec.ID, f.project.APIKey, nil).expectStatus(t, http.StatusNoContent)
		refusedWith(t, f.do(http.MethodPost, "/lanes", map[string]any{"name": "L", "spec_id": spec.ID}), "spec_id: spec "+spec.ID+" was deleted")
	})

	t.Run("a project without a code has no lanes", func(t *testing.T) {
		bare := laneFixtureFor(t, f.ts, f.ts.newProject())
		if _, err := testPool.Exec(context.Background(), `UPDATE projects SET code = NULL WHERE slug = $1`, bare.project.Slug); err != nil {
			t.Fatalf("clear the code: %v", err)
		}
		refusedWith(t, bare.do(http.MethodPost, "/lanes", map[string]any{"name": "L"}), "this project has no code")
	})
}

// ac-1: a lane follows planned -> active -> at_gate -> closed, or abandoned,
// and a move the flow does not allow is 400 naming the ones it does.
func TestLaneTransitions(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Flow")

	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": "closed"}),
		"invalid transition from planned to closed", "a lane can move to active, abandoned")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": "at_gate"}),
		"a lane can move to active, abandoned")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": "planned"}),
		"invalid transition from planned to planned")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{}), "status: ", "valid values are planned, active, at_gate, closed, abandoned")
	f.do(http.MethodPost, "/lanes/"+f.code+"-L9/transition", map[string]any{"status": "active"}).expectStatus(t, http.StatusNotFound)

	var active laneView
	f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/transition", map[string]any{"status": "active", "reason": "wave 1 is planned", "agent_id": "claude-coordinator"}).
		expectStatus(t, http.StatusOK).decodeData(t, &active)
	if active.Status != "active" || active.StartedAt == nil || active.ClosedAt != nil {
		t.Errorf("active lane = %+v", active)
	}
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": "planned"}),
		"a lane can move to at_gate, closed, abandoned")

	if got := f.moveLane(t, lane.ID, "at_gate"); got.Status != "at_gate" {
		t.Errorf("status = %s, want at_gate", got.Status)
	}
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": "planned"}),
		"a lane can move to closed, active, abandoned")
	// A rejected gate returns the lane to active.
	if got := f.moveLane(t, lane.ID, "active"); got.Status != "active" || !got.StartedAt.Equal(*active.StartedAt) {
		t.Errorf("back to active: %+v, want the first started_at kept", got)
	}

	// A lane does not close over a wave that is still open: nothing closes a
	// wave but its own transition.
	wave := f.wave(t, lane.ID, "One")
	second := f.wave(t, lane.ID, "Two")
	f.moveWave(t, second.ID, "active")
	for _, status := range []string{"closed", "abandoned"} {
		refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": status, "reason": "Out of time"}),
			"it has waves that are neither closed nor cancelled", wave.DisplayID+" (planned)", second.DisplayID+" (active)",
			"close or cancel each wave with POST /waves/{id}/transition first")
	}
	f.moveWave(t, wave.ID, "cancelled")
	f.moveWave(t, second.ID, "merged")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": "closed"}), second.DisplayID+" (merged)")
	f.moveWave(t, second.ID, "closed")

	closed := f.moveLane(t, lane.ID, "closed")
	if closed.Status != "closed" || closed.ClosedAt == nil {
		t.Errorf("closed lane = %+v", closed)
	}
	for _, status := range []string{"active", "abandoned", "closed"} {
		refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": status}),
			"a lane that is closed is final")
	}

	// What a finished lane refuses.
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/waves", map[string]any{}), "is closed: a finished lane takes no new wave")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/next", map[string]any{"next": "more"}), "a finished lane has no next")

	// Abandoned is reachable from planned, and final.
	dropped := f.lane(t, "Dropped")
	if got := f.moveLane(t, dropped.ID, "abandoned"); got.Status != "abandoned" || got.ClosedAt == nil || got.StartedAt != nil {
		t.Errorf("abandoned lane = %+v", got)
	}
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+dropped.ID+"/transition", map[string]any{"status": "active"}), "a lane that is abandoned is final")

	// Every move is in the log, with its reason and who made it.
	var moves []string
	for _, e := range f.log(t, lane.ID, "kind=status") {
		if e.WaveID == "" {
			moves = append(moves, e.Metadata.From+">"+e.Metadata.To)
		}
	}
	if got := strings.Join(moves, " "); got != "active>closed at_gate>active active>at_gate planned>active" {
		t.Errorf("lane moves in the log = %q", got)
	}
	entries := f.log(t, lane.ID, "kind=status")
	first := entries[len(entries)-1]
	if first.Reason != "wave 1 is planned" || first.Metadata.Actor != "claude-coordinator" || first.Message != "Lane "+lane.DisplayID+": planned -> active" {
		t.Errorf("first status entry = %+v", first)
	}
}

// ac-1: a wave follows planned -> active -> merged -> deployed -> closed, or
// cancelled.
func TestWaveTransitions(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Flow")

	var wave waveView
	f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/waves", map[string]any{}).expectStatus(t, http.StatusCreated).decodeData(t, &wave)
	if wave.DisplayID != lane.DisplayID+"-W1" || wave.Seq != 1 || wave.Status != "planned" || wave.Name != "" || wave.Tickets == nil || len(wave.Tickets) != 0 {
		t.Errorf("created wave = %+v", wave)
	}
	if second := f.wave(t, lane.ID, "Second"); second.DisplayID != lane.DisplayID+"-W2" || second.Name != "Second" {
		t.Errorf("second wave = %+v", second)
	}
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/waves", map[string]any{"name": strings.Repeat("n", 256)}), "name: expected 255 characters or fewer")
	f.do(http.MethodPost, "/lanes/"+f.code+"-L9/waves", map[string]any{}).expectStatus(t, http.StatusNotFound)

	t.Run("rename", func(t *testing.T) {
		var got waveView
		f.do(http.MethodPatch, "/waves/"+strings.ToLower(wave.DisplayID), map[string]any{"name": "  First  "}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.Name != "First" || got.ID != wave.ID {
			t.Errorf("renamed wave = %+v", got)
		}
		f.do(http.MethodPatch, "/waves/"+wave.ID, map[string]any{}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.Name != "First" {
			t.Errorf("an empty PATCH changed the name: %+v", got)
		}
		refusedWith(t, f.do(http.MethodPatch, "/waves/"+wave.ID, map[string]any{"name": strings.Repeat("n", 256)}), "name: expected 255")
		refusedWith(t, f.do(http.MethodPatch, "/waves/"+wave.ID, map[string]any{"status": "active"}), "status: status cannot be changed via PATCH")
		refusedWith(t, f.do(http.MethodPatch, "/waves/"+wave.ID, map[string]any{"tickets": []string{}}), "tickets: tickets cannot be changed via PATCH")
		for _, id := range []string{lane.DisplayID + "-W9", "ZZZZ-L1-W1", lane.DisplayID, "W1", "00000000-0000-4000-8000-000000000000", f.code + "-L9-W1"} {
			f.do(http.MethodPatch, "/waves/"+id, map[string]any{"name": "x"}).expectStatus(t, http.StatusNotFound)
		}
	})

	move := "/waves/" + wave.DisplayID + "/transition"
	refusedWith(t, f.do(http.MethodPost, move, map[string]any{"status": "merged"}),
		"invalid transition from planned to merged", "a wave can move to active, cancelled")
	refusedWith(t, f.do(http.MethodPost, move, map[string]any{}), "status: ", "valid values are planned, active, merged, deployed, closed, cancelled")
	f.do(http.MethodPost, "/waves/"+lane.DisplayID+"-W9/transition", map[string]any{"status": "active"}).expectStatus(t, http.StatusNotFound)

	// LT-1: a wave does not start while its lane is planned.
	refusedWith(t, f.do(http.MethodPost, move, map[string]any{"status": "active"}),
		"wave "+wave.DisplayID+" cannot start while its lane "+lane.DisplayID+" is planned", "start the lane first with POST /lanes/"+lane.DisplayID+"/transition")
	if got := f.getWave(t, wave); got.Status != "planned" || got.StartedAt != nil {
		t.Errorf("a refused start left the wave %+v", got)
	}
	f.moveLane(t, lane.ID, "active")

	var active waveView
	f.do(http.MethodPost, move, map[string]any{"status": "active", "reason": "agents are free", "agent_id": "claude-coordinator"}).
		expectStatus(t, http.StatusOK).decodeData(t, &active)
	if active.Status != "active" || active.StartedAt == nil {
		t.Errorf("active wave = %+v", active)
	}
	refusedWith(t, f.do(http.MethodPost, move, map[string]any{"status": "deployed"}), "a wave can move to merged, cancelled")
	if got := f.moveWave(t, wave.ID, "merged"); got.Status != "merged" || got.MergedAt == nil {
		t.Errorf("merged wave = %+v", got)
	}
	refusedWith(t, f.do(http.MethodPost, move, map[string]any{"status": "cancelled"}), "a wave can move to deployed, closed")
	f.moveWave(t, wave.ID, "deployed")
	refusedWith(t, f.do(http.MethodPost, move, map[string]any{"status": "merged"}), "a wave can move to closed")
	if got := f.moveWave(t, wave.ID, "closed"); got.Status != "closed" || got.ClosedAt == nil {
		t.Errorf("closed wave = %+v", got)
	}
	refusedWith(t, f.do(http.MethodPost, move, map[string]any{"status": "active"}), "a wave that is closed is final")

	// Cancelled from active, and final. Merged may close without a deploy.
	third := f.wave(t, lane.ID, "Third")
	f.moveWave(t, third.ID, "active")
	f.moveWave(t, third.ID, "cancelled")
	refusedWith(t, f.do(http.MethodPost, "/waves/"+third.ID+"/transition", map[string]any{"status": "planned"}), "a wave that is cancelled is final")
	fourth := f.wave(t, lane.ID, "Fourth")
	f.moveWave(t, fourth.ID, "active")
	f.moveWave(t, fourth.ID, "merged")
	f.moveWave(t, fourth.ID, "closed")

	// The oldest entry is the lane's start; the wave's follows it.
	entries := f.log(t, lane.ID, "kind=status")
	first := entries[len(entries)-2]
	if first.WaveID != wave.ID || first.Reason != "agents are free" || first.Metadata.Actor != "claude-coordinator" ||
		first.Metadata.Wave != wave.DisplayID || first.Message != "Wave "+wave.DisplayID+": planned -> active" {
		t.Errorf("first status entry = %+v", first)
	}
}

// ac-2 and ac-3: PUT /waves/{id}/tickets replaces the wave's tickets and
// order and logs what changed with the reason; a ticket in another open wave
// moves and is never in two.
func TestWaveTickets(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Plan")
	wave := f.wave(t, lane.ID, "One")
	a, b, c, d := f.ticket(t, "A", nil), f.ticket(t, "B", nil), f.ticket(t, "C", nil), f.ticket(t, "D", nil)

	// The newest plan_change entry of a lane.
	last := func(t *testing.T, lane string) laneLogView {
		t.Helper()
		entries := f.log(t, lane, "kind=plan_change")
		if len(entries) == 0 {
			t.Fatalf("lane %s has no plan_change entry", lane)
		}
		return entries[0]
	}
	changes := func(e laneLogView) string {
		return fmt.Sprintf("+[%s] -[%s] ~[%s]", tickets(e.Metadata.Added), tickets(e.Metadata.Removed), tickets(e.Metadata.Moved))
	}

	t.Run("the first plan adds", func(t *testing.T) {
		var got waveView
		f.do(http.MethodPut, "/waves/"+wave.DisplayID+"/tickets", map[string]any{
			"tickets": []string{a.DisplayID, strings.ToLower(b.DisplayID), c.ID}, "reason": "first plan", "agent_id": "claude-coordinator",
		}).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if want := a.DisplayID + "," + b.DisplayID + "," + c.DisplayID; got.order() != want {
			t.Errorf("order = %s, want %s", got.order(), want)
		}
		e := last(t, lane.ID)
		if e.Reason != "first plan" || e.WaveID != wave.ID || e.Metadata.Actor != "claude-coordinator" || e.Metadata.Wave != wave.DisplayID {
			t.Errorf("entry = %+v", e)
		}
		if want := fmt.Sprintf("+[%s@1,%s@2,%s@3] -[] ~[]", a.DisplayID, b.DisplayID, c.DisplayID); changes(e) != want {
			t.Errorf("changes = %s, want %s", changes(e), want)
		}
		if want := wave.DisplayID + ": added " + a.DisplayID + ", " + b.DisplayID + ", " + c.DisplayID; e.Message != want {
			t.Errorf("message = %q, want %q", e.Message, want)
		}
	})

	t.Run("a reorder reports the ticket that moved, not the ones behind it", func(t *testing.T) {
		got := f.setTickets(t, wave.ID, "C is urgent", c.DisplayID, a.DisplayID, b.DisplayID)
		if want := c.DisplayID + "," + a.DisplayID + "," + b.DisplayID; got.order() != want {
			t.Errorf("order = %s, want %s", got.order(), want)
		}
		e := last(t, lane.ID)
		if want := fmt.Sprintf("+[] -[] ~[%s:3@1]", c.DisplayID); changes(e) != want || e.Reason != "C is urgent" {
			t.Errorf("changes = %s (reason %q), want %s", changes(e), e.Reason, want)
		}
	})

	t.Run("added, removed and moved in one change", func(t *testing.T) {
		got := f.setTickets(t, wave.ID, "D replaces A", b.DisplayID, d.DisplayID, c.DisplayID)
		if want := b.DisplayID + "," + d.DisplayID + "," + c.DisplayID; got.order() != want {
			t.Errorf("order = %s, want %s", got.order(), want)
		}
		e := last(t, lane.ID)
		// C then B became B then C: one of the two is reported as moved.
		if len(e.Metadata.Added) != 1 || e.Metadata.Added[0].Ticket != d.DisplayID || e.Metadata.Added[0].Position != 2 ||
			tickets(e.Metadata.Removed) != a.DisplayID || len(e.Metadata.Moved) != 1 {
			t.Errorf("changes = %s", changes(e))
		}
		for _, part := range []string{"added " + d.DisplayID, "removed " + a.DisplayID, "moved "} {
			if !strings.Contains(e.Message, part) {
				t.Errorf("message = %q, want it to contain %q", e.Message, part)
			}
		}
	})

	t.Run("a request that changes nothing writes no entry", func(t *testing.T) {
		before := len(f.log(t, lane.ID, "kind=plan_change"))
		f.setTickets(t, wave.ID, "again", b.DisplayID, d.DisplayID, c.DisplayID)
		if after := len(f.log(t, lane.ID, "kind=plan_change")); after != before {
			t.Errorf("plan_change entries went from %d to %d for a request that changed nothing", before, after)
		}
	})

	t.Run("a ticket in another open wave moves", func(t *testing.T) {
		second := f.wave(t, lane.ID, "Two")
		got := f.setTickets(t, second.ID, "C waits for the next wave", a.DisplayID, c.DisplayID)
		if want := a.DisplayID + "," + c.DisplayID; got.order() != want {
			t.Errorf("second wave = %s, want %s", got.order(), want)
		}
		if got := f.getWave(t, wave); got.order() != b.DisplayID+","+d.DisplayID {
			t.Errorf("first wave = %s, want C gone and the rest in order", got.order())
		}
		// Never duplicated: C is in exactly one wave of the lane.
		held := 0
		for _, w := range f.getLane(t, lane.ID).Waves {
			for _, ticket := range w.Tickets {
				if ticket.TicketID == c.ID {
					held++
				}
			}
		}
		if held != 1 {
			t.Errorf("C is in %d waves, want 1", held)
		}

		entries := f.log(t, lane.ID, "kind=plan_change")
		target, source := entries[1], entries[0]
		if target.WaveID != second.ID {
			target, source = source, target
		}
		if want := fmt.Sprintf("+[%s@1] -[] ~[%s<%s@2]", a.DisplayID, c.DisplayID, wave.DisplayID); changes(target) != want {
			t.Errorf("target entry = %s, want %s", changes(target), want)
		}
		if !strings.Contains(target.Message, c.DisplayID+" (from "+wave.DisplayID+")") {
			t.Errorf("target message = %q", target.Message)
		}
		if want := fmt.Sprintf("+[] -[%s>%s] ~[]", c.DisplayID, second.DisplayID); changes(source) != want || source.WaveID != wave.ID ||
			source.Reason != "C waits for the next wave" || source.Message != wave.DisplayID+": "+c.DisplayID+" moved to "+second.DisplayID {
			t.Errorf("source entry = %s %+v, want %s", changes(source), source, want)
		}
	})

	t.Run("a ticket taken from another lane is logged in both lanes", func(t *testing.T) {
		other := f.lane(t, "Other lane")
		theirs := f.wave(t, other.ID, "Theirs")
		f.setTickets(t, theirs.ID, "B and D move lanes", d.DisplayID, b.DisplayID)
		if got := f.getWave(t, wave); got.order() != "" {
			t.Errorf("first wave = %q, want it empty", got.order())
		}
		if e := last(t, other.ID); changes(e) != fmt.Sprintf("+[] -[] ~[%s<%s@1,%s<%s@2]", d.DisplayID, wave.DisplayID, b.DisplayID, wave.DisplayID) {
			t.Errorf("entry in the lane that took them = %s", changes(e))
		}
		if e := last(t, lane.ID); e.WaveID != wave.ID || changes(e) != fmt.Sprintf("+[] -[%s>%s,%s>%s] ~[]", d.DisplayID, theirs.DisplayID, b.DisplayID, theirs.DisplayID) {
			t.Errorf("entry in the lane that lost them = %s %+v", changes(e), e)
		}
	})

	t.Run("an empty list empties the wave", func(t *testing.T) {
		emptied := f.wave(t, lane.ID, "Emptied")
		e1 := f.ticket(t, "E1", nil)
		f.setTickets(t, emptied.ID, "plan", e1.DisplayID)
		got := f.setTickets(t, emptied.ID, "not this lane")
		if got.Tickets == nil || len(got.Tickets) != 0 {
			t.Errorf("tickets = %+v, want an empty list", got.Tickets)
		}
		if e := last(t, lane.ID); changes(e) != fmt.Sprintf("+[] -[%s] ~[]", e1.DisplayID) {
			t.Errorf("changes = %s", changes(e))
		}
	})

	t.Run("a closed wave keeps its tickets, and a ticket in one is free", func(t *testing.T) {
		done := f.wave(t, lane.ID, "Done")
		x := f.ticket(t, "X", nil)
		f.setTickets(t, done.ID, "plan", x.DisplayID)
		f.moveWave(t, done.ID, "cancelled")
		refusedWith(t, f.do(http.MethodPut, "/waves/"+done.ID+"/tickets", map[string]any{"tickets": []string{}, "reason": "tidy"}),
			"wave "+done.DisplayID+" is closed or cancelled")

		// X joins a new wave and stays in the record of the closed one.
		next := f.wave(t, lane.ID, "Next")
		f.setTickets(t, next.ID, "carried over", x.DisplayID)
		if e := last(t, lane.ID); changes(e) != fmt.Sprintf("+[%s@1] -[] ~[]", x.DisplayID) {
			t.Errorf("changes = %s, want X added, not moved", changes(e))
		}
		if got := f.getWave(t, done); got.order() != x.DisplayID {
			t.Errorf("the cancelled wave = %q, want it to still list X", got.order())
		}
	})

	t.Run("refused", func(t *testing.T) {
		target := f.wave(t, lane.ID, "Refusals")
		kept := f.ticket(t, "Kept", nil)
		f.setTickets(t, target.ID, "plan", kept.DisplayID)
		foreign := laneFixtureFor(t, f.ts, f.ts.newProject()).ticket(t, "Foreign", nil)
		gone := f.ticket(t, "Gone", nil)
		f.do(http.MethodDelete, "/tickets/"+gone.ID, nil).expectStatus(t, http.StatusNoContent)
		before := len(f.log(t, lane.ID, ""))

		put := func(body map[string]any) *apiResponse {
			return f.do(http.MethodPut, "/waves/"+target.ID+"/tickets", body)
		}
		refusedWith(t, put(map[string]any{"tickets": []string{a.DisplayID}}), "reason: say why the plan changed")
		refusedWith(t, put(map[string]any{"tickets": []string{a.DisplayID}, "reason": "  "}), "reason: say why the plan changed")
		refusedWith(t, put(map[string]any{"reason": "r"}), "tickets: expected the wave's tickets in rank order")
		refusedWith(t, put(map[string]any{"tickets": nil, "reason": "r"}), "tickets: expected the wave's tickets in rank order")
		refusedWith(t, put(map[string]any{"tickets": []string{a.DisplayID, "HDN-99999"}, "reason": "r"}), "tickets[1]: no ticket HDN-99999")
		refusedWith(t, put(map[string]any{"tickets": []string{foreign.ID}, "reason": "r"}), "tickets[0]: no ticket "+foreign.ID)
		refusedWith(t, put(map[string]any{"tickets": []string{""}, "reason": "r"}), "tickets[0]: expected a ticket's UUID or display id")
		refusedWith(t, put(map[string]any{"tickets": []string{a.DisplayID, kept.DisplayID, a.ID}, "reason": "r"}),
			"tickets[2]: "+a.DisplayID+" is also tickets[0]")
		refusedWith(t, put(map[string]any{"tickets": []string{a.DisplayID}, "reason": "r", "position": 1}), "position: unknown field")
		refusedWith(t, f.ts.doRaw(http.MethodPut, f.base+"/waves/"+target.ID+"/tickets", f.project.APIKey, `{"tickets": `), "not valid JSON")
		refusedWith(t, f.ts.doRaw(http.MethodPut, f.base+"/waves/"+target.ID+"/tickets", f.project.APIKey, ""), "the request body is empty")
		many := make([]string, 501)
		for i := range many {
			many[i] = a.DisplayID
		}
		refusedWith(t, put(map[string]any{"tickets": many, "reason": "r"}), "a wave holds at most 500 tickets, got 501")

		resp := put(map[string]any{"tickets": []string{gone.ID}, "reason": "r"}).expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "DELETED" {
			t.Errorf("a deleted ticket: code = %q, want DELETED", code)
		}

		// Nothing was written by any of them.
		if got := f.getWave(t, target); got.order() != kept.DisplayID {
			t.Errorf("the wave = %q after refused requests, want %s", got.order(), kept.DisplayID)
		}
		if after := len(f.log(t, lane.ID, "")); after != before {
			t.Errorf("the log grew from %d to %d over refused requests", before, after)
		}
	})

	t.Run("a deleted ticket leaves the wave's list", func(t *testing.T) {
		listed := f.wave(t, lane.ID, "Listed")
		p, q := f.ticket(t, "P", nil), f.ticket(t, "Q", nil)
		f.setTickets(t, listed.ID, "plan", p.DisplayID, q.DisplayID)
		f.do(http.MethodDelete, "/tickets/"+p.ID, nil).expectStatus(t, http.StatusNoContent)
		if got := f.getWave(t, listed); got.order() != q.DisplayID {
			t.Errorf("the wave = %q, want only %s, at position 1", got.order(), q.DisplayID)
		}
	})
}

// ac-4: POST /lanes/{id}/next updates the lane, and its history is in the log.
func TestLaneNext(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Next")
	if lane.Next != "" || lane.NextUpdatedAt != nil {
		t.Errorf("a new lane has a next: %+v", lane)
	}

	var got laneView
	f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/next", map[string]any{"next": "  Plan wave 1  ", "agent_id": "claude-coordinator"}).
		expectStatus(t, http.StatusOK).decodeData(t, &got)
	if got.Next != "Plan wave 1" || got.NextUpdatedAt == nil {
		t.Errorf("after the first next: %+v", got)
	}
	first := *got.NextUpdatedAt
	f.do(http.MethodPost, "/lanes/"+lane.ID+"/next", map[string]any{"next": "Start wave 1"}).expectStatus(t, http.StatusOK).decodeData(t, &got)
	if got.Next != "Start wave 1" || got.NextUpdatedAt.Before(first) {
		t.Errorf("after the second next: %+v", got)
	}
	if read := f.getLane(t, lane.ID); read.Next != "Start wave 1" {
		t.Errorf("GET /lanes/{id} next = %q", read.Next)
	}

	history := f.log(t, lane.ID, "kind=next")
	if len(history) != 2 || history[0].Message != "Start wave 1" || history[1].Message != "Plan wave 1" || history[0].Kind != "next" {
		t.Fatalf("next history = %+v, want both values, newest first", history)
	}
	if history[1].Metadata.Actor != "claude-coordinator" || history[0].Metadata.Actor == "" {
		t.Errorf("actors = %q and %q, want the agent named and the key's name", history[1].Metadata.Actor, history[0].Metadata.Actor)
	}

	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/next", map[string]any{}), "next: say what the coordinator will do next")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/next", map[string]any{"next": " "}), "next: say what the coordinator will do next")
	f.do(http.MethodPost, "/lanes/"+f.code+"-L9/next", map[string]any{"next": "x"}).expectStatus(t, http.StatusNotFound)
	if len(f.log(t, lane.ID, "kind=next")) != 2 {
		t.Errorf("a refused next was logged")
	}
}

// ac-5: every write on a lane or one of its waves sets last_heartbeat_at, and
// so does POST /heartbeat. A read does not.
func TestLaneHeartbeat(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Heartbeat")
	wave := f.wave(t, lane.ID, "One")
	other := f.wave(t, lane.ID, "Two")
	ticket := f.ticket(t, "T", nil)
	old := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)

	writes := []struct {
		name, method, path string
		body               any
		status             int
	}{
		{"heartbeat", http.MethodPost, "/lanes/" + lane.ID + "/heartbeat", nil, http.StatusOK},
		{"update the lane", http.MethodPatch, "/lanes/" + lane.ID, map[string]any{"goal": "g"}, http.StatusOK},
		{"an update that changes nothing", http.MethodPatch, "/lanes/" + lane.ID, map[string]any{}, http.StatusOK},
		{"set next", http.MethodPost, "/lanes/" + lane.ID + "/next", map[string]any{"next": "n"}, http.StatusOK},
		{"append to the log", http.MethodPost, "/lanes/" + lane.ID + "/log", map[string]any{"message": "m"}, http.StatusCreated},
		{"move the lane", http.MethodPost, "/lanes/" + lane.ID + "/transition", map[string]any{"status": "active"}, http.StatusOK},
		{"add a wave", http.MethodPost, "/lanes/" + lane.ID + "/waves", map[string]any{}, http.StatusCreated},
		{"rename a wave", http.MethodPatch, "/waves/" + wave.ID, map[string]any{"name": "Renamed"}, http.StatusOK},
		{"a wave update that changes nothing", http.MethodPatch, "/waves/" + wave.ID, map[string]any{}, http.StatusOK},
		{"move a wave", http.MethodPost, "/waves/" + wave.ID + "/transition", map[string]any{"status": "active"}, http.StatusOK},
		{"set a wave's tickets", http.MethodPut, "/waves/" + wave.ID + "/tickets", map[string]any{"tickets": []string{ticket.ID}, "reason": "r"}, http.StatusOK},
		{"set the same tickets again", http.MethodPut, "/waves/" + wave.ID + "/tickets", map[string]any{"tickets": []string{ticket.ID}, "reason": "r"}, http.StatusOK},
		{"create a ticket in a wave", http.MethodPost, "/tickets", map[string]any{"title": "Placed", "description": "d", "wave": other.DisplayID}, http.StatusCreated},
	}
	for _, w := range writes {
		t.Run(w.name, func(t *testing.T) {
			if _, err := testPool.Exec(context.Background(), `UPDATE lanes SET last_heartbeat_at = $1 WHERE id = $2`, old, lane.ID); err != nil {
				t.Fatalf("age the heartbeat: %v", err)
			}
			f.do(w.method, w.path, w.body).expectStatus(t, w.status)
			got := f.getLane(t, lane.ID)
			if got.LastHeartbeatAt == nil || time.Since(*got.LastHeartbeatAt) > time.Minute {
				t.Errorf("last_heartbeat_at = %v after the write, want now", got.LastHeartbeatAt)
			}
		})
	}

	t.Run("the answer of POST /heartbeat carries the new heartbeat", func(t *testing.T) {
		if _, err := testPool.Exec(context.Background(), `UPDATE lanes SET last_heartbeat_at = $1 WHERE id = $2`, old, lane.ID); err != nil {
			t.Fatalf("age the heartbeat: %v", err)
		}
		var got laneView
		f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/heartbeat", nil).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.ID != lane.ID || got.LastHeartbeatAt == nil || time.Since(*got.LastHeartbeatAt) > time.Minute {
			t.Errorf("heartbeat answered %+v", got)
		}
		f.do(http.MethodPost, "/lanes/"+f.code+"-L9/heartbeat", nil).expectStatus(t, http.StatusNotFound)
	})

	t.Run("reads and refused writes leave it alone", func(t *testing.T) {
		if _, err := testPool.Exec(context.Background(), `UPDATE lanes SET last_heartbeat_at = $1 WHERE id = $2`, old, lane.ID); err != nil {
			t.Fatalf("age the heartbeat: %v", err)
		}
		f.do(http.MethodGet, "/lanes", nil).expectStatus(t, http.StatusOK)
		f.do(http.MethodGet, "/lanes/"+lane.ID+"/log", nil).expectStatus(t, http.StatusOK)
		f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": "planned"}).expectStatus(t, http.StatusBadRequest)
		f.do(http.MethodPut, "/waves/"+wave.ID+"/tickets", map[string]any{"tickets": []string{ticket.ID}}).expectStatus(t, http.StatusBadRequest)
		if got := f.getLane(t, lane.ID); got.LastHeartbeatAt == nil || !got.LastHeartbeatAt.Equal(old) {
			t.Errorf("last_heartbeat_at = %v, want it unchanged at %v", got.LastHeartbeatAt, old)
		}
	})
}

// ac-6: GET /lanes/{id} returns the lane's waves in order, each with its
// tickets in rank order, and the current next.
func TestLaneDetail(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.startedLane(t, "Detail")
	one, two, three := f.wave(t, lane.ID, "One"), f.wave(t, lane.ID, "Two"), f.wave(t, lane.ID, "Three")
	a, b, c, d := f.ticket(t, "A", nil), f.ticket(t, "B", nil), f.ticket(t, "C", nil), f.ticket(t, "D", nil)
	f.setTickets(t, two.ID, "plan", d.DisplayID, c.DisplayID)
	f.setTickets(t, one.ID, "plan", b.DisplayID, a.DisplayID)
	f.setTickets(t, one.ID, "A first", a.DisplayID, b.DisplayID)
	f.moveWave(t, one.ID, "active")
	f.do(http.MethodPost, "/lanes/"+lane.ID+"/next", map[string]any{"next": "Wait for wave 1 to merge"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/tickets/"+a.ID+"/transition", map[string]any{"status": "ready"}).expectStatus(t, http.StatusOK)

	got := f.getLane(t, lane.DisplayID)
	if got.Next != "Wait for wave 1 to merge" || got.NextUpdatedAt == nil {
		t.Errorf("next = %q (%v)", got.Next, got.NextUpdatedAt)
	}
	if len(got.Waves) != 3 {
		t.Fatalf("waves = %+v, want three", got.Waves)
	}
	for i, want := range []struct{ id, status, order string }{
		{one.DisplayID, "active", a.DisplayID + "," + b.DisplayID},
		{two.DisplayID, "planned", d.DisplayID + "," + c.DisplayID},
		{three.DisplayID, "planned", ""},
	} {
		w := got.Waves[i]
		if w.DisplayID != want.id || w.Status != want.status || w.order() != want.order || w.Seq != i+1 || w.Tickets == nil {
			t.Errorf("wave %d = %s %s [%s], want %s %s [%s]", i+1, w.DisplayID, w.Status, w.order(), want.id, want.status, want.order)
		}
	}
	if first := got.Waves[0].Tickets[0]; first.TicketID != a.ID || first.Title != "A" || first.Status != "ready" || first.Position != 1 {
		t.Errorf("first ticket of the first wave = %+v", first)
	}
}

// GET /lanes/{id} says where each ticket of a wave stands: its stage as a
// ticket read gives it, the milestone event the stage is read from and its
// pull request. A ticket nothing was reported on has none of the three, and
// the answers that carry one wave leave them out.
func TestLaneDetailPipeline(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.startedLane(t, "Pipeline")
	wave := f.wave(t, lane.ID, "One")
	inCI, failed, asked, quiet := f.ticket(t, "In CI", nil), f.ticket(t, "Failed", nil), f.ticket(t, "Asked", nil), f.ticket(t, "Quiet", nil)
	set := f.setTickets(t, wave.ID, "plan", inCI.DisplayID, failed.DisplayID, asked.DisplayID, quiet.DisplayID)
	for _, ticket := range set.Tickets {
		if ticket.Stage != "" || ticket.LastEvent != nil || ticket.PullRequest != nil {
			t.Errorf("PUT /waves/{id}/tickets answered with pipeline fields: %+v", ticket)
		}
	}

	event := func(ticket, kind string, data map[string]any) {
		t.Helper()
		f.do(http.MethodPost, "/tickets/"+ticket+"/events", map[string]any{"type": kind, "data": data}).expectStatus(t, http.StatusCreated)
	}
	event(inCI.DisplayID, "pr_opened", map[string]any{"pr_number": 41, "pr_url": "https://example.com/pull/41"})
	event(failed.DisplayID, "pr_opened", map[string]any{"pr_number": 42, "pr_url": "https://example.com/pull/42"})
	event(failed.DisplayID, "ci", map[string]any{"result": "fail", "attempt": 1})
	// A flaky test is not a milestone: the CI failure stays the latest.
	event(failed.DisplayID, "flaky_test", map[string]any{"test": "TestFlaky"})
	f.do(http.MethodPost, "/decisions", map[string]any{"key": "PIPE-1", "question": "Which?", "ticket_id": asked.DisplayID}).expectStatus(t, http.StatusCreated)

	tickets := f.getLane(t, lane.DisplayID).Waves[0].Tickets
	if len(tickets) != 4 {
		t.Fatalf("tickets = %+v, want four", tickets)
	}
	if got := tickets[0]; got.Stage != "in_ci" || got.LastEvent == nil || got.LastEvent.Type != "pr_opened" ||
		got.LastEvent.OccurredAt.IsZero() || got.PullRequest == nil || got.PullRequest.Number != 41 ||
		got.PullRequest.URL != "https://example.com/pull/41" {
		t.Errorf("ticket with a pull request = %+v", got)
	}
	if got := tickets[1]; got.Stage != "building" || got.LastEvent == nil || got.LastEvent.Type != "ci" ||
		got.LastEvent.Data["result"] != "fail" || got.PullRequest == nil || got.PullRequest.Number != 42 {
		t.Errorf("ticket whose CI failed = %+v", got)
	}
	if got := tickets[2]; got.Stage != "waiting_on_owner" || got.LastEvent != nil || got.PullRequest != nil {
		t.Errorf("ticket with an open decision = %+v", got)
	}
	if got := tickets[3]; got.Stage != "" || got.LastEvent != nil || got.PullRequest != nil {
		t.Errorf("ticket nothing was reported on = %+v", got)
	}
	// The stage is the one the ticket's own read gives.
	var read struct {
		Stage string `json:"stage"`
	}
	f.do(http.MethodGet, "/tickets/"+failed.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &read)
	if read.Stage != tickets[1].Stage {
		t.Errorf("ticket read stage = %q, lane detail = %q", read.Stage, tickets[1].Stage)
	}
}

// The lane log takes notes, plan changes and decisions, and lists by kind.
func TestLaneLog(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Log")
	wave := f.wave(t, lane.ID, "One")
	other := f.lane(t, "Other")
	theirs := f.wave(t, other.ID, "Theirs")
	post := func(body map[string]any) *apiResponse {
		return f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/log", body)
	}

	var note laneLogView
	post(map[string]any{"message": "  Waiting on CI  "}).expectStatus(t, http.StatusCreated).decodeData(t, &note)
	if note.Kind != "note" || note.Message != "Waiting on CI" || note.LaneID != lane.ID || note.ID == "" || note.Metadata.Actor == "" {
		t.Errorf("note = %+v", note)
	}

	var change laneLogView
	post(map[string]any{
		"kind": "plan_change", "message": "Wave 3 dropped", "reason": "out of scope", "wave": strings.ToLower(wave.DisplayID),
		"metadata": map[string]any{"note": "kept"}, "agent_id": "claude-coordinator",
	}).expectStatus(t, http.StatusCreated).decodeData(t, &change)
	if change.Kind != "plan_change" || change.Reason != "out of scope" || change.WaveID != wave.ID ||
		change.Metadata.Note != "kept" || change.Metadata.Actor != "claude-coordinator" {
		t.Errorf("plan change = %+v", change)
	}
	// Metadata that names an actor, or is not an object, is kept as sent.
	var kept laneLogView
	post(map[string]any{"message": "m", "wave": wave.ID, "metadata": map[string]any{"actor": "someone"}}).expectStatus(t, http.StatusCreated).decodeData(t, &kept)
	if kept.Metadata.Actor != "someone" || kept.WaveID != wave.ID {
		t.Errorf("entry with its own actor = %+v", kept)
	}
	if raw := string(f.do(http.MethodPost, "/lanes/"+f.lane(t, "Third").ID+"/log", map[string]any{"message": "m", "metadata": []string{"a"}}).
		expectStatus(t, http.StatusCreated).Body); !strings.Contains(raw, `"metadata":["a"]`) {
		t.Errorf("metadata that is a list was not kept as sent: %s", raw)
	}

	t.Run("a decision entry names a decision record", func(t *testing.T) {
		var decision struct {
			ID  string `json:"id"`
			Key string `json:"key"`
		}
		f.do(http.MethodPost, "/decisions", map[string]any{"key": "LANE-1", "question": "Split wave 2?", "lane_id": lane.DisplayID}).
			expectStatus(t, http.StatusCreated).decodeData(t, &decision)

		for _, ref := range []string{"lane-1", decision.ID} {
			var entry laneLogView
			post(map[string]any{"kind": "decision", "message": "Asked the owner about wave 2", "decision_id": ref}).
				expectStatus(t, http.StatusCreated).decodeData(t, &entry)
			if entry.Kind != "decision" || entry.DecisionID != decision.ID {
				t.Errorf("decision entry by %s = %+v, want decision_id %s", ref, entry, decision.ID)
			}
		}
		refusedWith(t, post(map[string]any{"kind": "decision", "message": "m"}), "decision_id: a decision entry names the decision record")
		refusedWith(t, post(map[string]any{"kind": "decision", "message": "m", "decision_id": "NOPE-1"}), "decision_id: no decision NOPE-1")
		refusedWith(t, post(map[string]any{"kind": "decision", "message": "m", "decision_id": "00000000-0000-4000-8000-000000000000"}), "decision_id: no decision")
		refusedWith(t, post(map[string]any{"message": "m", "decision_id": "LANE-1"}), "decision_id: a decision record goes with an entry of kind decision")
	})

	t.Run("refused", func(t *testing.T) {
		refusedWith(t, post(map[string]any{"kind": "note"}), "message: a log entry needs a message")
		refusedWith(t, post(map[string]any{"message": " "}), "message: a log entry needs a message")
		refusedWith(t, post(map[string]any{"kind": "plan_change", "message": "m"}), "reason: a plan_change entry needs a reason")
		for _, kind := range []string{"next", "status", "cap_exceeded"} {
			refusedWith(t, post(map[string]any{"kind": kind, "message": "m"}), "kind: the server writes "+kind+" entries itself", "note, plan_change, decision")
		}
		refusedWith(t, post(map[string]any{"kind": "warning", "message": "m"}), `kind: "warning" is not a lane log kind that can be posted`, "note, plan_change, decision")
		refusedWith(t, post(map[string]any{"message": "m", "wave": theirs.DisplayID}), "wave: no wave "+theirs.DisplayID+" in lane "+lane.DisplayID)
		refusedWith(t, post(map[string]any{"message": "m", "wave": "W1"}), "wave: no wave W1 in lane")
		f.do(http.MethodPost, "/lanes/"+f.code+"-L9/log", map[string]any{"message": "m"}).expectStatus(t, http.StatusNotFound)
	})

	t.Run("list", func(t *testing.T) {
		all := f.log(t, lane.ID, "")
		// Three notes and changes, the entry Hadron wrote when the decision
		// about the lane was asked, and the two posted about it.
		if len(all) != 6 || all[len(all)-1].ID != note.ID {
			t.Fatalf("log has %d entries, want 6 with the first note last", len(all))
		}
		if got := f.log(t, lane.ID, "kind=plan_change"); len(got) != 1 || got[0].ID != change.ID {
			t.Errorf("kind=plan_change = %+v", got)
		}
		if got := f.log(t, lane.ID, "kind=decision,plan_change"); len(got) != 4 {
			t.Errorf("kind=decision,plan_change returned %d entries, want 4", len(got))
		}
		var page []laneLogView
		total := f.do(http.MethodGet, "/lanes/"+lane.ID+"/log?per_page=2&page=2", nil).expectStatus(t, http.StatusOK).decodeItems(t, &page)
		if total != 6 || len(page) != 2 || page[0].ID != all[2].ID {
			t.Errorf("page 2 of 2 = %d entries of %d", len(page), total)
		}
		if got := f.log(t, other.ID, ""); len(got) != 0 {
			t.Errorf("the other lane's log = %+v, want it empty", got)
		}
		refusedWith(t, f.do(http.MethodGet, "/lanes/"+lane.ID+"/log?kind=info", nil), "kind: ", "cap_exceeded")
		f.do(http.MethodGet, "/lanes/"+f.code+"-L9/log", nil).expectStatus(t, http.StatusNotFound)
	})
}

// readyQueue returns the titles of the ready tickets in the order ignite
// lists them.
func (f *laneFixture) readyQueue(t *testing.T) string {
	t.Helper()
	var doc struct {
		Content string `json:"content"`
	}
	f.do(http.MethodGet, "/ignite?agent=tester", nil).expectStatus(t, http.StatusOK).decodeData(t, &doc)
	_, section, found := strings.Cut(doc.Content, "## Ready now")
	if !found {
		t.Fatalf("ignite has no ready section:\n%s", doc.Content)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	var titles []string
	for _, line := range strings.Split(section, "\n") {
		if i := strings.Index(line, "queue-"); i >= 0 {
			titles = append(titles, strings.Fields(line[i:])[0])
		}
	}
	return strings.Join(titles, " ")
}

// nextTicket returns the title GET /tickets/next offers, or "" for 404.
func (f *laneFixture) nextTicket(t *testing.T, query string) string {
	t.Helper()
	resp := f.do(http.MethodGet, "/tickets/next"+query, nil)
	if resp.Status == http.StatusNotFound {
		return ""
	}
	var ticket createdTicket
	resp.expectStatus(t, http.StatusOK).decodeData(t, &ticket)
	return ticket.Title
}

// drain claims what next offers until the queue is empty, and returns the
// titles in the order they were offered.
func (f *laneFixture) drain(t *testing.T) string {
	t.Helper()
	var titles []string
	for range 20 {
		resp := f.do(http.MethodGet, "/tickets/next", nil)
		if resp.Status == http.StatusNotFound {
			break
		}
		var ticket createdTicket
		resp.expectStatus(t, http.StatusOK).decodeData(t, &ticket)
		titles = append(titles, ticket.Title)
		f.do(http.MethodPost, "/tickets/"+ticket.ID+"/claim", map[string]any{"agent_id": "drain", "agent_provider": "test"}).expectStatus(t, http.StatusOK)
	}
	return strings.Join(titles, " ")
}

// queueTickets files the same five ready tickets in a project, as many as
// ignite lists: priorities out of order, and two of equal priority that only
// age tells apart.
func (f *laneFixture) queueTickets(t *testing.T) map[string]createdTicket {
	t.Helper()
	out := map[string]createdTicket{}
	for _, q := range []struct{ name, priority string }{
		{"low", "low"}, {"medium-old", "medium"}, {"critical", "critical"}, {"high", "high"}, {"medium-new", "medium"},
	} {
		out[q.name] = f.ticket(t, "queue-"+q.name, map[string]any{"priority": q.priority, "status": "ready", "ticket_type": "bug"})
		// created_at is the transaction's time; keep the ages apart.
		time.Sleep(2 * time.Millisecond)
	}
	return out
}

const priorityThenAge = "queue-critical queue-high queue-medium-old queue-medium-new queue-low"

// R4, the part that must not change: a project with no lanes is offered its
// ready tickets by priority and then by age, exactly as before lanes existed.
func TestReadyOrderWithoutLanesIsPriorityThenAge(t *testing.T) {
	f := newLaneFixture(t)
	q := f.queueTickets(t)

	if got := f.readyQueue(t); got != priorityThenAge {
		t.Errorf("ready queue = %q\nwant        %q", got, priorityThenAge)
	}
	if got := f.nextTicket(t, ""); got != "queue-critical" {
		t.Errorf("next = %q, want queue-critical", got)
	}
	if got := f.nextTicket(t, "?priority=medium"); got != "queue-medium-old" {
		t.Errorf("next?priority=medium = %q, want the older of the two", got)
	}
	if got := f.nextTicket(t, "?type=feature"); got != "" {
		t.Errorf("next?type=feature = %q, want nothing", got)
	}
	// A blocked ticket is skipped, as before.
	f.do(http.MethodPost, "/tickets/"+q["critical"].ID+"/dependencies", map[string]any{"blocked_by": []string{q["low"].ID}}).expectStatus(t, http.StatusOK)
	if got := f.nextTicket(t, ""); got != "queue-high" {
		t.Errorf("next with the critical ticket blocked = %q, want queue-high", got)
	}
	f.do(http.MethodDelete, "/tickets/"+q["critical"].ID+"/dependencies?blocked_by="+q["low"].ID, nil).expectStatus(t, http.StatusOK)

	if got := f.drain(t); got != priorityThenAge {
		t.Errorf("next, claimed in turn = %q\nwant                  %q", got, priorityThenAge)
	}

	// Lanes in another project do not touch this one's order.
	g := newLaneFixture(t)
	g.queueTickets(t)
	busy := laneFixtureFor(t, g.ts, g.ts.newProject())
	theirs := busy.queueTickets(t)
	lane := busy.startedLane(t, "Busy")
	wave := busy.wave(t, lane.ID, "One")
	busy.setTickets(t, wave.ID, "plan", theirs["low"].ID)
	busy.moveWave(t, wave.ID, "active")
	if got := g.readyQueue(t); got != priorityThenAge {
		t.Errorf("ready queue beside a project with lanes = %q", got)
	}
	if got := g.drain(t); got != priorityThenAge {
		t.Errorf("next beside a project with lanes = %q", got)
	}
}

// R4: next and the ready queue offer the tickets of an active wave first, in
// the wave's order, then the rest by priority and age.
func TestReadyOrderFollowsTheActiveWave(t *testing.T) {
	f := newLaneFixture(t)
	q := f.queueTickets(t)
	lane := f.lane(t, "Order")
	wave := f.wave(t, lane.ID, "One")
	f.setTickets(t, wave.ID, "plan", q["low"].ID, q["medium-new"].ID, q["high"].ID)

	t.Run("a planned wave does not change the order", func(t *testing.T) {
		if got := f.readyQueue(t); got != priorityThenAge {
			t.Errorf("ready queue = %q, want priority then age", got)
		}
		if got := f.nextTicket(t, ""); got != "queue-critical" {
			t.Errorf("next = %q, want queue-critical", got)
		}
	})

	f.moveLane(t, lane.ID, "active")
	f.moveWave(t, wave.ID, "active")
	const waveFirst = "queue-low queue-medium-new queue-high queue-critical queue-medium-old"

	t.Run("the active wave's tickets come first, in its order", func(t *testing.T) {
		if got := f.readyQueue(t); got != waveFirst {
			t.Errorf("ready queue = %q\nwant        %q", got, waveFirst)
		}
		if got := f.nextTicket(t, ""); got != "queue-low" {
			t.Errorf("next = %q, want queue-low, the first of the wave", got)
		}
		// The filters still narrow the queue.
		if got := f.nextTicket(t, "?priority=medium"); got != "queue-medium-new" {
			t.Errorf("next?priority=medium = %q, want the one in the wave, though it is the newer", got)
		}
		if got := f.nextTicket(t, "?priority=critical"); got != "queue-critical" {
			t.Errorf("next?priority=critical = %q", got)
		}
	})

	t.Run("a reorder changes what is offered", func(t *testing.T) {
		f.setTickets(t, wave.ID, "medium-new first", q["medium-new"].ID, q["low"].ID, q["high"].ID)
		if got := f.nextTicket(t, ""); got != "queue-medium-new" {
			t.Errorf("next = %q, want queue-medium-new", got)
		}
		f.setTickets(t, wave.ID, "back", q["low"].ID, q["medium-new"].ID, q["high"].ID)
	})

	t.Run("a blocked ticket of the wave is skipped", func(t *testing.T) {
		f.do(http.MethodPost, "/tickets/"+q["low"].ID+"/dependencies", map[string]any{"blocked_by": []string{q["critical"].ID}}).expectStatus(t, http.StatusOK)
		if got := f.nextTicket(t, ""); got != "queue-medium-new" {
			t.Errorf("next = %q, want queue-medium-new", got)
		}
		f.do(http.MethodDelete, "/tickets/"+q["low"].ID+"/dependencies?blocked_by="+q["critical"].ID, nil).expectStatus(t, http.StatusOK)
	})

	t.Run("an earlier lane's active wave comes before a later one's, and a wave before the next", func(t *testing.T) {
		second := f.wave(t, lane.ID, "Two")
		f.setTickets(t, second.ID, "plan", q["medium-old"].ID)
		f.moveWave(t, second.ID, "active")
		later := f.startedLane(t, "Later")
		theirs := f.wave(t, later.ID, "Theirs")
		f.setTickets(t, theirs.ID, "plan", q["critical"].ID)
		f.moveWave(t, theirs.ID, "active")
		want := "queue-low queue-medium-new queue-high queue-medium-old queue-critical"
		if got := f.readyQueue(t); got != want {
			t.Errorf("ready queue = %q\nwant        %q", got, want)
		}
		f.moveWave(t, second.ID, "cancelled")
		f.moveWave(t, theirs.ID, "cancelled")
	})

	t.Run("a wave that is no longer active stops ranking its tickets", func(t *testing.T) {
		if got := f.readyQueue(t); got != waveFirst {
			t.Errorf("ready queue = %q\nwant        %q", got, waveFirst)
		}
		f.landWave(t, wave)
		f.moveWave(t, wave.ID, "merged")
		// The briefing still lists them first, as the lane's work (HDN-101):
		// the wave is open and they are unfinished. next goes by priority.
		if got := f.readyQueue(t); got != waveFirst {
			t.Errorf("ready queue after the wave merged = %q\nwant %q", got, waveFirst)
		}
		if got := f.drain(t); got != priorityThenAge {
			t.Errorf("next, claimed in turn = %q", got)
		}
	})
}

// The wave and lane filters of GET /tickets, /tickets/count and
// /tickets/summary, and by_lane and by_wave in the summary.
func TestTicketLaneAndWaveFilters(t *testing.T) {
	f := newLaneFixture(t)
	lane, other := f.lane(t, "One"), f.lane(t, "Two")
	w1, w2 := f.wave(t, lane.ID, "W1"), f.wave(t, lane.ID, "W2")
	o1 := f.wave(t, other.ID, "O1")
	a, b, c, d := f.ticket(t, "A", map[string]any{"labels": []string{"x"}}), f.ticket(t, "B", nil), f.ticket(t, "C", nil), f.ticket(t, "D", nil)
	f.ticket(t, "Loose", nil)
	gone := f.ticket(t, "Gone", nil)

	// A and B were in W1, which closed; A was carried over into W2 with C.
	f.setTickets(t, w1.ID, "plan", a.ID, b.ID, gone.ID)
	f.moveWave(t, w1.ID, "cancelled")
	f.setTickets(t, w2.ID, "plan", a.ID, c.ID)
	f.setTickets(t, o1.ID, "plan", d.ID)
	f.do(http.MethodDelete, "/tickets/"+gone.ID, nil).expectStatus(t, http.StatusNoContent)

	list := func(t *testing.T, query string) string {
		t.Helper()
		var got []createdTicket
		total := f.do(http.MethodGet, "/tickets?sort=title&order=asc&"+query, nil).expectStatus(t, http.StatusOK).decodeItems(t, &got)
		titles := make([]string, len(got))
		for i, ticket := range got {
			titles[i] = ticket.Title
		}
		var count struct {
			Count int `json:"count"`
		}
		f.do(http.MethodGet, "/tickets/count?"+query, nil).expectStatus(t, http.StatusOK).decodeData(t, &count)
		if count.Count != total || total != len(got) {
			t.Errorf("?%s: list total %d, %d items, count %d", query, total, len(got), count.Count)
		}
		return strings.Join(titles, ",")
	}

	otherProject := laneFixtureFor(t, f.ts, f.ts.newProject())
	foreignLane := otherProject.lane(t, "Foreign")
	foreignWave := otherProject.wave(t, foreignLane.ID, "Foreign")
	otherProject.setTickets(t, foreignWave.ID, "plan", otherProject.ticket(t, "Theirs", nil).ID)

	for query, want := range map[string]string{
		"wave=" + w1.DisplayID:                              "A,B",
		"wave=" + strings.ToLower(w1.DisplayID):             "A,B",
		"wave=" + w1.ID:                                     "A,B",
		"wave=" + w2.DisplayID:                              "A,C",
		"wave=" + o1.ID:                                     "D",
		"lane=" + lane.DisplayID:                            "A,B,C",
		"lane=" + lane.ID:                                   "A,B,C",
		"lane=" + other.DisplayID:                           "D",
		"lane=" + lane.DisplayID + "&wave=" + w2.DisplayID:  "A,C",
		"lane=" + other.DisplayID + "&wave=" + w2.DisplayID: "",
		"lane=" + lane.DisplayID + "&label=x":               "A",
		"":                                                  "A,B,C,D,Loose",
		// A lane or wave the project does not have selects nothing.
		"lane=" + f.code + "-L9":                    "",
		"wave=" + f.code + "-L1-W9":                 "",
		"wave=ZZZZ-L1-W1":                           "",
		"lane=ZZZZ-L1":                              "",
		"lane=" + foreignLane.ID:                    "",
		"wave=" + foreignWave.ID:                    "",
		"lane=" + foreignLane.DisplayID:             "",
		"wave=00000000-0000-4000-8000-000000000000": "",
	} {
		if got := list(t, query); got != want {
			t.Errorf("GET /tickets?%s = %q, want %q", query, got, want)
		}
	}

	type summary struct {
		Total  int            `json:"total"`
		ByLane map[string]int `json:"by_lane"`
		ByWave map[string]int `json:"by_wave"`
	}
	summarise := func(t *testing.T, query string) summary {
		t.Helper()
		var got summary
		f.do(http.MethodGet, "/tickets/summary?"+query, nil).expectStatus(t, http.StatusOK).decodeData(t, &got)
		return got
	}

	// A is in two waves of one lane: counted under both waves, once under
	// the lane. The loose ticket is in neither map, the deleted one nowhere.
	got := summarise(t, "")
	if want := map[string]int{lane.DisplayID: 3, other.DisplayID: 1}; got.Total != 5 || !reflect.DeepEqual(got.ByLane, want) {
		t.Errorf("total = %d, by_lane = %v, want 5 and %v", got.Total, got.ByLane, want)
	}
	if want := map[string]int{w1.DisplayID: 2, w2.DisplayID: 2, o1.DisplayID: 1}; !reflect.DeepEqual(got.ByWave, want) {
		t.Errorf("by_wave = %v, want %v", got.ByWave, want)
	}
	// The summary takes the filters, the new ones included.
	got = summarise(t, "wave="+w2.DisplayID)
	if want := map[string]int{w1.DisplayID: 1, w2.DisplayID: 2}; got.Total != 2 || !reflect.DeepEqual(got.ByWave, want) || got.ByLane[lane.DisplayID] != 2 {
		t.Errorf("summary of one wave = %+v", got)
	}
	got = summarise(t, "label=x")
	if got.Total != 1 || got.ByLane[lane.DisplayID] != 1 || len(got.ByLane) != 1 || len(got.ByWave) != 2 {
		t.Errorf("summary of one label = %+v", got)
	}
	got = summarise(t, "lane="+f.code+"-L9")
	if got.Total != 0 || got.ByLane == nil || len(got.ByLane) != 0 || got.ByWave == nil || len(got.ByWave) != 0 {
		t.Errorf("summary of no lane = %+v, want zero and two empty maps", got)
	}
}

// POST /tickets with a wave places the new ticket in it, in the same
// transaction as the ticket.
func TestCreateTicketInAWave(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Placement")
	wave := f.wave(t, lane.ID, "One")
	a, b := f.ticket(t, "A", nil), f.ticket(t, "B", nil)
	f.setTickets(t, wave.ID, "plan", a.ID, b.ID)

	last := f.ticket(t, "Last", map[string]any{"wave": strings.ToLower(wave.DisplayID)})
	if got := f.getWave(t, wave); got.order() != a.DisplayID+","+b.DisplayID+","+last.DisplayID {
		t.Errorf("after a placement without a position: %s", got.order())
	}
	entry := f.log(t, lane.ID, "kind=plan_change")[0]
	if entry.WaveID != wave.ID || entry.Reason != "placed when the ticket was created" || tickets(entry.Metadata.Added) != last.DisplayID+"@3" ||
		entry.Message != wave.DisplayID+": added "+last.DisplayID {
		t.Errorf("placement entry = %+v", entry)
	}

	first := f.ticket(t, "First", map[string]any{"wave": wave.ID, "wave_position": 1})
	second := f.ticket(t, "Second", map[string]any{"wave": wave.DisplayID, "wave_position": 2})
	beyond := f.ticket(t, "Beyond", map[string]any{"wave": wave.DisplayID, "wave_position": 99})
	want := strings.Join([]string{first.DisplayID, second.DisplayID, a.DisplayID, b.DisplayID, last.DisplayID, beyond.DisplayID}, ",")
	if got := f.getWave(t, wave); got.order() != want {
		t.Errorf("order = %s\nwant    %s", got.order(), want)
	}
	if entry := f.log(t, lane.ID, "kind=plan_change")[0]; tickets(entry.Metadata.Added) != beyond.DisplayID+"@6" {
		t.Errorf("a position past the end was logged as %s, want the rank it got", tickets(entry.Metadata.Added))
	}

	t.Run("a replayed idempotency key places nothing twice", func(t *testing.T) {
		body := map[string]any{"title": "Once", "description": "d", "wave": wave.DisplayID, "idempotency_key": unique("placed")}
		var once, again createdTicket
		f.do(http.MethodPost, "/tickets", body).expectStatus(t, http.StatusCreated).decodeData(t, &once)
		f.do(http.MethodPost, "/tickets", body).expectStatus(t, http.StatusOK).decodeData(t, &again)
		if again.ID != once.ID {
			t.Fatalf("the replay returned %s, want %s", again.ID, once.ID)
		}
		if got := f.getWave(t, wave); got.order() != want+","+once.DisplayID {
			t.Errorf("order after the replay = %s", got.order())
		}
	})

	t.Run("refused, and no ticket is created", func(t *testing.T) {
		closed := f.wave(t, lane.ID, "Closed")
		f.moveWave(t, closed.ID, "cancelled")
		foreign := laneFixtureFor(t, f.ts, f.ts.newProject())
		theirs := foreign.wave(t, foreign.lane(t, "Theirs").ID, "Theirs")
		count := func() int {
			var c struct {
				Count int `json:"count"`
			}
			f.do(http.MethodGet, "/tickets/count", nil).expectStatus(t, http.StatusOK).decodeData(t, &c)
			return c.Count
		}
		before, entries := count(), len(f.log(t, lane.ID, ""))
		for _, tc := range []struct {
			fields map[string]any
			want   string
		}{
			{map[string]any{"wave": closed.DisplayID}, "wave: wave " + closed.DisplayID + " is cancelled and takes no new ticket"},
			{map[string]any{"wave": lane.DisplayID + "-W99"}, "wave: no wave " + lane.DisplayID + "-W99 in this project"},
			{map[string]any{"wave": theirs.ID}, "wave: no wave " + theirs.ID},
			{map[string]any{"wave": lane.DisplayID}, "wave: no wave " + lane.DisplayID},
			{map[string]any{"wave": wave.DisplayID, "wave_position": 0}, "wave_position: expected 1 or more (1 is first), got 0"},
			{map[string]any{"wave": wave.DisplayID, "wave_position": "first"}, "wave_position: expected an integer, got a string"},
			{map[string]any{"wave_position": 1}, "wave_position: a position needs the wave it is in"},
			{map[string]any{"wave": wave.DisplayID, "blocked_by": []string{"HDN-99999"}}, "blocked_by[0]: no ticket"},
		} {
			body := map[string]any{"title": "Must not exist", "description": "d"}
			for k, v := range tc.fields {
				body[k] = v
			}
			refusedWith(t, f.do(http.MethodPost, "/tickets", body), tc.want)
		}
		if after := count(); after != before {
			t.Errorf("tickets went from %d to %d over refused creates", before, after)
		}
		if after := len(f.log(t, lane.ID, "")); after != entries {
			t.Errorf("the lane log grew from %d to %d over refused creates", entries, after)
		}
	})
}
