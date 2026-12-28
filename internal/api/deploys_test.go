package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// What the deploy tests read back: every field of a deploy record.
type deployView struct {
	ID              string     `json:"id"`
	ProjectID       string     `json:"project_id"`
	WaveID          string     `json:"wave_id"`
	WaveDisplayID   string     `json:"wave_display_id"`
	LaneID          string     `json:"lane_id"`
	Environment     string     `json:"environment"`
	Version         string     `json:"version"`
	CommitSHA       string     `json:"commit_sha"`
	Status          string     `json:"status"`
	BrowserPassed   int        `json:"browser_passed"`
	BrowserFailed   int        `json:"browser_failed"`
	Notes           string     `json:"notes"`
	StartedBy       string     `json:"started_by"`
	StartedAt       time.Time  `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at"`
	WaveStatus      string     `json:"wave_status"`
	DeployedTickets []string   `json:"deployed_tickets"`
}

// deployFixture is a lane with one wave, for the deploy endpoints.
type deployFixture struct {
	*laneFixture
	lane laneView
	wave waveView
}

// newDeployFixture makes an active lane with one active wave that holds the
// tickets titled.
func newDeployFixture(t *testing.T, titles ...string) (*deployFixture, []createdTicket) {
	t.Helper()
	f := &deployFixture{laneFixture: newLaneFixture(t)}
	f.lane = f.lane_(t)
	f.wave = f.laneFixture.wave(t, f.lane.DisplayID, "Wave one")
	var made []createdTicket
	var ids []string
	for _, title := range titles {
		ticket := f.ticket(t, title, nil)
		made = append(made, ticket)
		ids = append(ids, ticket.DisplayID)
	}
	if len(ids) > 0 {
		f.setTickets(t, f.wave.DisplayID, "planned", ids...)
	}
	f.moveWave(t, f.wave.DisplayID, "active")
	return f, made
}

func (f *deployFixture) lane_(t *testing.T) laneView {
	t.Helper()
	lane := f.laneFixture.lane(t, "Deploys")
	return f.moveLane(t, lane.DisplayID, "active")
}

// done marks a ticket done without the pull request a close needs.
func (f *deployFixture) done(t *testing.T, ticket createdTicket) {
	t.Helper()
	f.exec(t, `UPDATE tickets SET status = 'done' WHERE id = $1`, ticket.ID)
}

func (f *deployFixture) merged(t *testing.T) {
	t.Helper()
	f.moveWave(t, f.wave.DisplayID, "merged")
}

// forceWave puts a wave in a status as the rules before HDN-98 allowed and
// the transition now refuses: merged with a ticket that has not landed,
// closed with a deploy still running. Such waves exist, and what is done to
// them afterwards has to keep working.
func (f *deployFixture) forceWave(t *testing.T, wave, status string) {
	t.Helper()
	f.exec(t, `UPDATE waves w SET status = $2::text,
	                  merged_at = COALESCE(w.merged_at, NOW()),
	                  closed_at = CASE WHEN $2::text = 'closed' THEN NOW() ELSE w.closed_at END
	             FROM lanes l JOIN projects p ON p.id = l.project_id
	            WHERE l.id = w.lane_id AND p.code || '-L' || l.number || '-W' || w.seq = $1`, wave, status)
}

func (f *deployFixture) start(t *testing.T, body map[string]any) deployView {
	t.Helper()
	var d deployView
	f.do(http.MethodPost, "/waves/"+f.wave.DisplayID+"/deploys", body).expectStatus(t, http.StatusCreated).decodeData(t, &d)
	return d
}

func (f *deployFixture) finish(t *testing.T, ref string, body map[string]any) deployView {
	t.Helper()
	var d deployView
	f.do(http.MethodPost, "/deploys/"+ref+"/finish", body).expectStatus(t, http.StatusOK).decodeData(t, &d)
	return d
}

func (f *deployFixture) waveStatus(t *testing.T) string {
	t.Helper()
	return f.getWave(t, f.wave).Status
}

// deployedEvents returns a ticket's deployed events.
func (f *deployFixture) deployedEvents(t *testing.T, ticket string) []eventView {
	t.Helper()
	var events []eventView
	f.do(http.MethodGet, "/tickets/"+ticket+"/events?type=deployed", nil).expectStatus(t, http.StatusOK).decodeItems(t, &events)
	return events
}

func (f *deployFixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// deployLog returns the lane's log entries about deploys, newest first, each
// as its metadata.
func (f *deployFixture) deployLog(t *testing.T) []map[string]any {
	t.Helper()
	var entries []struct {
		Kind     string         `json:"kind"`
		Message  string         `json:"message"`
		Reason   string         `json:"reason"`
		WaveID   string         `json:"wave_id"`
		Metadata map[string]any `json:"metadata"`
	}
	f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID+"/log?kind=status&per_page=100", nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	var out []map[string]any
	for _, e := range entries {
		event, _ := e.Metadata["event"].(string)
		if !strings.HasPrefix(event, "deploy_") {
			continue
		}
		if e.WaveID != f.wave.ID {
			t.Errorf("the log entry %q is not about the wave", e.Message)
		}
		e.Metadata["message"], e.Metadata["reason"] = e.Message, e.Reason
		out = append(out, e.Metadata)
	}
	return out
}

// TestDeployRecord is HDN-21 ac-1: a deploy record stores its environment,
// version, commit, status, browser counts, notes and times, and every one of
// them is returned by the start, the finish, the read, both lists and the
// lane.
func TestDeployRecord(t *testing.T) {
	f, _ := newDeployFixture(t)
	wave := f.wave.DisplayID
	body := map[string]any{"environment": "production", "version": "v1.4.0", "commit_sha": "abc1234", "notes": "rolling out", "agent_id": "coord-1"}

	// A deploy is started on a wave that is merged or deployed, and no other.
	conflict(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", body), "WAVE_NOT_MERGED", wave+" is active", "merged")
	f.merged(t)

	// What a start refuses.
	refusedWith(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", map[string]any{"version": "v1"}), "environment", "where")
	refusedWith(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", map[string]any{"environment": "  "}), "environment")
	refusedWith(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", map[string]any{"environment": strings.Repeat("e", 101)}), "environment", "100 characters")
	refusedWith(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", map[string]any{"environment": "p", "version": strings.Repeat("v", 256)}), "version")
	refusedWith(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", map[string]any{"environment": "p", "commit_sha": strings.Repeat("c", 65)}), "commit_sha")
	refusedWith(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", map[string]any{"environment": "p", "status": "succeeded"}), "status")
	f.do(http.MethodPost, "/waves/"+f.code+"-L99-W1/deploys", body).expectStatus(t, http.StatusNotFound)
	if n := f.count(t, `SELECT count(*) FROM deploys WHERE wave_id = $1`, f.wave.ID); n != 0 {
		t.Fatalf("%d deploys were stored by refused starts", n)
	}

	before := time.Now().Add(-time.Second)
	d := f.start(t, body)
	if d.ID == "" || d.Status != "running" || d.Environment != "production" || d.Version != "v1.4.0" || d.CommitSHA != "abc1234" ||
		d.Notes != "rolling out" || d.StartedBy != "coord-1" || d.StartedAt.Before(before) || d.FinishedAt != nil ||
		d.WaveID != f.wave.ID || d.WaveDisplayID != wave || d.LaneID != f.lane.ID || d.ProjectID != f.project.ID ||
		d.WaveStatus != "merged" || d.DeployedTickets == nil || len(d.DeployedTickets) != 0 {
		t.Errorf("started deploy = %+v", d)
	}

	// The start is in the lane log and is a heartbeat.
	log := f.deployLog(t)
	if len(log) != 1 || log[0]["event"] != "deploy_started" || log[0]["deploy_id"] != d.ID || log[0]["actor"] != "coord-1" ||
		log[0]["environment"] != "production" || log[0]["version"] != "v1.4.0" || log[0]["wave"] != wave ||
		log[0]["message"] != "Deploy of "+wave+" to production (v1.4.0, abc1234) started" {
		t.Errorf("lane log after the start = %+v", log)
	}
	if hb := f.getLane(t, f.lane.DisplayID).LastHeartbeatAt; hb == nil || hb.Before(before) {
		t.Errorf("the start did not set the lane's heartbeat: %v", hb)
	}

	// One running deploy for each wave and environment.
	conflict(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", body), "DEPLOY_RUNNING", d.ID, "started by coord-1", "/deploys/"+wave+"/finish")
	staging := f.start(t, map[string]any{"environment": "staging"})
	if staging.StartedBy == "" || staging.Version != "" {
		t.Errorf("a deploy with an environment only = %+v", staging)
	}

	// Read by UUID only, and through the project only.
	var read deployView
	f.do(http.MethodGet, "/deploys/"+d.ID, nil).expectStatus(t, http.StatusOK).decodeData(t, &read)
	if read.ID != d.ID || read.Status != "running" || read.WaveStatus != "merged" || !read.StartedAt.Equal(d.StartedAt) {
		t.Errorf("GET /deploys/{id} = %+v", read)
	}
	f.do(http.MethodGet, "/deploys/"+wave, nil).expectStatus(t, http.StatusNotFound)
	f.do(http.MethodGet, "/deploys/00000000-0000-4000-8000-000000000000", nil).expectStatus(t, http.StatusNotFound)
	other := laneFixtureFor(t, f.ts, f.ts.newProject())
	other.do(http.MethodGet, "/deploys/"+d.ID, nil).expectStatus(t, http.StatusNotFound)
	other.do(http.MethodPost, "/deploys/"+d.ID+"/finish", map[string]any{"status": "failed"}).expectStatus(t, http.StatusNotFound)

	// The finish stores the result.
	done := f.finish(t, d.ID, map[string]any{
		"status": "failed", "browser_passed": 11, "browser_failed": 2, "notes": "two checks failed",
		"version": "v1.4.1", "commit_sha": "def5678", "agent_id": "coord-1",
	})
	if done.Status != "failed" || done.BrowserPassed != 11 || done.BrowserFailed != 2 || done.Notes != "two checks failed" ||
		done.Version != "v1.4.1" || done.CommitSHA != "def5678" || done.FinishedAt == nil || done.FinishedAt.Before(d.StartedAt) ||
		done.Environment != "production" || done.StartedBy != "coord-1" || !done.StartedAt.Equal(d.StartedAt) {
		t.Errorf("finished deploy = %+v", done)
	}

	// Both lists and the lane carry the whole record, newest first.
	check := func(what string, deploys []deployView, wantIDs ...string) {
		t.Helper()
		var ids []string
		for _, got := range deploys {
			ids = append(ids, got.ID)
			if got.ID == d.ID && (got.Status != "failed" || got.BrowserPassed != 11 || got.BrowserFailed != 2 || got.Notes != "two checks failed" ||
				got.Version != "v1.4.1" || got.CommitSHA != "def5678" || got.Environment != "production" || got.FinishedAt == nil ||
				got.StartedBy != "coord-1" || got.WaveDisplayID != wave) {
				t.Errorf("%s: the failed deploy = %+v", what, got)
			}
		}
		if strings.Join(ids, ",") != strings.Join(wantIDs, ",") {
			t.Errorf("%s = %v, want %v", what, ids, wantIDs)
		}
	}
	var byWave, byLane, filtered, paged []deployView
	if total := f.do(http.MethodGet, "/waves/"+wave+"/deploys", nil).expectStatus(t, http.StatusOK).decodeItems(t, &byWave); total != 2 {
		t.Errorf("the wave's deploys: total = %d, want 2", total)
	}
	check("GET /waves/{id}/deploys", byWave, staging.ID, d.ID)
	f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID+"/deploys", nil).expectStatus(t, http.StatusOK).decodeItems(t, &byLane)
	check("GET /lanes/{id}/deploys", byLane, staging.ID, d.ID)
	f.do(http.MethodGet, "/lanes/"+f.lane.ID+"/deploys?status=failed,succeeded", nil).expectStatus(t, http.StatusOK).decodeItems(t, &filtered)
	check("?status=failed,succeeded", filtered, d.ID)
	f.do(http.MethodGet, "/waves/"+f.wave.ID+"/deploys?status=running", nil).expectStatus(t, http.StatusOK).decodeItems(t, &filtered)
	check("?status=running", filtered, staging.ID)
	if total := f.do(http.MethodGet, "/waves/"+wave+"/deploys?per_page=1&page=2", nil).expectStatus(t, http.StatusOK).decodeItems(t, &paged); total != 2 {
		t.Errorf("page 2: total = %d, want 2", total)
	}
	check("page 2 of 1", paged, d.ID)
	f.do(http.MethodGet, "/waves/"+wave+"/deploys?page=9", nil).expectStatus(t, http.StatusOK).decodeItems(t, &paged)
	check("a page past the end", paged)
	refusedWith(t, f.do(http.MethodGet, "/waves/"+wave+"/deploys?status=exploded", nil), "status", "rolled_back")
	refusedWith(t, f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID+"/deploys?status=exploded", nil), "status")
	refusedWith(t, f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID+"/deploys?environment=x", nil), "environment")
	f.do(http.MethodGet, "/waves/"+f.code+"-L99-W1/deploys", nil).expectStatus(t, http.StatusNotFound)
	f.do(http.MethodGet, "/lanes/"+f.code+"-L99/deploys", nil).expectStatus(t, http.StatusNotFound)

	var lane struct {
		Deploys []deployView `json:"deploys"`
	}
	f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &lane)
	check("GET /lanes/{id} deploys", lane.Deploys, staging.ID, d.ID)

	// A lane that was never deployed has an empty history, not none.
	empty := f.laneFixture.lane(t, "No deploys")
	var raw map[string]any
	f.do(http.MethodGet, "/lanes/"+empty.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &raw)
	if list, ok := raw["deploys"].([]any); !ok || len(list) != 0 {
		t.Errorf("deploys of a lane without any = %v, want []", raw["deploys"])
	}
}

// TestDeploySucceeded is HDN-21 ac-2: a succeeded deploy moves the merged
// wave to deployed and writes a deployed event on each merged ticket of the
// wave, once, however often the finish or the event is sent.
func TestDeploySucceeded(t *testing.T) {
	f, tickets := newDeployFixture(t, "Done", "Merged by event", "Not merged", "Done and deleted", "Has the event already")
	done, byEvent, open, deleted, already := tickets[0], tickets[1], tickets[2], tickets[3], tickets[4]
	f.done(t, done)
	f.event(t, byEvent.DisplayID, "merged", map[string]any{"pr_number": 41, "commit_sha": "abc1234"})
	f.done(t, deleted)
	f.do(http.MethodDelete, "/tickets/"+deleted.DisplayID, nil).expectStatus(t, http.StatusNoContent)
	f.done(t, already)
	// LT-2: the wave is not marked merged over the ticket that has not
	// landed. A wave merged before that rule holds one, and its deploy gives
	// the event to the tickets that did land.
	refusedWith(t, f.do(http.MethodPost, "/waves/"+f.wave.DisplayID+"/transition", map[string]any{"status": "merged"}),
		"cannot be marked merged while it has tickets that are not cancelled and have no merged event: "+open.DisplayID+" (backlog);")
	f.forceWave(t, f.wave.DisplayID, "merged")

	d := f.start(t, map[string]any{"environment": "production", "version": "v1.4.0", "commit_sha": "abc1234"})
	// A coordinator that posts the event by hand with the deploy's id is not
	// answered with a second one by the finish.
	f.event(t, already.DisplayID, "deployed", map[string]any{"deploy_id": d.ID})

	before := time.Now().Add(-time.Second)
	out := f.finish(t, d.ID, map[string]any{"status": "succeeded", "browser_passed": 12, "agent_id": "coord-1"})
	wantTickets := done.DisplayID + "," + byEvent.DisplayID + "," + already.DisplayID
	if out.Status != "succeeded" || out.WaveStatus != "deployed" || out.BrowserPassed != 12 || out.BrowserFailed != 0 ||
		strings.Join(out.DeployedTickets, ",") != wantTickets {
		t.Errorf("finished deploy = %+v, want succeeded, the wave deployed and events on %s", out, wantTickets)
	}
	wave := f.getWave(t, f.wave)
	if wave.Status != "deployed" {
		t.Errorf("the wave is %s, want deployed", wave.Status)
	}
	if n := f.count(t, `SELECT count(*) FROM waves WHERE id = $1 AND deployed_at IS NOT NULL`, f.wave.ID); n != 1 {
		t.Error("the wave has no deployed_at")
	}

	for _, ticket := range []createdTicket{done, byEvent} {
		events := f.deployedEvents(t, ticket.DisplayID)
		if len(events) != 1 {
			t.Fatalf("%s (%s) has %d deployed events, want 1", ticket.DisplayID, ticket.Title, len(events))
		}
		e := events[0]
		if e.Data["deploy_id"] != d.ID || e.Data["environment"] != "production" || e.Data["version"] != "v1.4.0" || e.Data["commit_sha"] != "abc1234" ||
			e.Source != "coordinator" || e.WaveID == nil || *e.WaveID != f.wave.ID || e.LaneID == nil || *e.LaneID != f.lane.ID ||
			out.FinishedAt == nil || !e.OccurredAt.Equal(*out.FinishedAt) {
			t.Errorf("%s: deployed event = %+v (deploy finished at %v)", ticket.DisplayID, e, out.FinishedAt)
		}
	}
	for _, ticket := range []createdTicket{open, deleted} {
		if n := f.count(t, `SELECT count(*) FROM ticket_events WHERE ticket_id = $1 AND type = 'deployed'`, ticket.ID); n != 0 {
			t.Errorf("%s (%s) has %d deployed events, want none", ticket.DisplayID, ticket.Title, n)
		}
	}
	if events := f.deployedEvents(t, already.DisplayID); len(events) != 1 || len(events[0].Data) != 1 {
		t.Errorf("the ticket that had the event by hand has %+v, want that one event", events)
	}

	// The event is mirrored into the ticket's log, and its stage follows.
	var log []milestoneLogEntry
	f.do(http.MethodGet, "/tickets/"+done.DisplayID+"/log", nil).expectStatus(t, http.StatusOK).decodeItems(t, &log)
	mirrored := 0
	for _, entry := range log {
		if entry.EventType == "milestone" && entry.Metadata.Event.Type == "deployed" {
			mirrored++
			if want := "deployed: deploy_id=" + d.ID + ", environment=production, version=v1.4.0, commit_sha=abc1234"; entry.Message != want {
				t.Errorf("log mirror = %q, want %q", entry.Message, want)
			}
		}
	}
	if mirrored != 1 {
		t.Errorf("%d log entries mirror the deployed event, want 1", mirrored)
	}
	var ticket struct {
		Stage string `json:"stage"`
	}
	f.do(http.MethodGet, "/tickets/"+byEvent.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &ticket)
	if ticket.Stage != "deployed" {
		t.Errorf("stage of a ticket with the deployed event = %q", ticket.Stage)
	}

	// One lane log entry says all of it, and the finish is a heartbeat.
	entries := f.deployLog(t)
	if len(entries) != 2 {
		t.Fatalf("the lane log has %d deploy entries, want the start and the finish: %+v", len(entries), entries)
	}
	entry := entries[0]
	if entry["event"] != "deploy_succeeded" || entry["deploy_id"] != d.ID || entry["from"] != "merged" || entry["to"] != "deployed" ||
		entry["actor"] != "coord-1" || fmt.Sprint(entry["tickets"]) != fmt.Sprint([]string{done.DisplayID, byEvent.DisplayID}) ||
		entry["browser_passed"] != float64(12) ||
		entry["message"] != fmt.Sprintf("Deploy of %s to production (v1.4.0, abc1234) succeeded: wave %s merged -> deployed; deployed event on %s, %s",
			f.wave.DisplayID, f.wave.DisplayID, done.DisplayID, byEvent.DisplayID) {
		t.Errorf("lane log entry of the finish = %+v", entry)
	}
	if hb := f.getLane(t, f.lane.DisplayID).LastHeartbeatAt; hb == nil || hb.Before(before) {
		t.Errorf("the finish did not set the lane's heartbeat: %v", hb)
	}

	// A finish sent again is answered with the record and writes nothing.
	events := f.count(t, `SELECT count(*) FROM ticket_events WHERE wave_id = $1 AND type = 'deployed'`, f.wave.ID)
	logged := f.count(t, `SELECT count(*) FROM lane_log WHERE lane_id = $1`, f.lane.ID)
	again := f.finish(t, d.ID, map[string]any{"status": "succeeded", "browser_passed": 99, "notes": "retry"})
	if again.Status != "succeeded" || again.BrowserPassed != 12 || again.Notes != "" || !again.FinishedAt.Equal(*out.FinishedAt) ||
		strings.Join(again.DeployedTickets, ",") != wantTickets || again.WaveStatus != "deployed" {
		t.Errorf("the finish sent again = %+v", again)
	}
	if n := f.count(t, `SELECT count(*) FROM ticket_events WHERE wave_id = $1 AND type = 'deployed'`, f.wave.ID); n != events || n != 3 {
		t.Errorf("%d deployed events after the retry, want the same %d", n, events)
	}
	if n := f.count(t, `SELECT count(*) FROM lane_log WHERE lane_id = $1`, f.lane.ID); n != logged {
		t.Errorf("the retry wrote %d lane log entries", n-logged)
	}

	// The event posted by hand for the same deploy is known already: 200.
	f.do(http.MethodPost, "/tickets/"+done.DisplayID+"/events", map[string]any{"type": "deployed", "data": map[string]any{"deploy_id": " " + d.ID + " "}}).
		expectStatus(t, http.StatusOK)
	// deploy_id is still any text, and the same text twice is one event.
	free := map[string]any{"type": "deployed", "data": map[string]any{"deploy_id": "deploy-17", "environment": "qa"}}
	f.do(http.MethodPost, "/tickets/"+open.DisplayID+"/events", free).expectStatus(t, http.StatusCreated)
	f.do(http.MethodPost, "/tickets/"+open.DisplayID+"/events", free).expectStatus(t, http.StatusOK)
	long := map[string]any{"type": "deployed", "data": map[string]any{"deploy_id": strings.Repeat("release ", 40)}}
	f.do(http.MethodPost, "/tickets/"+open.DisplayID+"/events", long).expectStatus(t, http.StatusCreated)
	f.do(http.MethodPost, "/tickets/"+open.DisplayID+"/events", long).expectStatus(t, http.StatusOK)
	if n := len(f.deployedEvents(t, open.DisplayID)); n != 2 {
		t.Errorf("the ticket has %d hand-posted deployed events, want 2", n)
	}

	// A wave that is deployed can be deployed again: it stays deployed, and
	// the merged tickets get the new deploy's event.
	redeploy := f.start(t, map[string]any{"environment": "production", "version": "v1.4.1"})
	second := f.finish(t, f.wave.DisplayID, map[string]any{"status": "succeeded"})
	if second.ID != redeploy.ID || second.WaveStatus != "deployed" || strings.Join(second.DeployedTickets, ",") != wantTickets {
		t.Errorf("redeploy = %+v", second)
	}
	if got := f.deployLog(t)[0]["message"]; got != fmt.Sprintf("Deploy of %s to production (v1.4.1) succeeded: wave %s stays deployed; deployed event on %s",
		f.wave.DisplayID, f.wave.DisplayID, strings.ReplaceAll(wantTickets, ",", ", ")) {
		t.Errorf("lane log entry of the redeploy = %q", got)
	}
	if n := len(f.deployedEvents(t, done.DisplayID)); n != 2 {
		t.Errorf("a ticket deployed twice has %d deployed events, want 2", n)
	}
}

// TestDeployFailed is HDN-21 ac-3: a failed deploy leaves the wave merged and
// its tickets without the event, and shows in the lane, its log and the
// briefing. It also holds what a finished deploy still accepts: the same
// status again, and rolled_back after succeeded.
func TestDeployFailed(t *testing.T) {
	f, tickets := newDeployFixture(t, "Done")
	f.done(t, tickets[0])
	f.merged(t)
	wave := f.wave.DisplayID

	d := f.start(t, map[string]any{"environment": "production", "version": "v1.4.0"})
	wantLines(t, section(f.briefing(t), "Lanes"), "Last deploys (open waves, and waves closed in the last 24h): "+wave+" v1.4.0 to production running for 0 min")

	failed := f.finish(t, d.ID, map[string]any{"status": "failed", "browser_failed": 3, "notes": "Health check\ntimed out", "agent_id": "coord-1"})
	if failed.Status != "failed" || failed.WaveStatus != "merged" || len(failed.DeployedTickets) != 0 || failed.FinishedAt == nil {
		t.Errorf("failed deploy = %+v", failed)
	}
	if got := f.waveStatus(t); got != "merged" {
		t.Errorf("the wave is %s after a failed deploy, want merged", got)
	}
	if n := len(f.deployedEvents(t, tickets[0].DisplayID)); n != 0 {
		t.Errorf("a failed deploy wrote %d deployed events", n)
	}

	// Visible in the lane, in its log and in the briefing.
	var lane struct {
		Deploys []deployView `json:"deploys"`
	}
	f.do(http.MethodGet, "/lanes/"+f.lane.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &lane)
	if len(lane.Deploys) != 1 || lane.Deploys[0].Status != "failed" || lane.Deploys[0].Notes != "Health check\ntimed out" || lane.Deploys[0].BrowserFailed != 3 {
		t.Errorf("the lane's deploys = %+v", lane.Deploys)
	}
	entry := f.deployLog(t)[0]
	if entry["event"] != "deploy_failed" || entry["status"] != "failed" || entry["reason"] != "Health check\ntimed out" || entry["from"] != nil ||
		entry["tickets"] != nil || entry["browser_failed"] != float64(3) ||
		entry["message"] != "Deploy of "+wave+" to production (v1.4.0) failed: wave "+wave+" stays merged" {
		t.Errorf("lane log entry of the failed deploy = %+v", entry)
	}
	wantLines(t, section(f.briefing(t), "Lanes"),
		"Last deploys (open waves, and waves closed in the last 24h): "+wave+" v1.4.0 to production FAILED 0 min ago (wave still merged): Health check timed out")

	// A finished deploy: the same status again is the record; another is refused.
	if again := f.finish(t, d.ID, map[string]any{"status": "failed"}); again.Status != "failed" || again.Notes != "Health check\ntimed out" {
		t.Errorf("failed sent again = %+v", again)
	}
	for _, status := range []string{"succeeded", "rolled_back"} {
		conflict(t, f.do(http.MethodPost, "/deploys/"+d.ID+"/finish", map[string]any{"status": status}),
			"DEPLOY_FINISHED", d.ID, "already failed", "/waves/"+wave+"/deploys")
	}
	if got := f.waveStatus(t); got != "merged" {
		t.Errorf("the wave is %s after refused finishes", got)
	}

	// The wave can be deployed again, and this time it works.
	retry := f.start(t, map[string]any{"environment": "production", "version": "v1.4.1"})
	ok := f.finish(t, retry.ID, map[string]any{"status": "succeeded"})
	if ok.WaveStatus != "deployed" || strings.Join(ok.DeployedTickets, ",") != tickets[0].DisplayID {
		t.Errorf("the second deploy = %+v", ok)
	}
	wantLines(t, section(f.briefing(t), "Lanes"), "Last deploys (open waves, and waves closed in the last 24h): "+wave+" v1.4.1 to production succeeded 0 min ago")

	// Rolled back afterwards: notes only, the record and the log say so, and
	// the wave and the events stay.
	refusedWith(t, f.do(http.MethodPost, "/deploys/"+retry.ID+"/finish", map[string]any{"status": "rolled_back", "browser_failed": 1}), "browser_failed", "notes only")
	refusedWith(t, f.do(http.MethodPost, "/deploys/"+retry.ID+"/finish", map[string]any{"status": "rolled_back", "version": "v0"}), "version")
	conflict(t, f.do(http.MethodPost, "/deploys/"+retry.ID+"/finish", map[string]any{"status": "failed"}), "DEPLOY_FINISHED", "already succeeded")
	logged := f.count(t, `SELECT count(*) FROM lane_log WHERE lane_id = $1`, f.lane.ID)
	rolled := f.finish(t, retry.ID, map[string]any{"status": "rolled_back", "notes": "Error rate doubled", "agent_id": "coord-1"})
	if rolled.Status != "rolled_back" || rolled.Notes != "Error rate doubled" || rolled.WaveStatus != "deployed" ||
		!rolled.FinishedAt.Equal(*ok.FinishedAt) || len(rolled.DeployedTickets) != 1 {
		t.Errorf("rolled back deploy = %+v", rolled)
	}
	entry = f.deployLog(t)[0]
	if entry["event"] != "deploy_rolled_back" || entry["reason"] != "Error rate doubled" || entry["actor"] != "coord-1" ||
		!strings.Contains(fmt.Sprint(entry["message"]), "rolled back after it succeeded") {
		t.Errorf("lane log entry of the rollback = %+v", entry)
	}
	if n := len(f.deployedEvents(t, tickets[0].DisplayID)); n != 1 {
		t.Errorf("the ticket has %d deployed events after the rollback, want the one it had", n)
	}
	wantLines(t, section(f.briefing(t), "Lanes"),
		"Last deploys (open waves, and waves closed in the last 24h): "+wave+" v1.4.1 to production ROLLED BACK 0 min ago (wave still deployed): Error rate doubled")
	f.finish(t, retry.ID, map[string]any{"status": "rolled_back"})
	if n := f.count(t, `SELECT count(*) FROM lane_log WHERE lane_id = $1`, f.lane.ID); n != logged+1 {
		t.Errorf("the rollback and its repeat wrote %d lane log entries, want 1", n-logged)
	}
	conflict(t, f.do(http.MethodPost, "/deploys/"+retry.ID+"/finish", map[string]any{"status": "succeeded"}), "DEPLOY_FINISHED", "already rolled_back")

	// A running deploy can end as rolled_back too; the wave does not move.
	third := f.start(t, map[string]any{"environment": "production"})
	if out := f.finish(t, third.ID, map[string]any{"status": "rolled_back"}); out.Status != "rolled_back" || out.WaveStatus != "deployed" {
		t.Errorf("a running deploy rolled back = %+v", out)
	}

	// A wave does not close while its deploy runs. One that did, before that
	// rule: the deploy still finishes, the wave stays closed, and the merged
	// tickets get their events.
	fourth := f.start(t, map[string]any{"environment": "production", "version": "v1.5.0"})
	refusedWith(t, f.do(http.MethodPost, "/waves/"+wave+"/transition", map[string]any{"status": "closed"}),
		"cannot be closed while it has deploys that are still running: "+fourth.ID+" ("+wave+" to production, running since ",
		"finish each deploy with POST /deploys/{id}/finish first")
	f.forceWave(t, wave, "closed")
	late := f.finish(t, fourth.ID, map[string]any{"status": "succeeded"})
	if late.WaveStatus != "closed" || len(late.DeployedTickets) != 1 || f.waveStatus(t) != "closed" {
		t.Errorf("a deploy finished after its wave closed = %+v", late)
	}
	conflict(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", map[string]any{"environment": "production"}), "WAVE_NOT_MERGED", "is closed")
	// A wave closed in the last day is still in the briefing's line of
	// deploys, as closed (HDN-101, round 3); one closed before that is not.
	wantLines(t, section(f.briefing(t), "Lanes"),
		"Last deploys (open waves, and waves closed in the last 24h): "+wave+" (closed 0 min ago) v1.5.0 to production succeeded 0 min ago")
	f.exec(t, `UPDATE waves SET closed_at = NOW() - INTERVAL '25 hours' WHERE lane_id = $1`, f.lane.ID)
	if lanes := section(f.briefing(t), "Lanes"); strings.Contains(lanes, "Last deploys") {
		t.Errorf("the briefing lists the deploy of a wave closed over a day ago:\n%s", lanes)
	}
}

// TestDeployFinishRequest holds what a finish refuses, and how it finds the
// deploy when the path names the wave.
func TestDeployFinishRequest(t *testing.T) {
	f, _ := newDeployFixture(t)
	f.merged(t)
	wave := f.wave.DisplayID

	// No deploy at all.
	conflict(t, f.do(http.MethodPost, "/deploys/"+wave+"/finish", map[string]any{"status": "failed"}), "DEPLOY_NOT_RUNNING", "no running deploy", "POST /waves/"+wave+"/deploys")
	f.do(http.MethodPost, "/deploys/"+f.code+"-L99-W1/finish", map[string]any{"status": "failed"}).expectStatus(t, http.StatusNotFound)
	f.do(http.MethodPost, "/deploys/nonsense/finish", map[string]any{"status": "failed"}).expectStatus(t, http.StatusNotFound)
	f.do(http.MethodPost, "/deploys/00000000-0000-4000-8000-000000000000/finish", map[string]any{"status": "failed"}).expectStatus(t, http.StatusNotFound)

	production := f.start(t, map[string]any{"environment": "production"})
	for what, body := range map[string]map[string]any{
		"status":         {},
		"not as running": {"status": "running"},
		"valid values":   {"status": "exploded"},
		"browser_passed": {"status": "failed", "browser_passed": -1},
		"browser_failed": {"status": "failed", "browser_failed": -2},
		"version":        {"status": "failed", "version": strings.Repeat("v", 256)},
		"commit_sha":     {"status": "failed", "commit_sha": strings.Repeat("c", 65)},
		"started_by":     {"status": "failed", "started_by": "someone"},
	} {
		refusedWith(t, f.do(http.MethodPost, "/deploys/"+production.ID+"/finish", body), what)
	}
	var still deployView
	f.do(http.MethodGet, "/deploys/"+production.ID, nil).expectStatus(t, http.StatusOK).decodeData(t, &still)
	if still.Status != "running" {
		t.Fatalf("a refused finish left the deploy %s", still.Status)
	}

	// Two running deploys: the wave alone does not say which.
	staging := f.start(t, map[string]any{"environment": "staging"})
	refusedWith(t, f.do(http.MethodPost, "/deploys/"+wave+"/finish", map[string]any{"status": "failed"}), "environment", "staging", "production")
	conflict(t, f.do(http.MethodPost, "/deploys/"+wave+"/finish", map[string]any{"status": "failed", "environment": "qa"}),
		"DEPLOY_NOT_RUNNING", "no running deploy to qa", "staging")
	if out := f.finish(t, strings.ToLower(wave), map[string]any{"status": "failed", "environment": "staging"}); out.ID != staging.ID || out.Status != "failed" {
		t.Errorf("finish by wave and environment = %+v", out)
	}
	// One left: the wave is enough.
	if out := f.finish(t, wave, map[string]any{"status": "succeeded"}); out.ID != production.ID || out.WaveStatus != "deployed" {
		t.Errorf("finish by wave = %+v", out)
	}
	// None running: a finished deploy is named by its UUID.
	conflict(t, f.do(http.MethodPost, "/deploys/"+wave+"/finish", map[string]any{"status": "succeeded"}),
		"DEPLOY_NOT_RUNNING", "its last deploy", "UUID")
}

// TestDeployFinishConcurrently: of two finishes with different results sent
// at once one wins and the other is refused, and the same finish sent many
// times at once writes each event and the log entry once.
func TestDeployFinishConcurrently(t *testing.T) {
	f, tickets := newDeployFixture(t, "One", "Two")
	for _, ticket := range tickets {
		f.done(t, ticket)
	}
	f.merged(t)

	send := func(id string, statuses ...string) []*apiResponse {
		out := make([]*apiResponse, len(statuses))
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i, status := range statuses {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				out[i] = f.do(http.MethodPost, "/deploys/"+id+"/finish", map[string]any{"status": status})
			}()
		}
		close(start)
		wg.Wait()
		return out
	}

	// Different results: one wins.
	for round := range 5 {
		d := f.start(t, map[string]any{"environment": fmt.Sprintf("env-%d", round)})
		results := send(d.ID, "failed", "rolled_back")
		won, refused := 0, 0
		for _, resp := range results {
			switch resp.Status {
			case http.StatusOK:
				won++
			case http.StatusConflict:
				refused++
				if code := resp.errorCode(t); code != "DEPLOY_FINISHED" {
					t.Errorf("the finish that lost: code %q, body %s", code, resp.Body)
				}
			default:
				t.Errorf("status %d: %s", resp.Status, resp.Body)
			}
		}
		if won != 1 || refused != 1 {
			t.Errorf("round %d: %d finishes won and %d were refused, want one of each", round, won, refused)
		}
		if n := f.count(t, `SELECT count(*) FROM lane_log WHERE metadata->>'deploy_id' = $1 AND metadata->>'event' <> 'deploy_started'`, d.ID); n != 1 {
			t.Errorf("round %d: %d lane log entries for the finish, want 1", round, n)
		}
	}
	if got := f.waveStatus(t); got != "merged" {
		t.Fatalf("the wave is %s after failed deploys", got)
	}

	// The same result many times: every answer is the record, stored once.
	d := f.start(t, map[string]any{"environment": "production"})
	for i, resp := range send(d.ID, "succeeded", "succeeded", "succeeded", "succeeded", "succeeded", "succeeded") {
		var out deployView
		resp.expectStatus(t, http.StatusOK).decodeData(t, &out)
		if out.Status != "succeeded" || out.WaveStatus != "deployed" || len(out.DeployedTickets) != 2 {
			t.Errorf("answer %d = %+v", i, out)
		}
	}
	for _, ticket := range tickets {
		if n := len(f.deployedEvents(t, ticket.DisplayID)); n != 1 {
			t.Errorf("%s has %d deployed events, want 1", ticket.DisplayID, n)
		}
		if n := f.count(t, `SELECT count(*) FROM execution_log WHERE ticket_id = $1 AND event_type = 'milestone'`, ticket.ID); n != 1 {
			t.Errorf("%s has %d milestone log entries, want 1", ticket.DisplayID, n)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM lane_log WHERE metadata->>'deploy_id' = $1 AND metadata->>'event' = 'deploy_succeeded'`, d.ID); n != 1 {
		t.Errorf("%d lane log entries for the succeeded deploy, want 1", n)
	}
}

// TestDeployAndTheLaneGate holds how deploy records and the lane's gate meet.
// A gate that is open or rejected does not stand in the way of a deploy. A
// gate is submitted only once every wave is closed or cancelled and no deploy
// of the lane is running, so while it is submitted no deploy can be started:
// the wave's status refuses it. A deploy that was left running in a wave
// closed under the earlier rules can be finished whatever the lane has
// become, so that no record is left running.
func TestDeployAndTheLaneGate(t *testing.T) {
	f, tickets := newDeployFixture(t, "Done")
	f.done(t, tickets[0])
	f.merged(t)
	wave := f.wave.DisplayID
	gate := f.gate(t, f.lane.DisplayID, "Phase gate")

	// Gate open: start and finish as without one.
	first := f.start(t, map[string]any{"environment": "production"})
	if out := f.finish(t, first.ID, map[string]any{"status": "succeeded"}); out.WaveStatus != "deployed" || len(out.DeployedTickets) != 1 {
		t.Errorf("a deploy with the lane's gate open = %+v", out)
	}

	// Deploys left running in a wave that closed before the rule against it:
	// the gate is not submitted over them, and each is named.
	running := f.start(t, map[string]any{"environment": "production", "version": "v2"})
	late := f.start(t, map[string]any{"environment": "staging"})
	f.forceWave(t, wave, "closed")
	submit := func() *apiResponse {
		return f.do(http.MethodPost, "/gates/"+gate.DisplayID+"/submit", map[string]any{"evidence": "All waves closed"})
	}
	refusedWith(t, submit(), "gate "+gate.DisplayID+" cannot be submitted while lane "+f.lane.DisplayID+" has deploys that are still running: ",
		running.ID+" ("+wave+" to production, running since ", late.ID+" ("+wave+" to staging, running since ",
		"finish each deploy with POST /deploys/{id}/finish first")
	if out := f.finish(t, running.ID, map[string]any{"status": "failed", "notes": "timed out"}); out.Status != "failed" || out.WaveStatus != "closed" {
		t.Errorf("a deploy finished in a closed wave = %+v", out)
	}
	if msg := submit().errorMessage(t); strings.Contains(msg, running.ID) || !strings.Contains(msg, late.ID) {
		t.Errorf("with one deploy left running: %q", msg)
	}
	// A lane that reached its gate with a deploy still running, as it could:
	// the deploy can be finished, and until then the gate is not approved.
	f.exec(t, `UPDATE deploys SET status = 'failed', finished_at = NOW() WHERE id = $1`, late.ID)
	f.submit(t, gate.DisplayID, "All waves closed")
	f.exec(t, `UPDATE deploys SET status = 'running', finished_at = NULL WHERE id = $1`, late.ID)
	if got := f.getLane(t, f.lane.DisplayID).Status; got != "at_gate" {
		t.Fatalf("the lane is %s after the gate was submitted, want at_gate", got)
	}
	conflict(t, f.do(http.MethodPost, "/waves/"+wave+"/deploys", map[string]any{"environment": "qa"}), "WAVE_NOT_MERGED", wave+" is closed")
	owner := f.ts.newOwnerKey(f.project, unique("owner"))
	refusedWith(t, f.decide(owner, gate.DisplayID, map[string]any{"decision": "approve"}),
		"gate "+gate.DisplayID+" cannot be approved while lane "+f.lane.DisplayID+" has deploys that are still running: "+late.ID,
		"finish each deploy with POST /deploys/{id}/finish first, or reject the gate with notes")
	if out := f.finish(t, late.ID, map[string]any{"status": "failed", "notes": "timed out"}); out.Status != "failed" || out.WaveStatus != "closed" {
		t.Errorf("a deploy finished while the gate is submitted = %+v", out)
	}
	if got := f.getLane(t, f.lane.DisplayID).Status; got != "at_gate" {
		t.Errorf("finishing a deploy moved the lane to %s", got)
	}

	// Rejected: the lane is active again, and a new wave can be deployed.
	f.decide(owner, gate.DisplayID, map[string]any{"decision": "reject", "notes": "one more wave"}).expectStatus(t, http.StatusOK)
	second := f.laneFixture.wave(t, f.lane.DisplayID, "Wave two")
	f.moveWave(t, second.DisplayID, "active")
	f.moveWave(t, second.DisplayID, "merged")
	var d deployView
	f.do(http.MethodPost, "/waves/"+second.DisplayID+"/deploys", map[string]any{"environment": "production"}).expectStatus(t, http.StatusCreated).decodeData(t, &d)
	if out := f.finish(t, d.ID, map[string]any{"status": "succeeded"}); out.WaveStatus != "deployed" {
		t.Errorf("a deploy with the lane's gate rejected = %+v", out)
	}

	// Approved: the lane is closed, and the last running deploy still finishes.
	f.moveWave(t, second.DisplayID, "closed")
	f.submit(t, gate.DisplayID, "Second round")
	f.decide(owner, gate.DisplayID, map[string]any{"decision": "approve"}).expectStatus(t, http.StatusOK)
	if got := f.getLane(t, f.lane.DisplayID).Status; got != "closed" {
		t.Fatalf("the lane is %s after the gate was approved, want closed", got)
	}
	// A deploy left running in a lane that closed, as it could: it finishes.
	f.exec(t, `UPDATE deploys SET status = 'running', finished_at = NULL WHERE id = $1`, d.ID)
	if out := f.finish(t, d.ID, map[string]any{"status": "rolled_back"}); out.Status != "rolled_back" {
		t.Errorf("a deploy finished after the lane closed = %+v", out)
	}
	conflict(t, f.do(http.MethodPost, "/waves/"+second.DisplayID+"/deploys", map[string]any{"environment": "production"}), "WAVE_NOT_MERGED")
}

// TestDeployLeftRunning is the first point of HDN-103 ac-2: a deploy nobody
// finished. Its record says how long it has been running, and after an hour
// the briefing marks it and prints the call that ends it, which works as
// printed.
func TestDeployLeftRunning(t *testing.T) {
	f, tickets := newDeployFixture(t, "Done")
	f.done(t, tickets[0])
	f.merged(t)

	d := f.start(t, map[string]any{"environment": "production", "version": "v1.4.0"})
	read := func() map[string]any {
		t.Helper()
		var out map[string]any
		f.do(http.MethodGet, "/deploys/"+d.ID, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
		return out
	}
	if seconds, ok := read()["running_seconds"].(float64); !ok || seconds < 0 || seconds > 60 {
		t.Errorf("running_seconds of a deploy just started = %v", read()["running_seconds"])
	}
	if lanes := section(f.briefing(t), "Lanes"); strings.Contains(lanes, "STILL RUNNING") {
		t.Errorf("a deploy just started is marked as left running:\n%s", lanes)
	}

	if _, err := testPool.Exec(context.Background(),
		`UPDATE deploys SET started_at = NOW() - INTERVAL '125 minutes' WHERE id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}
	if seconds, _ := read()["running_seconds"].(float64); seconds < 7500 || seconds > 7560 {
		t.Errorf("running_seconds after 125 minutes = %v", read()["running_seconds"])
	}
	call := "POST " + f.base + "/deploys/" + d.ID + "/finish {\"status\":\"failed\",\"notes\":\"...\"}"
	wantLines(t, section(f.briefing(t), "Lanes"), "Last deploys (open waves, and waves closed in the last 24h): "+f.wave.DisplayID+
		" v1.4.0 to production running for 2h, STILL RUNNING: if it is gone, finish it as failed: "+
		call+" | hadron deploy finish "+d.ID+" failed --notes=...")

	// The call, as printed.
	failed := f.finish(t, d.ID, map[string]any{"status": "failed", "notes": "..."})
	if failed.Status != "failed" {
		t.Errorf("finished as %s", failed.Status)
	}
	if _, has := read()["running_seconds"]; has {
		t.Errorf("a finished deploy has running_seconds: %v", read())
	}
	if lanes := section(f.briefing(t), "Lanes"); strings.Contains(lanes, "STILL RUNNING") {
		t.Errorf("a finished deploy is marked as left running:\n%s", lanes)
	}
}
