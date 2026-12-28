package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestPatchTicketSpec covers moving a ticket from one spec to another with
// PATCH /tickets/{id}.
func TestPatchTicketSpec(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	root := "/api/v1/projects/" + project.Slug
	tickets := root + "/tickets"

	newSpec := func(p testProject, title string) string {
		t.Helper()
		var out struct {
			ID string `json:"id"`
		}
		ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/specs", p.APIKey,
			map[string]any{"title": title, "description": "d", "author": "test"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &out)
		return out.ID
	}
	type ticketView struct {
		ID        string  `json:"id"`
		DisplayID string  `json:"display_id"`
		Title     string  `json:"title"`
		SpecID    *string `json:"spec_id"`
	}
	newTicket := func(specID string) ticketView {
		t.Helper()
		body := map[string]any{"title": "Movable", "description": "d"}
		if specID != "" {
			body["spec_id"] = specID
		}
		var out ticketView
		ts.do(http.MethodPost, tickets, project.APIKey, body).expectStatus(t, http.StatusCreated).decodeData(t, &out)
		return out
	}
	get := func(id string) ticketView {
		t.Helper()
		var out ticketView
		ts.do(http.MethodGet, tickets+"/"+id, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
		return out
	}
	specOf := func(v ticketView) string {
		if v.SpecID == nil {
			return ""
		}
		return *v.SpecID
	}
	type logEntry struct {
		EventType string            `json:"event_type"`
		Message   string            `json:"message"`
		Metadata  map[string]string `json:"metadata"`
	}
	// specChanges returns the log entries that record a change of spec,
	// newest first.
	specChanges := func(id string) []logEntry {
		t.Helper()
		var entries []logEntry
		ts.do(http.MethodGet, tickets+"/"+id+"/log", project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
		var out []logEntry
		for _, e := range entries {
			if e.Metadata["change"] == "spec" {
				out = append(out, e)
			}
		}
		return out
	}
	listedUnder := func(specID string) map[string]bool {
		t.Helper()
		var items []ticketView
		ts.do(http.MethodGet, tickets+"?spec_id="+specID, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items)
		ids := map[string]bool{}
		for _, item := range items {
			ids[item.ID] = true
		}
		return ids
	}

	old := newSpec(project, "Old spec")
	next := newSpec(project, "New spec")

	t.Run("moves a ticket to another spec and logs it", func(t *testing.T) {
		ticket := newTicket(old)

		var patched ticketView
		ts.do(http.MethodPatch, tickets+"/"+ticket.DisplayID, project.APIKey, map[string]any{"spec_id": next}).
			expectStatus(t, http.StatusOK).decodeData(t, &patched)
		if specOf(patched) != next {
			t.Errorf("PATCH answered spec_id %q, want %q", specOf(patched), next)
		}
		if got := specOf(get(ticket.ID)); got != next {
			t.Errorf("spec_id after the move = %q, want %q", got, next)
		}
		if listedUnder(old)[ticket.ID] || !listedUnder(next)[ticket.ID] {
			t.Errorf("the ticket is not listed under its new spec only")
		}

		changes := specChanges(ticket.ID)
		if len(changes) != 1 {
			t.Fatalf("log holds %d spec changes, want 1: %+v", len(changes), changes)
		}
		c := changes[0]
		if c.Metadata["from_spec_id"] != old || c.Metadata["to_spec_id"] != next {
			t.Errorf("log metadata = %v, want from %s to %s", c.Metadata, old, next)
		}
		for _, want := range []string{"Old spec", "New spec", old, next} {
			if !strings.Contains(c.Message, want) {
				t.Errorf("log message %q does not name %q", c.Message, want)
			}
		}
	})

	t.Run("changes nothing else, and other fields nothing about the spec", func(t *testing.T) {
		ticket := newTicket(old)
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"title": "Renamed"}).
			expectStatus(t, http.StatusOK)
		if got := get(ticket.ID); specOf(got) != old || got.Title != "Renamed" {
			t.Errorf("after a title change the ticket is %+v, want the title changed and the spec kept", got)
		}
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"spec_id": next}).
			expectStatus(t, http.StatusOK)
		if got := get(ticket.ID); got.Title != "Renamed" {
			t.Errorf("title after a move = %q, want it kept", got.Title)
		}
	})

	t.Run("the same spec again is accepted and not logged", func(t *testing.T) {
		ticket := newTicket(old)
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"spec_id": old}).
			expectStatus(t, http.StatusOK)
		if changes := specChanges(ticket.ID); len(changes) != 0 {
			t.Errorf("an unchanged spec was logged: %+v", changes)
		}
	})

	t.Run("a ticket without a spec gets one", func(t *testing.T) {
		ticket := newTicket("")
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"spec_id": next}).
			expectStatus(t, http.StatusOK)
		if got := specOf(get(ticket.ID)); got != next {
			t.Errorf("spec_id = %q, want %q", got, next)
		}
		changes := specChanges(ticket.ID)
		if len(changes) != 1 || changes[0].Metadata["from_spec_id"] != "" || !strings.Contains(changes[0].Message, "from no spec") {
			t.Errorf("log = %+v, want one change from no spec", changes)
		}
	})

	t.Run("null takes the ticket out of its spec", func(t *testing.T) {
		ticket := newTicket(old)
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"spec_id": nil}).
			expectStatus(t, http.StatusOK)
		if got := get(ticket.ID); got.SpecID != nil {
			t.Errorf("spec_id = %q, want none", *got.SpecID)
		}
		changes := specChanges(ticket.ID)
		if len(changes) != 1 || changes[0].Metadata["from_spec_id"] != old || changes[0].Metadata["to_spec_id"] != "" {
			t.Errorf("log = %+v, want one change from %s to no spec", changes, old)
		}
		// Null again has nothing to do.
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"spec_id": nil}).
			expectStatus(t, http.StatusOK)
		if again := specChanges(ticket.ID); len(again) != 1 {
			t.Errorf("detaching a ticket with no spec was logged: %+v", again)
		}
	})

	t.Run("refuses a spec that cannot take the ticket", func(t *testing.T) {
		other := ts.newProject()
		foreign := newSpec(other, "Spec of another project")
		deleted := newSpec(project, "Deleted spec")
		ts.do(http.MethodDelete, root+"/specs/"+deleted, project.APIKey, nil).expectStatus(t, http.StatusNoContent)

		cases := []struct {
			name   string
			specID any
			want   string
		}{
			{"a spec of another project", foreign, "spec_id: no spec " + foreign + " in this project"},
			{"an unknown spec", "00000000-0000-4000-8000-000000000001", "spec_id: no spec 00000000-0000-4000-8000-000000000001 in this project"},
			{"a deleted spec", deleted, "spec_id: spec " + deleted + " was deleted"},
			{"text that is not a UUID", "the-v0.2-spec", `spec_id: expected a spec's display id`},
			{"an empty string", "", `spec_id: expected a spec's display id`},
			{"a number", 7, `spec_id: expected the display id (HDN-S3) or UUID of a spec`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ticket := newTicket(old)
				resp := ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey,
					map[string]any{"spec_id": tc.specID, "title": "Must not be saved"}).
					expectStatus(t, http.StatusBadRequest)
				if code := resp.errorCode(t); code != "BAD_REQUEST" {
					t.Errorf("error code = %q, want BAD_REQUEST", code)
				}
				if !strings.Contains(string(resp.Body), tc.want) {
					t.Errorf("error does not say %q; body: %s", tc.want, resp.Body)
				}
				if got := get(ticket.ID); specOf(got) != old || got.Title != "Movable" {
					t.Errorf("a refused PATCH changed the ticket: %+v", got)
				}
				if changes := specChanges(ticket.ID); len(changes) != 0 {
					t.Errorf("a refused PATCH was logged: %+v", changes)
				}
			})
		}
	})

	t.Run("a ticket under a deleted spec can be moved out of it", func(t *testing.T) {
		gone := newSpec(project, "Superseded spec")
		ticket := newTicket(gone)
		ts.do(http.MethodDelete, root+"/specs/"+gone, project.APIKey, nil).expectStatus(t, http.StatusNoContent)

		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"spec_id": next}).
			expectStatus(t, http.StatusOK)
		if got := specOf(get(ticket.ID)); got != next {
			t.Errorf("spec_id = %q, want %q", got, next)
		}
	})

	t.Run("a deleted ticket is not moved", func(t *testing.T) {
		ticket := newTicket(old)
		ts.do(http.MethodDelete, tickets+"/"+ticket.ID, project.APIKey, nil).expectStatus(t, http.StatusNoContent)
		resp := ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"spec_id": next}).
			expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "DELETED" {
			t.Errorf("error code = %q, want DELETED", code)
		}
	})
}
