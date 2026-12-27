package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Count and Summary sit behind the project middleware. Reached without it,
// they must refuse rather than count across projects.
func TestCountAndSummaryNeedAProject(t *testing.T) {
	h := NewTicketHandler(nil)
	for name, handle := range map[string]http.HandlerFunc{"count": h.Count, "summary": h.Summary} {
		rec := httptest.NewRecorder()
		handle(rec, httptest.NewRequest(http.MethodGet, "/tickets/"+name, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a project: status %d, want 401", name, rec.Code)
		}
	}
}
