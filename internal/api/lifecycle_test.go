package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

type lifecycleTicket struct {
	ID        string     `json:"id"`
	DisplayID string     `json:"display_id"`
	Title     string     `json:"title"`
	Status    string     `json:"status"`
	ClosedAt  *time.Time `json:"closed_at"`
	ClosedBy  string     `json:"closed_by"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// lifecycle drives tickets of one project through their statuses.
type lifecycle struct {
	ts      *testServer
	project testProject
	base    string
}

func newLifecycle(t *testing.T) *lifecycle {
	ts := newTestServer(t)
	project := ts.newProject()
	return &lifecycle{ts: ts, project: project, base: "/api/v1/projects/" + project.Slug + "/tickets"}
}

func (l *lifecycle) post(t *testing.T, id, action string, body map[string]any) *apiResponse {
	t.Helper()
	return l.ts.do(http.MethodPost, l.base+"/"+id+"/"+action, l.project.APIKey, body)
}

func (l *lifecycle) transition(t *testing.T, id string, body map[string]any) *apiResponse {
	t.Helper()
	return l.post(t, id, "transition", body)
}

func (l *lifecycle) get(t *testing.T, id string) lifecycleTicket {
	t.Helper()
	var out lifecycleTicket
	l.ts.do(http.MethodGet, l.base+"/"+id, l.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

// ticketIn creates a ticket and takes it to the wanted status along the
// ordinary routes.
func (l *lifecycle) ticketIn(t *testing.T, status string) string {
	t.Helper()
	id := l.ts.newTicket(l.project, "Ticket to be "+status)
	to := func(s string) {
		t.Helper()
		l.transition(t, id, map[string]any{"status": s}).expectStatus(t, http.StatusOK)
	}
	claim := func() {
		t.Helper()
		to("ready")
		l.post(t, id, "claim", map[string]any{"agent_id": "agent-1", "agent_provider": "test"}).expectStatus(t, http.StatusOK)
	}
	complete := func() {
		t.Helper()
		claim()
		l.post(t, id, "complete", map[string]any{"summary": "built it"}).expectStatus(t, http.StatusOK)
	}
	switch status {
	case "backlog":
	case "ready":
		to("ready")
	case "assigned":
		to("ready")
		to("assigned")
	case "in_progress":
		claim()
	case "blocked":
		claim()
		to("blocked")
	case "in_review":
		complete()
	case "changes_requested":
		complete()
		to("changes_requested")
	case "done":
		complete()
		to("done")
	case "cancelled":
		l.transition(t, id, map[string]any{"status": "cancelled", "reason": "not needed"}).expectStatus(t, http.StatusOK)
	default:
		t.Fatalf("no route to status %s", status)
	}
	if got := l.get(t, id).Status; got != status {
		t.Fatalf("ticket is %s, want %s", got, status)
	}
	return id
}

var openStatuses = []string{"backlog", "ready", "assigned", "in_progress", "in_review", "blocked", "changes_requested"}

// TestCancelTicket covers ac-1: any open ticket can be cancelled, with a
// reason, and never without one.
func TestCancelTicket(t *testing.T) {
	l := newLifecycle(t)

	for _, status := range openStatuses {
		t.Run("from "+status, func(t *testing.T) {
			id := l.ticketIn(t, status)

			for name, body := range map[string]map[string]any{
				"no reason":    {"status": "cancelled"},
				"blank reason": {"status": "cancelled", "reason": "  \n"},
			} {
				resp := l.transition(t, id, body).expectStatus(t, http.StatusBadRequest)
				if !strings.Contains(string(resp.Body), "reason is required") {
					t.Errorf("%s: the refusal does not name the reason: %s", name, resp.Body)
				}
			}
			if after := l.get(t, id); after.Status != status || after.ClosedAt != nil {
				t.Fatalf("a refused cancel changed the ticket: status %s, closed_at %v", after.Status, after.ClosedAt)
			}

			before := time.Now().Add(-time.Minute)
			var returned lifecycleTicket
			l.transition(t, id, map[string]any{"status": "cancelled", "reason": "superseded by another ticket", "agent_id": "claude-x"}).
				expectStatus(t, http.StatusOK).decodeData(t, &returned)
			if returned.Status != "cancelled" {
				t.Fatalf("status = %s, want cancelled", returned.Status)
			}
			if returned.ClosedAt == nil || returned.ClosedAt.Before(before) {
				t.Errorf("closed_at = %v, want now", returned.ClosedAt)
			}
			if returned.ClosedBy != "claude-x" {
				t.Errorf("closed_by = %q, want the agent that cancelled it", returned.ClosedBy)
			}
		})
	}

	t.Run("the reason is kept in the ticket's log", func(t *testing.T) {
		id := l.ticketIn(t, "in_progress")
		l.transition(t, id, map[string]any{"status": "cancelled", "reason": "  the feature was dropped  "}).
			expectStatus(t, http.StatusOK)

		var entries []struct {
			EventType string            `json:"event_type"`
			Message   string            `json:"message"`
			Metadata  map[string]string `json:"metadata"`
		}
		l.ts.do(http.MethodGet, l.base+"/"+id+"/log", l.project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeItems(t, &entries)
		for _, e := range entries {
			if e.EventType != "cancelled" {
				continue
			}
			if e.Metadata["reason"] != "the feature was dropped" || e.Metadata["from_status"] != "in_progress" ||
				e.Metadata["closed_by"] != "default" || !strings.Contains(e.Message, "the feature was dropped") {
				t.Errorf("log entry = %+v", e)
			}
			return
		}
		t.Fatalf("no cancelled entry in the log: %+v", entries)
	})

	t.Run("a closed ticket cannot be cancelled or moved", func(t *testing.T) {
		for _, closed := range []string{"done", "cancelled"} {
			id := l.ticketIn(t, closed)
			was := l.get(t, id)
			for _, target := range []string{"cancelled", "ready", "in_progress", "done"} {
				resp := l.transition(t, id, map[string]any{"status": target, "reason": "again"}).
					expectStatus(t, http.StatusBadRequest)
				if !strings.Contains(string(resp.Body), "closed") {
					t.Errorf("%s -> %s: the refusal does not say the ticket is closed: %s", closed, target, resp.Body)
				}
			}
			l.post(t, id, "claim", map[string]any{"agent_id": "a", "agent_provider": "test"}).
				expectStatus(t, http.StatusBadRequest)
			now := l.get(t, id)
			if now.Status != closed || !now.ClosedAt.Equal(*was.ClosedAt) {
				t.Errorf("a refused move changed a %s ticket", closed)
			}
		}
	})

	t.Run("an agent id that does not fit is refused", func(t *testing.T) {
		id := l.ticketIn(t, "backlog")
		l.transition(t, id, map[string]any{"status": "cancelled", "reason": "r", "agent_id": strings.Repeat("a", 256)}).
			expectStatus(t, http.StatusBadRequest)
	})

	t.Run("an unknown ticket", func(t *testing.T) {
		l.transition(t, "00000000-0000-0000-0000-000000000000", map[string]any{"status": "cancelled", "reason": "r"}).
			expectStatus(t, http.StatusBadRequest)
	})
}

// TestCloseFields covers ac-2: closed_at and closed_by are set on done and on
// cancelled, and nothing that happens to the ticket afterwards changes them.
func TestCloseFields(t *testing.T) {
	l := newLifecycle(t)

	t.Run("an open ticket has neither", func(t *testing.T) {
		for _, status := range openStatuses {
			if got := l.get(t, l.ticketIn(t, status)); got.ClosedAt != nil || got.ClosedBy != "" {
				t.Errorf("%s ticket: closed_at %v, closed_by %q", status, got.ClosedAt, got.ClosedBy)
			}
		}
	})

	t.Run("closed_by is who the request says it is", func(t *testing.T) {
		// Named in the body, as an agent names itself in a claim.
		id := l.ticketIn(t, "in_review")
		l.transition(t, id, map[string]any{"status": "done", "agent_id": " reviewer-1 "}).expectStatus(t, http.StatusOK)
		if got := l.get(t, id); got.ClosedBy != "reviewer-1" || got.ClosedAt == nil {
			t.Errorf("named: closed_by %q, closed_at %v", got.ClosedBy, got.ClosedAt)
		}

		// A key with no name given in the body is recorded by the key's own
		// name: the project's first key is called "default".
		id = l.ticketIn(t, "in_review")
		l.transition(t, id, map[string]any{"status": "done"}).expectStatus(t, http.StatusOK)
		if got := l.get(t, id); got.ClosedBy != "default" || got.ClosedAt == nil {
			t.Errorf("keyed: closed_by %q, closed_at %v", got.ClosedBy, got.ClosedAt)
		}

		// A key with an agent label is recorded by the label.
		var labelled keyView
		l.ts.do(http.MethodPost, "/api/v1/projects/"+l.project.Slug+"/keys", l.project.APIKey,
			map[string]any{"name": unique("closer"), "agent_id": "claude-closer"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &labelled)
		id = l.ticketIn(t, "in_review")
		l.ts.do(http.MethodPost, l.base+"/"+id+"/transition", labelled.Secret, map[string]any{"status": "done"}).
			expectStatus(t, http.StatusOK)
		if got := l.get(t, id); got.ClosedBy != "claude-closer" {
			t.Errorf("labelled key: closed_by %q, want the key's agent label", got.ClosedBy)
		}

		// The web UI, which sends no key.
		id = l.ticketIn(t, "in_review")
		l.ts.doWithHeaders(http.MethodPost, l.base+"/"+id+"/transition", "",
			map[string]any{"status": "done"}, l.ts.browserHeaders()).expectStatus(t, http.StatusOK)
		if got := l.get(t, id); got.ClosedBy != "web_ui" || got.ClosedAt == nil {
			t.Errorf("web UI: closed_by %q, closed_at %v", got.ClosedBy, got.ClosedAt)
		}
	})

	for _, closed := range []string{"done", "cancelled"} {
		t.Run("later edits leave a "+closed+" ticket's close fields alone", func(t *testing.T) {
			id := l.ticketIn(t, closed)
			was := l.get(t, id)
			if was.ClosedAt == nil || was.ClosedBy == "" {
				t.Fatalf("closed_at %v, closed_by %q", was.ClosedAt, was.ClosedBy)
			}

			// closed_at and closed_by in a PATCH are not fields a client can
			// set: a body that carries one is refused whole.
			for _, field := range []string{"closed_at", "closed_by"} {
				resp := l.ts.do(http.MethodPatch, l.base+"/"+id, l.project.APIKey, map[string]any{
					"title": "Not applied", field: "2001-01-01T00:00:00Z",
				}).expectStatus(t, http.StatusBadRequest)
				if msg := resp.errorMessage(t); !strings.HasPrefix(msg, field+": unknown field") {
					t.Errorf("%s: message = %q", field, msg)
				}
			}
			l.ts.do(http.MethodPatch, l.base+"/"+id, l.project.APIKey, map[string]any{
				"title": "Edited after closing", "priority": "low", "labels": []string{"late"},
			}).expectStatus(t, http.StatusOK)
			l.post(t, id, "notes", map[string]any{"notes": "a late note"}).expectStatus(t, http.StatusOK)
			l.post(t, id, "cost", map[string]any{"tokens_in": 1, "tokens_out": 2, "dollars": 0.5}).expectStatus(t, http.StatusOK)
			l.post(t, id, "criteria/ac-1", map[string]any{"passed": true}).expectStatus(t, http.StatusOK)
			l.post(t, id, "log", map[string]any{"event_type": "progress", "message": "late"}).expectStatus(t, http.StatusCreated)

			now := l.get(t, id)
			if now.Title != "Edited after closing" || !now.UpdatedAt.After(was.UpdatedAt) {
				t.Fatalf("the edits did not land: %+v", now)
			}
			if !now.ClosedAt.Equal(*was.ClosedAt) {
				t.Errorf("closed_at moved from %v to %v", was.ClosedAt, now.ClosedAt)
			}
			if now.ClosedBy != was.ClosedBy {
				t.Errorf("closed_by changed from %q to %q", was.ClosedBy, now.ClosedBy)
			}
		})
	}
}

// TestCancelledIsClosed covers ac-3: lists, the ignite briefing and analytics
// count a cancelled ticket as closed.
func TestCancelledIsClosed(t *testing.T) {
	l := newLifecycle(t)
	ts, project := l.ts, l.project
	root := "/api/v1/projects/" + project.Slug

	var spec struct {
		ID string `json:"id"`
	}
	ts.do(http.MethodPost, root+"/specs", project.APIKey, map[string]any{
		"title": "Lifecycle spec", "description": "d", "author": "test",
	}).expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	for _, s := range []string{"review", "approved"} {
		ts.do(http.MethodPost, root+"/specs/"+spec.ID+"/transition", project.APIKey, map[string]any{"status": s, "approved_by": "test"}).
			expectStatus(t, http.StatusOK)
	}
	create := func(title string, extra map[string]any) string {
		t.Helper()
		body := map[string]any{"title": title, "description": "d", "spec_id": spec.ID}
		for k, v := range extra {
			body[k] = v
		}
		var out struct {
			ID string `json:"id"`
		}
		ts.do(http.MethodPost, l.base, project.APIKey, body).expectStatus(t, http.StatusCreated).decodeData(t, &out)
		return out.ID
	}
	step := func(id, action string, body map[string]any) {
		t.Helper()
		l.post(t, id, action, body).expectStatus(t, http.StatusOK)
	}

	// One ticket done, one cancelled after an agent started it, one waiting on
	// the cancelled one, one untouched.
	finished := create("Finished work", nil)
	step(finished, "transition", map[string]any{"status": "ready"})
	step(finished, "claim", map[string]any{"agent_id": "agent-1", "agent_provider": "test"})
	step(finished, "complete", map[string]any{"summary": "all built"})
	step(finished, "transition", map[string]any{"status": "done"})

	dropped := create("Dropped work", nil)
	step(dropped, "transition", map[string]any{"status": "ready"})
	step(dropped, "claim", map[string]any{"agent_id": "agent-1", "agent_provider": "test"})

	waiting := create("Waiting on the dropped work", map[string]any{"blocked_by": []string{dropped}})
	step(waiting, "transition", map[string]any{"status": "ready"})
	create("Untouched", nil)

	// While its blocker is open the waiting ticket cannot be claimed.
	l.post(t, waiting, "claim", map[string]any{"agent_id": "agent-2", "agent_provider": "test"}).
		expectStatus(t, http.StatusBadRequest)

	step(dropped, "transition", map[string]any{"status": "cancelled", "reason": "no longer wanted", "agent_id": "owner"})

	listTitles := func(query string) []string {
		t.Helper()
		var items []lifecycleTicket
		ts.do(http.MethodGet, l.base+"?"+query, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items)
		titles := make([]string, len(items))
		for i, it := range items {
			titles[i] = it.Title
		}
		return titles
	}

	t.Run("lists filter and sort by closing", func(t *testing.T) {
		if got := listTitles("status=cancelled"); len(got) != 1 || got[0] != "Dropped work" {
			t.Errorf("status=cancelled lists %v", got)
		}
		if got := listTitles("status=done,cancelled&sort=closed_at&order=desc"); len(got) != 2 || got[0] != "Dropped work" || got[1] != "Finished work" {
			t.Errorf("closed tickets, newest first: %v", got)
		}
		// Open tickets have no closed_at and come after the closed ones.
		if got := listTitles("sort=closed_at&order=asc"); len(got) != 4 || got[0] != "Finished work" || got[1] != "Dropped work" {
			t.Errorf("all tickets by closed_at: %v", got)
		}
	})

	t.Run("search returns the close fields", func(t *testing.T) {
		var out struct {
			Results []lifecycleTicket `json:"results"`
		}
		ts.do(http.MethodGet, l.base+"/search?q=Dropped+work", project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeData(t, &out)
		if len(out.Results) == 0 || out.Results[0].Title != "Dropped work" {
			t.Fatalf("results = %+v", out.Results)
		}
		if hit := out.Results[0]; hit.Status != "cancelled" || hit.ClosedAt == nil || hit.ClosedBy != "owner" {
			t.Errorf("hit = %+v", hit)
		}
	})

	t.Run("a cancelled blocker no longer blocks", func(t *testing.T) {
		var next lifecycleTicket
		ts.do(http.MethodGet, l.base+"/next", project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &next)
		if next.ID != waiting {
			t.Errorf("next = %q, want the ticket whose blocker was cancelled", next.Title)
		}
	})

	t.Run("ignite", func(t *testing.T) {
		var out struct {
			Content string `json:"content"`
		}
		ts.do(http.MethodGet, root+"/ignite", project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
		section := func(heading string) string {
			_, rest, found := strings.Cut(out.Content, "\n## "+heading)
			if !found {
				return ""
			}
			body, _, _ := strings.Cut(rest, "\n## ")
			return body
		}
		closed := section("Recently closed")
		if !strings.Contains(closed, "Dropped work [cancelled]") || !strings.Contains(closed, "Finished work") {
			t.Errorf("Recently closed:\n%s", closed)
		}
		if strings.Index(closed, "Dropped work") > strings.Index(closed, "Finished work") {
			t.Errorf("the most recently closed ticket is not first:\n%s", closed)
		}
		if strings.Contains(section("In progress"), "Dropped work") {
			t.Error("a cancelled ticket is listed as in progress")
		}
		if !strings.Contains(section("Ready now"), "Waiting on the dropped work") {
			t.Errorf("the ticket behind a cancelled blocker is not ready:\n%s", out.Content)
		}
		if strings.Contains(out.Content, "\n## Blocked") {
			t.Errorf("a cancelled blocker is still reported as blocking:\n%s", out.Content)
		}
		// Three tickets remain to be done; one is.
		if !strings.Contains(section("Active specs"), "1/3 tickets done") {
			t.Errorf("Active specs:\n%s", section("Active specs"))
		}
	})

	t.Run("analytics", func(t *testing.T) {
		var summary struct {
			Overview struct {
				Open      int `json:"tickets_open"`
				Done      int `json:"tickets_done"`
				Cancelled int `json:"tickets_cancelled"`
				Total     int `json:"tickets_total"`
				ByStatus  []struct {
					Status string `json:"status"`
					Count  int    `json:"count"`
				} `json:"tickets_by_status"`
			} `json:"overview"`
			AgentStats []struct {
				Agent       string  `json:"agent"`
				Total       int     `json:"total"`
				Done        int     `json:"done"`
				SuccessRate float64 `json:"success_rate"`
			} `json:"agents"`
			SpecProgress []struct {
				Total    int     `json:"total"`
				Done     int     `json:"done"`
				Progress float64 `json:"progress"`
			} `json:"spec_progress"`
		}
		resp := ts.do(http.MethodGet, root+"/analytics", project.APIKey, nil).expectStatus(t, http.StatusOK)
		resp.decodeData(t, &summary)

		o := summary.Overview
		if o.Open != 2 || o.Done != 1 || o.Cancelled != 1 || o.Total != 4 {
			t.Errorf("overview: open %d, done %d, cancelled %d, total %d; want 2, 1, 1, 4", o.Open, o.Done, o.Cancelled, o.Total)
		}
		cancelled := 0
		for _, s := range o.ByStatus {
			if s.Status == "cancelled" {
				cancelled = s.Count
			}
		}
		if cancelled != 1 {
			t.Errorf("tickets_by_status reports %d cancelled: %s", cancelled, resp.Body)
		}
		if len(summary.AgentStats) != 1 || summary.AgentStats[0].Total != 1 || summary.AgentStats[0].Done != 1 ||
			summary.AgentStats[0].SuccessRate != 100 {
			t.Errorf("agent stats count the cancelled ticket against the agent: %+v", summary.AgentStats)
		}
		if len(summary.SpecProgress) != 1 || summary.SpecProgress[0].Total != 3 || summary.SpecProgress[0].Done != 1 {
			t.Errorf("spec progress: %+v", summary.SpecProgress)
		}
	})

	t.Run("the CSV export carries the close fields", func(t *testing.T) {
		resp := ts.do(http.MethodGet, root+"/analytics/export", project.APIKey, nil).expectStatus(t, http.StatusOK)
		lines := strings.Split(strings.TrimSpace(string(resp.Body)), "\n")
		if !strings.Contains(lines[0], "completed_at,closed_at,closed_by") {
			t.Fatalf("header = %s", lines[0])
		}
		found := false
		for _, line := range lines[1:] {
			if strings.Contains(line, "Dropped work") {
				found = true
				if !strings.Contains(line, ",cancelled,") || !strings.Contains(line, ",owner,") {
					t.Errorf("row = %s", line)
				}
			}
		}
		if !found {
			t.Error("the cancelled ticket is not in the export")
		}
	})
}
