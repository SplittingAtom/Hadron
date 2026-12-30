package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/keys"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
	"golang.org/x/crypto/bcrypt"
)

// runKeys runs the server-side command `hadron keys ...` against the test
// database and returns what it wrote to standard output and standard error.
func runKeys(args ...string) (stdout, stderr string, err error) {
	var out, errOut bytes.Buffer
	err = keys.Run(context.Background(), args, &out, &errOut, database.Connect)
	return out.String(), errOut.String(), err
}

// newOwnerKey bootstraps an owner key for the project the way an operator
// does, with the server-side command, and returns its secret.
func (ts *testServer) newOwnerKey(p testProject, name string) string {
	ts.t.Helper()
	out, _, err := runKeys("create", "--project", p.Slug, "--name", name, "--role", "owner")
	if err != nil {
		ts.t.Fatalf("hadron keys create: %v", err)
	}
	return strings.TrimSpace(out)
}

// keyNamed returns the listed key with the given name.
func (ts *testServer) keyNamed(p testProject, name string) keyView {
	ts.t.Helper()
	for _, k := range ts.listKeys(p) {
		if k.Name == name {
			return k
		}
	}
	ts.t.Fatalf("project has no key named %q", name)
	return keyView{}
}

func expectOwnerKeyRequired(t *testing.T, resp *apiResponse) {
	t.Helper()
	resp.expectStatus(t, http.StatusForbidden)
	if got := resp.errorCode(t); got != "OWNER_KEY_REQUIRED" {
		t.Errorf("error code = %q, want OWNER_KEY_REQUIRED", got)
	}
	if msg := resp.errorMessage(t); !strings.Contains(msg, "owner") {
		t.Errorf("message %q does not say an owner key is needed", msg)
	}
}

// TestKeysCreateCommand covers the server-side bootstrap: it creates an owner
// key, prints the secret once and nowhere else, and stores only the hash.
func TestKeysCreateCommand(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug

	// Anything the command logged would land here.
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	stdout, stderr, err := runKeys("create", "--project", project.Slug, "--name", "owner", "--role", "owner")
	if err != nil {
		t.Fatalf("hadron keys create: %v", err)
	}
	secret := strings.TrimSuffix(stdout, "\n")

	t.Run("standard output is the secret and nothing else", func(t *testing.T) {
		if !strings.HasPrefix(secret, "hdn_proj_") || strings.ContainsAny(secret, " \n") || stdout != secret+"\n" {
			t.Errorf("stdout = %q, want one line holding the secret", stdout)
		}
	})

	t.Run("the secret is printed once and not logged", func(t *testing.T) {
		if strings.Contains(stderr, secret) {
			t.Errorf("stderr repeats the secret: %q", stderr)
		}
		if strings.Contains(logged.String(), secret) || strings.Contains(logged.String(), secret[17:]) {
			t.Errorf("the secret was logged: %q", logged.String())
		}
		for _, want := range []string{"owner key", project.Slug, "shown once"} {
			if !strings.Contains(stderr, want) {
				t.Errorf("stderr %q does not mention %q", stderr, want)
			}
		}
	})

	t.Run("only the hash is stored", func(t *testing.T) {
		var row string
		var prefix, hash, role string
		if err := testPool.QueryRow(context.Background(),
			`SELECT k::text, key_prefix, key_hash, role FROM project_api_keys k WHERE project_id = $1 AND name = 'owner'`,
			project.ID).Scan(&row, &prefix, &hash, &role); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(row, secret) {
			t.Error("the stored row holds the plaintext secret")
		}
		if role != "owner" || prefix != secret[:17] {
			t.Errorf("stored role %q, prefix %q", role, prefix)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(secret)); err != nil {
			t.Errorf("the stored hash is not the bcrypt hash of the secret: %v", err)
		}
	})

	t.Run("the key works and is listed as an owner key", func(t *testing.T) {
		ts.do(http.MethodPost, base+"/memories", secret, map[string]any{"body": "written with the owner key"}).
			expectStatus(t, http.StatusCreated)
		if k := ts.keyNamed(project, "owner"); k.Role != "owner" || k.Secret != "" {
			t.Errorf("listed key = %+v, want role owner and no secret", k)
		}
	})

	t.Run("it takes an agent label and an expiry, and defaults to an agent key", func(t *testing.T) {
		expires := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
		_, stderr, err := runKeys("create", "--project", project.Slug, "--name", "second",
			"--role", "owner", "--agent-id", " pat ", "--expires-at", expires.Format(time.RFC3339))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(stderr, expires.Format(time.RFC3339)) {
			t.Errorf("stderr %q does not give the expiry", stderr)
		}
		k := ts.keyNamed(project, "second")
		if k.Role != "owner" || k.AgentID == nil || *k.AgentID != "pat" || k.ExpiresAt == nil || !k.ExpiresAt.Equal(expires) {
			t.Errorf("key = %+v", k)
		}

		if _, _, err := runKeys("create", "--project", project.Slug, "--name", "worker"); err != nil {
			t.Fatal(err)
		}
		if k := ts.keyNamed(project, "worker"); k.Role != "agent" {
			t.Errorf("role = %q, want agent when --role is not given", k.Role)
		}
	})

	t.Run("it refuses what the API refuses", func(t *testing.T) {
		for name, tc := range map[string]struct {
			args []string
			want string
		}{
			"a name already in use": {[]string{"--project", project.Slug, "--name", "owner", "--role", "owner"}, "already exists"},
			"an unknown project":    {[]string{"--project", unique("nowhere"), "--name", "owner", "--role", "owner"}, "not found"},
			"an unknown role":       {[]string{"--project", project.Slug, "--name", "x", "--role", "admin"}, "role must be"},
			"an expiry in the past": {[]string{"--project", project.Slug, "--name", "x", "--expires-at", "2001-01-01T00:00:00Z"}, "in the future"},
			"an unreadable expiry":  {[]string{"--project", project.Slug, "--name", "x", "--expires-at", "next week"}, "RFC 3339"},
		} {
			stdout, _, err := runKeys(append([]string{"create"}, tc.args...)...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: err = %v, want one containing %q", name, err, tc.want)
			}
			if stdout != "" {
				t.Errorf("%s: wrote %q to stdout on failure", name, stdout)
			}
		}
	})

	t.Run("the key limit applies", func(t *testing.T) {
		t.Setenv("HADRON_PROJECT_KEY_LIMIT", "10")
		full := ts.newProject()
		for i := 1; i < 10; i++ {
			if _, _, err := runKeys("create", "--project", full.Slug, "--name", unique("k")); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := runKeys("create", "--project", full.Slug, "--name", "one-too-many", "--role", "owner"); err == nil ||
			!strings.Contains(err.Error(), "limit of API keys") {
			t.Errorf("err = %v, want the key limit", err)
		}
	})

	t.Run("bad arguments print usage without opening the database", func(t *testing.T) {
		noConnect := func(context.Context) (*pgxpool.Pool, error) {
			t.Error("the database was opened")
			return nil, context.Canceled
		}
		for _, args := range [][]string{
			nil,
			{"list"},
			{"create"},
			{"create", "--project", project.Slug},
			{"create", "--name", "owner"},
			{"create", "--project", project.Slug, "--name", "owner", "extra"},
			{"create", "--project", project.Slug, "--name", "owner", "--no-such-flag"},
		} {
			var out, errOut bytes.Buffer
			if code := keys.Main(context.Background(), args, &out, &errOut, noConnect); code != 1 {
				t.Errorf("%v: exit code %d, want 1", args, code)
			}
			if !strings.Contains(errOut.String(), "Usage:") || out.Len() != 0 {
				t.Errorf("%v: stdout %q, stderr %q", args, out.String(), errOut.String())
			}
		}
	})

	t.Run("Main reports success and a database that cannot be reached", func(t *testing.T) {
		var out, errOut bytes.Buffer
		args := []string{"create", "--project", project.Slug, "--name", "via-main", "--role", "owner"}
		if code := keys.Main(context.Background(), args, &out, &errOut, database.Connect); code != 0 {
			t.Fatalf("exit code %d; stderr %q", code, errOut.String())
		}
		unreachable := func(context.Context) (*pgxpool.Pool, error) { return nil, context.DeadlineExceeded }
		out.Reset()
		errOut.Reset()
		if code := keys.Main(context.Background(), args, &out, &errOut, unreachable); code != 1 || out.Len() != 0 {
			t.Errorf("exit code %d, stdout %q", code, out.String())
		}
	})
}

// TestOwnerKeyCreationNeedsAnOwnerKey: through the API, only an owner key of
// the project creates another owner key.
func TestOwnerKeyCreationNeedsAnOwnerKey(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	owner := ts.newOwnerKey(project, "owner")
	path := "/api/v1/projects/" + project.Slug + "/keys"

	t.Run("an owner key creates an owner key", func(t *testing.T) {
		var k keyView
		ts.do(http.MethodPost, path, owner, map[string]any{"name": "second-owner", "role": "owner", "agent_id": "pat"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &k)
		if k.Role != "owner" || k.Secret == "" {
			t.Fatalf("created key = %+v, want an owner key with its secret", k)
		}
		// And the new key is an owner key in its own right.
		ts.do(http.MethodPost, path, k.Secret, map[string]any{"name": "third-owner", "role": "owner"}).
			expectStatus(t, http.StatusCreated)
	})

	t.Run("an owner key still creates agent keys", func(t *testing.T) {
		var k keyView
		ts.do(http.MethodPost, path, owner, map[string]any{"name": "made-by-owner"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &k)
		if k.Role != "agent" {
			t.Errorf("role = %q, want agent", k.Role)
		}
	})

	t.Run("an agent key and the web UI are refused", func(t *testing.T) {
		before := len(ts.listKeys(project))
		body := map[string]any{"name": "sneaky", "role": "owner"}
		expectOwnerKeyRequired(t, ts.do(http.MethodPost, path, project.APIKey, body))
		expectOwnerKeyRequired(t, ts.doWithHeaders(http.MethodPost, path, "", body, ts.browserHeaders()))
		ts.do(http.MethodPost, path, "", body).expectStatus(t, http.StatusUnauthorized)
		if after := len(ts.listKeys(project)); after != before {
			t.Errorf("key count went from %d to %d on refused requests", before, after)
		}
	})

	t.Run("another project's owner key is refused", func(t *testing.T) {
		other := ts.newProject()
		otherOwner := ts.newOwnerKey(other, "owner")
		ts.do(http.MethodPost, path, otherOwner, map[string]any{"name": "foreign", "role": "owner"}).
			expectStatus(t, http.StatusForbidden)
	})

	t.Run("an expired owner key is refused", func(t *testing.T) {
		expiring := ts.newOwnerKey(project, "expiring-owner")
		if _, err := testPool.Exec(context.Background(),
			`UPDATE project_api_keys SET expires_at = NOW() - INTERVAL '1 minute' WHERE project_id = $1 AND name = 'expiring-owner'`,
			project.ID); err != nil {
			t.Fatal(err)
		}
		resp := ts.do(http.MethodPost, path, expiring, map[string]any{"name": "late", "role": "owner"}).
			expectStatus(t, http.StatusUnauthorized)
		if got := resp.errorCode(t); got != "KEY_EXPIRED" {
			t.Errorf("error code = %q, want KEY_EXPIRED", got)
		}
	})
}

// TestOwnerKeysAreProtected: an owner key is rotated and revoked only with an
// owner key; agent keys are managed as before.
func TestOwnerKeysAreProtected(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	owner := ts.newOwnerKey(project, "owner")
	ownerID := ts.keyNamed(project, "owner").ID
	path := "/api/v1/projects/" + project.Slug + "/keys"

	t.Run("an agent key and the web UI cannot rotate or revoke an owner key", func(t *testing.T) {
		expectOwnerKeyRequired(t, ts.do(http.MethodPost, path+"/"+ownerID+"/rotate", project.APIKey, nil))
		expectOwnerKeyRequired(t, ts.doWithHeaders(http.MethodPost, path+"/"+ownerID+"/rotate", "", nil, ts.browserHeaders()))
		expectOwnerKeyRequired(t, ts.do(http.MethodDelete, path+"/"+ownerID, project.APIKey, nil))
		expectOwnerKeyRequired(t, ts.doWithHeaders(http.MethodDelete, path+"/"+ownerID, "", nil, ts.browserHeaders()))
		// The owner key is untouched: same secret, still there.
		ts.do(http.MethodGet, path, owner, nil).expectStatus(t, http.StatusOK)
	})

	t.Run("agent keys are managed as before", func(t *testing.T) {
		for _, viaUI := range []bool{false, true} {
			var k, rotated keyView
			ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": unique("worker")}).
				expectStatus(t, http.StatusCreated).decodeData(t, &k)
			key, headers := project.APIKey, map[string]string(nil)
			if viaUI {
				key, headers = "", ts.browserHeaders()
			}
			ts.doWithHeaders(http.MethodPost, path+"/"+k.ID+"/rotate", key, nil, headers).
				expectStatus(t, http.StatusOK).decodeData(t, &rotated)
			if rotated.Role != "agent" || rotated.Secret == "" || rotated.Secret == k.Secret {
				t.Errorf("rotated key = %+v", rotated)
			}
			ts.doWithHeaders(http.MethodDelete, path+"/"+k.ID, key, nil, headers).expectStatus(t, http.StatusNoContent)
		}
	})

	t.Run("a key that does not exist is still not found", func(t *testing.T) {
		missing := "00000000-0000-4000-8000-000000000000"
		ts.do(http.MethodPost, path+"/"+missing+"/rotate", project.APIKey, nil).expectStatus(t, http.StatusNotFound)
		ts.do(http.MethodDelete, path+"/"+missing, project.APIKey, nil).expectStatus(t, http.StatusNotFound)
		// Nor is another project's key, owner or not.
		other := ts.newProject()
		ts.newOwnerKey(other, "owner")
		foreignID := ts.keyNamed(other, "owner").ID
		ts.do(http.MethodPost, path+"/"+foreignID+"/rotate", owner, nil).expectStatus(t, http.StatusNotFound)
		ts.do(http.MethodDelete, path+"/"+foreignID, owner, nil).expectStatus(t, http.StatusNotFound)
	})

	t.Run("an owner key rotates and revokes owner keys", func(t *testing.T) {
		second := ts.newOwnerKey(project, "second-owner")
		secondID := ts.keyNamed(project, "second-owner").ID

		var rotated keyView
		ts.do(http.MethodPost, path+"/"+secondID+"/rotate", owner, nil).
			expectStatus(t, http.StatusOK).decodeData(t, &rotated)
		if rotated.Role != "owner" || rotated.Secret == "" {
			t.Errorf("rotated key = %+v, want an owner key with a new secret", rotated)
		}
		ts.do(http.MethodGet, path, second, nil).expectStatus(t, http.StatusUnauthorized)
		ts.do(http.MethodGet, path, rotated.Secret, nil).expectStatus(t, http.StatusOK)

		ts.do(http.MethodDelete, path+"/"+secondID, owner, nil).expectStatus(t, http.StatusNoContent)
		ts.do(http.MethodGet, path, rotated.Secret, nil).expectStatus(t, http.StatusUnauthorized)
	})

	t.Run("the last key cannot be deleted, whatever its role", func(t *testing.T) {
		solo := ts.newProject()
		soloOwner := ts.newOwnerKey(solo, "owner")
		soloPath := "/api/v1/projects/" + solo.Slug + "/keys"
		ts.do(http.MethodDelete, soloPath+"/"+ts.keyNamed(solo, "default").ID, soloOwner, nil).
			expectStatus(t, http.StatusNoContent)

		resp := ts.do(http.MethodDelete, soloPath+"/"+ts.keyNamed(testProject{Slug: solo.Slug}, "owner").ID, soloOwner, nil).
			expectStatus(t, http.StatusConflict)
		if got := resp.errorCode(t); got != "LAST_KEY" {
			t.Errorf("error code = %q, want LAST_KEY", got)
		}
		// With only an owner key left, the web UI can still add an agent key.
		ts.doWithHeaders(http.MethodPost, soloPath, "", map[string]any{"name": "new-agent"}, ts.browserHeaders()).
			expectStatus(t, http.StatusCreated)
	})
}

// guardedServer serves two routes behind the real project middleware and the
// owner-only guard, the way an owner-only route is mounted in the router. The
// handler reports the key it was given.
func guardedServer(t *testing.T) *testServer {
	t.Helper()
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping API integration test")
	}
	projectSvc := service.NewProjectService(
		repository.NewProjectRepo(testPool), repository.NewSubProjectRepo(testPool), repository.NewAPIKeyRepo(testPool))

	seen := func(w http.ResponseWriter, r *http.Request) {
		key := middleware.GetAPIKey(r.Context())
		json.NewEncoder(w).Encode(map[string]any{
			"key_id": key.ID, "role": key.Role, "agent_id": key.AgentID, "name": key.Name,
			"is_owner": middleware.IsOwner(r.Context()),
		})
	}
	r := chi.NewRouter()
	r.Route("/api/v1/projects/{slug}", func(r chi.Router) {
		r.Use(middleware.APIKeyAuth(projectSvc))
		r.Use(middleware.RequireKeyOrBrowser(nil))
		r.With(middleware.RequireOwnerKey).Post("/owner-only", seen)
		r.With(middleware.RequireOwnerKey).Get("/owner-only", seen)
		r.Get("/whoami", func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{
				"keyed":    middleware.GetAPIKey(r.Context()) != nil,
				"is_owner": middleware.IsOwner(r.Context()),
			})
		})
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return &testServer{t: t, URL: srv.URL, client: srv.Client()}
}

// TestRequireOwnerKey tests the owner-only guard directly, on a route of its
// own: only a valid, unexpired owner key of the addressed project passes.
func TestRequireOwnerKey(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	other := ts.newProject()
	guarded := guardedServer(t)
	path := "/api/v1/projects/" + project.Slug + "/owner-only"

	if _, _, err := runKeys("create", "--project", project.Slug, "--name", "owner", "--role", "owner", "--agent-id", "pat"); err != nil {
		t.Fatal(err)
	}
	// The secret is needed below, so take a second owner key through the helper.
	owner := ts.newOwnerKey(project, "owner-2")
	otherOwner := ts.newOwnerKey(other, "owner")

	t.Run("an owner key passes, and the handler is given the key", func(t *testing.T) {
		for _, method := range []string{http.MethodPost, http.MethodGet} {
			var got struct {
				KeyID   string  `json:"key_id"`
				Role    string  `json:"role"`
				Name    string  `json:"name"`
				AgentID *string `json:"agent_id"`
				IsOwner bool    `json:"is_owner"`
			}
			guarded.do(method, path, owner, nil).expectStatus(t, http.StatusOK).decodeJSON(t, &got)
			if got.Role != "owner" || got.Name != "owner-2" || !got.IsOwner || got.KeyID != ts.keyNamed(project, "owner-2").ID {
				t.Errorf("%s: handler saw %+v", method, got)
			}
		}
	})

	t.Run("an agent key is refused", func(t *testing.T) {
		expectOwnerKeyRequired(t, guarded.do(http.MethodPost, path, project.APIKey, nil))
		expectOwnerKeyRequired(t, guarded.do(http.MethodGet, path, project.APIKey, nil))
		// From the web UI's origin as well: the key decides, not the origin.
		expectOwnerKeyRequired(t, guarded.doWithHeaders(http.MethodPost, path, project.APIKey, nil, guarded.browserHeaders()))
	})

	t.Run("a keyless request is refused, the web UI included", func(t *testing.T) {
		expectOwnerKeyRequired(t, guarded.doWithHeaders(http.MethodPost, path, "", nil, guarded.browserHeaders()))
		expectOwnerKeyRequired(t, guarded.do(http.MethodGet, path, "", nil))
		expectOwnerKeyRequired(t, guarded.doWithHeaders(http.MethodGet, path, "", nil, guarded.browserHeaders()))
		// With neither a key nor a browser, a write does not get as far as the guard.
		guarded.do(http.MethodPost, path, "", nil).expectStatus(t, http.StatusUnauthorized)
	})

	t.Run("another project's owner key is refused", func(t *testing.T) {
		resp := guarded.do(http.MethodPost, path, otherOwner, nil).expectStatus(t, http.StatusForbidden)
		if got := resp.errorCode(t); got != "FORBIDDEN" {
			t.Errorf("error code = %q, want FORBIDDEN", got)
		}
		guarded.do(http.MethodGet, path, otherOwner, nil).expectStatus(t, http.StatusForbidden)
	})

	t.Run("a wrong secret is refused", func(t *testing.T) {
		forged := owner[:17] + strings.Repeat("x", len(owner)-17)
		guarded.do(http.MethodPost, path, forged, nil).expectStatus(t, http.StatusUnauthorized)
	})

	t.Run("an owner key stops passing the moment it expires", func(t *testing.T) {
		expiring := ts.newOwnerKey(project, "expiring")
		guarded.do(http.MethodPost, path, expiring, nil).expectStatus(t, http.StatusOK)
		if _, err := testPool.Exec(context.Background(),
			`UPDATE project_api_keys SET expires_at = NOW() - INTERVAL '1 minute' WHERE project_id = $1 AND name = 'expiring'`,
			project.ID); err != nil {
			t.Fatal(err)
		}
		resp := guarded.do(http.MethodPost, path, expiring, nil).expectStatus(t, http.StatusUnauthorized)
		if got := resp.errorCode(t); got != "KEY_EXPIRED" {
			t.Errorf("error code = %q, want KEY_EXPIRED", got)
		}
	})

	t.Run("a revoked owner key is refused", func(t *testing.T) {
		revoked := ts.newOwnerKey(project, "revoked")
		ts.do(http.MethodDelete, "/api/v1/projects/"+project.Slug+"/keys/"+ts.keyNamed(project, "revoked").ID, owner, nil).
			expectStatus(t, http.StatusNoContent)
		guarded.do(http.MethodPost, path, revoked, nil).expectStatus(t, http.StatusUnauthorized)
	})

	t.Run("an unguarded route knows who is an owner", func(t *testing.T) {
		whoami := "/api/v1/projects/" + project.Slug + "/whoami"
		for name, tc := range map[string]struct {
			key          string
			keyed, owner bool
		}{
			"owner key": {owner, true, true},
			"agent key": {project.APIKey, true, false},
			"keyless":   {"", false, false},
		} {
			var got struct {
				Keyed   bool `json:"keyed"`
				IsOwner bool `json:"is_owner"`
			}
			guarded.do(http.MethodGet, whoami, tc.key, nil).expectStatus(t, http.StatusOK).decodeJSON(t, &got)
			if got.Keyed != tc.keyed || got.IsOwner != tc.owner {
				t.Errorf("%s: keyed %v, owner %v", name, got.Keyed, got.IsOwner)
			}
		}
	})
}
