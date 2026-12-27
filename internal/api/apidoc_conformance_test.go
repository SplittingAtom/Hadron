package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// reporter is the part of *testing.T the check needs, so that a test can
// watch it fail.
type reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

type recorder struct{ failures []string }

func (r *recorder) Helper() {}
func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

// checkAgainstDocument holds one response of the server to the OpenAPI
// document. Every request the API test suite sends goes through it, so the
// document is checked against whatever the suite exercises: the status must
// be one the operation documents, and the body must have the documented
// shape, with no field the schema does not name and none missing that it
// requires.
//
// A request for a route the API does not have, and a 5xx, are not the
// document's business and are let through.
func checkAgainstDocument(t reporter, method, path string, status int, contentType string, body []byte) {
	t.Helper()
	path, _, _ = strings.Cut(path, "?")
	doc := apiDocument()
	template, op := doc.Find(method, strings.TrimSuffix(path, "/"))
	if op == nil || status >= http.StatusInternalServerError {
		return
	}
	at := method + " " + template
	response := op.Responses[strconv.Itoa(status)]
	if response == nil {
		t.Errorf("%s answered %d, which the OpenAPI document does not list for it; body: %.300s", at, status, body)
		return
	}
	if response.Ref != "" {
		response = doc.Components.Responses[strings.TrimPrefix(response.Ref, "#/components/responses/")]
	}
	if status == http.StatusNoContent {
		if len(body) != 0 {
			t.Errorf("%s answered 204 with a body: %.300s", at, body)
		}
		return
	}

	mediaType, _, _ := strings.Cut(contentType, ";")
	media := response.Content[strings.TrimSpace(mediaType)]
	if media == nil {
		t.Errorf("%s answered %d as %q, which the OpenAPI document does not list for it", at, status, contentType)
		return
	}
	if mediaType != "application/json" {
		return
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		t.Errorf("%s answered %d with a body that is not JSON: %v", at, status, err)
		return
	}
	for _, problem := range doc.Conforms(media.Schema, value) {
		t.Errorf("%s answered %d with a body that is not what the OpenAPI document says: %s", at, status, problem)
	}
}

// TestCheckAgainstDocumentCatchesDrift makes sure the check above can fail:
// a status, a field and a content type the document does not have are each
// reported.
func TestCheckAgainstDocumentCatchesDrift(t *testing.T) {
	meta := `"meta":{"request_id":"r","timestamp":"2026-01-31T09:00:00Z"}`
	cases := []struct {
		name, method, path string
		status             int
		contentType, body  string
		wantFailure        bool
	}{
		{"the documented shape", "GET", "/api/v1/version", 200, "application/json", `{"data":{"version":"v1","commit":"abc"},` + meta + `}`, false},
		{"an error envelope", "GET", "/api/v1/version", 401, "application/json", `{"error":{"code":"UNAUTHORIZED","message":"m"},` + meta + `}`, false},
		{"a route the API does not have", "GET", "/api/v1/nothing", 404, "text/plain", `404 page not found`, false},
		{"an undocumented status", "GET", "/api/v1/version", 418, "application/json", `{}`, true},
		{"an undocumented field", "GET", "/api/v1/version", 200, "application/json", `{"data":{"version":"v1","commit":"abc","built":"today"},` + meta + `}`, true},
		{"a missing field", "GET", "/api/v1/version", 200, "application/json", `{"data":{"version":"v1"},` + meta + `}`, true},
		{"an unlisted error code", "GET", "/api/v1/version", 401, "application/json", `{"error":{"code":"NOPE","message":"m"},` + meta + `}`, true},
		{"an undocumented content type", "GET", "/api/v1/version", 200, "text/html", `<p>`, true},
		{"a body that is not JSON", "GET", "/api/v1/version", 200, "application/json", `<p>`, true},
		{"a 204 with a body", "DELETE", "/api/v1/projects/p/tickets/HDN-1", 204, "", `{}`, true},
		{"a list", "GET", "/api/v1/projects?page=1", 200, "application/json",
			`{"data":{"items":[],"pagination":{"total":0,"page":1,"per_page":50,"pages":0}},` + meta + `}`, false},
		{"a list without pagination", "GET", "/api/v1/projects", 200, "application/json", `{"data":{"items":[]},` + meta + `}`, true},
		{"markdown", "GET", "/api/v1/agent-api", 200, "text/markdown; charset=utf-8", `# Reference`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			probe := &recorder{}
			checkAgainstDocument(probe, c.method, c.path, c.status, c.contentType, []byte(c.body))
			if failed := len(probe.failures) > 0; failed != c.wantFailure {
				t.Errorf("failed = %v, want %v: %v", failed, c.wantFailure, probe.failures)
			}
		})
	}
}
