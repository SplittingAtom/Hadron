package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
)

// decisionView is a decision as the API returns it.
type decisionView struct {
	ID              string   `json:"id"`
	Key             string   `json:"key"`
	Question        string   `json:"question"`
	Options         []string `json:"options"`
	Status          string   `json:"status"`
	Chosen          string   `json:"chosen"`
	Note            string   `json:"note"`
	DecidedBy       string   `json:"decided_by"`
	DecidedAt       string   `json:"decided_at"`
	AskedBy         string   `json:"asked_by"`
	RecordedBy      string   `json:"recorded_by"`
	TicketID        string   `json:"ticket_id"`
	TicketDisplayID string   `json:"ticket_display_id"`
	SpecID          string   `json:"spec_id"`
	LaneID          string   `json:"lane_id"`
	LaneDisplayID   string   `json:"lane_display_id"`
	SupersedesID    string   `json:"supersedes_id"`
	SupersededByID  string   `json:"superseded_by_id"`
	SupersededAt    string   `json:"superseded_at"`

	History []decisionView `json:"history"`
}

func decisionsPath(p testProject) string { return "/api/v1/projects/" + p.Slug + "/decisions" }

// ask creates a decision and returns it.
func (ts *testServer) ask(p testProject, body map[string]any) decisionView {
	ts.t.Helper()
	var d decisionView
	ts.do(http.MethodPost, decisionsPath(p), p.APIKey, body).expectStatus(ts.t, http.StatusCreated).decodeData(ts.t, &d)
	return d
}

func (ts *testServer) listDecisions(p testProject, query string) ([]decisionView, int) {
	ts.t.Helper()
	var items []decisionView
	total := ts.do(http.MethodGet, decisionsPath(p)+query, p.APIKey, nil).expectStatus(ts.t, http.StatusOK).decodeItems(ts.t, &items)
	return items, total
}

func decisionKeys(items []decisionView) string {
	keys := make([]string, len(items))
	for i, d := range items {
		keys[i] = d.Key
	}
	return strings.Join(keys, ",")
}

// ticketDisplayID reads a ticket's display id.
func (ts *testServer) ticketDisplayID(p testProject, id string) string {
	ts.t.Helper()
	var out struct {
		DisplayID string `json:"display_id"`
	}
	ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug+"/tickets/"+id, p.APIKey, nil).expectStatus(ts.t, http.StatusOK).decodeData(ts.t, &out)
	return out.DisplayID
}

func (ts *testServer) newSpec(p testProject) string {
	ts.t.Helper()
	var out struct {
		ID string `json:"id"`
	}
	ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/specs", p.APIKey,
		map[string]any{"title": "A spec", "description": "d", "author": "tester"}).expectStatus(ts.t, http.StatusCreated).decodeData(ts.t, &out)
	return out.ID
}

// newLane puts a lane in the project and returns its id and display id.
// There is no lane API yet, so it is written to the table.
func (ts *testServer) newLane(p testProject, number int) (id, displayID string) {
	ts.t.Helper()
	var code string
	err := testPool.QueryRow(context.Background(),
		`WITH lane AS (INSERT INTO lanes (project_id, number, name) VALUES ($1, $2, 'A lane') RETURNING id, project_id)
		 SELECT lane.id::text, p.code FROM lane JOIN projects p ON p.id = lane.project_id`,
		p.ID, number).Scan(&id, &code)
	if err != nil {
		ts.t.Fatalf("insert lane: %v", err)
	}
	return id, fmt.Sprintf("%s-L%d", code, number)
}

// TestDecisionAskAnswerSupersede is the life of one decision (HDN-76 ac-1
// and ac-2): asked, answered, the answer changed, and every record kept.
func TestDecisionAskAnswerSupersede(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	ticketID := ts.newTicket(p, "A ticket with a question")
	display := ts.ticketDisplayID(p, ticketID)

	asked := ts.ask(p, map[string]any{
		"key": "CR-4", "question": "Keep the v1 export format?", "options": []string{"keep", "drop"},
		"ticket_id": display, "agent_id": "asker",
	})
	if asked.Status != "open" || asked.AskedBy != "asker" || asked.TicketID != ticketID || asked.TicketDisplayID != display {
		t.Fatalf("asked = %+v", asked)
	}
	if asked.Chosen != "" || asked.DecidedBy != "" || asked.RecordedBy != "" || asked.DecidedAt != "" {
		t.Errorf("an open question carries an answer: %+v", asked)
	}
	if got := strings.Join(asked.Options, ","); got != "keep,drop" {
		t.Errorf("options = %q", got)
	}
	if open, total := ts.listDecisions(p, "?status=open"); total != 1 || open[0].ID != asked.ID {
		t.Errorf("open decisions = %+v", open)
	}

	// Answered by key, in another case, by someone other than who decided.
	var answered decisionView
	ts.do(http.MethodPost, decisionsPath(p)+"/cr-4/answer", p.APIKey, map[string]any{
		"chosen": "keep", "decided_by": "owner", "note": "Two customers still read it", "agent_id": "recorder",
	}).expectStatus(t, http.StatusOK).decodeData(t, &answered)
	if answered.ID != asked.ID || answered.Status != "decided" || answered.Chosen != "keep" || answered.Note != "Two customers still read it" {
		t.Fatalf("answered = %+v", answered)
	}
	if answered.DecidedBy != "owner" || answered.RecordedBy != "recorder" || answered.AskedBy != "asker" || answered.DecidedAt == "" {
		t.Errorf("decided_by, recorded_by, asked_by, decided_at = %q, %q, %q, %q", answered.DecidedBy, answered.RecordedBy, answered.AskedBy, answered.DecidedAt)
	}

	// A second answer is refused, and says what the answer is.
	again := ts.do(http.MethodPost, decisionsPath(p)+"/CR-4/answer", p.APIKey, map[string]any{"chosen": "drop", "decided_by": "owner"}).
		expectStatus(t, http.StatusConflict)
	if code := again.errorCode(t); code != "DECISION_ANSWERED" {
		t.Errorf("code = %q", code)
	}
	if msg := again.errorMessage(t); !strings.Contains(msg, `"keep"`) || !strings.Contains(msg, "supersede") {
		t.Errorf("message = %q", msg)
	}

	// Superseding writes a new record and keeps the old one.
	var replaced decisionView
	ts.do(http.MethodPost, decisionsPath(p)+"/CR-4/answer", p.APIKey, map[string]any{
		"chosen": "drop", "decided_by": "owner", "supersede": true, "agent_id": "recorder-2", "decided_at": "2026-11-02T10:00:00Z",
	}).expectStatus(t, http.StatusCreated).decodeData(t, &replaced)
	if replaced.ID == asked.ID || replaced.SupersedesID != asked.ID || replaced.Status != "decided" || replaced.Chosen != "drop" {
		t.Fatalf("replaced = %+v", replaced)
	}
	if replaced.Key != "CR-4" || replaced.Question != asked.Question || replaced.TicketID != ticketID || strings.Join(replaced.Options, ",") != "keep,drop" {
		t.Errorf("the new record does not carry the question over: %+v", replaced)
	}
	decidedAt, _ := time.Parse(time.RFC3339, replaced.DecidedAt)
	if replaced.AskedBy != "asker" || replaced.RecordedBy != "recorder-2" || !decidedAt.Equal(time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("asked_by, recorded_by, decided_at = %q, %q, %q", replaced.AskedBy, replaced.RecordedBy, replaced.DecidedAt)
	}

	// The key names the current record, with its history.
	var current decisionView
	ts.do(http.MethodGet, decisionsPath(p)+"/CR-4", p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &current)
	if current.ID != replaced.ID || len(current.History) != 1 || current.History[0].ID != asked.ID {
		t.Fatalf("current = %+v", current)
	}
	if h := current.History[0]; h.Status != "superseded" || h.Chosen != "keep" || h.RecordedBy != "recorder" || h.SupersededByID != replaced.ID || h.SupersededAt == "" {
		t.Errorf("history[0] = %+v", h)
	}

	// The old record is still there by id, and can no longer be changed.
	var old decisionView
	ts.do(http.MethodGet, decisionsPath(p)+"/"+asked.ID, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &old)
	if old.Status != "superseded" || old.SupersededByID != replaced.ID || len(old.History) != 0 {
		t.Errorf("old = %+v", old)
	}
	for _, body := range []map[string]any{
		{"chosen": "keep", "decided_by": "owner"},
		{"chosen": "keep", "decided_by": "owner", "supersede": true},
	} {
		resp := ts.do(http.MethodPost, decisionsPath(p)+"/"+asked.ID+"/answer", p.APIKey, body).expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "DECISION_SUPERSEDED" {
			t.Errorf("answering a superseded record: code = %q", code)
		}
	}

	// Lists show the current record; history is asked for.
	if items, total := ts.listDecisions(p, ""); total != 1 || items[0].ID != replaced.ID {
		t.Errorf("list = %+v", items)
	}
	if items, total := ts.listDecisions(p, "?status=decided"); total != 1 || items[0].ID != replaced.ID {
		t.Errorf("decided = %+v", items)
	}
	if items, total := ts.listDecisions(p, "?status=superseded"); total != 1 || items[0].ID != asked.ID {
		t.Errorf("superseded = %+v", items)
	}
	if _, total := ts.listDecisions(p, "?status=open"); total != 0 {
		t.Errorf("open total = %d, want 0", total)
	}

	// A third answer: the chain is a line, newest first.
	ts.do(http.MethodPost, decisionsPath(p)+"/CR-4/answer", p.APIKey, map[string]any{"chosen": "keep after all", "decided_by": "owner", "supersede": true}).
		expectStatus(t, http.StatusCreated)
	ts.do(http.MethodGet, decisionsPath(p)+"/CR-4", p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &current)
	if len(current.History) != 2 || current.History[0].ID != replaced.ID || current.History[1].ID != asked.ID {
		t.Errorf("history = %+v", current.History)
	}

	// Each step is in the ticket's log as a decision.
	var entries []struct {
		Kind     string         `json:"kind"`
		Message  string         `json:"message"`
		Metadata map[string]any `json:"metadata"`
	}
	ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug+"/tickets/"+ticketID+"/log?kind=decision", p.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	if len(entries) != 4 {
		t.Fatalf("decision log entries = %d, want 4 (asked, answered, superseded twice): %+v", len(entries), entries)
	}
	oldest := entries[len(entries)-1]
	if !strings.Contains(oldest.Message, "CR-4") || oldest.Metadata["decision_id"] != asked.ID {
		t.Errorf("log entry = %+v", oldest)
	}
}

// TestDecisionActors: who asked and who recorded come from the request, the
// key or the web UI, and who decided is always said.
func TestDecisionActors(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	ticketID := ts.newTicket(p, "A ticket")
	labelled := ""
	{
		var out struct {
			APIKey string `json:"api_key"`
		}
		ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/keys", p.APIKey, map[string]any{"name": unique("coord"), "agent_id": "coordinator-1"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &out)
		labelled = out.APIKey
	}

	t.Run("a decision recorded with its answer", func(t *testing.T) {
		var d decisionView
		ts.do(http.MethodPost, decisionsPath(p), labelled, map[string]any{
			"key": "MN-1", "question": "Which name?", "ticket_id": ticketID, "chosen": "Hadron", "decided_by": "chris",
		}).expectStatus(t, http.StatusCreated).decodeData(t, &d)
		if d.Status != "decided" || d.AskedBy != "coordinator-1" || d.RecordedBy != "coordinator-1" || d.DecidedBy != "chris" || d.DecidedAt == "" {
			t.Errorf("decision = %+v", d)
		}
		if len(d.Options) != 0 || d.Options == nil {
			t.Errorf("options = %#v, want an empty list", d.Options)
		}
	})

	t.Run("the web UI asks and answers as web_ui", func(t *testing.T) {
		var d decisionView
		ts.doWithHeaders(http.MethodPost, decisionsPath(p), "", map[string]any{"key": "MN-2", "question": "Which colour?", "ticket_id": ticketID}, ts.browserHeaders()).
			expectStatus(t, http.StatusCreated).decodeData(t, &d)
		if d.AskedBy != "web_ui" {
			t.Errorf("asked_by = %q", d.AskedBy)
		}
		ts.doWithHeaders(http.MethodPost, decisionsPath(p)+"/MN-2/answer", "", map[string]any{"chosen": "green", "decided_by": "chris"}, ts.browserHeaders()).
			expectStatus(t, http.StatusOK).decodeData(t, &d)
		if d.RecordedBy != "web_ui" || d.DecidedBy != "chris" {
			t.Errorf("recorded_by, decided_by = %q, %q", d.RecordedBy, d.DecidedBy)
		}
	})

	t.Run("an agent key answers a question another key asked", func(t *testing.T) {
		ts.ask(p, map[string]any{"key": "MN-3", "question": "Which font?", "ticket_id": ticketID})
		var d decisionView
		ts.do(http.MethodPost, decisionsPath(p)+"/MN-3/answer", labelled, map[string]any{"chosen": "mono", "decided_by": "chris"}).
			expectStatus(t, http.StatusOK).decodeData(t, &d)
		if d.RecordedBy != "coordinator-1" || d.AskedBy == "coordinator-1" || d.AskedBy == "" {
			t.Errorf("asked_by, recorded_by = %q, %q", d.AskedBy, d.RecordedBy)
		}
	})

	t.Run("an answer needs chosen and decided_by", func(t *testing.T) {
		ts.ask(p, map[string]any{"key": "MN-4", "question": "Which?", "ticket_id": ticketID})
		for _, c := range []struct {
			body map[string]any
			want string
		}{
			{map[string]any{"chosen": "x"}, "decided_by: is required"},
			{map[string]any{"decided_by": "chris"}, "chosen: is required"},
			{map[string]any{"chosen": "  ", "decided_by": "chris"}, "chosen: is required"},
			{map[string]any{"chosen": "x", "decided_by": strings.Repeat("n", 256)}, "decided_by: must be 255 characters or fewer"},
			{map[string]any{"chosen": strings.Repeat("c", 4001), "decided_by": "chris"}, "chosen: must be 4000 characters or fewer"},
			{map[string]any{"chosen": "x", "decided_by": "chris", "note": strings.Repeat("c", 4001)}, "note: must be 4000 characters or fewer"},
			{map[string]any{"chosen": "x", "decided_by": "chris", "agent_id": strings.Repeat("a", 256)}, "agent_id: must be 255 characters or fewer"},
			{map[string]any{"chosen": "x", "decided_by": "chris", "decided_at": "yesterday"}, "decided_at: "},
		} {
			msg := refusal(t, c.want, ts.do(http.MethodPost, decisionsPath(p)+"/MN-4/answer", p.APIKey, c.body))
			if !strings.HasPrefix(msg, c.want) {
				t.Errorf("message = %q, want it to start %q", msg, c.want)
			}
		}
		if _, total := ts.listDecisions(p, "?status=open&key=MN-4"); total != 1 {
			t.Errorf("a refused answer changed the decision")
		}
	})

	t.Run("a decision that does not exist is 404", func(t *testing.T) {
		for _, ref := range []string{"NOPE-1", uuid.NewString()} {
			ts.do(http.MethodGet, decisionsPath(p)+"/"+ref, p.APIKey, nil).expectStatus(t, http.StatusNotFound)
			ts.do(http.MethodPost, decisionsPath(p)+"/"+ref+"/answer", p.APIKey, map[string]any{"chosen": "x", "decided_by": "y"}).
				expectStatus(t, http.StatusNotFound)
		}
	})

	t.Run("another project's decision is not found", func(t *testing.T) {
		other := ts.newProject()
		theirs := ts.ask(other, map[string]any{"key": "MN-1", "question": "Theirs", "ticket_id": ts.newTicket(other, "Their ticket")})
		ts.do(http.MethodGet, decisionsPath(p)+"/"+theirs.ID, p.APIKey, nil).expectStatus(t, http.StatusNotFound)
		ts.do(http.MethodPost, decisionsPath(p)+"/"+theirs.ID+"/answer", p.APIKey, map[string]any{"chosen": "x", "decided_by": "y"}).
			expectStatus(t, http.StatusNotFound)
		refusal(t, "superseding another project's decision", ts.do(http.MethodPost, decisionsPath(p), p.APIKey,
			map[string]any{"key": "MN-9", "question": "Mine", "ticket_id": ticketID, "supersedes": theirs.ID}))
	})
}

// TestDecisionCreateRules covers what POST /decisions refuses.
func TestDecisionCreateRules(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	ticketID := ts.newTicket(p, "A ticket")
	specID := ts.newSpec(p)
	laneID, laneDisplay := ts.newLane(p, 3)

	with := func(overrides map[string]any) map[string]any {
		body := map[string]any{"key": unique("K"), "question": "A question?", "ticket_id": ticketID}
		for k, v := range overrides {
			if v == nil {
				delete(body, k)
			} else {
				body[k] = v
			}
		}
		return body
	}

	t.Run("refused with the field named", func(t *testing.T) {
		for _, c := range []struct {
			name string
			body map[string]any
			want string
		}{
			{"no key", with(map[string]any{"key": nil}), "key: is required"},
			{"a blank key", with(map[string]any{"key": "  "}), "key: is required"},
			{"a key with a space", with(map[string]any{"key": "CR 4"}), "key: must start with a letter or a digit"},
			{"a key with a slash", with(map[string]any{"key": "CR/4"}), "key: must start with"},
			{"a key that is a UUID", with(map[string]any{"key": uuid.NewString()}), "key: must not be a UUID"},
			{"a long key", with(map[string]any{"key": strings.Repeat("k", 65)}), "key: must be 64 characters or fewer"},
			{"no question", with(map[string]any{"question": nil}), "question: is required"},
			{"a long question", with(map[string]any{"question": strings.Repeat("q", 4001)}), "question: must be 4000 characters or fewer"},
			{"no target", with(map[string]any{"ticket_id": nil}), "ticket_id: a decision is about exactly one of a ticket, a spec, a lane or a benchmark"},
			{"two targets", with(map[string]any{"spec_id": specID}), "ticket_id: a decision is about exactly one"},
			{"a spec and a lane", with(map[string]any{"ticket_id": nil, "spec_id": specID, "lane_id": laneID}), "spec_id: a decision is about exactly one"},
			{"an unknown ticket", with(map[string]any{"ticket_id": "NOPE-999"}), "ticket_id: no ticket NOPE-999"},
			{"an unknown spec", with(map[string]any{"ticket_id": nil, "spec_id": uuid.NewString()}), "spec_id: no spec "},
			{"a spec id that is not a UUID", with(map[string]any{"ticket_id": nil, "spec_id": "spec-1"}), "spec_id: "},
			{"an unknown lane", with(map[string]any{"ticket_id": nil, "lane_id": "NOPE-L9"}), "lane_id: no lane NOPE-L9"},
			{"an unknown lane id", with(map[string]any{"ticket_id": nil, "lane_id": uuid.NewString()}), "lane_id: no lane "},
			{"too many options", with(map[string]any{"options": strings.Split(strings.Repeat("o,", 20)+"o", ",")}), "options: takes at most 20 options, got 21"},
			{"an empty option", with(map[string]any{"options": []string{"a", " "}}), "options[1]: is empty"},
			{"a long option", with(map[string]any{"options": []string{strings.Repeat("o", 501)}}), "options[0]: must be 500 characters or fewer"},
			{"options that are not strings", with(map[string]any{"options": []int{1}}), "options[0]: "},
			{"a note without an answer", with(map[string]any{"note": "because"}), "note: is part of an answer"},
			{"decided_by without an answer", with(map[string]any{"decided_by": "chris"}), "decided_by: is part of an answer"},
			{"decided_at without an answer", with(map[string]any{"decided_at": "2026-11-02T10:00:00Z"}), "decided_at: is part of an answer"},
			{"an answer without decided_by", with(map[string]any{"chosen": "yes"}), "decided_by: is required"},
			{"a long agent_id", with(map[string]any{"agent_id": strings.Repeat("a", 256)}), "agent_id: must be 255 characters or fewer"},
			{"superseding nothing", with(map[string]any{"supersedes": "NOPE-1"}), "supersedes: no decision NOPE-1"},
		} {
			msg := refusal(t, c.name, ts.do(http.MethodPost, decisionsPath(p), p.APIKey, c.body))
			if !strings.HasPrefix(msg, c.want) {
				t.Errorf("%s: message = %q, want it to start %q", c.name, msg, c.want)
			}
		}
		if _, total := ts.listDecisions(p, ""); total != 0 {
			t.Errorf("a refused request stored a decision: total = %d", total)
		}
	})

	t.Run("each kind of target", func(t *testing.T) {
		onSpec := ts.ask(p, with(map[string]any{"ticket_id": nil, "spec_id": specID}))
		if onSpec.SpecID != specID || onSpec.TicketID != "" || onSpec.LaneID != "" {
			t.Errorf("on a spec = %+v", onSpec)
		}
		byDisplay := ts.ask(p, with(map[string]any{"ticket_id": nil, "lane_id": strings.ToLower(laneDisplay)}))
		byID := ts.ask(p, with(map[string]any{"ticket_id": nil, "lane_id": laneID}))
		for _, d := range []decisionView{byDisplay, byID} {
			if d.LaneID != laneID || d.LaneDisplayID != laneDisplay || d.TicketID != "" || d.SpecID != "" {
				t.Errorf("on a lane = %+v", d)
			}
		}
		onTicket := ts.ask(p, with(nil))
		if onTicket.TicketID != ticketID || onTicket.SpecID != "" || onTicket.LaneID != "" {
			t.Errorf("on a ticket = %+v", onTicket)
		}
	})

	t.Run("a key is unique among current decisions, in any case", func(t *testing.T) {
		first := ts.ask(p, with(map[string]any{"key": "DUP-1"}))
		resp := ts.do(http.MethodPost, decisionsPath(p), p.APIKey, with(map[string]any{"key": "dup-1"})).expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "DUPLICATE_DECISION_KEY" {
			t.Errorf("code = %q", code)
		}
		// Another project may use it.
		other := ts.newProject()
		ts.ask(other, map[string]any{"key": "DUP-1", "question": "Theirs?", "ticket_id": ts.newTicket(other, "Their ticket")})

		// Once superseded, the key is free: its successor may take another.
		renamed := ts.ask(p, with(map[string]any{"key": "DUP-2", "supersedes": first.ID}))
		if renamed.SupersedesID != first.ID {
			t.Errorf("renamed = %+v", renamed)
		}
		ts.ask(p, with(map[string]any{"key": "DUP-1"}))
	})

	t.Run("a deleted ticket or spec cannot be the target", func(t *testing.T) {
		gone := ts.newTicket(p, "A ticket to delete")
		ts.do(http.MethodDelete, "/api/v1/projects/"+p.Slug+"/tickets/"+gone, p.APIKey, nil).expectStatus(t, http.StatusNoContent)
		resp := ts.do(http.MethodPost, decisionsPath(p), p.APIKey, with(map[string]any{"ticket_id": gone})).expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "DELETED" {
			t.Errorf("deleted ticket: code = %q", code)
		}
		goneSpec := ts.newSpec(p)
		ts.do(http.MethodDelete, "/api/v1/projects/"+p.Slug+"/specs/"+goneSpec, p.APIKey, nil).expectStatus(t, http.StatusNoContent)
		resp = ts.do(http.MethodPost, decisionsPath(p), p.APIKey, with(map[string]any{"ticket_id": nil, "spec_id": goneSpec})).expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "DELETED" {
			t.Errorf("deleted spec: code = %q", code)
		}
	})
}

// TestDecisionSupersedeByCreate: POST /decisions with supersedes rewords a
// question or moves it, and the old record stays.
func TestDecisionSupersedeByCreate(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	ticketID := ts.newTicket(p, "A ticket")
	specID := ts.newSpec(p)

	first := ts.ask(p, map[string]any{"key": "WR-1", "question": "Rewrite the writer?", "ticket_id": ticketID})
	second := ts.ask(p, map[string]any{
		"key": "WR-1", "question": "Rewrite the writer, or wrap it?", "options": []string{"rewrite", "wrap"},
		"spec_id": specID, "supersedes": "wr-1", "agent_id": "rewriter",
	})
	if second.SupersedesID != first.ID || second.Status != "open" || second.SpecID != specID || second.AskedBy != "rewriter" {
		t.Fatalf("second = %+v", second)
	}

	// The first cannot be superseded twice.
	resp := ts.do(http.MethodPost, decisionsPath(p), p.APIKey,
		map[string]any{"key": "WR-1b", "question": "Again?", "ticket_id": ticketID, "supersedes": first.ID}).expectStatus(t, http.StatusConflict)
	if code := resp.errorCode(t); code != "DECISION_SUPERSEDED" {
		t.Errorf("code = %q", code)
	}
	if msg := resp.errorMessage(t); !strings.Contains(msg, second.ID) {
		t.Errorf("the message does not name the record that replaced it: %q", msg)
	}

	// Superseding with the answer in the same call, under a key that is taken
	// by a different decision, is refused and supersedes nothing.
	ts.ask(p, map[string]any{"key": "WR-2", "question": "Other?", "ticket_id": ticketID})
	resp = ts.do(http.MethodPost, decisionsPath(p), p.APIKey,
		map[string]any{"key": "WR-2", "question": "Clash?", "ticket_id": ticketID, "supersedes": second.ID}).expectStatus(t, http.StatusConflict)
	if code := resp.errorCode(t); code != "DUPLICATE_DECISION_KEY" {
		t.Errorf("code = %q", code)
	}
	var still decisionView
	ts.do(http.MethodGet, decisionsPath(p)+"/"+second.ID, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &still)
	if still.Status != "open" || still.SupersededAt != "" {
		t.Errorf("a refused supersede marked the record: %+v", still)
	}

	third := ts.ask(p, map[string]any{
		"key": "WR-1", "question": "Rewrite the writer, or wrap it?", "spec_id": specID, "supersedes": second.ID,
		"chosen": "wrap", "decided_by": "owner",
	})
	var current decisionView
	ts.do(http.MethodGet, decisionsPath(p)+"/WR-1", p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &current)
	if current.ID != third.ID || current.Status != "decided" || len(current.History) != 2 || current.History[0].ID != second.ID || current.History[1].ID != first.ID {
		t.Errorf("current = %+v", current)
	}
}

// TestDecisionSearchAndFilters is HDN-76 ac-3: GET /decisions?q= finds
// decisions by key and by text, and the filters narrow the list.
func TestDecisionSearchAndFilters(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	ticketID := ts.newTicket(p, "A ticket")
	display := ts.ticketDisplayID(p, ticketID)
	otherTicket := ts.newTicket(p, "Another ticket")
	specID := ts.newSpec(p)
	laneID, laneDisplay := ts.newLane(p, 1)

	ts.ask(p, map[string]any{"key": "CR-1", "question": "Use Postgres advisory locks?", "ticket_id": ticketID})
	ts.ask(p, map[string]any{"key": "CR-2", "question": "Which queue?", "options": []string{"Kafka", "NATS"}, "ticket_id": otherTicket})
	ts.ask(p, map[string]any{"key": "TS-1", "question": "Snapshot tests?", "spec_id": specID, "chosen": "Only for the renderer", "decided_by": "owner"})
	ts.ask(p, map[string]any{"key": "AC-1", "question": "Gate on coverage?", "lane_id": laneID, "chosen": "yes", "decided_by": "owner", "note": "80% of changed lines"})
	ts.ask(p, map[string]any{"key": "ES-1", "question": "Is 100% enough?", "lane_id": laneID})

	// Another project's decisions never show.
	other := ts.newProject()
	ts.ask(other, map[string]any{"key": "CR-1", "question": "Use Postgres advisory locks?", "ticket_id": ts.newTicket(other, "Theirs")})

	for _, c := range []struct {
		query string
		want  string // keys, newest first
	}{
		{"", "ES-1,AC-1,TS-1,CR-2,CR-1"},
		{"?q=cr-", "CR-2,CR-1"},                     // by key, in any case
		{"?q=TS-1", "TS-1"},                         // by a whole key
		{"?q=advisory", "CR-1"},                     // in the question
		{"?q=POSTGRES", "CR-1"},                     // in any case
		{"?q=nats", "CR-2"},                         // in an option
		{"?q=renderer", "TS-1"},                     // in the chosen value
		{"?q=changed+lines", "AC-1"},                // in the note
		{"?q=" + url.QueryEscape("%"), "ES-1,AC-1"}, // a literal %, not a wildcard
		{"?q=" + url.QueryEscape("_"), ""},          // a literal _, not a wildcard
		{"?q=nothing-matches-this", ""},
		{"?q=+++", "ES-1,AC-1,TS-1,CR-2,CR-1"}, // blank: no search
		{"?status=open", "ES-1,CR-2,CR-1"},
		{"?status=decided", "AC-1,TS-1"},
		{"?status=superseded", ""},
		{"?key=cr-2", "CR-2"},
		{"?key=CR", ""}, // a key is matched whole
		{"?ticket_id=" + ticketID, "CR-1"},
		{"?ticket_id=" + strings.ToLower(display), "CR-1"},
		{"?spec_id=" + specID, "TS-1"},
		{"?lane_id=" + laneID, "ES-1,AC-1"},
		{"?lane_id=" + laneDisplay, "ES-1,AC-1"},
		{"?lane_id=" + laneID + "&status=open", "ES-1"},
		{"?q=enough&status=decided", ""},
		{"?ticket_id=" + uuid.NewString(), ""},
	} {
		items, total := ts.listDecisions(p, c.query)
		got := decisionKeys(items)
		if got != c.want || total != len(items) {
			t.Errorf("GET /decisions%s = %q (total %d), want %q", c.query, got, total, c.want)
		}
	}

	t.Run("pages", func(t *testing.T) {
		items, total := ts.listDecisions(p, "?per_page=2&page=2")
		if total != 5 || decisionKeys(items) != "TS-1,CR-2" {
			t.Errorf("page 2 = %q (total %d)", decisionKeys(items), total)
		}
	})

	t.Run("a filter that cannot be read is refused", func(t *testing.T) {
		for query, want := range map[string]string{
			"?status=answered":   `status: "answered" is not a valid decision status; valid values are open, decided, superseded`,
			"?spec_id=spec-1":    `spec_id: expected a spec's display id (such as HDN-S3) or UUID, got "spec-1"`,
			"?ticket_id=NOPE-99": "ticket_id: no ticket NOPE-99",
			"?lane_id=NOPE-L99":  "lane_id: no lane NOPE-L99",
			"?superseded=true":   "superseded: unknown query parameter; accepted parameters are q, status, key, ticket_id, spec_id, lane_id, benchmark_id, page, per_page",
		} {
			if msg := refusal(t, query, ts.do(http.MethodGet, decisionsPath(p)+query, p.APIKey, nil)); msg != want {
				t.Errorf("GET /decisions%s: message = %q, want %q", query, msg, want)
			}
		}
	})

	t.Run("reads need no key", func(t *testing.T) {
		ts.do(http.MethodGet, decisionsPath(p), "", nil).expectStatus(t, http.StatusOK)
		ts.do(http.MethodGet, decisionsPath(p)+"/CR-1", "", nil).expectStatus(t, http.StatusOK)
	})
}

// TestDecisionAnsweredOnce: of several answers sent at once to an open
// question, one lands and the rest are told it is answered.
func TestDecisionAnsweredOnce(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	ts.ask(p, map[string]any{"key": "RACE-1", "question": "Who wins?", "ticket_id": ts.newTicket(p, "A ticket")})

	const callers = 8
	statuses := make([]int, callers)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = ts.do(http.MethodPost, decisionsPath(p)+"/RACE-1/answer", p.APIKey,
				map[string]any{"chosen": fmt.Sprintf("answer %d", i), "decided_by": "owner"}).Status
		}()
	}
	wg.Wait()

	landed := 0
	for _, status := range statuses {
		switch status {
		case http.StatusOK:
			landed++
		case http.StatusConflict:
		default:
			t.Errorf("status = %d, want 200 or 409", status)
		}
	}
	if landed != 1 {
		t.Errorf("%d answers landed, want exactly 1: %v", landed, statuses)
	}
	if items, total := ts.listDecisions(p, "?status=superseded"); total != 0 {
		t.Errorf("a race left superseded records: %+v", items)
	}
}

// TestDecisionSupersededOnce: of several replacements sent at once, one
// lands, so history stays a line.
func TestDecisionSupersededOnce(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	ts.ask(p, map[string]any{"key": "RACE-2", "question": "Who wins?", "ticket_id": ts.newTicket(p, "A ticket"), "chosen": "nobody", "decided_by": "owner"})

	const callers = 8
	statuses := make([]int, callers)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = ts.do(http.MethodPost, decisionsPath(p)+"/RACE-2/answer", p.APIKey,
				map[string]any{"chosen": fmt.Sprintf("answer %d", i), "decided_by": "owner", "supersede": true}).Status
		}()
	}
	wg.Wait()

	for _, status := range statuses {
		if status != http.StatusCreated && status != http.StatusConflict {
			t.Errorf("status = %d, want 201 or 409", status)
		}
	}
	// However many landed, one after another, there is one current record
	// and every other record is in its history.
	current, total := ts.listDecisions(p, "?key=RACE-2")
	old, olds := ts.listDecisions(p, "?key=RACE-2&status=superseded")
	if total != 1 || olds < 1 {
		t.Fatalf("current = %d, superseded = %d: %+v %+v", total, olds, current, old)
	}
	var detail decisionView
	ts.do(http.MethodGet, decisionsPath(p)+"/RACE-2", p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &detail)
	if len(detail.History) != olds {
		t.Errorf("history has %d records and %d are superseded", len(detail.History), olds)
	}
}

// TestDecisionsForLaterWork covers the calls ignite, ticket briefs and the
// lane views will make (HDN-77, HDN-75, HDN-78), which have no endpoint of
// their own, and the lane log's link to a decision.
func TestDecisionsForLaterWork(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	ctx := context.Background()
	projectID := uuid.MustParse(p.ID)

	specID := ts.newSpec(p)
	var ticket struct {
		ID string `json:"id"`
	}
	ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/tickets", p.APIKey,
		map[string]any{"title": "In a spec and a lane", "description": "d", "spec_id": specID}).expectStatus(t, http.StatusCreated).decodeData(t, &ticket)
	unrelated := ts.newTicket(p, "Unrelated")
	laneID, _ := ts.newLane(p, 1)
	otherLane, _ := ts.newLane(p, 2)

	// The ticket is in a wave of the first lane.
	if _, err := testPool.Exec(ctx,
		`WITH wave AS (INSERT INTO waves (lane_id, seq) VALUES ($1, 1) RETURNING id)
		 INSERT INTO wave_tickets (wave_id, ticket_id) SELECT wave.id, $2 FROM wave`,
		laneID, ticket.ID); err != nil {
		t.Fatalf("put the ticket in a wave: %v", err)
	}

	// It was planned in a wave of the third lane, which was cancelled.
	cancelledLane, _ := ts.newLane(p, 3)
	if _, err := testPool.Exec(ctx,
		`WITH wave AS (INSERT INTO waves (lane_id, seq, status) VALUES ($1, 1, 'cancelled') RETURNING id)
		 INSERT INTO wave_tickets (wave_id, ticket_id) SELECT wave.id, $2 FROM wave`,
		cancelledLane, ticket.ID); err != nil {
		t.Fatalf("put the ticket in a cancelled wave: %v", err)
	}
	ts.ask(p, map[string]any{"key": "L-3", "question": "About a lane it left?", "lane_id": cancelledLane})

	onTicket := ts.ask(p, map[string]any{"key": "T-1", "question": "About the ticket?", "ticket_id": ticket.ID})
	ts.ask(p, map[string]any{"key": "S-1", "question": "About its spec?", "spec_id": specID, "chosen": "yes", "decided_by": "owner"})
	onLane := ts.ask(p, map[string]any{"key": "L-1", "question": "About its lane?", "lane_id": laneID})
	ts.ask(p, map[string]any{"key": "L-2", "question": "About another lane?", "lane_id": otherLane})
	ts.ask(p, map[string]any{"key": "U-1", "question": "About another ticket?", "ticket_id": unrelated})
	// A superseded record does not bear on anything any more.
	ts.do(http.MethodPost, decisionsPath(p)+"/L-1/answer", p.APIKey, map[string]any{"chosen": "no", "decided_by": "owner"}).expectStatus(t, http.StatusOK)
	ts.do(http.MethodPost, decisionsPath(p)+"/L-1/answer", p.APIKey, map[string]any{"chosen": "yes", "decided_by": "owner", "supersede": true}).expectStatus(t, http.StatusCreated)

	repo := repository.NewDecisionRepo(testPool)
	svc := service.NewDecisionService(repo, nil, nil, nil)
	keysOf := func(items []models.Decision) string {
		keys := make([]string, len(items))
		for i, d := range items {
			keys[i] = d.Key + ":" + string(d.Status)
		}
		return strings.Join(keys, ",")
	}

	forTicket, err := svc.ListForTicket(ctx, projectID, uuid.MustParse(ticket.ID))
	if err != nil {
		t.Fatalf("ListForTicket: %v", err)
	}
	if got := keysOf(forTicket); got != "T-1:open,S-1:decided,L-1:decided" {
		t.Errorf("decisions that bear on the ticket = %q", got)
	}
	forUnrelated, _ := svc.ListForTicket(ctx, projectID, uuid.MustParse(unrelated))
	if got := keysOf(forUnrelated); got != "U-1:open" {
		t.Errorf("decisions that bear on the unrelated ticket = %q", got)
	}

	open, err := svc.ListOpen(ctx, projectID)
	if err != nil {
		t.Fatalf("ListOpen: %v", err)
	}
	if got := keysOf(open); got != "L-3:open,T-1:open,L-2:open,U-1:open" {
		t.Errorf("open questions = %q", got)
	}
	if n, err := svc.CountOpen(ctx, projectID); err != nil || n != 4 {
		t.Errorf("CountOpen = %d, %v; want 4", n, err)
	}

	status := models.DecisionStatusOpen
	laneOpen, _ := svc.ListForLane(ctx, projectID, uuid.MustParse(otherLane), &status)
	laneAll, _ := svc.ListForLane(ctx, projectID, uuid.MustParse(laneID), nil)
	if keysOf(laneOpen) != "L-2:open" || keysOf(laneAll) != "L-1:decided" {
		t.Errorf("lane decisions = %q and %q", keysOf(laneOpen), keysOf(laneAll))
	}

	t.Run("a lane log entry names a decision that exists", func(t *testing.T) {
		if _, err := testPool.Exec(ctx, `INSERT INTO lane_log (lane_id, kind, message, decision_id) VALUES ($1, 'decision', 'Decided', $2)`,
			laneID, onLane.ID); err != nil {
			t.Fatalf("a lane log entry naming a decision: %v", err)
		}
		_, err := testPool.Exec(ctx, `INSERT INTO lane_log (lane_id, kind, message, decision_id) VALUES ($1, 'decision', 'Decided', $2)`,
			laneID, uuid.NewString())
		if err == nil || !strings.Contains(err.Error(), "lane_log_decision_id_fkey") {
			t.Errorf("a lane log entry naming no decision: err = %v, want the foreign key to refuse it", err)
		}
	})

	t.Run("deleting the project takes its decisions with it", func(t *testing.T) {
		ts.do(http.MethodDelete, "/api/v1/projects/"+p.Slug, p.APIKey, nil).expectStatus(t, http.StatusNoContent)
		var left int
		if err := testPool.QueryRow(ctx, `SELECT COUNT(*) FROM decisions WHERE project_id = $1 OR id = $2`, projectID, onTicket.ID).Scan(&left); err != nil || left != 0 {
			t.Errorf("decisions left = %d, %v", left, err)
		}
	})
}
