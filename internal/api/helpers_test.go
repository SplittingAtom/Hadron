package api_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/splittingatom/hadron/internal/api"
)

// seq makes names unique within a run. Combined with the process ID it keeps
// slugs distinct across repeated runs against a persistent test database.
var seq atomic.Int64

func unique(prefix string) string {
	return fmt.Sprintf("%s-%d-%d", prefix, os.Getpid(), seq.Add(1))
}

type testServer struct {
	t      *testing.T
	URL    string
	client *http.Client
}

// newTestServer starts the real router — same wiring `hadron serve` uses —
// against the shared test database.
func newTestServer(t *testing.T) *testServer {
	t.Helper()
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping API integration test")
	}
	srv := httptest.NewServer(api.BuildRouter(testPool, nil))
	t.Cleanup(srv.Close)
	return &testServer{t: t, URL: srv.URL, client: srv.Client()}
}

type apiResponse struct {
	Status int
	Body   []byte
}

// do issues a request against the test server. An empty apiKey omits the
// X-API-Key header entirely, which exercises the keyless slug fallback.
func (ts *testServer) do(method, path, apiKey string, body any) *apiResponse {
	ts.t.Helper()
	return ts.doWithHeaders(method, path, apiKey, body, nil)
}

// doWithHeaders is do with extra headers — used to imitate the browser, which
// attaches Origin to the requests the key routes care about.
func (ts *testServer) doWithHeaders(method, path, apiKey string, body any, headers map[string]string) *apiResponse {
	ts.t.Helper()

	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			ts.t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequest(method, ts.URL+path, reader)
	if err != nil {
		ts.t.Fatalf("build request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		ts.t.Fatalf("read response body: %v", err)
	}
	checkAgainstDocument(ts.t, method, path, resp.StatusCode, resp.Header.Get("Content-Type"), raw)
	return &apiResponse{Status: resp.StatusCode, Body: raw}
}

// expectStatus fails the test unless the response carries the wanted status,
// reporting the body so failures are diagnosable without a rerun.
func (r *apiResponse) expectStatus(t *testing.T, want int) *apiResponse {
	t.Helper()
	if r.Status != want {
		t.Fatalf("status = %d, want %d; body: %s", r.Status, want, r.Body)
	}
	return r
}

// decodeJSON decodes the whole response body into target.
func (r *apiResponse) decodeJSON(t *testing.T, target any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, target); err != nil {
		t.Fatalf("decode body: %v; body: %s", err, r.Body)
	}
}

// decodeData unwraps the {"data": ...} envelope into target.
func (r *apiResponse) decodeData(t *testing.T, target any) {
	t.Helper()
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(r.Body, &envelope); err != nil {
		t.Fatalf("decode envelope: %v; body: %s", err, r.Body)
	}
	if len(envelope.Data) == 0 {
		t.Fatalf("response carried no data field; body: %s", r.Body)
	}
	if err := json.Unmarshal(envelope.Data, target); err != nil {
		t.Fatalf("decode data: %v; body: %s", err, r.Body)
	}
}

// decodeItems unwraps a paginated {"data":{"items":[...],"pagination":{...}}}
// response into target and returns the reported total. Collection endpoints in
// this API are split between this shape and a bare array under "data", so tests
// pick the matching helper.
func (r *apiResponse) decodeItems(t *testing.T, target any) int {
	t.Helper()
	var envelope struct {
		Data struct {
			Items      json.RawMessage `json:"items"`
			Pagination struct {
				Total int `json:"total"`
			} `json:"pagination"`
		} `json:"data"`
	}
	if err := json.Unmarshal(r.Body, &envelope); err != nil {
		t.Fatalf("decode paginated envelope: %v; body: %s", err, r.Body)
	}
	if err := json.Unmarshal(envelope.Data.Items, target); err != nil {
		t.Fatalf("decode items: %v; body: %s", err, r.Body)
	}
	return envelope.Data.Pagination.Total
}

// errorCode returns the {"error":{"code":...}} value, or "" if absent.
func (r *apiResponse) errorCode(t *testing.T) string {
	t.Helper()
	var envelope struct {
		Error *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(r.Body, &envelope); err != nil {
		t.Fatalf("decode error envelope: %v; body: %s", err, r.Body)
	}
	if envelope.Error == nil {
		return ""
	}
	return envelope.Error.Code
}

// uniqueCode returns a valid project code that no other project holds. Codes
// are unique across the instance and at most ten characters, so it is random
// rather than built from the process ID.
func uniqueCode() string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	raw := make([]byte, 9)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	code := []byte("T")
	for _, b := range raw {
		code = append(code, alphabet[int(b)%len(alphabet)])
	}
	return string(code)
}

type testProject struct {
	ID     string
	Slug   string
	APIKey string
}

// newProject creates a project with a unique slug and returns it with its
// default API key. Every entity in Hadron is project-scoped, so giving each
// test its own project isolates it without truncating tables between runs.
func (ts *testServer) newProject() testProject {
	ts.t.Helper()
	slug := unique("proj")

	// No key can exist before the first project, so creation goes the way the
	// web UI does it: a same-origin browser request.
	resp := ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
		"name": "Test " + slug,
		"slug": slug,
		"code": uniqueCode(),
	}, ts.browserHeaders()).expectStatus(ts.t, http.StatusCreated)

	var out struct {
		ID     string `json:"id"`
		Slug   string `json:"slug"`
		APIKey string `json:"api_key"`
	}
	resp.decodeData(ts.t, &out)

	if out.APIKey == "" {
		ts.t.Fatalf("project creation returned no API key; body: %s", resp.Body)
	}
	return testProject{ID: out.ID, Slug: out.Slug, APIKey: out.APIKey}
}

// newTicket creates a minimal valid ticket in the project and returns its ID.
func (ts *testServer) newTicket(p testProject, title string) string {
	ts.t.Helper()
	resp := ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/tickets", p.APIKey, map[string]any{
		"title":       title,
		"description": "created by the API integration suite",
	}).expectStatus(ts.t, http.StatusCreated)

	var out struct {
		ID string `json:"id"`
	}
	resp.decodeData(ts.t, &out)
	return out.ID
}

// browserHeaders imitates a same-origin request from the web UI.
func (ts *testServer) browserHeaders() map[string]string {
	return map[string]string{"Origin": ts.URL}
}
