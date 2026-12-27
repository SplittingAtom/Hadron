package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type ticketRef struct {
	DisplayID string `json:"display_id"`
	TicketID  string `json:"ticket_id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Deleted   bool   `json:"deleted"`
}

type refTicket struct {
	ID          string      `json:"id"`
	DisplayID   string      `json:"display_id"`
	Description string      `json:"description"`
	AgentNotes  string      `json:"agent_notes"`
	References  []ticketRef `json:"references"`
}

type refLogEntry struct {
	Message    string      `json:"message"`
	References []ticketRef `json:"references"`
}

func refIDs(refs []ticketRef) string {
	ids := make([]string, len(refs))
	for i, r := range refs {
		ids[i] = r.DisplayID
	}
	return strings.Join(ids, " ")
}

// refFixture is a project with tickets to refer to, and one more project
// whose ticket must stay out of reach.
type refFixture struct {
	ts      *testServer
	project testProject
	base    string
}

func (f *refFixture) create(t *testing.T, p testProject, title, description string) refTicket {
	t.Helper()
	var out refTicket
	f.ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/tickets", p.APIKey, map[string]any{
		"title": title, "description": description,
	}).expectStatus(t, http.StatusCreated).decodeData(t, &out)
	return out
}

func (f *refFixture) get(t *testing.T, id string) refTicket {
	t.Helper()
	var out refTicket
	f.ts.do(http.MethodGet, f.base+"/"+id, f.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

// A7: a display id written in a ticket's text comes back as a reference to
// the ticket it names; a name with no ticket behind it does not.
func TestTicketReferences(t *testing.T) {
	ts := newTestServer(t)
	f := &refFixture{ts: ts, project: ts.newProject()}
	f.base = "/api/v1/projects/" + f.project.Slug + "/tickets"

	first := f.create(t, f.project, "The first target", "plain")
	second := f.create(t, f.project, "The second target", "plain")
	gone := f.create(t, f.project, "A deleted target", "plain")
	ts.do(http.MethodDelete, f.base+"/"+gone.ID, f.project.APIKey, nil).expectStatus(t, http.StatusNoContent)

	other := ts.newProject()
	foreign := f.create(t, other, "Another project's ticket", "plain")

	code := strings.SplitN(first.DisplayID, "-", 2)[0]
	missing := code + "-99999"

	t.Run("a ticket with no reference has no references field", func(t *testing.T) {
		raw := ts.do(http.MethodGet, f.base+"/"+first.ID, f.project.APIKey, nil).expectStatus(t, http.StatusOK)
		if strings.Contains(string(raw.Body), `"references"`) {
			t.Errorf("unexpected references: %s", raw.Body)
		}
	})

	description := fmt.Sprintf("Follows %s and %s; see also %s, %s and %s. Not %s9x or x%s. %s again.",
		second.DisplayID, first.DisplayID, missing, foreign.DisplayID, gone.DisplayID,
		first.DisplayID, first.DisplayID, second.DisplayID)
	source := f.create(t, f.project, "The source", description)

	t.Run("the description's references resolve, in the order written", func(t *testing.T) {
		got := f.get(t, source.ID)
		want := second.DisplayID + " " + first.DisplayID + " " + gone.DisplayID
		if refIDs(got.References) != want {
			t.Fatalf("references = %q, want %q", refIDs(got.References), want)
		}
		r := got.References[0]
		if r.TicketID != second.ID || r.Title != "The second target" || r.Status != "backlog" || r.Deleted {
			t.Errorf("reference = %+v, want the second target, in backlog, not deleted", r)
		}
		if d := got.References[2]; d.TicketID != gone.ID || !d.Deleted {
			t.Errorf("reference to the deleted ticket = %+v, want it marked deleted", d)
		}
		if got.Description != description {
			t.Errorf("the description was changed: %q", got.Description)
		}
	})

	t.Run("a missing ticket and another project's ticket are left as text", func(t *testing.T) {
		for _, r := range f.get(t, source.ID).References {
			if r.DisplayID == missing || r.DisplayID == foreign.DisplayID {
				t.Errorf("%s was resolved: %+v", r.DisplayID, r)
			}
		}
	})

	t.Run("read by display id, with notes and evidence scanned too", func(t *testing.T) {
		id := f.create(t, f.project, "Worked on", "No reference here.").ID
		ts.do(http.MethodPost, f.base+"/"+id+"/transition", f.project.APIKey, map[string]any{"status": "ready"}).
			expectStatus(t, http.StatusOK)
		ts.do(http.MethodPost, f.base+"/"+id+"/claim", f.project.APIKey, map[string]any{"agent_id": "a", "agent_provider": "test"}).
			expectStatus(t, http.StatusOK)
		ts.do(http.MethodPost, f.base+"/"+id+"/notes", f.project.APIKey, map[string]any{"notes": "Blocked on " + first.DisplayID}).
			expectStatus(t, http.StatusOK)
		ts.do(http.MethodPost, f.base+"/"+id+"/complete", f.project.APIKey, map[string]any{
			"summary": "Done as in " + second.DisplayID, "verification": "Same check as " + first.DisplayID + " and " + source.DisplayID,
		}).expectStatus(t, http.StatusOK)

		worked := f.get(t, id)
		got := f.get(t, worked.DisplayID)
		want := first.DisplayID + " " + second.DisplayID + " " + source.DisplayID
		if refIDs(got.References) != want {
			t.Errorf("references = %q, want %q", refIDs(got.References), want)
		}
	})

	t.Run("a ticket that names itself gets a reference to itself", func(t *testing.T) {
		self := f.create(t, f.project, "Self", "plain")
		ts.do(http.MethodPatch, f.base+"/"+self.ID, f.project.APIKey, map[string]any{"description": "I am " + self.DisplayID}).
			expectStatus(t, http.StatusOK)
		got := f.get(t, self.ID)
		if len(got.References) != 1 || got.References[0].TicketID != self.ID {
			t.Errorf("references = %+v, want the ticket itself", got.References)
		}
	})

	t.Run("the list does not carry references", func(t *testing.T) {
		raw := ts.do(http.MethodGet, f.base+"?per_page=100", f.project.APIKey, nil).expectStatus(t, http.StatusOK)
		if strings.Contains(string(raw.Body), `"references"`) {
			t.Errorf("the list carries references")
		}
	})

	t.Run("log messages carry their own references", func(t *testing.T) {
		logPath := f.base + "/" + source.ID + "/log"
		for _, msg := range []string{
			"Same cause as " + first.DisplayID + " and " + missing,
			"nothing named",
			"See " + second.DisplayID + ", " + gone.DisplayID + " and " + foreign.DisplayID,
		} {
			ts.do(http.MethodPost, logPath, f.project.APIKey, map[string]any{"event_type": "progress", "message": msg}).
				expectStatus(t, http.StatusCreated)
		}
		var entries []refLogEntry
		ts.do(http.MethodGet, logPath, f.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)

		want := map[string]string{
			"Same cause as " + first.DisplayID + " and " + missing: first.DisplayID,
			"nothing named": "",
			"See " + second.DisplayID + ", " + gone.DisplayID + " and " + foreign.DisplayID: second.DisplayID + " " + gone.DisplayID,
		}
		seen := 0
		for _, e := range entries {
			w, ok := want[e.Message]
			if !ok {
				continue
			}
			seen++
			if refIDs(e.References) != w {
				t.Errorf("entry %q: references = %q, want %q", e.Message, refIDs(e.References), w)
			}
			for _, r := range e.References {
				if r.DisplayID == gone.DisplayID && !r.Deleted {
					t.Errorf("entry %q: the deleted ticket is not marked deleted", e.Message)
				}
				if r.DisplayID == first.DisplayID && (r.TicketID != first.ID || r.Title != "The first target") {
					t.Errorf("entry %q: reference = %+v, want the first target", e.Message, r)
				}
			}
		}
		if seen != len(want) {
			t.Errorf("found %d of the %d entries written", seen, len(want))
		}
	})

	t.Run("the other project resolves its own ticket only", func(t *testing.T) {
		otherBase := "/api/v1/projects/" + other.Slug + "/tickets"
		src := f.create(t, other, "Other source", "Names "+foreign.DisplayID+" and "+first.DisplayID)
		var got refTicket
		ts.do(http.MethodGet, otherBase+"/"+src.ID, other.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if refIDs(got.References) != foreign.DisplayID {
			t.Errorf("references = %q, want %q only", refIDs(got.References), foreign.DisplayID)
		}
	})
}
