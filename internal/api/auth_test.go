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

// TestCrossProjectKeyManagement asserts that a credential for one project
// cannot manage another project's keys.
//
// SKIPPED: this describes intended behaviour, not current behaviour. The key
// management handlers resolve the project from the {slug} URL parameter rather
// than from the authenticated caller, so today any valid key — and, via the
// keyless fallback, any unauthenticated caller — can mint a working key for any
// project. Unskip this test as the acceptance criterion for that fix.
func TestCrossProjectKeyManagement(t *testing.T) {
	t.Skip("known vulnerability: key handlers trust the URL slug over the authenticated project")

	ts := newTestServer(t)
	attacker := ts.newProject()
	victim := ts.newProject()

	minted := ts.do(http.MethodPost, "/api/v1/projects/"+victim.Slug+"/keys", attacker.APIKey,
		map[string]any{"name": unique("cross-project")})
	if minted.Status == http.StatusCreated {
		t.Errorf("a key for %q minted a credential for %q", attacker.Slug, victim.Slug)
	}

	listed := ts.do(http.MethodGet, "/api/v1/projects/"+victim.Slug+"/keys", attacker.APIKey, nil)
	if listed.Status == http.StatusOK {
		t.Errorf("a key for %q listed the credentials of %q", attacker.Slug, victim.Slug)
	}
}
