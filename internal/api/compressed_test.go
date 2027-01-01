package api_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/signin"
)

// wire asks as a client that decodes nothing by itself, and returns the answer
// as it was sent.
func wire(t *testing.T, client *http.Client, method, url, body string, headers ...string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, got
}

func gunzip(t *testing.T, body []byte) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// largeProject has enough in it that its lists are well over the smallest size.
func (ts *testServer) largeProject() testProject {
	ts.t.Helper()
	p := ts.newProject()
	for i := range 4 { // each takes a while: the server checks the key
		ts.do("POST", "/api/v1/projects/"+p.Slug+"/tickets", p.APIKey, map[string]any{
			"title": fmt.Sprintf("Compression ticket %d ", i) + strings.Repeat("of a long name ", 10), "description": strings.Repeat("What is to be done, at length. ", 60),
		}).expectStatus(ts.t, http.StatusCreated)
		ts.do("POST", "/api/v1/projects/"+p.Slug+"/keys", p.APIKey, map[string]any{"name": fmt.Sprintf("key %d", i)}).
			expectStatus(ts.t, http.StatusCreated)
	}
	ts.do("POST", "/api/v1/projects/"+p.Slug+"/memories", p.APIKey, map[string]any{"body": strings.Repeat("worth knowing ", 80)}).
		expectStatus(ts.t, http.StatusCreated)
	return p
}

// The list holds routes that are served, and none that lists keys, repeats the
// request or says who people are. See compressedRoutes for why.
func TestTheListOfCompressedRoutes(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	served := map[string]bool{}
	for _, rt := range allRoutes(t, project.Slug, "x") {
		if rt.method == http.MethodGet {
			served[rt.pattern] = true
		}
	}
	never := regexp.MustCompile(`key|search|ignite|audit|export|metrics|members|callers|auth|/me$`)
	for pattern := range api.CompressedRoutes {
		if !served[pattern] {
			t.Errorf("%s is listed and no GET route", pattern)
		}
		if never.MatchString(pattern) {
			t.Errorf("%s must not be compressed", pattern)
		}
	}
}

var changing = regexp.MustCompile(`"timestamp":"[^"]*"`)

func TestLargeAnswersAreCompressed(t *testing.T) {
	ts := newTestServer(t)
	p := ts.largeProject()
	base := "/api/v1/projects/" + p.Slug
	var list struct{ Items []struct{ ID string } }
	ts.do("GET", base+"/tickets", "", nil).expectStatus(t, http.StatusOK).decodeData(t, &list)
	id := list.Items[0].ID
	ts.do("POST", base+"/tickets/"+id+"/log", p.APIKey, map[string]any{"event_type": "note", "message": strings.Repeat("progress ", 200)}).
		expectStatus(t, http.StatusCreated)
	for _, path := range []string{
		base + "/tickets", base + "/tickets?per_page=2", base + "/tickets/" + id, base + "/tickets/" + id + "/log", base + "/analytics",
		"/api/v1/projects", "/api/v1/openapi.json", "/api/v1/agent-api", "/api/v1/onboarding", "/api/v1/onboarding?format=json",
	} {
		t.Run(path, func(t *testing.T) {
			ask := func(accept string) (*http.Response, []byte) {
				return wire(t, ts.client, "GET", ts.URL+path, "", "Accept-Encoding", accept, "X-Request-ID", "same")
			}
			plain, want := ask("gzip;q=0")
			if plain.StatusCode != 200 || plain.Header.Get("Content-Encoding") != "" || !strings.Contains(strings.Join(plain.Header.Values("Vary"), ","), "Accept-Encoding") {
				t.Fatalf("plain: %d %v", plain.StatusCode, plain.Header)
			}
			if len(want) < 1024 {
				t.Fatalf("only %d bytes here", len(want))
			}
			zipped, sent := ask("gzip")
			if zipped.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(strings.Join(zipped.Header.Values("Vary"), ","), "Accept-Encoding") {
				t.Fatalf("compressed: %d %v", zipped.StatusCode, zipped.Header)
			}
			if zipped.Header.Get("Content-Type") != plain.Header.Get("Content-Type") || len(sent) >= len(want) {
				t.Errorf("type %q, %d bytes for %d", zipped.Header.Get("Content-Type"), len(sent), len(want))
			}
			if got := gunzip(t, sent); !bytes.Equal(changing.ReplaceAll(got, nil), changing.ReplaceAll(want, nil)) {
				t.Errorf("the compressed answer is another one: %d bytes for %d", len(got), len(want))
			}
		})
	}

	t.Run("a small answer is not", func(t *testing.T) {
		if resp, body := wire(t, ts.client, "GET", ts.URL+"/api/v1/projects/"+ts.newProject().Slug+"/tickets", "", "Accept-Encoding", "gzip"); resp.Header.Get("Content-Encoding") != "" || len(body) >= 1024 {
			t.Errorf("%d bytes, %v", len(body), resp.Header)
		}
	})
	t.Run("many at once", func(t *testing.T) {
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				for range 5 {
					resp, body := wire(t, ts.client, "GET", ts.URL+base+"/tickets", "", "Accept-Encoding", "gzip")
					if resp.StatusCode != 200 || bytes.Count(gunzip(t, body), []byte(`"display_id"`)) < 4 {
						t.Errorf("%d, %d bytes", resp.StatusCode, len(body))
					}
				}
			})
		}
		wg.Wait()
	})
}

func TestAnswersThatAreNeverCompressed(t *testing.T) {
	ts := newTestServer(t)
	p := ts.largeProject()
	base := "/api/v1/projects/" + p.Slug
	long := strings.Repeat("x", 3000)
	for _, tc := range []struct {
		name, method, path, body string
		status                   int
		long                     bool // it would be compressed if it were not left out
	}{
		{"the search", "GET", base + "/tickets/search?q=Compression+ticket", "", 200, true},
		{"the briefing", "GET", base + "/ignite?agent=impl-1&format=text", "", 200, true},
		{"the keys", "GET", base + "/keys", "", 200, true},
		{"the export of tickets", "GET", base + "/analytics/export", "", 200, true},
		{"the metrics", "GET", "/api/v1/metrics", "", 200, true},
		{"who is signed in", "GET", "/api/v1/me", "", 200, false},
		{"liveness", "GET", "/health", "", 200, false},
		{"readiness", "GET", "/ready", "", 200, false},
		{"an unknown ticket", "GET", base + "/tickets/" + long, "", 404, false},
		{"a parameter that is refused", "GET", base + "/tickets?" + long + "=1", "", 400, false},
		{"a write", "POST", base + "/tickets", `{"title":"a write","description":"` + long + `"}`, 201, true},
		{"MCP", "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := []string{"Accept-Encoding", "gzip", "X-API-Key", p.APIKey, "Content-Type", "application/json"}
			if tc.path == "/mcp" {
				headers = append(headers, "X-API-Key", "", "Authorization", "Bearer "+p.APIKey, "Accept", "application/json, text/event-stream")
			}
			resp, body := wire(t, ts.client, tc.method, ts.URL+tc.path, tc.body, headers...)
			if tc.status != 0 && resp.StatusCode != tc.status {
				t.Errorf("status %d, want %d: %.200s", resp.StatusCode, tc.status, body)
			}
			if tc.long && len(body) < 1024 {
				t.Errorf("%d bytes is short of what is compressed: %s", len(body), body)
			}
			if resp.Header.Get("Content-Encoding") != "" || bytes.HasPrefix(body, []byte{0x1f, 0x8b}) {
				t.Errorf("compressed: %v", resp.Header)
			}
		})
	}
	// The tickets of an export are the ones it had without compression.
	_, asked := wire(t, ts.client, "GET", ts.URL+base+"/analytics/export", "", "Accept-Encoding", "gzip")
	_, plain := wire(t, ts.client, "GET", ts.URL+base+"/analytics/export", "", "Accept-Encoding", "identity")
	if !bytes.Equal(asked, plain) || bytes.Count(asked, []byte("\n")) < 5 {
		t.Errorf("the export has %d bytes, and %d for a client that accepts gzip", len(plain), len(asked))
	}
}

// What only somebody signed in gets.
func TestWhatPeopleAloneReadIsNotCompressed(t *testing.T) {
	s := newSignInServerIn(t, signin.ModeOptional)
	project := s.newProject()
	admin := s.newBrowser()
	s.newPerson(adminGroup)
	admin.open("/auth/sign-in")
	if _, err := testPool.Exec(context.Background(), `INSERT INTO audit_log (action, actor, project_id, project_slug, detail)
		SELECT 'key_created', 'Ada', $1, $2, '{"name": "a key"}' FROM generate_series(1, 30)`, project.ID, project.Slug); err != nil {
		t.Fatal(err)
	}
	audit := "/api/v1/projects/" + project.Slug + "/audit"
	for _, path := range []string{audit, audit + "/export", "/api/v1/audit", "/api/v1/audit/export", "/api/v1/me", "/api/v1/unsigned-callers",
		"/api/v1/provisioning-keys", "/api/v1/projects/" + project.Slug + "/keys", "/api/v1/projects/" + project.Slug + "/members"} {
		resp, body := wire(t, admin.client, "GET", s.URL+path, "", "Accept-Encoding", "gzip")
		if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "" || len(body) == 0 || bytes.HasPrefix(body, []byte{0x1f, 0x8b}) {
			t.Errorf("%s: %d, %d bytes, %v", path, resp.StatusCode, len(body), resp.Header)
		}
	}
	for _, path := range []string{"/auth/sign-in", signin.CallbackPath} {
		if resp, _ := wire(t, admin.client, "GET", s.URL+path, "", "Accept-Encoding", "gzip"); resp.StatusCode != 303 || resp.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s: %d %v", path, resp.StatusCode, resp.Header)
		}
	}
	// A list is compressed here too, past what optional sign-in puts around it.
	if resp, body := wire(t, s.client, "GET", s.URL+"/api/v1/agent-api", "", "Accept-Encoding", "gzip"); resp.Header.Get("Content-Encoding") != "gzip" || len(gunzip(t, body)) < 10000 {
		t.Errorf("the reference: %d %v", resp.StatusCode, resp.Header)
	}
}

// The log tells the status, and the bytes that were sent.
func TestTheLogOfACompressedAnswer(t *testing.T) {
	ts := newTestServer(t)
	p := ts.largeProject()
	var lines bytes.Buffer
	srv := httptest.NewServer(api.BuildRouter(testPool, nil))
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&lines, nil)))
	path := "/api/v1/projects/" + p.Slug + "/tickets"
	_, body := wire(t, srv.Client(), "GET", srv.URL+path, "", "Accept-Encoding", "gzip")
	missing, short := wire(t, srv.Client(), "GET", srv.URL+path+"/none", "", "Accept-Encoding", "gzip")
	srv.Close() // waits for the requests, whose lines come last
	slog.SetDefault(was)
	for _, want := range []string{
		fmt.Sprintf("path=%s status=200 size=%d ", path, len(body)),
		fmt.Sprintf("path=%s/none status=%d size=%d ", path, missing.StatusCode, len(short)),
	} {
		if !strings.Contains(lines.String(), want) {
			t.Errorf("the log has no %q:\n%s", want, &lines)
		}
	}
}
