package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/signin"
)

// faultyDatabase is the test database over connections that can fail.
type faultyDatabase struct {
	pool *pgxpool.Pool
	down atomic.Bool
	// failing is a part of a statement: one that has it fails.
	failing atomic.Value
}

func (f *faultyDatabase) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if part, _ := f.failing.Load().(string); part != "" && strings.Contains(q.SQL, part) {
		ctx, cancel := context.WithCancel(ctx)
		cancel()
		return ctx
	}
	return ctx
}
func (f *faultyDatabase) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (f *faultyDatabase) setDown(down bool) {
	f.down.Store(down)
	f.pool.Reset()
}

func newFaultyDatabase(t *testing.T) *faultyDatabase {
	t.Helper()
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping API integration test")
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("HADRON_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	f := &faultyDatabase{}
	dial := cfg.ConnConfig.DialFunc
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if f.down.Load() {
			return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("connection refused")}
		}
		return dial(ctx, network, addr)
	}
	cfg.ConnConfig.Tracer = f
	if f.pool, err = pgxpool.NewWithConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.pool.Close)
	return f
}

// captureLog gives what is logged until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	return &log
}

// While the database does not answer, no key is told that it is wrong, nothing
// is told to be missing, and nobody is let through.
func TestADatabaseThatIsDownRefusesNoKey(t *testing.T) {
	for _, mode := range []signin.Mode{signin.ModeOff, signin.ModeOptional, signin.ModeRequired} {
		t.Run(string(mode), func(t *testing.T) {
			s := newSignInServerIn(t, signin.ModeOptional)
			project := s.newProject()
			admin, _ := s.siteAdmin()
			provisioning := admin.provisioningKey(nil)
			db := newFaultyDatabase(t)
			router := api.BuildRouter(db.pool, nil)
			if mode != signin.ModeOff {
				router = api.BuildRouter(db.pool, nil, newSignInServerIn(t, mode).service)
			}
			srv := httptest.NewServer(router)
			t.Cleanup(srv.Close)
			ts := &testServer{t: t, URL: srv.URL, client: srv.Client()}
			base := "/api/v1/projects/" + project.Slug
			note := map[string]any{"body": "b"}
			newProject := map[string]any{"name": "never", "slug": unique("never")}

			requests := map[string]func(secret string) *apiResponse{
				"a read":                func(k string) *apiResponse { return ts.do(http.MethodGet, base+"/tickets", k, nil) },
				"a write":               func(k string) *apiResponse { return ts.do(http.MethodPost, base+"/memories", k, note) },
				"a write in no project": func(k string) *apiResponse { return ts.do(http.MethodPost, "/api/v1/suggestions", k, map[string]any{}) },
				"MCP": func(k string) *apiResponse {
					r := ts.mcp(k).request(t, "tools/list", nil, nil)
					return &apiResponse{Status: r.Status, Body: []byte(r.Body)}
				},
				"a read without a key": func(string) *apiResponse { return ts.do(http.MethodGet, base+"/tickets", "", nil) },
				"a write from a browser": func(string) *apiResponse {
					return ts.doWithHeaders(http.MethodPost, base+"/memories", "", note, ts.browserHeaders())
				},
				"a provisioning key": func(string) *apiResponse {
					return ts.do(http.MethodPost, "/api/v1/projects", provisioning.Secret, newProject)
				},
			}
			if mode == signin.ModeOff { // there are no provisioning keys
				delete(requests, "a provisioning key")
			}
			if mode == signin.ModeRequired { // refused before anything is looked up
				delete(requests, "a read without a key")
				delete(requests, "a write from a browser")
			}
			all := func(when string) {
				t.Helper()
				for name, send := range requests {
					for which, secret := range map[string]string{"right": project.APIKey, "wrong": wrongSecret(project.APIKey)} {
						log := captureLog(t)
						r := send(secret)
						if r.Status != http.StatusServiceUnavailable || !strings.Contains(string(r.Body), "the server could not look this up") {
							t.Errorf("%s, %s with the %s key: %d %s", when, name, which, r.Status, r.Body)
						}
						if strings.Contains(string(r.Body), "refused") || !strings.Contains(log.String(), "connection refused") || strings.Contains(log.String(), secret) {
							t.Errorf("%s, %s: answered %s, logged %s", when, name, r.Body, log)
						}
						if name == "MCP" {
							var answer struct {
								JSONRPC string
								Error   struct{ Code int }
							}
							if json.Unmarshal(r.Body, &answer) != nil || answer.JSONRPC != "2.0" || answer.Error.Code == 0 {
								t.Errorf("not JSON-RPC: %s", r.Body)
							}
						} else if r.errorCode(t) != "UNAVAILABLE" {
							t.Errorf("%s: code %s", name, r.errorCode(t))
						}
					}
				}
			}
			db.setDown(true)
			all("never used")
			db.setDown(false)
			ts.do(http.MethodGet, base+"/tickets", project.APIKey, nil).expectStatus(t, http.StatusOK)
			db.setDown(true)
			all("used before")
			db.setDown(false)
			ts.do(http.MethodGet, base+"/tickets", project.APIKey, nil).expectStatus(t, http.StatusOK)
			if code := ts.do(http.MethodGet, base+"/tickets", wrongSecret(project.APIKey), nil).expectStatus(t, http.StatusUnauthorized).errorCode(t); code != "UNAUTHORIZED" {
				t.Error(code)
			}
		})
	}
}

// Every route that names a ticket by its display id, when only that lookup
// fails; and the bulk requests, when a change does.
func TestAFaultWhileFindingATicket(t *testing.T) {
	db := newFaultyDatabase(t)
	srv := httptest.NewServer(api.BuildRouter(db.pool, nil))
	t.Cleanup(srv.Close)
	ts := &testServer{t: t, URL: srv.URL, client: srv.Client()}
	project := ts.newProject()
	owner := ts.newOwnerKey(project, "owner")
	var ticket struct {
		DisplayID string `json:"display_id"`
	}
	id := ts.newTicket(project, "Found or not")
	base := "/api/v1/projects/" + project.Slug
	ts.do(http.MethodGet, base+"/tickets/"+id, owner, nil).expectStatus(t, http.StatusOK).decodeData(t, &ticket)

	db.failing.Store("SELECT id FROM tickets WHERE display_id")
	tried := 0
	for _, rt := range allRoutes(t, project.Slug, ticket.DisplayID) {
		if !strings.Contains(rt.pattern, "{ticketID}") {
			continue
		}
		tried++
		log := captureLog(t)
		r := ts.do(rt.method, rt.path, owner, map[string]any{})
		if r.Status != http.StatusServiceUnavailable || r.errorCode(t) != "UNAVAILABLE" || !strings.Contains(log.String(), "context canceled") {
			t.Errorf("%s %s: %d %s, logged %s", rt.method, rt.pattern, r.Status, r.Body, log)
		}
	}
	if tried < 15 {
		t.Errorf("only %d routes name a ticket", tried)
	}
	if r := ts.do(http.MethodPost, base+"/tickets/"+id+"/links", owner, map[string]any{"ticket_id": ticket.DisplayID, "link_type": "related"}); r.Status != http.StatusServiceUnavailable {
		t.Errorf("the target of a link: %d %s", r.Status, r.Body)
	}

	label := map[string]any{"tickets": []string{ticket.DisplayID}, "add": []string{"x"}}
	var bulk bulkResponse
	ts.do(http.MethodPost, base+"/tickets/bulk/label", owner, label).expectStatus(t, http.StatusOK).decodeData(t, &bulk)
	if len(bulk.Results) != 1 || bulk.Results[0].Error == nil || bulk.Results[0].Error.Code != "INTERNAL_ERROR" || bulk.Results[0].Error.Message != "the request could not be carried out" {
		t.Errorf("a bulk request: %+v", bulk)
	}

	// What is refused is refused as before, also a name that is no text.
	db.failing.Store("")
	for path, message := range map[string]string{
		base + "/tickets/NONE-1": "invalid or unknown ticket ID",
		base + "/tickets/%FF":    "invalid or unknown ticket ID",
		base + "/tickets/%00":    "invalid or unknown ticket ID",
		"/api/v1/projects/%FF":   "project not found",
		"/api/v1/projects/none-": "project not found",
	} {
		if r := ts.do(http.MethodGet, path, "", nil); r.Status != http.StatusNotFound || r.errorMessage(t) != message {
			t.Errorf("%s: %d %s", path, r.Status, r.Body)
		}
	}
	if r := ts.do(http.MethodGet, base, "hdn_proj_\xff\xff\xff\xff\xff\xff\xff\xff\xff", nil); r.Status != http.StatusUnauthorized || r.errorMessage(t) != "invalid API key" {
		t.Errorf("a key that is no text: %d %s", r.Status, r.Body)
	}
}

// With sign-in optional, a route that does not look at keys still says nothing
// of a key that could not be checked.
func TestAKeyThatCannotBeCheckedIsNotCountedAsUnsigned(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	db := newFaultyDatabase(t)
	srv := httptest.NewServer(api.BuildRouter(db.pool, nil, s.service))
	t.Cleanup(srv.Close)
	ts := &testServer{t: t, URL: srv.URL, client: srv.Client()}
	// A client whose name has many digits is not told apart.
	client := strings.Map(func(r rune) rune {
		if r <= '9' {
			return r - '0' + 'a'
		}
		return r
	}, uniqueCode())
	count := func() (n int) {
		t.Helper()
		if err := testPool.QueryRow(context.Background(), `SELECT COUNT(*) FROM unsigned_callers WHERE client LIKE $1 || '%'`, client).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	send := func() {
		t.Helper()
		ts.doWithHeaders(http.MethodGet, "/api/v1/projects", wrongSecret(project.APIKey), nil, map[string]string{"User-Agent": client}).expectStatus(t, http.StatusOK)
	}
	db.failing.Store("FROM project_api_keys WHERE key_prefix")
	send()
	if n := count(); n != 0 {
		t.Errorf("counted %d", n)
	}
	db.failing.Store("")
	send()
	if n := count(); n != 1 {
		t.Errorf("a wrong key was counted %d times, want 1", n)
	}
}
