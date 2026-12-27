package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestPatchTicketSubProject covers moving a ticket between sub-projects, and
// out of its sub-project, with PATCH /tickets/{id}.
func TestPatchTicketSubProject(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	root := "/api/v1/projects/" + project.Slug
	tickets := root + "/tickets"

	newSubProject := func(slug string) string {
		t.Helper()
		var out struct {
			ID string `json:"id"`
		}
		ts.do(http.MethodPost, root+"/sub-projects", project.APIKey, map[string]any{"name": slug, "slug": slug}).
			expectStatus(t, http.StatusCreated).decodeData(t, &out)
		return out.ID
	}
	type ticketView struct {
		ID           string  `json:"id"`
		Title        string  `json:"title"`
		SubProjectID *string `json:"sub_project_id"`
		SpecID       *string `json:"spec_id"`
	}
	newTicket := func(body map[string]any) ticketView {
		t.Helper()
		body["title"], body["description"] = "Movable", "d"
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
	subProjectOf := func(v ticketView) string {
		if v.SubProjectID == nil {
			return ""
		}
		return *v.SubProjectID
	}

	web := newSubProject("web")
	api := newSubProject("api")

	t.Run("null takes the ticket out of its sub-project", func(t *testing.T) {
		ticket := newTicket(map[string]any{"sub_project_id": web})
		if got := subProjectOf(ticket); got != web {
			t.Fatalf("created with sub_project_id %q, want %q", got, web)
		}

		var patched ticketView
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"sub_project_id": nil}).
			expectStatus(t, http.StatusOK).decodeData(t, &patched)
		if patched.SubProjectID != nil {
			t.Errorf("PATCH answered sub_project_id %q, want none", *patched.SubProjectID)
		}
		if got := get(ticket.ID); got.SubProjectID != nil {
			t.Errorf("sub_project_id after the PATCH = %q, want none", *got.SubProjectID)
		}

		var listed []ticketView
		ts.do(http.MethodGet, tickets+"?sub_project_id="+web, project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeItems(t, &listed)
		for _, item := range listed {
			if item.ID == ticket.ID {
				t.Errorf("the ticket is still listed under the sub-project it left")
			}
		}

		// Null again has nothing to do and is accepted.
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"sub_project_id": nil}).
			expectStatus(t, http.StatusOK)
	})

	t.Run("leaving the field out keeps the sub-project", func(t *testing.T) {
		ticket := newTicket(map[string]any{"sub_project_id": web})
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"title": "Renamed"}).
			expectStatus(t, http.StatusOK)
		if got := get(ticket.ID); subProjectOf(got) != web || got.Title != "Renamed" {
			t.Errorf("after a title change the ticket is %+v, want the title changed and the sub-project kept", got)
		}
	})

	t.Run("a UUID moves the ticket to that sub-project", func(t *testing.T) {
		ticket := newTicket(map[string]any{"sub_project_id": web})
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"sub_project_id": api}).
			expectStatus(t, http.StatusOK)
		if got := subProjectOf(get(ticket.ID)); got != api {
			t.Errorf("sub_project_id = %q, want %q", got, api)
		}
	})

	t.Run("clearing the sub-project leaves the spec alone, and the other way round", func(t *testing.T) {
		var spec struct {
			ID string `json:"id"`
		}
		ts.do(http.MethodPost, root+"/specs", project.APIKey,
			map[string]any{"title": "Spec", "description": "d", "author": "test"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &spec)

		ticket := newTicket(map[string]any{"sub_project_id": web, "spec_id": spec.ID})
		ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey, map[string]any{"sub_project_id": nil}).
			expectStatus(t, http.StatusOK)
		if got := get(ticket.ID); got.SubProjectID != nil || got.SpecID == nil || *got.SpecID != spec.ID {
			t.Errorf("after clearing the sub-project the ticket is %+v, want no sub-project and the spec kept", got)
		}

		other := newTicket(map[string]any{"sub_project_id": web, "spec_id": spec.ID})
		ts.do(http.MethodPatch, tickets+"/"+other.ID, project.APIKey, map[string]any{"spec_id": nil}).
			expectStatus(t, http.StatusOK)
		if got := get(other.ID); got.SpecID != nil || subProjectOf(got) != web {
			t.Errorf("after clearing the spec the ticket is %+v, want no spec and the sub-project kept", got)
		}
	})

	t.Run("a value that is not a UUID is refused and says null is accepted", func(t *testing.T) {
		ticket := newTicket(map[string]any{"sub_project_id": web})
		for _, value := range []any{"", "web", 7} {
			resp := ts.do(http.MethodPatch, tickets+"/"+ticket.ID, project.APIKey,
				map[string]any{"sub_project_id": value, "title": "Must not be saved"}).
				expectStatus(t, http.StatusBadRequest)
			want := "sub_project_id: expected the UUID of a sub-project, or null to take the ticket out of its sub-project"
			if !strings.Contains(string(resp.Body), want) {
				t.Errorf("error for %v does not say %q; body: %s", value, want, resp.Body)
			}
		}
		if got := get(ticket.ID); subProjectOf(got) != web || got.Title != "Movable" {
			t.Errorf("a refused PATCH changed the ticket: %+v", got)
		}
	})
}
