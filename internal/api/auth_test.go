package api_test

import (
	"net/http"
	"testing"
)

// TestAuthMatrix pins down how APIKeyAuth resolves a project. These are
// characterization tests: they record what the middleware does today so the
// keyless fallback can be changed deliberately rather than by accident.
func TestAuthMatrix(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	path := "/api/v1/projects/" + project.Slug + "/tickets"

	t.Run("valid key is accepted", func(t *testing.T) {
		ts.do(http.MethodGet, path, project.APIKey, nil).expectStatus(t, http.StatusOK)
	})

	t.Run("malformed key is rejected", func(t *testing.T) {
		resp := ts.do(http.MethodGet, path, "not-a-hadron-key", nil).
			expectStatus(t, http.StatusUnauthorized)
		if got := resp.errorCode(t); got != "UNAUTHORIZED" {
			t.Errorf("error code = %q, want UNAUTHORIZED", got)
		}
	})

	t.Run("well-formed but unknown key is rejected", func(t *testing.T) {
		resp := ts.do(http.MethodGet, path, "hdn_proj_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa_zz", nil).
			expectStatus(t, http.StatusUnauthorized)
		if got := resp.errorCode(t); got != "UNAUTHORIZED" {
			t.Errorf("error code = %q, want UNAUTHORIZED", got)
		}
	})

	// The web UI calls the API without a key and relies on the project slug in
	// the URL. That fallback grants full read AND write access to anyone who
	// can reach the server — the behaviour a REQUIRE_API_KEY option would gate.
	t.Run("no key falls back to the slug in the URL", func(t *testing.T) {
		ts.do(http.MethodGet, path, "", nil).expectStatus(t, http.StatusOK)
	})

	t.Run("no key and unknown slug is not found", func(t *testing.T) {
		resp := ts.do(http.MethodGet, "/api/v1/projects/no-such-project-xyz/tickets", "", nil).
			expectStatus(t, http.StatusNotFound)
		if got := resp.errorCode(t); got != "NOT_FOUND" {
			t.Errorf("error code = %q, want NOT_FOUND", got)
		}
	})
}

// TestRevokedKeyIsRejected covers the multi-key lifecycle: a minted key works,
// and stops working once revoked.
func TestRevokedKeyIsRejected(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()

	resp := ts.do(http.MethodPost, "/api/v1/projects/"+project.Slug+"/keys", project.APIKey,
		map[string]any{"name": "worker-key"}).expectStatus(t, http.StatusCreated)

	var minted struct {
		ID     string `json:"id"`
		Secret string `json:"api_key"`
	}
	resp.decodeData(t, &minted)

	path := "/api/v1/projects/" + project.Slug + "/tickets"
	ts.do(http.MethodGet, path, minted.Secret, nil).expectStatus(t, http.StatusOK)

	ts.do(http.MethodDelete, "/api/v1/projects/"+project.Slug+"/keys/"+minted.ID, project.APIKey, nil).
		expectStatus(t, http.StatusNoContent)

	ts.do(http.MethodGet, path, minted.Secret, nil).expectStatus(t, http.StatusUnauthorized)
}

// TestLastKeyCannotBeDeleted guards the invariant that a project always keeps
// at least one usable credential.
func TestLastKeyCannotBeDeleted(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()

	resp := ts.do(http.MethodGet, "/api/v1/projects/"+project.Slug+"/keys", project.APIKey, nil).
		expectStatus(t, http.StatusOK)

	var keys []struct {
		ID string `json:"id"`
	}
	resp.decodeData(t, &keys)
	if len(keys) != 1 {
		t.Fatalf("new project has %d keys, want 1", len(keys))
	}

	deleted := ts.do(http.MethodDelete, "/api/v1/projects/"+project.Slug+"/keys/"+keys[0].ID,
		project.APIKey, nil).expectStatus(t, http.StatusConflict)
	if got := deleted.errorCode(t); got != "LAST_KEY" {
		t.Errorf("error code = %q, want LAST_KEY", got)
	}
}

// TestCrossProjectAccessIsRefused covers the guard that keeps a credential
// inside its own project: an API key is scoped to one project, so addressing
// another project's URL with it is refused rather than silently served from the
// key's own project.
func TestCrossProjectAccessIsRefused(t *testing.T) {
	ts := newTestServer(t)
	attacker := ts.newProject()
	victim := ts.newProject()

	t.Run("cannot mint a key for another project", func(t *testing.T) {
		resp := ts.do(http.MethodPost, "/api/v1/projects/"+victim.Slug+"/keys", attacker.APIKey,
			map[string]any{"name": unique("cross-project")}).
			expectStatus(t, http.StatusForbidden)
		if got := resp.errorCode(t); got != "FORBIDDEN" {
			t.Errorf("error code = %q, want FORBIDDEN", got)
		}
	})

	t.Run("cannot list another project's keys", func(t *testing.T) {
		ts.do(http.MethodGet, "/api/v1/projects/"+victim.Slug+"/keys", attacker.APIKey, nil).
			expectStatus(t, http.StatusForbidden)
	})

	t.Run("cannot read another project's tickets", func(t *testing.T) {
		ts.do(http.MethodGet, "/api/v1/projects/"+victim.Slug+"/tickets", attacker.APIKey, nil).
			expectStatus(t, http.StatusForbidden)
	})

	t.Run("cannot write to another project", func(t *testing.T) {
		ts.do(http.MethodPost, "/api/v1/projects/"+victim.Slug+"/tickets", attacker.APIKey,
			map[string]any{"title": "planted", "description": "should never land"}).
			expectStatus(t, http.StatusForbidden)
	})

	t.Run("own project still works", func(t *testing.T) {
		ts.do(http.MethodGet, "/api/v1/projects/"+attacker.Slug+"/tickets", attacker.APIKey, nil).
			expectStatus(t, http.StatusOK)
	})
}

// TestKeyManagementRequiresKeyOrBrowser covers the guard on credential
// creation: an agent with no key cannot mint one, while the web UI can.
func TestKeyManagementRequiresKeyOrBrowser(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	path := "/api/v1/projects/" + project.Slug + "/keys"

	t.Run("keyless without an origin is refused", func(t *testing.T) {
		resp := ts.do(http.MethodPost, path, "", map[string]any{"name": unique("curl")}).
			expectStatus(t, http.StatusForbidden)
		if got := resp.errorCode(t); got != "FORBIDDEN" {
			t.Errorf("error code = %q, want FORBIDDEN", got)
		}
	})

	t.Run("keyless from the web UI is allowed", func(t *testing.T) {
		ts.doWithHeaders(http.MethodPost, path, "", map[string]any{"name": unique("webui")},
			ts.browserHeaders()).expectStatus(t, http.StatusCreated)
	})

	t.Run("keyless with a foreign origin is refused", func(t *testing.T) {
		ts.doWithHeaders(http.MethodPost, path, "", map[string]any{"name": unique("evil")},
			map[string]string{"Origin": "http://evil.example.com"}).
			expectStatus(t, http.StatusForbidden)
	})

	t.Run("a key for this project is allowed", func(t *testing.T) {
		ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": unique("agent")}).
			expectStatus(t, http.StatusCreated)
	})

	t.Run("listing keys stays open to the keyless web UI", func(t *testing.T) {
		ts.do(http.MethodGet, path, "", nil).expectStatus(t, http.StatusOK)
	})

	t.Run("revoking keyless without an origin is refused", func(t *testing.T) {
		resp := ts.do(http.MethodGet, path, "", nil).expectStatus(t, http.StatusOK)
		var keys []struct {
			ID string `json:"id"`
		}
		resp.decodeData(t, &keys)
		ts.do(http.MethodDelete, path+"/"+keys[0].ID, "", nil).expectStatus(t, http.StatusForbidden)
	})
}

// TestRequireAPIKeyClosesKeylessFallback covers the switch a deployment beyond
// a trusted network flips.
func TestRequireAPIKeyClosesKeylessFallback(t *testing.T) {
	t.Setenv("REQUIRE_API_KEY", "true")

	ts := newTestServer(t)
	// Project creation is a global route and stays open; the key it returns is
	// the only way into the project once the fallback is closed.
	project := ts.newProject()
	path := "/api/v1/projects/" + project.Slug + "/tickets"

	t.Run("keyless is refused", func(t *testing.T) {
		resp := ts.do(http.MethodGet, path, "", nil).expectStatus(t, http.StatusUnauthorized)
		if got := resp.errorCode(t); got != "UNAUTHORIZED" {
			t.Errorf("error code = %q, want UNAUTHORIZED", got)
		}
	})

	t.Run("keyless is refused even from the web UI", func(t *testing.T) {
		ts.doWithHeaders(http.MethodGet, path, "", nil, ts.browserHeaders()).
			expectStatus(t, http.StatusUnauthorized)
	})

	t.Run("a valid key still works", func(t *testing.T) {
		ts.do(http.MethodGet, path, project.APIKey, nil).expectStatus(t, http.StatusOK)
	})
}
