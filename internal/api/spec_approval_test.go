package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestSpecApproval covers F5 from the server's side: the transition to
// approved needs approved_by, which is what the web UI now sends.
func TestSpecApproval(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	base := "/api/v1/projects/" + p.Slug + "/specs"

	var spec struct {
		ID         string `json:"id"`
		Status     string `json:"status"`
		ApprovedBy string `json:"approved_by"`
		ApprovedAt string `json:"approved_at"`
	}
	ts.do(http.MethodPost, base, p.APIKey, map[string]any{"title": "Approve me", "description": "A spec to approve", "author": "sam"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	transition := base + "/" + spec.ID + "/transition"
	ts.do(http.MethodPost, transition, p.APIKey, map[string]any{"status": "review"}).expectStatus(t, http.StatusOK)

	// What the web UI used to send: the status alone.
	refused := ts.do(http.MethodPost, transition, p.APIKey, map[string]any{"status": "approved"})
	if refused.Status < 400 || !strings.Contains(string(refused.Body), "approved_by is required") {
		t.Fatalf("approval without approved_by: status %d, body %s", refused.Status, refused.Body)
	}

	// What it sends now, as a same-origin browser request without a key.
	ts.doWithHeaders(http.MethodPost, transition, "", map[string]any{"status": "approved", "approved_by": "Robin"}, ts.browserHeaders()).
		expectStatus(t, http.StatusOK)

	ts.do(http.MethodGet, base+"/"+spec.ID, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &spec)
	if spec.Status != "approved" || spec.ApprovedBy != "Robin" || spec.ApprovedAt == "" {
		t.Fatalf("spec after approval = %+v", spec)
	}
}
