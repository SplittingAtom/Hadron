package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// HDN-22: lane gates with checklist items and owner-only approval.

type gateItemView struct {
	ID                    string     `json:"id"`
	GateID                string     `json:"gate_id"`
	Text                  string     `json:"text"`
	SourceTicketID        string     `json:"source_ticket_id"`
	SourceTicketDisplayID string     `json:"source_ticket_display_id"`
	Kind                  string     `json:"kind"`
	State                 string     `json:"state"`
	WaiveNote             string     `json:"waive_note"`
	CreatedBy             string     `json:"created_by"`
	ResolvedBy            string     `json:"resolved_by"`
	ResolvedAt            *time.Time `json:"resolved_at"`
}

type gateView struct {
	ID            string         `json:"id"`
	LaneID        string         `json:"lane_id"`
	Seq           int            `json:"seq"`
	DisplayID     string         `json:"display_id"`
	LaneDisplayID string         `json:"lane_display_id"`
	Title         string         `json:"title"`
	Status        string         `json:"status"`
	Evidence      string         `json:"evidence"`
	Round         int            `json:"round"`
	CreatedBy     string         `json:"created_by"`
	SubmittedBy   string         `json:"submitted_by"`
	SubmittedAt   *time.Time     `json:"submitted_at"`
	DecidedBy     string         `json:"decided_by"`
	DecidedAt     *time.Time     `json:"decided_at"`
	DecisionNotes string         `json:"decision_notes"`
	OpenItems     int            `json:"open_items"`
	Items         []gateItemView `json:"items"`
	Unblocks      []struct {
		DisplayID string `json:"display_id"`
		Status    string `json:"status"`
	} `json:"unblocks"`
}

// gatedLaneView is what GET /lanes/{id} says about gates.
type gatedLaneView struct {
	Status         string     `json:"status"`
	ClosedAt       *time.Time `json:"closed_at"`
	RequiresGateID string     `json:"requires_gate_id"`
	RequiresGate   *struct {
		DisplayID     string `json:"display_id"`
		LaneDisplayID string `json:"lane_display_id"`
		Status        string `json:"status"`
	} `json:"requires_gate"`
	Gates []gateView `json:"gates"`
}

type gateLogView struct {
	Kind     string `json:"kind"`
	Message  string `json:"message"`
	Reason   string `json:"reason"`
	Metadata struct {
		Event string `json:"event"`
		Gate  string `json:"gate"`
		Actor string `json:"actor"`
		Round int    `json:"round"`
		From  string `json:"from"`
		To    string `json:"to"`
	} `json:"metadata"`
}

func (f *laneFixture) gatedLane(t *testing.T, id string) gatedLaneView {
	t.Helper()
	var lane gatedLaneView
	f.do(http.MethodGet, "/lanes/"+id, nil).expectStatus(t, http.StatusOK).decodeData(t, &lane)
	return lane
}

// activeLane creates a lane and starts it.
func (f *laneFixture) activeLane(t *testing.T, name string) laneView {
	t.Helper()
	lane := f.lane(t, name)
	f.moveLane(t, lane.ID, "active")
	return lane
}

func (f *laneFixture) gate(t *testing.T, lane, title string) gateView {
	t.Helper()
	var gate gateView
	f.do(http.MethodPost, "/lanes/"+lane+"/gates", map[string]any{"title": title}).expectStatus(t, http.StatusCreated).decodeData(t, &gate)
	return gate
}

func (f *laneFixture) getGate(t *testing.T, id string) gateView {
	t.Helper()
	var gate gateView
	f.do(http.MethodGet, "/gates/"+id, nil).expectStatus(t, http.StatusOK).decodeData(t, &gate)
	return gate
}

func (f *laneFixture) item(t *testing.T, gate string, body map[string]any) gateItemView {
	t.Helper()
	var item gateItemView
	f.do(http.MethodPost, "/gates/"+gate+"/items", body).expectStatus(t, http.StatusCreated).decodeData(t, &item)
	return item
}

func (f *laneFixture) patchItem(t *testing.T, item string, body map[string]any) gateItemView {
	t.Helper()
	var out gateItemView
	f.do(http.MethodPatch, "/gate-items/"+item, body).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (f *laneFixture) submit(t *testing.T, gate, evidence string) gateView {
	t.Helper()
	var out gateView
	f.do(http.MethodPost, "/gates/"+gate+"/submit", map[string]any{"evidence": evidence}).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

// decide sends a decision with the given key.
func (f *laneFixture) decide(key, gate string, body map[string]any) *apiResponse {
	return f.ts.do(http.MethodPost, f.base+"/gates/"+gate+"/decide", key, body)
}

// gateLog returns the lane's log, newest first, as the gate tests read it.
func (f *laneFixture) gateLog(t *testing.T, lane string) []gateLogView {
	t.Helper()
	var entries []gateLogView
	f.do(http.MethodGet, "/lanes/"+lane+"/log?per_page=100", nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	return entries
}

// conflict checks a 409 with the given code whose message contains wants.
func conflict(t *testing.T, resp *apiResponse, code string, wants ...string) {
	t.Helper()
	if resp.Status != http.StatusConflict || resp.errorCode(t) != code {
		t.Errorf("status = %d, code = %q, want 409 %s; body: %s", resp.Status, resp.errorCode(t), code, resp.Body)
		return
	}
	msg := resp.errorMessage(t)
	for _, want := range wants {
		if !strings.Contains(msg, want) {
			t.Errorf("message = %q, want it to contain %q", msg, want)
		}
	}
}

// A gate is opened on a lane, one at a time, and read by display id or UUID,
// on its own and with its lane.
func TestGateCreateAndRead(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Gated")

	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/gates", map[string]any{"title": "  "}), "title: a gate needs a title")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/gates", map[string]any{"title": strings.Repeat("x", 256)}), "title: expected 255 characters or fewer")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/gates", map[string]any{"title": "t", "agent_id": strings.Repeat("x", 256)}), "agent_id: expected 255")
	f.do(http.MethodPost, "/lanes/"+f.code+"-L9/gates", map[string]any{"title": "No lane"}).expectStatus(t, http.StatusNotFound)

	var gate gateView
	f.do(http.MethodPost, "/lanes/"+lane.DisplayID+"/gates", map[string]any{"title": " Ready to ship ", "agent_id": "coord-1"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &gate)
	want := lane.DisplayID + "-G1"
	if gate.DisplayID != want || gate.Seq != 1 || gate.LaneID != lane.ID || gate.LaneDisplayID != lane.DisplayID ||
		gate.Title != "Ready to ship" || gate.Status != "open" || gate.Round != 0 || gate.CreatedBy != "coord-1" ||
		gate.Items == nil || len(gate.Items) != 0 || gate.Unblocks == nil {
		t.Errorf("created gate = %+v", gate)
	}

	// One gate per lane at a time.
	conflict(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/gates", map[string]any{"title": "Another"}),
		"LANE_HAS_GATE", "already has gate "+want+" (open)", "one gate at a time")

	for _, ref := range []string{gate.ID, want, strings.ToLower(want)} {
		if got := f.getGate(t, ref); got.ID != gate.ID || got.DisplayID != want {
			t.Errorf("GET /gates/%s = %+v", ref, got)
		}
	}
	for _, ref := range []string{"nonsense", f.code + "-L9-G1", want[:len(want)-1] + "7", "ZZZZ-L1-G1", "00000000-0000-4000-8000-000000000000"} {
		f.do(http.MethodGet, "/gates/"+ref, nil).expectStatus(t, http.StatusNotFound)
	}
	// Another project does not see it.
	other := laneFixtureFor(t, f.ts, f.ts.newProject())
	other.do(http.MethodGet, "/gates/"+gate.ID, nil).expectStatus(t, http.StatusNotFound)
	other.do(http.MethodPost, "/gates/"+gate.ID+"/items", map[string]any{"text": "x"}).expectStatus(t, http.StatusNotFound)

	var listed []gateView
	f.do(http.MethodGet, "/lanes/"+lane.DisplayID+"/gates", nil).expectStatus(t, http.StatusOK).decodeData(t, &listed)
	if len(listed) != 1 || listed[0].ID != gate.ID {
		t.Errorf("the lane's gates = %+v", listed)
	}
	f.do(http.MethodGet, "/lanes/"+f.code+"-L9/gates", nil).expectStatus(t, http.StatusNotFound)
	var none []gateView
	empty := f.lane(t, "No gate")
	f.do(http.MethodGet, "/lanes/"+empty.ID+"/gates", nil).expectStatus(t, http.StatusOK).decodeData(t, &none)
	if none == nil || len(none) != 0 {
		t.Errorf("a lane without a gate lists %v, want an empty list", none)
	}

	detail := f.gatedLane(t, lane.ID)
	if len(detail.Gates) != 1 || detail.Gates[0].DisplayID != want || detail.RequiresGate != nil {
		t.Errorf("the lane's detail: gates = %+v, requires_gate = %+v", detail.Gates, detail.RequiresGate)
	}
	if got := f.gatedLane(t, empty.ID); got.Gates == nil || len(got.Gates) != 0 {
		t.Errorf("a lane without a gate has gates = %v, want an empty list", got.Gates)
	}

	// Opening the gate is in the lane log, and is a heartbeat.
	entries := f.gateLog(t, lane.ID)
	if len(entries) == 0 || entries[0].Kind != "note" || entries[0].Message != "Gate "+want+" opened: Ready to ship" ||
		entries[0].Metadata.Event != "gate_created" || entries[0].Metadata.Gate != want || entries[0].Metadata.Actor != "coord-1" {
		t.Errorf("log after opening the gate = %+v", entries)
	}

	// A finished lane takes no gate.
	dropped := f.lane(t, "Dropped")
	f.moveLane(t, dropped.ID, "abandoned")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+dropped.ID+"/gates", map[string]any{"title": "Too late"}), "a finished lane takes no gate")
}

// Items are added by any key, marked done, waived with a note and reopened,
// and each write is a heartbeat of the lane.
func TestGateItems(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.activeLane(t, "Checklist")
	gate := f.gate(t, lane.ID, "Checklist gate")
	ticket := f.ticket(t, "Found a thing", nil)

	refusedWith(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/items", map[string]any{"text": " "}), "text: an item needs a text")
	refusedWith(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/items", map[string]any{"text": "x", "kind": "wish"}),
		"kind: ", "valid values are check, decision, deploy_step")
	refusedWith(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/items", map[string]any{"text": "x", "source_ticket": f.code + "-999"}),
		"source_ticket: no ticket "+f.code+"-999")
	refusedWith(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/items", map[string]any{"text": "x", "agent_id": strings.Repeat("x", 256)}), "agent_id: expected 255")
	f.do(http.MethodPost, "/gates/"+f.code+"-L9-G1/items", map[string]any{"text": "x"}).expectStatus(t, http.StatusNotFound)

	check := f.item(t, gate.DisplayID, map[string]any{"text": " Load test passes ", "agent_id": "agent-2"})
	if check.Text != "Load test passes" || check.Kind != "check" || check.State != "open" || check.CreatedBy != "agent-2" ||
		check.GateID != gate.ID || check.ResolvedAt != nil {
		t.Errorf("item = %+v", check)
	}
	step := f.item(t, gate.ID, map[string]any{"text": "Run migration 12", "kind": "deploy_step", "source_ticket": ticket.DisplayID})
	if step.Kind != "deploy_step" || step.SourceTicketID != ticket.ID || step.SourceTicketDisplayID != ticket.DisplayID {
		t.Errorf("item with a source ticket = %+v", step)
	}
	question := f.item(t, gate.ID, map[string]any{"text": "Per account or per key?", "kind": "decision", "source_ticket": ticket.ID})
	if question.Kind != "decision" || question.SourceTicketDisplayID != ticket.DisplayID {
		t.Errorf("decision item = %+v", question)
	}
	if got := f.getGate(t, gate.ID); got.OpenItems != 3 || len(got.Items) != 3 || got.Items[0].ID != check.ID || got.Items[2].ID != question.ID {
		t.Errorf("gate with three items = %+v", got)
	}

	// What a change refuses.
	path := "/gate-items/" + check.ID
	refusedWith(t, f.do(http.MethodPatch, path, map[string]any{}), "nothing to change", "state (done, waived or open), text or kind")
	refusedWith(t, f.do(http.MethodPatch, path, map[string]any{"state": "skipped"}), "state: ", "valid values are open, done, waived")
	refusedWith(t, f.do(http.MethodPatch, path, map[string]any{"state": "waived"}), "waive_note: a waived item needs a note")
	refusedWith(t, f.do(http.MethodPatch, path, map[string]any{"state": "waived", "waive_note": "  "}), "waive_note: a waived item needs a note")
	refusedWith(t, f.do(http.MethodPatch, path, map[string]any{"state": "done", "waive_note": "why"}), "waive_note: a note goes with state waived")
	refusedWith(t, f.do(http.MethodPatch, path, map[string]any{"text": " "}), "text: an item needs a text")
	refusedWith(t, f.do(http.MethodPatch, path, map[string]any{"state": "done", "agent_id": strings.Repeat("x", 256)}), "agent_id: expected 255")
	f.do(http.MethodPatch, "/gate-items/not-a-uuid", map[string]any{"state": "done"}).expectStatus(t, http.StatusNotFound)
	f.do(http.MethodPatch, "/gate-items/00000000-0000-4000-8000-000000000000", map[string]any{"state": "done"}).expectStatus(t, http.StatusNotFound)
	other := laneFixtureFor(t, f.ts, f.ts.newProject())
	other.do(http.MethodPatch, path, map[string]any{"state": "done"}).expectStatus(t, http.StatusNotFound)

	done := f.patchItem(t, check.ID, map[string]any{"state": "done", "agent_id": "agent-2"})
	if done.State != "done" || done.ResolvedBy != "agent-2" || done.ResolvedAt == nil || done.WaiveNote != "" {
		t.Errorf("done item = %+v", done)
	}
	waived := f.patchItem(t, step.ID, map[string]any{"state": "waived", "waive_note": " No schema change in this lane ", "agent_id": "coord-1"})
	if waived.State != "waived" || waived.WaiveNote != "No schema change in this lane" || waived.ResolvedBy != "coord-1" || waived.ResolvedAt == nil {
		t.Errorf("waived item = %+v", waived)
	}
	reworded := f.patchItem(t, question.ID, map[string]any{"text": "Per account or per API key?", "kind": "check"})
	if reworded.Text != "Per account or per API key?" || reworded.Kind != "check" || reworded.State != "open" {
		t.Errorf("reworded item = %+v", reworded)
	}
	if got := f.getGate(t, gate.ID); got.OpenItems != 1 {
		t.Errorf("open_items = %d, want 1", got.OpenItems)
	}
	reopened := f.patchItem(t, step.ID, map[string]any{"state": "open", "agent_id": "coord-1"})
	if reopened.State != "open" || reopened.WaiveNote != "" || reopened.ResolvedBy != "" || reopened.ResolvedAt != nil {
		t.Errorf("reopened item = %+v", reopened)
	}

	// The log has the item added, the waiver with its note, and the reopening;
	// done is on the item only.
	var events []string
	var waiver gateLogView
	for _, e := range f.gateLog(t, lane.ID) {
		if strings.HasPrefix(e.Metadata.Event, "gate_item") {
			events = append(events, e.Metadata.Event)
		}
		if e.Metadata.Event == "gate_item_waived" {
			waiver = e
		}
	}
	if got := strings.Join(events, " "); got != "gate_item_reopened gate_item_waived gate_item_added gate_item_added gate_item_added" {
		t.Errorf("item events in the log, newest first = %q", got)
	}
	if waiver.Kind != "note" || waiver.Reason != "No schema change in this lane" || waiver.Metadata.Actor != "coord-1" ||
		waiver.Message != "Gate "+gate.DisplayID+": item waived: Run migration 12" {
		t.Errorf("waiver entry = %+v", waiver)
	}

	// Each gate write is a heartbeat.
	old := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)
	for name, write := range map[string]func(){
		"add an item":  func() { f.item(t, gate.ID, map[string]any{"text": "One more"}) },
		"mark it done": func() { f.patchItem(t, step.ID, map[string]any{"state": "done"}) },
	} {
		f.exec(t, `UPDATE lanes SET last_heartbeat_at = $1 WHERE id = $2`, old, lane.ID)
		write()
		if got := f.getLane(t, lane.ID); got.LastHeartbeatAt == nil || time.Since(*got.LastHeartbeatAt) > time.Minute {
			t.Errorf("%s: last_heartbeat_at = %v, want now", name, got.LastHeartbeatAt)
		}
	}
}

// Spec ac-14, first part: a gate with an unresolved item cannot be
// submitted. Nor can one whose lane has work still going on, and a submitted
// gate holds still until the owner decides or it is withdrawn.
func TestGateSubmit(t *testing.T) {
	f := newLaneFixture(t)
	lane := f.lane(t, "Submitting")
	gate := f.gate(t, lane.ID, "Submit gate")
	first := f.item(t, gate.ID, map[string]any{"text": "Tests pass"})
	second := f.item(t, gate.ID, map[string]any{"text": "Docs updated", "kind": "deploy_step"})
	submitPath := "/gates/" + gate.DisplayID + "/submit"

	refusedWith(t, f.do(http.MethodPost, submitPath, map[string]any{"evidence": " "}), "evidence: a gate is submitted with evidence")
	refusedWith(t, f.do(http.MethodPost, submitPath, map[string]any{"evidence": "e", "agent_id": strings.Repeat("x", 256)}), "agent_id: expected 255")
	f.do(http.MethodPost, "/gates/"+f.code+"-L9-G1/submit", map[string]any{"evidence": "e"}).expectStatus(t, http.StatusNotFound)

	// An open item stops it, and the refusal names every open item.
	refusedWith(t, f.do(http.MethodPost, submitPath, map[string]any{"evidence": "e"}),
		"gate "+gate.DisplayID+" has 2 open items",
		`1. "Tests pass" (check, id `+first.ID+`)`, `2. "Docs updated" (deploy_step, id `+second.ID+`)`,
		"mark each done or waive it with a note")
	f.patchItem(t, first.ID, map[string]any{"state": "done"})
	refusedWith(t, f.do(http.MethodPost, submitPath, map[string]any{"evidence": "e"}), "has 1 open item:", `2. "Docs updated"`)
	if strings.Contains(f.do(http.MethodPost, submitPath, map[string]any{"evidence": "e"}).errorMessage(t), "Tests pass") {
		t.Error("the refusal names an item that is done")
	}
	f.patchItem(t, second.ID, map[string]any{"state": "waived", "waive_note": "No user-facing change"})

	// The lane has to be active.
	refusedWith(t, f.do(http.MethodPost, submitPath, map[string]any{"evidence": "e"}), "its lane "+lane.DisplayID+" is not active")
	f.moveLane(t, lane.ID, "active")

	// Nothing of the lane may still be going on: approving closes it.
	wave := f.wave(t, lane.ID, "One")
	cancelled := f.wave(t, lane.ID, "Dropped")
	f.moveWave(t, cancelled.ID, "cancelled")
	run := f.startRun(t, map[string]any{"lane": lane.DisplayID, "role": "reviewer"})
	refusedWith(t, f.do(http.MethodPost, submitPath, map[string]any{"evidence": "e"}),
		"cannot be submitted while lane "+lane.DisplayID+" has waves that are neither closed nor cancelled: "+wave.DisplayID+" (planned)",
		"runs that have not ended: "+run.ID+" (reviewer)",
		"close or cancel each wave with POST /waves/{id}/transition, end each run with POST /runs/{id}/end first")
	f.closeWave(t, wave.ID)
	msg := f.do(http.MethodPost, submitPath, map[string]any{"evidence": "e"}).errorMessage(t)
	if strings.Contains(msg, wave.DisplayID) || !strings.Contains(msg, run.ID) {
		t.Errorf("with only a run left: %q", msg)
	}
	f.do(http.MethodPost, "/runs/"+run.ID+"/end", map[string]any{"status": "succeeded"}).expectStatus(t, http.StatusOK)

	var submitted gateView
	f.do(http.MethodPost, submitPath, map[string]any{"evidence": " ## Evidence\n- all merged ", "agent_id": "coord-1"}).
		expectStatus(t, http.StatusOK).decodeData(t, &submitted)
	if submitted.Status != "submitted" || submitted.Round != 1 || submitted.Evidence != "## Evidence\n- all merged" ||
		submitted.SubmittedBy != "coord-1" || submitted.SubmittedAt == nil || submitted.DecidedAt != nil || len(submitted.Items) != 2 {
		t.Errorf("submitted gate = %+v", submitted)
	}
	if got := f.getLane(t, lane.ID); got.Status != "at_gate" {
		t.Errorf("lane status = %s, want at_gate", got.Status)
	}
	entry := f.gateLog(t, lane.ID)[0]
	if entry.Kind != "status" || entry.Metadata.Event != "gate_submitted" || entry.Metadata.Round != 1 || entry.Metadata.Actor != "coord-1" ||
		entry.Message != "Gate "+gate.DisplayID+" submitted (round 1): lane "+lane.DisplayID+" active -> at_gate" {
		t.Errorf("log entry of the submission = %+v", entry)
	}

	// With the owner, the gate and its items hold still.
	conflict(t, f.do(http.MethodPost, submitPath, map[string]any{"evidence": "again"}), "GATE_NOT_EDITABLE", "is submitted and cannot be submitted", "it is with the owner")
	conflict(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/items", map[string]any{"text": "Late"}), "GATE_NOT_EDITABLE", "takes no new item")
	conflict(t, f.do(http.MethodPatch, "/gate-items/"+first.ID, map[string]any{"state": "open"}), "GATE_NOT_EDITABLE", "its items do not change", "withdraw")

	// And the lane is not moved by hand: the owner's decision moves it.
	for _, status := range []string{"active", "closed", "abandoned"} {
		refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": status, "reason": "Changed my mind"}),
			"cannot be moved by hand while its gate "+gate.DisplayID+" is submitted", "POST /gates/"+gate.DisplayID+"/withdraw")
	}
	if got := f.getLane(t, lane.ID); got.Status != "at_gate" {
		t.Errorf("lane status after the refused moves = %s, want at_gate", got.Status)
	}

	// Withdrawing takes the submission back.
	refusedWith(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/withdraw", map[string]any{"agent_id": strings.Repeat("x", 256)}), "agent_id: expected 255")
	var withdrawn gateView
	f.do(http.MethodPost, "/gates/"+gate.DisplayID+"/withdraw", map[string]any{"reason": "one more check", "agent_id": "coord-1"}).
		expectStatus(t, http.StatusOK).decodeData(t, &withdrawn)
	if withdrawn.Status != "open" || withdrawn.Round != 0 || withdrawn.SubmittedAt != nil || withdrawn.SubmittedBy != "" {
		t.Errorf("withdrawn gate = %+v", withdrawn)
	}
	if got := f.getLane(t, lane.ID); got.Status != "active" {
		t.Errorf("lane status after the withdrawal = %s, want active", got.Status)
	}
	entry = f.gateLog(t, lane.ID)[0]
	if entry.Kind != "status" || entry.Metadata.Event != "gate_withdrawn" || entry.Reason != "one more check" ||
		entry.Message != "Gate "+gate.DisplayID+" withdrawn (round 1): lane "+lane.DisplayID+" at_gate -> active" {
		t.Errorf("log entry of the withdrawal = %+v", entry)
	}
	conflict(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/withdraw", map[string]any{}), "GATE_NOT_SUBMITTED", "is open: only a submitted gate is withdrawn")
	f.do(http.MethodPost, "/gates/"+f.code+"-L9-G1/withdraw", map[string]any{}).expectStatus(t, http.StatusNotFound)

	// Open again, it takes an item, and the lane moves by hand again.
	f.item(t, gate.ID, map[string]any{"text": "One more check"})
	f.moveLane(t, lane.ID, "at_gate")
	f.moveLane(t, lane.ID, "active")
}

// ac-1: decide with an agent key or keyless returns 403; with an owner key it
// records decided_by and decided_at.
func TestGateDecideTakesAnOwnerKey(t *testing.T) {
	f := newLaneFixture(t)
	owner := f.ts.newOwnerKey(f.project, "the-owner")
	lane := f.activeLane(t, "Owner decides")
	gate := f.gate(t, lane.ID, "Owner gate")
	f.submit(t, gate.ID, "evidence")
	approve := map[string]any{"decision": "approve", "notes": "Good work"}

	// An agent key.
	expectOwnerKeyRequired(t, f.decide(f.project.APIKey, gate.ID, approve))
	expectOwnerKeyRequired(t, f.decide(f.project.APIKey, gate.DisplayID, map[string]any{"decision": "reject", "notes": "no"}))
	// No key: the web UI in a browser, and a bare request.
	expectOwnerKeyRequired(t, f.ts.doWithHeaders(http.MethodPost, f.base+"/gates/"+gate.ID+"/decide", "", approve, f.ts.browserHeaders()))
	f.decide("", gate.ID, approve).expectStatus(t, http.StatusUnauthorized)
	// Another project's owner key is not this project's.
	stranger := f.ts.newProject()
	f.decide(f.ts.newOwnerKey(stranger, "their-owner"), gate.ID, approve).expectStatus(t, http.StatusForbidden)

	if got := f.getGate(t, gate.ID); got.Status != "submitted" || got.DecidedBy != "" || got.DecidedAt != nil {
		t.Errorf("after the refused decisions the gate = %+v, want it submitted and undecided", got)
	}
	if got := f.getLane(t, lane.ID); got.Status != "at_gate" {
		t.Errorf("after the refused decisions the lane is %s, want at_gate", got.Status)
	}

	// What the owner's request can still get wrong.
	refusedWith(t, f.decide(owner, gate.ID, map[string]any{}), "decision: ", "valid values are approve, reject")
	refusedWith(t, f.decide(owner, gate.ID, map[string]any{"decision": "maybe"}), "decision: ", "valid values are approve, reject")
	refusedWith(t, f.decide(owner, gate.ID, map[string]any{"decision": "approve", "agent_id": "someone-else"}), "agent_id: unknown field")
	f.decide(owner, f.code+"-L9-G1", approve).expectStatus(t, http.StatusNotFound)

	before := time.Now().Add(-time.Minute)
	var decided gateView
	f.decide(owner, gate.DisplayID, approve).expectStatus(t, http.StatusOK).decodeData(t, &decided)
	if decided.Status != "approved" || decided.DecidedBy != "the-owner" || decided.DecidedAt == nil || decided.DecidedAt.Before(before) ||
		decided.DecisionNotes != "Good work" {
		t.Errorf("decided gate = %+v, want approved by the-owner, now", decided)
	}
	if got := f.getGate(t, gate.ID); got.DecidedBy != "the-owner" || got.DecidedAt == nil || !got.DecidedAt.Equal(*decided.DecidedAt) {
		t.Errorf("the gate read back = %+v", got)
	}
}

// ac-2: approve moves the lane to closed; reject moves it back to active
// with the notes in the lane log. A rejected gate is worked on and submitted
// again: the same gate, next round.
func TestGateRejectThenApprove(t *testing.T) {
	f := newLaneFixture(t)
	owner := f.ts.newOwnerKey(f.project, "owner")
	lane := f.activeLane(t, "Rounds")
	gate := f.gate(t, lane.ID, "Rounds gate")
	item := f.item(t, gate.ID, map[string]any{"text": "Smoke test"})

	// Only a submitted gate is decided.
	conflict(t, f.decide(owner, gate.ID, map[string]any{"decision": "approve"}), "GATE_NOT_SUBMITTED", "is open: only a submitted gate is decided")
	f.patchItem(t, item.ID, map[string]any{"state": "done"})
	f.submit(t, gate.ID, "round one")

	// Reject: notes are required, the lane returns to active, the notes are
	// in the lane log.
	refusedWith(t, f.decide(owner, gate.ID, map[string]any{"decision": "reject"}), "notes: a rejection needs notes")
	refusedWith(t, f.decide(owner, gate.ID, map[string]any{"decision": "reject", "notes": "  "}), "notes: a rejection needs notes")
	var rejected gateView
	f.decide(owner, gate.ID, map[string]any{"decision": "reject", "notes": " The smoke test missed checkout "}).
		expectStatus(t, http.StatusOK).decodeData(t, &rejected)
	if rejected.Status != "rejected" || rejected.Round != 1 || rejected.DecidedBy != "owner" || rejected.DecidedAt == nil ||
		rejected.DecisionNotes != "The smoke test missed checkout" {
		t.Errorf("rejected gate = %+v", rejected)
	}
	if got := f.getLane(t, lane.ID); got.Status != "active" || got.ClosedAt != nil {
		t.Errorf("after the rejection the lane = %+v, want active", got)
	}
	entry := f.gateLog(t, lane.ID)[0]
	if entry.Kind != "status" || entry.Reason != "The smoke test missed checkout" || entry.Metadata.Event != "gate_rejected" ||
		entry.Metadata.From != "at_gate" || entry.Metadata.To != "active" || entry.Metadata.Actor != "owner" ||
		entry.Message != "Gate "+gate.DisplayID+" rejected (round 1): lane "+lane.DisplayID+" at_gate -> active" {
		t.Errorf("log entry of the rejection = %+v", entry)
	}
	conflict(t, f.decide(owner, gate.ID, map[string]any{"decision": "approve"}), "GATE_NOT_SUBMITTED", "is rejected")

	// The rejected gate is worked on: still the lane's one gate, its items
	// change again, and it is submitted again as round 2.
	conflict(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/gates", map[string]any{"title": "A fresh one"}), "LANE_HAS_GATE", gate.DisplayID+" (rejected)")
	f.patchItem(t, item.ID, map[string]any{"state": "open"})
	extra := f.item(t, gate.ID, map[string]any{"text": "Checkout smoke test"})
	refusedWith(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/submit", map[string]any{"evidence": "round two"}), "has 2 open items")
	f.patchItem(t, item.ID, map[string]any{"state": "done"})
	f.patchItem(t, extra.ID, map[string]any{"state": "done"})
	again := f.submit(t, gate.ID, "round two")
	if again.ID != gate.ID || again.Status != "submitted" || again.Round != 2 || again.Evidence != "round two" ||
		again.DecisionNotes != "The smoke test missed checkout" || again.DecidedAt == nil {
		t.Errorf("resubmitted gate = %+v, want the same gate in round 2, still carrying the rejection", again)
	}

	// Withdrawn in round 2, it is the rejected gate of round 1 again.
	var withdrawn gateView
	f.do(http.MethodPost, "/gates/"+gate.ID+"/withdraw", map[string]any{}).expectStatus(t, http.StatusOK).decodeData(t, &withdrawn)
	if withdrawn.Status != "rejected" || withdrawn.Round != 1 || withdrawn.DecisionNotes != "The smoke test missed checkout" {
		t.Errorf("withdrawn in round 2 = %+v, want rejected, round 1", withdrawn)
	}
	f.submit(t, gate.ID, "round two, again")

	// A lane whose gate is with the owner takes no new wave and no new run:
	// the owner is deciding on the lane as it stands.
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/waves", map[string]any{"name": "Late"}),
		"lane "+lane.DisplayID+" takes no new wave while its gate "+gate.DisplayID+" is submitted", "POST /gates/"+gate.DisplayID+"/withdraw")
	conflict(t, f.do(http.MethodPost, "/runs", map[string]any{"lane": lane.DisplayID, "role": "reviewer"}), "GATE_SUBMITTED",
		"lane "+lane.DisplayID+" takes no new run while its gate "+gate.DisplayID+" is submitted", "POST /gates/"+gate.DisplayID+"/withdraw")
	if got := f.getLane(t, lane.ID); len(got.Waves) != 0 {
		t.Errorf("a refused wave was created: %+v", got.Waves)
	}

	// What opened after the submission stops an approval, not a rejection:
	// the approval is checked again, in its own transaction.
	f.do(http.MethodPost, "/decisions", map[string]any{"key": "LATE-1", "question": "Ship on Friday?", "lane_id": lane.DisplayID}).
		expectStatus(t, http.StatusCreated)
	refusedWith(t, f.decide(owner, gate.ID, map[string]any{"decision": "approve"}),
		"gate "+gate.DisplayID+" cannot be approved while lane "+lane.DisplayID+" has open decisions: LATE-1 (about the lane)",
		"have each decision answered (POST /decisions/{id}/answer) first, or reject the gate with notes")
	if got := f.getGate(t, gate.ID); got.Status != "submitted" {
		t.Errorf("a refused approval left the gate %s", got.Status)
	}
	f.do(http.MethodPost, "/decisions/LATE-1/answer", map[string]any{"chosen": "Yes", "decided_by": "owner"}).expectStatus(t, http.StatusOK)

	// Approve: the lane closes, and both are final.
	var approved gateView
	f.decide(owner, gate.ID, map[string]any{"decision": "approve"}).expectStatus(t, http.StatusOK).decodeData(t, &approved)
	if approved.Status != "approved" || approved.Round != 2 || approved.DecisionNotes != "" || approved.DecidedBy != "owner" {
		t.Errorf("approved gate = %+v", approved)
	}
	closed := f.getLane(t, lane.ID)
	if closed.Status != "closed" || closed.ClosedAt == nil {
		t.Errorf("after the approval the lane = %+v, want closed", closed)
	}
	entry = f.gateLog(t, lane.ID)[0]
	if entry.Metadata.Event != "gate_approved" || entry.Metadata.To != "closed" ||
		entry.Message != "Gate "+gate.DisplayID+" approved (round 2): lane "+lane.DisplayID+" at_gate -> closed" {
		t.Errorf("log entry of the approval = %+v", entry)
	}

	conflict(t, f.decide(owner, gate.ID, map[string]any{"decision": "reject", "notes": "changed my mind"}), "GATE_NOT_SUBMITTED", "is approved")
	conflict(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/withdraw", map[string]any{}), "GATE_NOT_SUBMITTED", "is approved")
	conflict(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/submit", map[string]any{"evidence": "more"}), "GATE_NOT_EDITABLE", "an approved gate is final")
	conflict(t, f.do(http.MethodPost, "/gates/"+gate.ID+"/items", map[string]any{"text": "More"}), "GATE_NOT_EDITABLE", "an approved gate is final")
	conflict(t, f.do(http.MethodPatch, "/gate-items/"+item.ID, map[string]any{"state": "open"}), "GATE_NOT_EDITABLE", "an approved gate is final")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/transition", map[string]any{"status": "active"}), "a lane that is closed is final")
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+lane.ID+"/gates", map[string]any{"title": "After the end"}), "a finished lane takes no gate")
}

// ac-3: starting a lane whose required gate is not approved returns 400
// naming the gate. The requirement is set and lifted on create and update.
func TestLaneRequiresGate(t *testing.T) {
	f := newLaneFixture(t)
	owner := f.ts.newOwnerKey(f.project, "owner")
	first := f.activeLane(t, "First")
	gate := f.gate(t, first.ID, "First is done")

	// Set when the lane is created, by display id.
	var second laneView
	f.do(http.MethodPost, "/lanes", map[string]any{"name": "Second", "requires_gate_id": strings.ToLower(gate.DisplayID)}).
		expectStatus(t, http.StatusCreated).decodeData(t, &second)
	detail := f.gatedLane(t, second.ID)
	if detail.RequiresGateID != gate.ID || detail.RequiresGate == nil || detail.RequiresGate.DisplayID != gate.DisplayID ||
		detail.RequiresGate.LaneDisplayID != first.DisplayID || detail.RequiresGate.Status != "open" {
		t.Errorf("the lane's requirement = %q %+v", detail.RequiresGateID, detail.RequiresGate)
	}
	if got := f.getGate(t, gate.ID); len(got.Unblocks) != 1 || got.Unblocks[0].DisplayID != second.DisplayID || got.Unblocks[0].Status != "planned" {
		t.Errorf("the gate unblocks %+v, want %s", got.Unblocks, second.DisplayID)
	}

	// ac-3: it does not start while the gate is open, submitted or rejected.
	start := func() *apiResponse {
		return f.do(http.MethodPost, "/lanes/"+second.ID+"/transition", map[string]any{"status": "active"})
	}
	refusedWith(t, start(), "lane "+second.DisplayID+" requires gate "+gate.DisplayID+" (First is done), which is open, not approved")
	f.submit(t, gate.ID, "evidence")
	refusedWith(t, start(), "requires gate "+gate.DisplayID, "which is submitted, not approved")
	f.decide(owner, gate.ID, map[string]any{"decision": "reject", "notes": "not yet"}).expectStatus(t, http.StatusOK)
	refusedWith(t, start(), "requires gate "+gate.DisplayID, "which is rejected, not approved")
	if got := f.getLane(t, second.ID); got.Status != "planned" || got.StartedAt != nil {
		t.Errorf("the lane after the refused starts = %+v, want planned", got)
	}
	// Abandoning it needs no gate.
	third := f.lane(t, "Third")
	var required laneView
	f.do(http.MethodPatch, "/lanes/"+third.ID, map[string]any{"requires_gate_id": gate.ID, "goal": "after the first"}).
		expectStatus(t, http.StatusOK).decodeData(t, &required)
	if got := f.gatedLane(t, third.ID); got.RequiresGateID != gate.ID || required.Goal != "after the first" {
		t.Errorf("requirement set by PATCH with a UUID: %q, goal %q", got.RequiresGateID, required.Goal)
	}
	f.moveLane(t, third.ID, "abandoned")

	// Approved, it starts.
	f.submit(t, gate.ID, "evidence, again")
	f.decide(owner, gate.ID, map[string]any{"decision": "approve"}).expectStatus(t, http.StatusOK)
	start().expectStatus(t, http.StatusOK)
	if got := f.gatedLane(t, second.ID); got.Status != "active" || got.RequiresGate == nil || got.RequiresGate.Status != "approved" {
		t.Errorf("the started lane = %+v", got)
	}

	// The requirement says when a lane may start, so it changes only while
	// the lane is planned.
	refusedWith(t, f.do(http.MethodPatch, "/lanes/"+second.ID, map[string]any{"requires_gate_id": nil}),
		"requires_gate_id: lane "+second.DisplayID+" is active", "changes only while the lane is planned")
	refusedWith(t, f.do(http.MethodPatch, "/lanes/"+second.ID, map[string]any{"requires_gate_id": gate.DisplayID}), "changes only while the lane is planned")

	// What a requirement refuses.
	a := f.lane(t, "A")
	gateA := f.gate(t, a.ID, "A's gate")
	b := f.lane(t, "B")
	gateB := f.gate(t, b.ID, "B's gate")
	c := f.lane(t, "C")
	gateC := f.gate(t, c.ID, "C's gate")
	patch := func(lane string, value any) *apiResponse {
		return f.do(http.MethodPatch, "/lanes/"+lane, map[string]any{"requires_gate_id": value})
	}
	refusedWith(t, patch(a.ID, gateA.DisplayID), "requires_gate_id: gate "+gateA.DisplayID+" is this lane's own gate")
	refusedWith(t, patch(a.ID, f.code+"-L99-G1"), "requires_gate_id: no gate "+f.code+"-L99-G1 in this project")
	refusedWith(t, patch(a.ID, "the first one"), "requires_gate_id: no gate the first one in this project")
	refusedWith(t, patch(a.ID, 7), "requires_gate_id: expected a gate's display id or UUID, or null to lift the requirement")
	refusedWith(t, f.do(http.MethodPost, "/lanes", map[string]any{"name": "Nowhere", "requires_gate_id": "00000000-0000-4000-8000-000000000000"}),
		"requires_gate_id: no gate 00000000-0000-4000-8000-000000000000")
	other := laneFixtureFor(t, f.ts, f.ts.newProject())
	theirs := other.gate(t, other.lane(t, "Theirs").ID, "Their gate")
	refusedWith(t, patch(a.ID, theirs.ID), "requires_gate_id: no gate "+theirs.ID+" in this project")

	// Two lanes cannot wait on each other, directly or through a third.
	patch(b.ID, gateA.DisplayID).expectStatus(t, http.StatusOK)
	refusedWith(t, patch(a.ID, gateB.DisplayID),
		"gate "+gateB.DisplayID+" cannot be required", "already waits on this lane's gate "+gateA.DisplayID, b.DisplayID+" -> "+a.DisplayID, "neither lane could start")
	patch(c.ID, gateB.DisplayID).expectStatus(t, http.StatusOK)
	refusedWith(t, patch(a.ID, gateC.DisplayID), "gate "+gateC.DisplayID+" cannot be required", c.DisplayID+" -> "+b.DisplayID+" -> "+a.DisplayID)
	if got := f.gatedLane(t, a.ID); got.RequiresGateID != "" {
		t.Errorf("lane A requires %q after the refused changes, want nothing", got.RequiresGateID)
	}

	// null lifts it, and the lane starts.
	refusedWith(t, f.do(http.MethodPost, "/lanes/"+b.ID+"/transition", map[string]any{"status": "active"}), "requires gate "+gateA.DisplayID)
	patch(b.ID, nil).expectStatus(t, http.StatusOK)
	if got := f.gatedLane(t, b.ID); got.RequiresGateID != "" || got.RequiresGate != nil {
		t.Errorf("after null the lane requires %q", got.RequiresGateID)
	}
	f.moveLane(t, b.ID, "active")
	// With B started, A may wait on B's gate: C waits on it too, and nothing waits on A.
	patch(a.ID, gateB.DisplayID).expectStatus(t, http.StatusOK)

	// The gate of an abandoned lane will never be approved.
	dead := f.lane(t, "Dead")
	gateDead := f.gate(t, dead.ID, "Never")
	f.moveLane(t, dead.ID, "abandoned")
	refusedWith(t, f.do(http.MethodPost, "/lanes", map[string]any{"name": "Waits forever", "requires_gate_id": gateDead.DisplayID}),
		"belongs to lane "+dead.DisplayID+", which is abandoned")
}

// Of two decisions sent at once, one wins and the other is told the gate is
// no longer submitted.
func TestGateConcurrentDecisions(t *testing.T) {
	f := newLaneFixture(t)
	owner := f.ts.newOwnerKey(f.project, "owner")
	for round := 0; round < 5; round++ {
		lane := f.activeLane(t, fmt.Sprintf("Race %d", round))
		gate := f.gate(t, lane.ID, "Raced")
		f.submit(t, gate.ID, "evidence")

		bodies := []map[string]any{{"decision": "approve"}, {"decision": "reject", "notes": "no"}}
		answers := make([]*apiResponse, len(bodies))
		var wg sync.WaitGroup
		for i := range bodies {
			wg.Add(1)
			go func() {
				defer wg.Done()
				answers[i] = f.decide(owner, gate.ID, bodies[i])
			}()
		}
		wg.Wait()

		won := -1
		for i, resp := range answers {
			switch resp.Status {
			case http.StatusOK:
				if won >= 0 {
					t.Fatalf("round %d: both decisions were accepted", round)
				}
				won = i
			case http.StatusConflict:
				conflict(t, resp, "GATE_NOT_SUBMITTED", "only a submitted gate is decided")
			default:
				t.Fatalf("round %d: decision %d got %d: %s", round, i, resp.Status, resp.Body)
			}
		}
		if won < 0 {
			t.Fatalf("round %d: neither decision was accepted", round)
		}
		wantGate, wantLane := "approved", "closed"
		if won == 1 {
			wantGate, wantLane = "rejected", "active"
		}
		if got := f.getGate(t, gate.ID); got.Status != wantGate {
			t.Errorf("round %d: gate is %s, want %s", round, got.Status, wantGate)
		}
		if got := f.getLane(t, lane.ID); got.Status != wantLane {
			t.Errorf("round %d: lane is %s, want %s", round, got.Status, wantLane)
		}
		decisions := 0
		for _, e := range f.gateLog(t, lane.ID) {
			if e.Metadata.Event == "gate_approved" || e.Metadata.Event == "gate_rejected" {
				decisions++
			}
		}
		if decisions != 1 {
			t.Errorf("round %d: the lane log has %d decisions, want 1", round, decisions)
		}
	}
}

// A submission that races an item being added never leaves a submitted gate
// with an open item: either the item was added and the submission refused,
// or the gate was submitted and the item refused.
func TestGateSubmitRacesAnItem(t *testing.T) {
	f := newLaneFixture(t)
	outcomes := map[string]int{}
	for round := 0; round < 12; round++ {
		lane := f.activeLane(t, fmt.Sprintf("Item race %d", round))
		gate := f.gate(t, lane.ID, "Raced")

		var added, submitted *apiResponse
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			added = f.do(http.MethodPost, "/gates/"+gate.ID+"/items", map[string]any{"text": "Found at the last moment"})
		}()
		go func() {
			defer wg.Done()
			submitted = f.do(http.MethodPost, "/gates/"+gate.ID+"/submit", map[string]any{"evidence": "evidence"})
		}()
		wg.Wait()

		got := f.getGate(t, gate.ID)
		switch {
		case added.Status == http.StatusCreated && submitted.Status == http.StatusBadRequest:
			outcomes["item first"]++
			if !strings.Contains(submitted.errorMessage(t), `has 1 open item: 1. "Found at the last moment"`) {
				t.Errorf("round %d: the refused submission says %q", round, submitted.errorMessage(t))
			}
			if got.Status != "open" || got.OpenItems != 1 {
				t.Errorf("round %d: gate = %s with %d open items, want open with 1", round, got.Status, got.OpenItems)
			}
		case added.Status == http.StatusConflict && submitted.Status == http.StatusOK:
			outcomes["submission first"]++
			conflict(t, added, "GATE_NOT_EDITABLE", "takes no new item")
			if got.Status != "submitted" || len(got.Items) != 0 {
				t.Errorf("round %d: gate = %s with %d items, want submitted with none", round, got.Status, len(got.Items))
			}
		default:
			t.Fatalf("round %d: item %d %s; submission %d %s", round, added.Status, added.Body, submitted.Status, submitted.Body)
		}
	}
	t.Logf("outcomes: %v", outcomes)
}
