package api_test

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
)

// The ticket fields review_status, tests_passed and git_issue_url were removed
// in v0.2 (F7). No response carries them, the CSV export has no such column,
// and a request that still sends one is refused: they are unknown fields (A1).
func TestRemovedTicketFields(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug
	removed := []string{"review_status", "tests_passed", "git_issue_url"}

	absent := func(t *testing.T, what string, body []byte) {
		t.Helper()
		for _, field := range removed {
			if strings.Contains(string(body), `"`+field+`"`) {
				t.Errorf("%s carries %s: %s", what, field, body)
			}
		}
	}

	// A client written for v0.1 still sends the fields. Each is refused as
	// any unknown field is, and nothing is written.
	for field, value := range map[string]any{
		"git_issue_url": "https://example.com/issues/1", "review_status": "approved", "tests_passed": true,
	} {
		resp := ts.do(http.MethodPost, base+"/tickets", project.APIKey, map[string]any{
			"title": "Sent with a removed field", "description": "d", field: value,
		}).expectStatus(t, http.StatusBadRequest)
		if msg := resp.errorMessage(t); !strings.HasPrefix(msg, field+": unknown field; accepted fields are ") {
			t.Errorf("create with %s: message = %q", field, msg)
		}
	}

	created := ts.do(http.MethodPost, base+"/tickets", project.APIKey, map[string]any{
		"title": "Sent without the removed fields", "description": "d",
	}).expectStatus(t, http.StatusCreated)
	absent(t, "create", created.Body)
	var ticket struct {
		ID string `json:"id"`
	}
	created.decodeData(t, &ticket)
	one := base + "/tickets/" + ticket.ID

	ts.do(http.MethodPatch, one, project.APIKey, map[string]any{
		"title":         "Not applied",
		"git_issue_url": "https://example.com/issues/2",
	}).expectStatus(t, http.StatusBadRequest)
	updated := ts.do(http.MethodPatch, one, project.APIKey, map[string]any{
		"title": "Sent with removed fields, edited",
	}).expectStatus(t, http.StatusOK)
	absent(t, "update", updated.Body)
	var after struct {
		Title string `json:"title"`
	}
	updated.decodeData(t, &after)
	if after.Title != "Sent with removed fields, edited" {
		t.Errorf("title = %q: the refused update was applied", after.Title)
	}

	absent(t, "get", ts.do(http.MethodGet, one, project.APIKey, nil).expectStatus(t, http.StatusOK).Body)
	absent(t, "list", ts.do(http.MethodGet, base+"/tickets", project.APIKey, nil).expectStatus(t, http.StatusOK).Body)
	absent(t, "search", ts.do(http.MethodGet, base+"/tickets/search?q=removed+fields", project.APIKey, nil).expectStatus(t, http.StatusOK).Body)

	export := ts.do(http.MethodGet, base+"/analytics/export", project.APIKey, nil).expectStatus(t, http.StatusOK)
	records, err := csv.NewReader(bytes.NewReader(export.Body)).ReadAll()
	if err != nil {
		t.Fatalf("read the CSV export: %v; body: %s", err, export.Body)
	}
	const want = "id,display_id,title,type,priority,effort,status,assigned_to,agent_provider," +
		"attempts,cost_dollars,tokens_in,tokens_out,branch,pull_request_url," +
		"created_at,updated_at,started_at,completed_at,closed_at,closed_by," +
		"cost_dollars_measured,cost_dollars_estimated"
	if header := strings.Join(records[0], ","); header != want {
		t.Errorf("CSV header = %s\nwant        %s", header, want)
	}
	// ReadAll has already refused a row whose length differs from the header's.
	if len(records) != 2 || records[1][2] != "Sent with removed fields, edited" || records[1][6] != "backlog" {
		t.Errorf("CSV rows = %q", records[1:])
	}

	// The columns themselves stay through v0.2 (HDN-90) and are never written:
	// a request that sends the fields leaves them at their defaults.
	var holding int
	if err := testPool.QueryRow(t.Context(),
		`SELECT COUNT(*) FROM tickets
		  WHERE git_issue_url IS NOT NULL OR tests_passed IS NOT NULL
		     OR review_status IS DISTINCT FROM 'pending'`).Scan(&holding); err != nil {
		t.Fatalf("the three columns should still exist, unread: %v", err)
	}
	if holding != 0 {
		t.Errorf("%d tickets hold a value in a removed field", holding)
	}
}
