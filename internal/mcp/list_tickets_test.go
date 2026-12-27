package mcp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/splittingatom/hadron/internal/cli"
)

// hadron_list_tickets hands its filters to GET /tickets under the same names,
// escaped, and leaves out the ones it was not given.
func TestListTicketsPassesFilters(t *testing.T) {
	var got url.Values
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"items":[]}}`))
	}))
	defer api.Close()
	s := &Server{client: cli.NewClientWithConfig(api.URL, "hdn_proj_test")}

	args := map[string]string{
		"status": "done,cancelled", "type": "bug", "label": "p1,agent-api", "assigned_to": "agent a",
		"q": "login & redirect", "closed_after": "2026-01-31T00:00:00+02:00", "sort": "closed_at", "order": "asc",
		"priority": "", "unknown": "dropped",
	}
	if _, err := s.toolListTickets("/api/v1/projects/p", args); err != nil {
		t.Fatal(err)
	}
	for name, want := range args {
		if name == "priority" || name == "unknown" {
			want = ""
		}
		if got.Get(name) != want {
			t.Errorf("%s = %q, want %q", name, got.Get(name), want)
		}
	}

	if _, err := s.toolListTickets("/api/v1/projects/p", nil); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("a call with no filters sent %v", got)
	}

	tools, err := toolsForProfile("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Name != "hadron_list_tickets" {
			continue
		}
		for _, name := range listTicketFilters {
			if _, ok := tool.InputSchema.Properties[name]; !ok {
				t.Errorf("the tool's schema does not describe %q", name)
			}
		}
	}
}
