package api_test

import (
	"net/http"
	"testing"
)

// TestTicketCRUD covers the core ticket surface agents drive.
func TestTicketCRUD(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug + "/tickets"

	t.Run("create requires a title", func(t *testing.T) {
		ts.do(http.MethodPost, base, project.APIKey, map[string]any{
			"description": "no title supplied",
		}).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("create refuses a blank title", func(t *testing.T) {
		ts.do(http.MethodPost, base, project.APIKey, map[string]any{
			"title": " \t\n", "description": "the title is only spaces",
		}).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("create requires a description", func(t *testing.T) {
		ts.do(http.MethodPost, base, project.APIKey, map[string]any{
			"title": "no description supplied",
		}).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("create then fetch round-trips", func(t *testing.T) {
		id := ts.newTicket(project, "Round-trip ticket")

		resp := ts.do(http.MethodGet, base+"/"+id, project.APIKey, nil).
			expectStatus(t, http.StatusOK)

		var fetched struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Status   string `json:"status"`
			Priority string `json:"priority"`
			Type     string `json:"ticket_type"`
		}
		resp.decodeData(t, &fetched)

		if fetched.ID != id {
			t.Errorf("id = %q, want %q", fetched.ID, id)
		}
		if fetched.Title != "Round-trip ticket" {
			t.Errorf("title = %q, want %q", fetched.Title, "Round-trip ticket")
		}
		if fetched.Status != "backlog" {
			t.Errorf("status = %q, want backlog", fetched.Status)
		}
		if fetched.Priority != "medium" {
			t.Errorf("priority = %q, want the medium default", fetched.Priority)
		}
		if fetched.Type != "feature" {
			t.Errorf("ticket_type = %q, want the feature default", fetched.Type)
		}
	})

	t.Run("patch updates fields", func(t *testing.T) {
		id := ts.newTicket(project, "Before patch")

		ts.do(http.MethodPatch, base+"/"+id, project.APIKey, map[string]any{
			"title":    "After patch",
			"priority": "high",
		}).expectStatus(t, http.StatusOK)

		resp := ts.do(http.MethodGet, base+"/"+id, project.APIKey, nil).
			expectStatus(t, http.StatusOK)

		var fetched struct {
			Title    string `json:"title"`
			Priority string `json:"priority"`
		}
		resp.decodeData(t, &fetched)

		if fetched.Title != "After patch" {
			t.Errorf("title = %q, want %q", fetched.Title, "After patch")
		}
		if fetched.Priority != "high" {
			t.Errorf("priority = %q, want high", fetched.Priority)
		}
	})

	t.Run("patch refuses an empty or blank title and changes nothing", func(t *testing.T) {
		id := ts.newTicket(project, "Keeps its title")
		type stored struct {
			Title     string `json:"title"`
			Priority  string `json:"priority"`
			UpdatedAt string `json:"updated_at"`
		}
		read := func() (out stored) {
			ts.do(http.MethodGet, base+"/"+id, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
			return out
		}
		before := read()

		for _, title := range []string{"", "   ", "\t\n"} {
			resp := ts.do(http.MethodPatch, base+"/"+id, project.APIKey, map[string]any{
				"title": title, "priority": "high",
			}).expectStatus(t, http.StatusBadRequest)
			if code := resp.errorCode(t); code != "BAD_REQUEST" {
				t.Errorf("title %q: code %s, want BAD_REQUEST", title, code)
			}
			if msg := resp.errorMessage(t); msg != "title: cannot be empty; leave it out to keep it" {
				t.Errorf("title %q: message %q does not name the field", title, msg)
			}
		}
		if after := read(); after != before {
			t.Errorf("refused patches changed the ticket: %+v, was %+v", after, before)
		}

		// Leaving the title out, or sending null, keeps it.
		for _, body := range []map[string]any{{"priority": "low"}, {"title": nil, "priority": "low"}} {
			ts.do(http.MethodPatch, base+"/"+id, project.APIKey, body).expectStatus(t, http.StatusOK)
		}
		if after := read(); after.Title != before.Title || after.Priority != "low" {
			t.Errorf("stored %+v, want the title kept and priority low", after)
		}
	})

	t.Run("delete hides the ticket and keeps it readable by id", func(t *testing.T) {
		id := ts.newTicket(project, "Doomed ticket")

		ts.do(http.MethodDelete, base+"/"+id, project.APIKey, nil).
			expectStatus(t, http.StatusNoContent)
		var fetched struct {
			DeletedAt *string `json:"deleted_at"`
		}
		ts.do(http.MethodGet, base+"/"+id, project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeData(t, &fetched)
		if fetched.DeletedAt == nil {
			t.Error("a deleted ticket read by id does not say it is deleted")
		}
	})

	t.Run("unknown ticket is not found", func(t *testing.T) {
		ts.do(http.MethodGet, base+"/00000000-0000-0000-0000-000000000000", project.APIKey, nil).
			expectStatus(t, http.StatusNotFound)
	})
}

// TestTicketIdempotency covers the guarantee agents rely on when retrying a
// create: the same key never yields a second ticket.
func TestTicketIdempotency(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug + "/tickets"

	body := map[string]any{
		"title":           "Idempotent ticket",
		"description":     "submitted twice with one key",
		"idempotency_key": unique("idem"),
	}

	first := ts.do(http.MethodPost, base, project.APIKey, body).
		expectStatus(t, http.StatusCreated)
	second := ts.do(http.MethodPost, base, project.APIKey, body).
		expectStatus(t, http.StatusOK)

	var created, replayed struct {
		ID string `json:"id"`
	}
	first.decodeData(t, &created)
	second.decodeData(t, &replayed)

	if created.ID != replayed.ID {
		t.Fatalf("replay produced a different ticket: %q then %q", created.ID, replayed.ID)
	}
}
