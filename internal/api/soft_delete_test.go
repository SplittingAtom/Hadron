package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

type deletableTicket struct {
	ID        string     `json:"id"`
	DisplayID string     `json:"display_id"`
	Title     string     `json:"title"`
	Status    string     `json:"status"`
	SpecID    string     `json:"spec_id"`
	ParentID  string     `json:"parent_ticket_id"`
	DeletedAt *time.Time `json:"deleted_at"`
	DeletedBy string     `json:"deleted_by"`
	Links     []struct {
		TicketID string `json:"ticket_id"`
		Deleted  bool   `json:"deleted"`
	} `json:"links"`
}

// softDelete works one project's tickets and specs through deletion.
type softDelete struct {
	ts      *testServer
	project testProject
	root    string
	base    string
}

func newSoftDelete(t *testing.T) *softDelete {
	ts := newTestServer(t)
	project := ts.newProject()
	root := "/api/v1/projects/" + project.Slug
	return &softDelete{ts: ts, project: project, root: root, base: root + "/tickets"}
}

func (s *softDelete) create(t *testing.T, title string, extra map[string]any) deletableTicket {
	t.Helper()
	body := map[string]any{"title": title, "description": "d"}
	for k, v := range extra {
		body[k] = v
	}
	var out deletableTicket
	s.ts.do(http.MethodPost, s.base, s.project.APIKey, body).expectStatus(t, http.StatusCreated).decodeData(t, &out)
	return out
}

func (s *softDelete) get(t *testing.T, id string) deletableTicket {
	t.Helper()
	var out deletableTicket
	s.ts.do(http.MethodGet, s.base+"/"+id, s.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (s *softDelete) delete(t *testing.T, id string) {
	t.Helper()
	s.ts.do(http.MethodDelete, s.base+"/"+id, s.project.APIKey, nil).expectStatus(t, http.StatusNoContent)
}

func (s *softDelete) post(id, action string, body map[string]any) *apiResponse {
	return s.ts.do(http.MethodPost, s.base+"/"+id+"/"+action, s.project.APIKey, body)
}

func (s *softDelete) ready(t *testing.T, id string) {
	t.Helper()
	s.post(id, "transition", map[string]any{"status": "ready"}).expectStatus(t, http.StatusOK)
}

// listed returns the titles a ticket list answers with, and the total it reports.
func (s *softDelete) listed(t *testing.T, path string) (map[string]bool, int) {
	t.Helper()
	var items []deletableTicket
	total := s.ts.do(http.MethodGet, path, s.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items)
	titles := map[string]bool{}
	for _, item := range items {
		titles[item.Title] = true
	}
	return titles, total
}

func (s *softDelete) ignite(t *testing.T) string {
	t.Helper()
	var out struct {
		Content string `json:"content"`
	}
	s.ts.do(http.MethodGet, s.root+"/ignite", s.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out.Content
}

type deleteAnalytics struct {
	Overview struct {
		TicketsOpen     int `json:"tickets_open"`
		TicketsTotal    int `json:"tickets_total"`
		SpecsTotal      int `json:"specs_total"`
		SpecsDraft      int `json:"specs_draft"`
		ActiveAgents    int `json:"active_agents"`
		TicketsByStatus []struct {
			Status string `json:"status"`
			Count  int    `json:"count"`
		} `json:"tickets_by_status"`
		TotalCost float64 `json:"total_cost"`
	} `json:"overview"`
	SpecProgress []struct {
		SpecID string `json:"spec_id"`
		Total  int    `json:"total"`
	} `json:"spec_progress"`
	AgentStats []struct {
		Agent string `json:"agent"`
	} `json:"agent_stats"`
}

func (s *softDelete) analytics(t *testing.T) deleteAnalytics {
	t.Helper()
	var out deleteAnalytics
	s.ts.do(http.MethodGet, s.root+"/analytics", s.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

// TestDeletedTicketIsHidden: a deleted ticket is gone from everything that
// lists, searches, counts or queues tickets, and is still there by id.
func TestDeletedTicketIsHidden(t *testing.T) {
	s := newSoftDelete(t)
	ts, project := s.ts, s.project

	var spec struct {
		ID string `json:"id"`
	}
	ts.do(http.MethodPost, s.root+"/specs", project.APIKey, map[string]any{
		"title": "Spec with tickets", "description": "d", "author": "test",
	}).expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	for _, status := range []string{"review", "approved"} {
		ts.do(http.MethodPost, s.root+"/specs/"+spec.ID+"/transition", project.APIKey,
			map[string]any{"status": status, "approved_by": "test"}).expectStatus(t, http.StatusOK)
	}

	kept := s.create(t, "Kept zebra ticket", map[string]any{"spec_id": spec.ID})
	doomed := s.create(t, "Doomed zebra ticket", map[string]any{"spec_id": spec.ID, "priority": "critical"})
	s.ready(t, kept.ID)
	s.ready(t, doomed.ID)
	// The doomed ticket is held by an agent and has a cost, so that it counts
	// in every figure before it is deleted.
	s.post(doomed.ID, "claim", map[string]any{"agent_id": "doomed-agent"}).expectStatus(t, http.StatusOK)
	s.post(doomed.ID, "cost", map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 2.5}).expectStatus(t, http.StatusOK)

	before := s.analytics(t)
	if before.Overview.TicketsTotal != 2 || before.Overview.ActiveAgents != 1 || before.Overview.TotalCost != 2.5 {
		t.Fatalf("before the delete: total %d, agents %d, cost %v; want 2, 1, 2.5",
			before.Overview.TicketsTotal, before.Overview.ActiveAgents, before.Overview.TotalCost)
	}

	ts.do(http.MethodDelete, s.base+"/"+doomed.DisplayID+"?agent_id=cleaner", project.APIKey, nil).
		expectStatus(t, http.StatusNoContent)

	t.Run("it can be read by id and by display id, and says it is deleted", func(t *testing.T) {
		for _, ref := range []string{doomed.ID, doomed.DisplayID} {
			got := s.get(t, ref)
			if got.DeletedAt == nil || got.DeletedBy != "cleaner" {
				t.Errorf("GET %s: deleted_at = %v, deleted_by = %q; want a time and cleaner", ref, got.DeletedAt, got.DeletedBy)
			}
			if got.DisplayID != doomed.DisplayID || got.Title != doomed.Title || got.Status != "in_progress" {
				t.Errorf("GET %s: the ticket changed: %+v", ref, got)
			}
		}
		if live := s.get(t, kept.ID); live.DeletedAt != nil || live.DeletedBy != "" {
			t.Errorf("a live ticket carries a delete marker: %+v", live)
		}
	})

	t.Run("its log is kept and records the delete", func(t *testing.T) {
		var entries []struct {
			EventType string `json:"event_type"`
			Message   string `json:"message"`
		}
		ts.do(http.MethodGet, s.base+"/"+doomed.ID+"/log", project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeItems(t, &entries)
		found := false
		for _, e := range entries {
			if e.EventType == "deleted" && e.Message == "Deleted by cleaner" {
				found = true
			}
		}
		if !found || len(entries) < 2 {
			t.Errorf("log = %+v, want the earlier entries and a deleted event", entries)
		}
	})

	t.Run("lists leave it out", func(t *testing.T) {
		for _, path := range []string{
			s.base,
			s.base + "?status=in_progress",
			s.base + "?search=zebra",
			s.base + "?search=" + doomed.DisplayID,
			s.base + "?spec_id=" + spec.ID,
			s.base + "?assigned_to=doomed-agent",
		} {
			titles, total := s.listed(t, path)
			if titles[doomed.Title] {
				t.Errorf("GET %s lists the deleted ticket", path)
			}
			if total != len(titles) {
				t.Errorf("GET %s: total = %d for %d items", path, total, len(titles))
			}
		}
		if titles, _ := s.listed(t, s.base); !titles[kept.Title] {
			t.Error("the live ticket is missing from the list")
		}

		var underSpec []deletableTicket
		ts.do(http.MethodGet, s.root+"/specs/"+spec.ID+"/tickets", project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeData(t, &underSpec)
		if len(underSpec) != 1 || underSpec[0].ID != kept.ID {
			t.Errorf("the spec's tickets = %+v, want only the live one", underSpec)
		}
	})

	t.Run("search leaves it out", func(t *testing.T) {
		for _, q := range []string{"zebra", doomed.DisplayID} {
			var out struct {
				Results []deletableTicket `json:"results"`
			}
			ts.do(http.MethodGet, s.base+"/search?q="+q, project.APIKey, nil).
				expectStatus(t, http.StatusOK).decodeData(t, &out)
			for _, r := range out.Results {
				if r.ID == doomed.ID {
					t.Errorf("search for %q found the deleted ticket", q)
				}
			}
		}
	})

	t.Run("analytics and the export leave it out", func(t *testing.T) {
		after := s.analytics(t)
		o := after.Overview
		if o.TicketsTotal != 1 || o.TicketsOpen != 1 || o.ActiveAgents != 0 || o.TotalCost != 0 {
			t.Errorf("overview: total %d, open %d, agents %d, cost %v; want 1, 1, 0, 0",
				o.TicketsTotal, o.TicketsOpen, o.ActiveAgents, o.TotalCost)
		}
		for _, sc := range o.TicketsByStatus {
			if sc.Status == "in_progress" {
				t.Errorf("tickets_by_status still counts %d in_progress", sc.Count)
			}
		}
		if len(after.SpecProgress) != 1 || after.SpecProgress[0].Total != 1 {
			t.Errorf("spec progress = %+v, want one spec with one ticket", after.SpecProgress)
		}
		if len(after.AgentStats) != 0 {
			t.Errorf("agent stats = %+v, want none", after.AgentStats)
		}

		csv := ts.do(http.MethodGet, s.root+"/analytics/export", project.APIKey, nil).expectStatus(t, http.StatusOK)
		if strings.Contains(string(csv.Body), doomed.Title) || !strings.Contains(string(csv.Body), kept.Title) {
			t.Errorf("CSV export should hold the live ticket only:\n%s", csv.Body)
		}
	})

	t.Run("ignite and the activity feed leave it out", func(t *testing.T) {
		if briefing := s.ignite(t); strings.Contains(briefing, doomed.DisplayID) || !strings.Contains(briefing, kept.DisplayID) {
			t.Errorf("ignite should name the live ticket only:\n%s", briefing)
		}

		for _, path := range []string{"/api/v1/activity?projects=" + project.Slug, "/api/v1/activity?limit=200"} {
			feed := ts.do(http.MethodGet, path, project.APIKey, nil).expectStatus(t, http.StatusOK)
			if strings.Contains(string(feed.Body), doomed.ID) {
				t.Errorf("GET %s still shows the deleted ticket", path)
			}
		}
		feed := ts.do(http.MethodGet, "/api/v1/activity?projects="+project.Slug, project.APIKey, nil)
		if !strings.Contains(string(feed.Body), kept.ID) {
			t.Error("the activity feed lost the live ticket")
		}
	})

	t.Run("deleting again changes nothing", func(t *testing.T) {
		first := s.get(t, doomed.ID)
		s.delete(t, doomed.ID)
		again := s.get(t, doomed.ID)
		if !again.DeletedAt.Equal(*first.DeletedAt) || again.DeletedBy != "cleaner" {
			t.Errorf("the second delete rewrote the marker: %v by %q", again.DeletedAt, again.DeletedBy)
		}
	})

	t.Run("an unknown ticket is not found", func(t *testing.T) {
		ts.do(http.MethodDelete, s.base+"/00000000-0000-0000-0000-000000000000", project.APIKey, nil).
			expectStatus(t, http.StatusNotFound)
		ts.do(http.MethodDelete, s.base+"/"+doomed.ID+"?agent_id="+strings.Repeat("a", 256), project.APIKey, nil).
			expectStatus(t, http.StatusBadRequest)
	})
}

// TestDeletedTicketLeavesTheQueue: next does not hand out a deleted ticket.
func TestDeletedTicketLeavesTheQueue(t *testing.T) {
	s := newSoftDelete(t)
	only := s.create(t, "Only ready ticket", nil)
	s.ready(t, only.ID)
	var next deletableTicket
	s.ts.do(http.MethodGet, s.base+"/next", s.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &next)
	if next.ID != only.ID {
		t.Fatalf("next = %s, want %s", next.ID, only.ID)
	}

	s.delete(t, only.ID)
	s.ts.do(http.MethodGet, s.base+"/next", s.project.APIKey, nil).expectStatus(t, http.StatusNotFound)
	if briefing := s.ignite(t); !strings.Contains(briefing, "Nothing is ready") {
		t.Errorf("ignite still offers work:\n%s", briefing)
	}
}

// TestDisplayIDsAreNeverReused: the number of a deleted ticket, even the
// newest one, is not given to the next ticket.
func TestDisplayIDsAreNeverReused(t *testing.T) {
	s := newSoftDelete(t)
	first := s.create(t, "First", nil)
	newest := s.create(t, "Newest", nil)
	code := strings.TrimSuffix(first.DisplayID, "-1")
	if first.DisplayID != code+"-1" || newest.DisplayID != code+"-2" {
		t.Fatalf("display ids = %s, %s; want %s-1 and %s-2", first.DisplayID, newest.DisplayID, code, code)
	}

	s.delete(t, newest.ID)
	if next := s.create(t, "After deleting the newest", nil); next.DisplayID != code+"-3" {
		t.Errorf("display id after deleting %s = %s, want %s-3", newest.DisplayID, next.DisplayID, code)
	}

	// Deleting every ticket does not start the numbers again either.
	for _, ref := range []string{code + "-1", code + "-3"} {
		s.delete(t, ref)
	}
	if next := s.create(t, "After deleting them all", nil); next.DisplayID != code+"-4" {
		t.Errorf("display id after deleting every ticket = %s, want %s-4", next.DisplayID, code)
	}
	// The deleted number still names the deleted ticket.
	if got := s.get(t, newest.DisplayID); got.ID != newest.ID || got.DeletedAt == nil {
		t.Errorf("%s resolves to %+v, want the deleted ticket", newest.DisplayID, got)
	}
}

// TestDeletedTicketRefusesWrites: every call that would change a deleted
// ticket is refused with 409 and a message that says why.
func TestDeletedTicketRefusesWrites(t *testing.T) {
	s := newSoftDelete(t)
	ts, project := s.ts, s.project
	live := s.create(t, "Live", nil)
	linked := s.create(t, "Linked before the delete", nil)
	gone := s.create(t, "Gone", map[string]any{"idempotency_key": "gone-key"})
	s.ready(t, gone.ID)
	s.post(linked.ID, "links", map[string]any{"ticket_id": gone.ID, "link_type": "related"}).expectStatus(t, http.StatusOK)
	s.post(gone.ID, "links", map[string]any{"ticket_id": live.ID, "link_type": "duplicates"}).expectStatus(t, http.StatusOK)
	s.delete(t, gone.ID)

	refused := func(name string, resp *apiResponse) {
		t.Helper()
		if resp.Status != http.StatusConflict || resp.errorCode(t) != "DELETED" {
			t.Errorf("%s: status %d, code %q; want 409 DELETED; body: %s", name, resp.Status, resp.errorCode(t), resp.Body)
			return
		}
		if !strings.Contains(string(resp.Body), gone.DisplayID+" was deleted") {
			t.Errorf("%s: the message does not name the deleted ticket: %s", name, resp.Body)
		}
	}
	refused("patch", ts.do(http.MethodPatch, s.base+"/"+gone.ID, project.APIKey, map[string]any{"title": "Changed"}))
	refused("transition", s.post(gone.ID, "transition", map[string]any{"status": "cancelled", "reason": "r"}))
	refused("claim", s.post(gone.ID, "claim", map[string]any{"agent_id": "a"}))
	refused("complete", s.post(gone.ID, "complete", map[string]any{"summary": "done"}))
	refused("log", s.post(gone.ID, "log", map[string]any{"event_type": "progress", "message": "m"}))
	refused("notes", s.post(gone.ID, "notes", map[string]any{"notes": "n"}))
	refused("criteria", s.post(gone.ID, "criteria/ac-1", map[string]any{"passed": true}))
	refused("cost", s.post(gone.ID, "cost", map[string]any{"tokens_in": 1, "tokens_out": 1, "dollars": 1}))
	refused("link from it", s.post(gone.ID, "links", map[string]any{"ticket_id": live.ID, "link_type": "related"}))
	refused("link to it", s.post(live.ID, "links", map[string]any{"ticket_id": gone.DisplayID, "link_type": "related"}))
	refused("unlink from it", ts.do(http.MethodDelete, s.base+"/"+gone.ID+"/links/duplicates/"+live.ID, project.APIKey, nil))
	refused("child of it", ts.do(http.MethodPost, s.base, project.APIKey,
		map[string]any{"title": "Child", "description": "d", "parent_ticket_id": gone.ID}))
	// The key belongs to the deleted ticket: neither a replay nor a new ticket.
	refused("replay of its idempotency key", ts.do(http.MethodPost, s.base, project.APIKey,
		map[string]any{"title": "Gone", "description": "d", "idempotency_key": "gone-key"}))

	if after := s.get(t, gone.ID); after.Title != "Gone" || after.Status != "ready" {
		t.Errorf("a refused write changed the ticket: %+v", after)
	}

	t.Run("links to it are kept, marked, and can be removed from the live end", func(t *testing.T) {
		got := s.get(t, linked.ID)
		if len(got.Links) != 1 || got.Links[0].TicketID != gone.ID || !got.Links[0].Deleted {
			t.Fatalf("links = %+v, want one link marked deleted", got.Links)
		}
		if back := s.get(t, gone.ID); len(back.Links) != 2 {
			t.Errorf("the deleted ticket shows %d links, want its 2", len(back.Links))
		}
		for _, l := range s.get(t, live.ID).Links {
			if !l.Deleted {
				t.Errorf("link to the deleted ticket is not marked: %+v", l)
			}
		}
		ts.do(http.MethodDelete, s.base+"/"+linked.ID+"/links/related/"+gone.ID, project.APIKey, nil).
			expectStatus(t, http.StatusNoContent)
		if got := s.get(t, linked.ID); len(got.Links) != 0 {
			t.Errorf("links after removal = %+v", got.Links)
		}
	})

	t.Run("a ticket that does not exist is not found", func(t *testing.T) {
		const missing = "00000000-0000-0000-0000-000000000000"
		for action, body := range map[string]map[string]any{
			"log":           {"event_type": "progress", "message": "m"},
			"notes":         {"notes": "n"},
			"criteria/ac-1": {"passed": true},
			"cost":          {"tokens_in": 1, "tokens_out": 1, "dollars": 1},
		} {
			s.post(missing, action, body).expectStatus(t, http.StatusNotFound)
		}
	})
}

// TestDeletedTicketRelations: a deleted blocker stops blocking, as a done or
// cancelled one does, and the children of a deleted ticket are left alone.
func TestDeletedTicketRelations(t *testing.T) {
	s := newSoftDelete(t)
	blocker := s.create(t, "Blocker", nil)
	waiting := s.create(t, "Waiting", map[string]any{"blocked_by": []string{blocker.ID}})
	child := s.create(t, "Child", map[string]any{"parent_ticket_id": blocker.ID})
	s.ready(t, waiting.ID)

	s.post(waiting.ID, "claim", map[string]any{"agent_id": "a"}).expectStatus(t, http.StatusBadRequest)
	s.ts.do(http.MethodGet, s.base+"/next", s.project.APIKey, nil).expectStatus(t, http.StatusNotFound)
	if briefing := s.ignite(t); !strings.Contains(briefing, "blocked by "+blocker.DisplayID) {
		t.Fatalf("ignite does not show the blocked ticket:\n%s", briefing)
	}

	s.delete(t, blocker.ID)

	if briefing := s.ignite(t); strings.Contains(briefing, "## Blocked") || !strings.Contains(briefing, waiting.DisplayID+" [") {
		t.Errorf("ignite should list the ticket as ready and nothing as blocked:\n%s", briefing)
	}
	var next deletableTicket
	s.ts.do(http.MethodGet, s.base+"/next", s.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &next)
	if next.ID != waiting.ID {
		t.Errorf("next = %s, want the ticket whose blocker was deleted", next.ID)
	}
	s.post(waiting.ID, "claim", map[string]any{"agent_id": "a"}).expectStatus(t, http.StatusOK)

	// The dependency itself is kept, and so is the child's parent.
	var dependencies int
	if err := testPool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM ticket_dependencies WHERE blocker_id = $1`, blocker.ID).Scan(&dependencies); err != nil {
		t.Fatal(err)
	}
	if dependencies != 1 {
		t.Errorf("the deleted ticket has %d dependency rows, want 1", dependencies)
	}
	if got := s.get(t, child.ID); got.ParentID != blocker.ID || got.DeletedAt != nil {
		t.Errorf("child = %+v, want it live under its deleted parent", got)
	}
	if titles, _ := s.listed(t, s.base); !titles["Child"] {
		t.Error("the child of a deleted ticket left the list")
	}
}

// TestDeletedSpec: a deleted spec leaves the list and the counts, stays
// readable by id, refuses changes, and keeps its tickets.
func TestDeletedSpec(t *testing.T) {
	s := newSoftDelete(t)
	ts, project := s.ts, s.project
	specs := s.root + "/specs"

	type specView struct {
		ID        string     `json:"id"`
		Title     string     `json:"title"`
		Status    string     `json:"status"`
		DeletedAt *time.Time `json:"deleted_at"`
		DeletedBy string     `json:"deleted_by"`
	}
	newSpec := func(title string) specView {
		t.Helper()
		var out specView
		ts.do(http.MethodPost, specs, project.APIKey, map[string]any{"title": title, "description": "d", "author": "test"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &out)
		return out
	}
	kept := newSpec("Kept spec")
	gone := newSpec("Gone spec")
	under := s.create(t, "Ticket under the spec", map[string]any{"spec_id": gone.ID})

	ts.do(http.MethodDelete, specs+"/"+gone.ID, project.APIKey, nil).expectStatus(t, http.StatusNoContent)

	var got specView
	ts.do(http.MethodGet, specs+"/"+gone.ID, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &got)
	if got.DeletedAt == nil || got.DeletedBy != "default" || got.Title != "Gone spec" {
		t.Errorf("deleted spec by id = %+v, want it marked as deleted by the key, named default", got)
	}
	var live specView
	ts.do(http.MethodGet, specs+"/"+kept.ID, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &live)
	if live.DeletedAt != nil {
		t.Errorf("a live spec carries a delete marker: %+v", live)
	}

	for _, path := range []string{specs, specs + "?status=draft"} {
		var listed []specView
		total := ts.do(http.MethodGet, path, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &listed)
		if total != 1 || len(listed) != 1 || listed[0].ID != kept.ID {
			t.Errorf("GET %s = %+v (total %d), want only the live spec", path, listed, total)
		}
	}
	if o := s.analytics(t).Overview; o.SpecsTotal != 1 || o.SpecsDraft != 1 {
		t.Errorf("analytics counts %d specs, %d draft; want 1 and 1", o.SpecsTotal, o.SpecsDraft)
	}

	for name, resp := range map[string]*apiResponse{
		"patch":      ts.do(http.MethodPatch, specs+"/"+gone.ID, project.APIKey, map[string]any{"title": "Changed"}),
		"transition": ts.do(http.MethodPost, specs+"/"+gone.ID+"/transition", project.APIKey, map[string]any{"status": "review"}),
	} {
		if resp.Status != http.StatusConflict || resp.errorCode(t) != "DELETED" {
			t.Errorf("%s of a deleted spec: status %d, code %q; want 409 DELETED", name, resp.Status, resp.errorCode(t))
		}
	}
	ts.do(http.MethodPatch, specs+"/"+kept.ID, project.APIKey, map[string]any{"title": "Kept spec, edited"}).
		expectStatus(t, http.StatusOK)

	// Its tickets stay live and stay under it; no new ticket joins it.
	if ticket := s.get(t, under.ID); ticket.SpecID != gone.ID || ticket.DeletedAt != nil {
		t.Errorf("ticket under the deleted spec = %+v, want it live with its spec_id", ticket)
	}
	if titles, _ := s.listed(t, s.base); !titles[under.Title] {
		t.Error("the ticket under a deleted spec left the list")
	}
	var underSpec []deletableTicket
	ts.do(http.MethodGet, specs+"/"+gone.ID+"/tickets", project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &underSpec)
	if len(underSpec) != 1 {
		t.Errorf("the deleted spec lists %d tickets, want 1", len(underSpec))
	}
	added := ts.do(http.MethodPost, s.base, project.APIKey, map[string]any{"title": "Late", "description": "d", "spec_id": gone.ID})
	if added.Status != http.StatusBadRequest || !strings.Contains(string(added.Body), "deleted spec") {
		t.Errorf("a ticket added to a deleted spec: status %d, body %s", added.Status, added.Body)
	}

	// Deleting again changes nothing; an unknown spec is not found.
	ts.do(http.MethodDelete, specs+"/"+gone.ID+"?agent_id=someone-else", project.APIKey, nil).expectStatus(t, http.StatusNoContent)
	var again specView
	ts.do(http.MethodGet, specs+"/"+gone.ID, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &again)
	if !again.DeletedAt.Equal(*got.DeletedAt) || again.DeletedBy != "default" {
		t.Errorf("the second delete rewrote the marker: %+v", again)
	}
	ts.do(http.MethodDelete, specs+"/00000000-0000-0000-0000-000000000000", project.APIKey, nil).expectStatus(t, http.StatusNotFound)
	ts.do(http.MethodDelete, specs+"/"+kept.ID+"?agent_id="+strings.Repeat("a", 256), project.APIKey, nil).
		expectStatus(t, http.StatusBadRequest)
}

// TestProjectDeleteIsStillPermanent: deleting a project removes its rows,
// soft-deleted ones included.
func TestProjectDeleteIsStillPermanent(t *testing.T) {
	s := newSoftDelete(t)
	ctx := context.Background()
	ticket := s.create(t, "Soft-deleted first", nil)
	s.create(t, "Live", nil)
	s.delete(t, ticket.ID)

	count := func() (n int) {
		t.Helper()
		if err := testPool.QueryRow(ctx, `SELECT COUNT(*) FROM tickets WHERE project_id = $1`, s.project.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(); n != 2 {
		t.Fatalf("the project holds %d ticket rows after a soft delete, want 2", n)
	}
	s.ts.do(http.MethodDelete, s.root, s.project.APIKey, nil).expectStatus(t, http.StatusNoContent)
	if n := count(); n != 0 {
		t.Errorf("%d ticket rows are left after the project was deleted", n)
	}
}
