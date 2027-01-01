package api_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/api/handlers"
)

// paddedBody is a JSON body made size bytes long with spaces after it.
func paddedBody(body string, size int) string { return body + strings.Repeat(" ", size-len(body)) }

// A body is read up to the limit and no further, whether or not the request
// says how long it is. TestStrictInputs tries every route one byte over.
func TestRequestBodyLimit(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	ticket := ts.newTicket(project, "Body limit")
	tickets := "/api/v1/projects/" + project.Slug + "/tickets"

	for _, route := range []struct {
		name, method, path, body string
		status                   int
	}{
		{"a create", http.MethodPost, tickets, `{"title": "t", "description": "d"}`, http.StatusCreated},
		{"a bulk change", http.MethodPost, tickets + "/bulk/label", `{"tickets": ["` + ticket + `"], "add": ["x"]}`, http.StatusOK},
		{"a dependency", http.MethodPost, tickets + "/" + ticket + "/dependencies", `{"blocked_by": []}`, http.StatusBadRequest},
		{"a dependency taken off", http.MethodDelete, tickets + "/" + ticket + "/dependencies", `{"blocked_by": []}`, http.StatusBadRequest},
	} {
		for _, length := range []struct {
			name    string
			chunked bool
		}{{"with its length", false}, {"chunked", true}} {
			send := func(size int) *apiResponse {
				var body io.Reader = strings.NewReader(paddedBody(route.body, size))
				if length.chunked {
					body = io.MultiReader(body) // net/http cannot tell its length
				}
				req, err := http.NewRequest(route.method, ts.URL+route.path, body)
				if err != nil {
					t.Fatal(err)
				}
				if (req.ContentLength > 0) == length.chunked {
					t.Fatalf("Content-Length is %d", req.ContentLength)
				}
				req.Header.Set("X-API-Key", project.APIKey)
				resp, err := ts.client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				raw, _ := io.ReadAll(resp.Body)
				checkAgainstDocument(t, route.method, route.path, resp.StatusCode, resp.Header.Get("Content-Type"), raw)
				return &apiResponse{Status: resp.StatusCode, Body: raw}
			}
			t.Run(route.name+" "+length.name, func(t *testing.T) {
				if at := send(handlers.MaxBodyBytes); at.Status != route.status || strings.Contains(string(at.Body), "larger") {
					t.Errorf("at the limit: %d %s", at.Status, at.Body)
				}
				over := send(handlers.MaxBodyBytes + 1)
				if over.Status != http.StatusRequestEntityTooLarge || over.errorCode(t) != "REQUEST_TOO_LARGE" ||
					over.errorMessage(t) != "the request body is larger than 8 MiB (8388608 bytes); send less in one request" {
					t.Errorf("one byte over: %d %s", over.Status, over.Body)
				}
			})
		}
	}
}
