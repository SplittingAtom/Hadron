package api_test

import (
	"net/http"
	"testing"
)

// TestPublicEndpoints covers the routes that carry no auth at all — the ones an
// agent or operator hits before holding a key.
func TestPublicEndpoints(t *testing.T) {
	ts := newTestServer(t)

	t.Run("health", func(t *testing.T) {
		ts.do(http.MethodGet, "/health", "", nil).expectStatus(t, http.StatusOK)
	})

	t.Run("onboarding guide", func(t *testing.T) {
		resp := ts.do(http.MethodGet, "/api/v1/onboarding", "", nil).expectStatus(t, http.StatusOK)
		if len(resp.Body) == 0 {
			t.Error("onboarding guide is empty")
		}
	})

	t.Run("agent api reference", func(t *testing.T) {
		resp := ts.do(http.MethodGet, "/api/v1/agent-api", "", nil).expectStatus(t, http.StatusOK)
		if len(resp.Body) == 0 {
			t.Error("agent API reference is empty")
		}
	})

	t.Run("cross-project activity feed", func(t *testing.T) {
		ts.do(http.MethodGet, "/api/v1/activity?limit=5", "", nil).expectStatus(t, http.StatusOK)
	})
}

// TestProjectLifecycle covers creation, listing and the guards around slugs.
func TestProjectLifecycle(t *testing.T) {
	ts := newTestServer(t)

	t.Run("create returns a usable key", func(t *testing.T) {
		project := ts.newProject()
		ts.do(http.MethodGet, "/api/v1/projects/"+project.Slug, project.APIKey, nil).
			expectStatus(t, http.StatusOK)
	})

	t.Run("duplicate slug is rejected", func(t *testing.T) {
		project := ts.newProject()
		ts.do(http.MethodPost, "/api/v1/projects", project.APIKey, map[string]any{
			"name": "Duplicate",
			"slug": project.Slug,
		}).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("missing name is rejected", func(t *testing.T) {
		ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
			"slug": unique("noname"),
		}, ts.browserHeaders()).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("missing slug is rejected", func(t *testing.T) {
		ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
			"name": "No Slug",
		}, ts.browserHeaders()).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("created project appears in the list", func(t *testing.T) {
		project := ts.newProject()
		resp := ts.do(http.MethodGet, "/api/v1/projects", "", nil).expectStatus(t, http.StatusOK)

		var listed []struct {
			Slug string `json:"slug"`
		}
		resp.decodeItems(t, &listed)

		for _, p := range listed {
			if p.Slug == project.Slug {
				return
			}
		}
		t.Errorf("project %q missing from the list of %d projects", project.Slug, len(listed))
	})
}
