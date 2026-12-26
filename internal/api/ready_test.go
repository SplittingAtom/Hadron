package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/api"
)

func decodeReady(t *testing.T, resp *apiResponse) map[string]string {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(resp.Body, &body); err != nil {
		t.Fatalf("decode: %v; body: %s", err, resp.Body)
	}
	return body
}

func TestReadiness(t *testing.T) {
	ts := newTestServer(t)

	t.Run("ready when the database answers and the schema is current", func(t *testing.T) {
		resp := ts.do(http.MethodGet, "/ready", "", nil).expectStatus(t, http.StatusOK)
		if body := decodeReady(t, resp); body["status"] != "ready" {
			t.Errorf("body = %v, want status ready", body)
		}
	})

	t.Run("503 naming the migration when one is pending", func(t *testing.T) {
		ctx := context.Background()
		// Make the newest migration look unapplied, then put the record back.
		var version string
		if err := testPool.QueryRow(ctx,
			`DELETE FROM schema_migrations WHERE version = (SELECT max(version) FROM schema_migrations) RETURNING version`,
		).Scan(&version); err != nil {
			t.Fatalf("remove migration record: %v", err)
		}
		t.Cleanup(func() {
			if _, err := testPool.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
				t.Fatalf("restore migration record: %v", err)
			}
		})

		resp := ts.do(http.MethodGet, "/ready", "", nil).expectStatus(t, http.StatusServiceUnavailable)
		body := decodeReady(t, resp)
		if body["status"] != "not_ready" || !strings.Contains(body["reason"], version) {
			t.Errorf("body = %v, want not_ready with a reason naming %s", body, version)
		}

		// Liveness is unaffected: the pod should not be restarted for this.
		ts.do(http.MethodGet, "/health", "", nil).expectStatus(t, http.StatusOK)
	})

	t.Run("503 when the database is unreachable", func(t *testing.T) {
		// A pool is lazy: it connects on first use, so one pointed at a closed
		// port builds fine and fails when the probe queries it.
		dead, err := pgxpool.New(context.Background(),
			"postgres://hadron:unused@127.0.0.1:1/hadron?sslmode=disable&connect_timeout=1")
		if err != nil {
			t.Fatalf("build pool: %v", err)
		}
		t.Cleanup(dead.Close)
		srv := httptest.NewServer(api.BuildRouter(dead, nil))
		t.Cleanup(srv.Close)
		down := &testServer{t: t, URL: srv.URL, client: srv.Client()}

		resp := down.do(http.MethodGet, "/ready", "", nil).expectStatus(t, http.StatusServiceUnavailable)
		body := decodeReady(t, resp)
		if body["status"] != "not_ready" || body["reason"] != "database unreachable" {
			t.Errorf("body = %v, want not_ready, database unreachable", body)
		}
		if strings.Contains(string(resp.Body), "127.0.0.1") {
			t.Errorf("response leaks the database address: %s", resp.Body)
		}
		down.do(http.MethodGet, "/health", "", nil).expectStatus(t, http.StatusOK)
	})
}
