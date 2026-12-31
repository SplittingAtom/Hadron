package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/cli"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/githubsync"
	"github.com/splittingatom/hadron/internal/openapi"
	"github.com/splittingatom/hadron/internal/signin"
)

// publicRoutes is every route a server that requires sign-in serves to anyone.
// It is written apart from the server's own lists, so that each checks the
// other: a route that becomes public fails here until somebody means it.
var publicRoutes = []string{
	"GET /health", "GET /ready",
	"GET /auth/sign-in", "GET /auth/callback", "POST /auth/sign-out",
	"GET /api/v1/me", "GET /api/v1/version", "GET /api/v1/onboarding", "GET /api/v1/agent-api", "GET /api/v1/openapi.json",
}

// everyRoute walks the whole router of a server, what is outside /api/v1
// included.
func everyRoute(t *testing.T, s *signInServer, slug string) (keys []string, paths map[string]string) {
	t.Helper()
	paths = map[string]string{}
	err := chi.Walk(api.BuildRouter(testPool, nil, s.service), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if len(pattern) > 1 {
			pattern = strings.TrimSuffix(pattern, "/")
		}
		key := method + " " + pattern
		keys = append(keys, key)
		paths[key] = fill(pattern, slug, "00000000-0000-4000-8000-000000000000")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return keys, paths
}

// raw sends a request as it is, with nothing checked against the document.
func (ts *testServer) raw(method, path string, headers map[string]string) *apiResponse {
	ts.t.Helper()
	var body io.Reader
	if method != http.MethodGet {
		body = strings.NewReader("{}")
	}
	req, err := http.NewRequest(method, ts.URL+path, body)
	if err != nil {
		ts.t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := *ts.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		ts.t.Fatal(err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		ts.t.Fatal(err)
	}
	return &apiResponse{Status: resp.StatusCode, Body: answer}
}

// Every route but the public ones refuses a request with neither a session nor
// a key, and nothing a caller can make up stands in for them (ac-2).
func TestRequiredRefusesUnsignedCallersOnEveryRoute(t *testing.T) {
	s := newSignInServerIn(t, signin.ModeRequired)
	project := s.newProject()
	keys, paths := everyRoute(t, s, project.Slug)
	if len(keys) < 100 {
		t.Fatalf("the walk found only %d routes", len(keys))
	}
	for _, public := range publicRoutes {
		if !slices.Contains(keys, public) {
			t.Errorf("%s is not served", public)
		}
	}
	forged := map[string]map[string]string{
		"nothing":                     nil,
		"a forged Origin":             {"Origin": s.URL},
		"a forged Origin of CORS":     {"Origin": "http://localhost:18882"},
		"a forged Referer":            {"Referer": s.URL + "/projects"},
		"the web UI's headers":        {"Origin": s.URL, "X-Hadron-Session": "1"},
		"a made-up session":           {"Origin": s.URL, "X-Hadron-Session": "1", "Cookie": "hadron_session=made-up"},
		"a made-up key":               {"Origin": s.URL, "X-API-Key": "hdn_proj_00000000000000000000"},
		"no key at all":               {"Origin": s.URL, "X-API-Key": "nonsense"},
		"a made-up provisioning key":  {"Origin": s.URL, "X-API-Key": "hdn_prov_00000000000000000000"},
		"a key in the wrong header":   {"Origin": s.URL, "Authorization": "Bearer " + project.APIKey},
		"a method said to be another": {"Origin": s.URL, "X-HTTP-Method-Override": "GET"},
	}
	refusedReads, refusedWrites := 0, 0
	for _, key := range keys {
		method, pattern, _ := strings.Cut(key, " ")
		if slices.Contains(publicRoutes, key) {
			if got := s.raw(method, paths[key], nil); got.Status == http.StatusUnauthorized {
				t.Errorf("%s is public and answered %d", key, got.Status)
			}
			continue
		}
		if isWrite(method) {
			refusedWrites++
		} else {
			refusedReads++
		}
		for name, headers := range forged {
			got := s.raw(method, paths[key], headers)
			if pattern == "/mcp" {
				// Its own guard: a key, and POST only, and no Origin but the allowed.
				if name != "a key in the wrong header" && got.Status != http.StatusUnauthorized && got.Status != http.StatusForbidden && got.Status != http.StatusMethodNotAllowed {
					t.Errorf("%s with %s: %d", key, name, got.Status)
				}
				continue
			}
			// A provisioning key is told what it is for, valid or not.
			if name == "a made-up provisioning key" && got.Status == http.StatusForbidden && got.errorCode(t) == "PROVISIONING_KEY_REFUSED" {
				continue
			}
			if got.Status != http.StatusUnauthorized {
				t.Errorf("%s with %s: %d %s, want 401", key, name, got.Status, got.Body)
			}
		}
	}
	if refusedReads < 40 || refusedWrites < 60 {
		t.Errorf("%d reads and %d writes were tried", refusedReads, refusedWrites)
	}

	// An address no route answers says nothing either, however it is spelled.
	for _, path := range []string{"/api/v1", "/api/v1/", "/api/v1/nothing", "/api/v1/projects/" + project.Slug + "/", "/api/v1/projects/" + project.Slug + "%2Ftickets",
		"/api/v1/%70rojects", "/api/v1/projects/" + project.Slug + "/tickets?q=x"} {
		if got := s.raw(http.MethodGet, path, nil); got.Status != http.StatusUnauthorized && got.Status != http.StatusNotFound || strings.Contains(string(got.Body), project.Slug) {
			t.Errorf("%s: %d %s", path, got.Status, got.Body)
		}
	}
	if got := s.raw(http.MethodHead, "/api/v1/projects", nil); got.Status != http.StatusUnauthorized {
		t.Errorf("HEAD: %d", got.Status)
	}
}

// The document's public and open reads are the ones served and refused.
func TestRequiredIsWhatTheDocumentSays(t *testing.T) {
	for _, rt := range api.Routes(api.BuildRouter(nil, nil)) {
		public := rt.Access == openapi.AccessPublic
		if rt.Pattern != metricsPath && public != slices.Contains(publicRoutes, rt.Key()) {
			t.Errorf("%s is %s in the document", rt.Key(), rt.Access)
		}
	}
}

// A route somebody adds and forgets to declare is refused, under /api/v1 and
// outside it, and while sign-in is not required it is served as any other.
func TestARouteAddedLaterIsRefused(t *testing.T) {
	for mode, want := range map[signin.Mode]int{signin.ModeRequired: http.StatusUnauthorized, signin.ModeOptional: http.StatusTeapot} {
		s := newSignInServerIn(t, mode)
		router := api.BuildRouter(testPool, nil, s.service)
		teapot := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }
		router.Get("/added-later", teapot)
		router.Post("/added-later", teapot)
		for _, r := range router.Routes() {
			if r.Pattern == "/api/v1/*" {
				r.SubRoutes.(chi.Router).Get("/added-later", teapot)
				r.SubRoutes.(chi.Router).Post("/added-later", teapot)
			}
		}
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			for _, path := range []string{"/added-later", "/api/v1/added-later"} {
				req := httptest.NewRequest(method, path, nil)
				req.Header.Set("Origin", "http://example.com") // the host of the request
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if w.Code != want {
					t.Errorf("%s: %s %s answered %d, want %d", mode, method, path, w.Code, want)
				}
			}
		}
	}
}

// The web UI has to open for somebody to sign in.
func TestRequiredServesTheWebUIAndSignsPeopleIn(t *testing.T) {
	s := newSignInServerIn(t, signin.ModeRequired)
	router := api.BuildRouter(testPool, uiBuild, s.service)
	for _, path := range []string{"/", "/sign-in", "/projects/x", "/assets/index-Ab12.js"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s: %d", path, w.Code)
		}
	}

	project := s.newProject()
	base := "/api/v1/projects/" + project.Slug
	b, _ := s.member(project, "contributor")
	if m := b.me(); m.SignIn != "required" || m.User == nil {
		t.Fatalf("me = %+v", m)
	}
	b.send(http.MethodGet, base, nil, nil).expectStatus(t, http.StatusOK)
	b.send(http.MethodPost, base+"/memories", map[string]any{"body": "a note"}, nil).expectStatus(t, http.StatusCreated)
	// A session is still not enough for another site's page.
	b.send(http.MethodPost, base+"/memories", map[string]any{"body": "a note"}, map[string]string{"Origin": "https://evil.example.com"}).
		expectStatus(t, http.StatusForbidden)
}

// A key works where it did, and lists that span projects hold its own.
func TestRequiredWithAKey(t *testing.T) {
	s := newSignInServerIn(t, signin.ModeRequired)
	plain := &signInServer{testServer: newTestServer(t), service: s.service}
	mine, other := plain.busyProject(), plain.busyProject()
	base := "/api/v1/projects/" + mine.Slug
	s.do(http.MethodGet, base+"/tickets", mine.APIKey, nil).expectStatus(t, http.StatusOK)
	s.do(http.MethodPost, base+"/memories", mine.APIKey, map[string]any{"body": "a note"}).expectStatus(t, http.StatusCreated)
	s.do(http.MethodPost, "/api/v1/suggestions", mine.APIKey, map[string]any{"project_slug": mine.Slug, "body": "b"}).expectStatus(t, http.StatusCreated)
	s.do(http.MethodGet, "/api/v1/projects/"+other.Slug, mine.APIKey, nil).expectStatus(t, http.StatusForbidden)
	if got := s.do(http.MethodGet, "/api/v1/unsigned-callers", mine.APIKey, nil).expectStatus(t, http.StatusForbidden); got.errorCode(t) != "SIGN_IN_REQUIRED" {
		t.Errorf("code %s", got.errorCode(t))
	}
	for _, path := range []string{"/api/v1/projects", "/api/v1/suggestions"} {
		var page listedPage
		s.do(http.MethodGet, path+"?per_page=200", mine.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &page)
		if got := slugsOf(page.Items); len(got) != 1 || got[0] != mine.Slug {
			t.Errorf("%s holds %v", path, got)
		}
	}
	activity := s.do(http.MethodGet, "/api/v1/activity?limit=200", mine.APIKey, nil).expectStatus(t, http.StatusOK)
	if body := string(activity.Body); !strings.Contains(body, mine.Slug) || strings.Contains(body, other.Slug) {
		t.Error("the activity feed is not the key's project's")
	}
}

// The CLI, MCP, the metrics scraper and the GitHub sync (ac-3).
func TestRequiredLeavesTheMachinesWorking(t *testing.T) {
	const token = "scrape-token"
	t.Setenv("HADRON_METRICS_TOKEN", token)
	s := newSignInServerIn(t, signin.ModeRequired)
	project := s.newProject()
	ticket := s.newTicket(project, "Work it")
	base := "/api/v1/projects/" + project.Slug
	s.do(http.MethodPost, base+"/tickets/"+ticket+"/transition", project.APIKey, map[string]any{"status": "ready"}).expectStatus(t, http.StatusOK)

	t.Run("the CLI", func(t *testing.T) {
		t.Setenv("HADRON_API_URL", s.URL)
		t.Setenv("HADRON_API_KEY", project.APIKey)
		t.Setenv("HADRON_PROJECT", project.Slug)
		silence(t)
		for _, args := range [][]string{
			{"ignite"}, {"next"}, {"tickets"}, {"search", "Work"}, {"ticket", ticket}, {"claim", ticket}, {"log", ticket, "started"},
			{"done", ticket, "--summary=it works"},
		} {
			if err := cli.Run(args); err != nil {
				t.Errorf("hadron %s: %v", strings.Join(args, " "), err)
			}
		}
		t.Setenv("HADRON_API_KEY", "hdn_proj_wrong")
		if err := cli.Run([]string{"ignite"}); err == nil || !strings.Contains(err.Error(), "UNAUTHORIZED") {
			t.Errorf("with a wrong key: %v", err)
		}
	})

	t.Run("MCP", func(t *testing.T) {
		if text, refused := s.mcp(project.APIKey).try(t, "hadron_brief", nil); refused {
			t.Errorf("refused: %s", text)
		}
		if got := s.mcp("").request(t, "tools/list", nil, nil); got.Status != http.StatusUnauthorized {
			t.Errorf("without a key: %d", got.Status)
		}
	})

	t.Run("the metrics scraper", func(t *testing.T) {
		if text, _ := scrapeFrom(t, s.testServer, map[string]string{"Authorization": "Bearer " + token}); !strings.Contains(text, project.Slug) {
			t.Error("the scrape does not hold the project")
		}
		s.do(http.MethodGet, metricsPath, "", nil).expectStatus(t, http.StatusUnauthorized)
		s.do(http.MethodGet, metricsPath, project.APIKey, nil).expectStatus(t, http.StatusUnauthorized)
	})

	t.Run("the GitHub sync", func(t *testing.T) {
		var at struct {
			DisplayID string `json:"display_id"`
		}
		s.do(http.MethodGet, base+"/tickets/"+ticket, project.APIKey, nil).decodeData(t, &at)
		now := time.Now().UTC()
		github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var answer any = map[string]any{}
			if strings.HasSuffix(r.URL.Path, "/pulls") {
				pulls := []any{}
				if r.URL.Query().Get("state") == "open" {
					pulls = append(pulls, map[string]any{"number": 7, "title": at.DisplayID + ": work it", "state": "open", "html_url": "https://example.com/pr/7",
						"created_at": now, "updated_at": now, "head": map[string]any{"ref": "work", "sha": strings.Repeat("ab", 20)}})
				}
				answer = pulls
			} else if strings.HasSuffix(r.URL.Path, "/events") {
				answer = []any{}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(answer)
		}))
		defer github.Close()
		admin, _ := s.siteAdmin()
		setting := func(on bool) {
			admin.send(http.MethodPatch, base, map[string]any{"repository": "acme/widgets", "settings": map[string]any{"github_sync": on}}, nil).expectStatus(t, http.StatusOK)
		}
		setting(true)
		defer setting(false)
		env := map[string]string{githubsync.TokenEnv: "token", githubsync.APIURLEnv: github.URL, signin.EnvMode: "required"}
		var out strings.Builder
		if code := githubsync.Main(context.Background(), []string{"--project", project.Slug}, &out, &out, func(name string) string { return env[name] }, database.Connect); code != 0 {
			t.Fatalf("exit %d: %s", code, out.String())
		}
		if got := s.do(http.MethodGet, base+"/tickets/"+ticket+"/events", project.APIKey, nil).expectStatus(t, http.StatusOK); !strings.Contains(string(got.Body), "pr_opened") {
			t.Errorf("no event was recorded: %s\n%s", got.Body, out.String())
		}
	})
}

// silence sends what the CLI prints nowhere.
func silence(t *testing.T) {
	t.Helper()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := os.Stdout
	os.Stdout = null
	t.Cleanup(func() { os.Stdout = out; null.Close() })
}

// The mode is one setting. Going to required and back leaves the data and the
// credentials as they were (ac-4).
func TestTheModeCanBeTurnedBack(t *testing.T) {
	project := newTestServer(t).newProject()
	base := "/api/v1/projects/" + project.Slug
	owner := newTestServer(t).newOwnerKey(project, "owner")
	migrations := func() (n int) {
		if err := testPool.QueryRow(context.Background(), `SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := migrations()
	modes := []signin.Mode{signin.ModeOff, signin.ModeOptional, signin.ModeRequired, signin.ModeOptional, signin.ModeOff}
	for _, mode := range modes {
		ts := newTestServer(t)
		if mode != signin.ModeOff {
			ts = newSignInServerIn(t, mode).testServer
		}
		open := mode != signin.ModeRequired
		want := func(whenOpen int) int {
			if open {
				return whenOpen
			}
			return http.StatusUnauthorized
		}
		note := map[string]any{"body": "in " + string(mode)}
		for path, status := range map[string]int{"/api/v1/projects": http.StatusOK, base: http.StatusOK, base + "/tickets": http.StatusOK} {
			if got := ts.do(http.MethodGet, path, "", nil); got.Status != want(status) {
				t.Errorf("%s: an unsigned read of %s: %d", mode, path, got.Status)
			}
		}
		if got := ts.doWithHeaders(http.MethodPost, base+"/memories", "", note, ts.browserHeaders()); got.Status != want(http.StatusCreated) {
			t.Errorf("%s: a write of the web UI: %d", mode, got.Status)
		}
		ts.do(http.MethodPost, base+"/memories", project.APIKey, note).expectStatus(t, http.StatusCreated)
		// An owner key has its role again as soon as people need not sign in.
		reopen := ts.do(http.MethodPost, base+"/tickets/00000000-0000-4000-8000-000000000000/reopen", owner, map[string]any{"reason": "r"})
		if refused := reopen.Status == http.StatusForbidden; refused == open {
			t.Errorf("%s: an owner key got %d", mode, reopen.Status)
		}
	}
	if after := migrations(); after != before {
		t.Errorf("%d migrations, then %d", before, after)
	}
}

// The report of unsigned callers.

type unsignedReport struct {
	SignIn  string `json:"sign_in"`
	Days    int
	Total   int
	Callers []struct {
		Method, Route, Client string
		Requests              int
	}
}

func (s *signInServer) unsigned(b *browser) unsignedReport {
	s.t.Helper()
	var out unsignedReport
	b.send(http.MethodGet, "/api/v1/unsigned-callers", nil, nil).expectStatus(s.t, http.StatusOK).decodeData(s.t, &out)
	return out
}

func (r unsignedReport) lines() string {
	var out []string
	for _, c := range r.Callers {
		out = append(out, strings.Join([]string{c.Method, c.Route, c.Client, strings.Repeat("|", c.Requests)}, " "))
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func clearUnsigned(t *testing.T) {
	t.Helper()
	if _, err := testPool.Exec(context.Background(), `DELETE FROM unsigned_callers`); err != nil {
		t.Fatal(err)
	}
}

// While sign-in is optional, what would be refused is served as before and
// counted, and what would not be, or is refused anyway, is not (ac-1).
func TestUnsignedCallersAreReported(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	base := "/api/v1/projects/" + project.Slug
	admin, _ := s.siteAdmin()
	member, who := s.member(project, "contributor")
	personal := member.personalKey(project, nil).Secret
	clearUnsigned(t)

	const secret = "hdn_proj_aaaaaaaabbbbbbbbccccccccdddddddd"
	as := func(agent string, more ...string) map[string]string {
		h := map[string]string{"User-Agent": agent}
		for i := 0; i < len(more); i += 2 {
			h[more[i]] = more[i+1]
		}
		return h
	}
	// Counted.
	s.raw(http.MethodGet, base+"/tickets", as("curl/8.5.0")).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, base+"/tickets?per_page=5", as("curl/7.1 (ada@example.com; 192.0.2.1)")).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, "/api/v1/projects", as("Mozilla/5.0 (X11)")).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, "/api/v1/projects", as(secret)).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, "/api/v1/projects", as("ada@example.com")).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, "/api/v1/projects", as("stale-key/1", "X-API-Key", secret)).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, metricsPath, as("Prometheus/3.0")).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, base+"/tickets/00000000-0000-4000-8000-000000000000", as("curl/8")).expectStatus(t, http.StatusNotFound)
	s.raw(http.MethodPatch, base, as("forger/1", "Origin", s.URL)).expectStatus(t, http.StatusOK)
	// Not counted: signed, public, refused as it is, or no route.
	s.raw(http.MethodGet, base+"/tickets", as("keyed/1", "X-API-Key", project.APIKey)).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, "/api/v1/projects", as("keyed/1", "X-API-Key", project.APIKey)).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, "/api/v1/projects", as("keyed/1", "X-API-Key", personal)).expectStatus(t, http.StatusOK)
	member.send(http.MethodGet, base+"/tickets", nil, nil).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, "/api/v1/version", as("public/1")).expectStatus(t, http.StatusOK)
	s.raw(http.MethodGet, "/health", as("kube-probe/1")).expectStatus(t, http.StatusOK)
	s.raw(http.MethodPost, base+"/memories", as("refused/1")).expectStatus(t, http.StatusUnauthorized)
	s.raw(http.MethodGet, base+"/members", as("refused/1")).expectStatus(t, http.StatusForbidden)
	s.raw(http.MethodGet, "/api/v1/nothing", as("lost/1"))

	const projectRoute = "/api/v1/projects/{slug}"
	want := strings.Join([]string{
		"GET /api/v1/metrics Prometheus |",
		"GET /api/v1/projects browser |",
		"GET /api/v1/projects other ||",
		"GET /api/v1/projects stale-key |",
		"GET " + projectRoute + "/tickets curl ||",
		"GET " + projectRoute + "/tickets/{ticketID} curl |",
		"PATCH " + projectRoute + " forger |",
	}, "\n")
	report := s.unsigned(admin)
	if got := report.lines(); got != want {
		t.Errorf("the report holds\n%s\nwant\n%s", got, want)
	}
	if report.SignIn != "optional" || report.Days != 30 || report.Total != 7 {
		t.Errorf("report = %+v", report)
	}

	// No key, no address and no person is in it, or in the table.
	body := string(admin.send(http.MethodGet, "/api/v1/unsigned-callers", nil, nil).Body)
	var stored string
	if err := testPool.QueryRow(context.Background(), `SELECT string_agg(u::text, ' ') FROM unsigned_callers u`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{body, stored} {
		for _, private := range []string{"hdn_", "aaaaaaaa", "@", "example.com", "192.0.2", "127.0.0.1", project.Slug, who.Email, who.ID} {
			if strings.Contains(text, private) {
				t.Errorf("%q is in %s", private, text)
			}
		}
		if at := regexp.MustCompile(`\d+\.\d+\.\d+\.\d+`).FindString(text); at != "" {
			t.Errorf("an address, %s, is in %s", at, text)
		}
	}

	// It is for a Hadron Admin alone.
	if got := member.send(http.MethodGet, "/api/v1/unsigned-callers", nil, nil).expectStatus(t, http.StatusForbidden); got.errorCode(t) != "ROLE_REQUIRED" {
		t.Errorf("a member is told %s", got.errorCode(t))
	}
	s.do(http.MethodGet, "/api/v1/unsigned-callers", "", nil).expectStatus(t, http.StatusForbidden)
	s.do(http.MethodGet, "/api/v1/unsigned-callers", project.APIKey, nil).expectStatus(t, http.StatusForbidden)

	// Every replica counts into it, and it is there once sign-in is required,
	// when nothing more is counted.
	other := newSignInServerIn(t, signin.ModeOptional)
	other.raw(http.MethodGet, base+"/tickets", as("curl/8")).expectStatus(t, http.StatusOK)
	required := newSignInServerIn(t, signin.ModeRequired)
	required.raw(http.MethodGet, base+"/tickets", as("curl/8")).expectStatus(t, http.StatusUnauthorized)
	theirs, _ := required.siteAdmin()
	report = required.unsigned(theirs)
	if got := report.lines(); report.SignIn != "required" || got != strings.Replace(want, "tickets curl ||", "tickets curl |||", 1) {
		t.Errorf("%s: the report holds\n%s", report.SignIn, got)
	}
	// Without sign-in nothing is counted.
	newTestServer(t).raw(http.MethodGet, base+"/specs", as("curl/8")).expectStatus(t, http.StatusOK)
	if got := s.unsigned(admin); got.Total != 7 {
		t.Errorf("off counted: %+v", got)
	}
}

// Callers name themselves, so the names are bounded, and what was not seen for
// a month goes.
func TestTheReportDoesNotGrowWithItsCallers(t *testing.T) {
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	clearUnsigned(t)
	t.Cleanup(func() { clearUnsigned(t) })
	s.raw(http.MethodGet, "/api/v1/projects", map[string]string{"User-Agent": "old-script"})
	if _, err := testPool.Exec(context.Background(), `UPDATE unsigned_callers SET last_seen = NOW() - INTERVAL '31 days'`); err != nil {
		t.Fatal(err)
	}
	if got := s.unsigned(admin); got.Total != 0 || got.Callers == nil {
		t.Errorf("a month later: %+v", got)
	}
	letters := func(i int) string { return "x" + string(rune('a'+i/26)) + string(rune('a'+i%26)) }
	const made = 80
	for i := range made {
		s.raw(http.MethodGet, "/api/v1/projects", map[string]string{"User-Agent": letters(i)}).expectStatus(t, http.StatusOK)
	}
	s.raw(http.MethodGet, "/api/v1/suggestions", map[string]string{"User-Agent": letters(0)}) // one it knows, elsewhere
	s.raw(http.MethodGet, "/api/v1/projects", map[string]string{"User-Agent": "Mozilla/5.0"}) // always told apart
	report := s.unsigned(admin)
	names, others, all := map[string]bool{}, 0, 0
	for _, c := range report.Callers {
		names[c.Client] = true
		all += c.Requests
		if c.Client == "other" {
			others += c.Requests
		}
	}
	if len(names) != 52 || others != made-50 || all != made+2 || !names["browser"] || names["old-script"] || report.Total != 53 {
		t.Errorf("%d clients, %d requests as other, %d in all, %d rows", len(names), others, all, report.Total)
	}
}

// A count that cannot be kept, or read, is not the caller's trouble.
func TestCountingNeverFailsARequest(t *testing.T) {
	s := newSignInServer(t)
	admin, _ := s.siteAdmin()
	if _, err := testPool.Exec(context.Background(), `ALTER TABLE unsigned_callers RENAME TO unsigned_callers_away`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := testPool.Exec(context.Background(), `ALTER TABLE unsigned_callers_away RENAME TO unsigned_callers`); err != nil {
			t.Fatal(err)
		}
	})
	s.raw(http.MethodGet, "/api/v1/projects", nil).expectStatus(t, http.StatusOK)
	admin.send(http.MethodGet, "/api/v1/unsigned-callers", nil, nil).expectStatus(t, http.StatusInternalServerError)
}
