package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/api"
)

// A database that does not answer is a 500, or a 503 while a reference is looked
// up: not a record without its relations, an empty list or a reference that
// names nothing.
func TestDatabaseFaultIsNotAnAnswer(t *testing.T) {
	f := newLaneFixture(t)
	ctx := context.Background()
	blocker := f.ticket(t, "Blocker", nil)
	var spec struct{ ID string }
	f.do(http.MethodPost, "/specs", map[string]any{"title": "Spec", "description": "d", "author": "sam"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	replay := map[string]any{"title": "Blocked", "description": "d", "spec_id": spec.ID, "idempotency_key": "once",
		"blocked_by": []string{blocker.ID}}
	ticket := f.ticket(t, "Blocked", replay)

	// One connection, which has each statement prepared by the first round:
	// in the second the timeout then comes while the rows are read.
	config := testPool.Config()
	config.MaxConns = 1
	config.ConnConfig.RuntimeParams["statement_timeout"] = "150"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	srv := httptest.NewServer(api.BuildRouter(pool, nil))
	t.Cleanup(srv.Close)
	slow := &testServer{t: t, URL: srv.URL, client: srv.Client()}

	for _, tc := range []struct {
		name, table, method, path string
		body                      any
	}{
		{"a ticket without its dependencies", "ticket_dependencies", "GET", "/tickets/" + ticket.ID, nil},
		{"a ticket without its links", "ticket_links", "GET", "/tickets/" + ticket.ID, nil},
		{"a replay without its links", "ticket_links", "POST", "/tickets", replay},
		{"a display id", "tickets", "GET", "/tickets/" + ticket.DisplayID, nil},
		{"a display id, its events", "tickets", "GET", "/tickets/" + ticket.DisplayID + "/events", nil},
		{"a spec's tickets", "tickets", "GET", "/specs/" + spec.ID + "/tickets", nil},
		{"the export", "tickets", "GET", "/analytics/export", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if r := slow.do(tc.method, f.base+tc.path, f.project.APIKey, tc.body); r.Status != http.StatusOK {
				t.Fatalf("before the fault: status %d, body %s", r.Status, r.Body)
			}
			tx, err := testPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, `LOCK TABLE `+tc.table+` IN ACCESS EXCLUSIVE MODE`); err != nil {
				t.Fatal(err)
			}
			want, code := http.StatusInternalServerError, "INTERNAL_ERROR"
			if strings.HasPrefix(tc.name, "a display id") {
				want, code = http.StatusServiceUnavailable, "UNAVAILABLE"
			}
			if r := slow.do(tc.method, f.base+tc.path, f.project.APIKey, tc.body); r.Status != want || r.errorCode(t) != code {
				t.Errorf("status %d, want %d %s; body %s", r.Status, want, code, r.Body)
			}
		})
	}
	if r := f.do(http.MethodGet, "/tickets/%FF", nil); r.Status != http.StatusNotFound {
		t.Errorf("a reference that is no text: status %d, body %s", r.Status, r.Body)
	}
}

// A ticket the project does not have is a 404 on every route that names one.
func TestUnknownTicketIsNotFound(t *testing.T) {
	f := newLaneFixture(t)
	f.owner = f.ts.newOwnerKey(f.project, unique("owner"))
	known := f.ticket(t, "Known", nil).DisplayID
	for _, route := range []string{
		"GET /X-1", "PATCH /X-1", "DELETE /X-1", "POST /X-1/transition", "POST /X-1/reopen", "POST /X-1/claim", "POST /X-1/complete",
		"POST /X-1/cost", "POST /X-1/notes", "POST /X-1/criteria/1", "GET /X-1/log", "POST /X-1/log", "GET /X-1/events", "POST /X-1/events",
		"POST /X-1/links", "POST /X-1/dependencies", "DELETE /X-1/dependencies", "DELETE /X-1/links/related/" + known,
		"POST /" + known + "/links", "DELETE /" + known + "/links/related/X-1",
	} {
		method, path, _ := strings.Cut(route, " ")
		r := f.asOwner(method, "/tickets"+path, map[string]any{"ticket_id": "X-1", "link_type": "related"})
		if r.Status != http.StatusNotFound || !strings.Contains(string(r.Body), "invalid or unknown") {
			t.Errorf("%s: status %d, body %s", route, r.Status, r.Body)
		}
	}
}
