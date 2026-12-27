package api_test

import (
	"net/http"
	"strings"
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
			"code": uniqueCode(),
		}).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("missing name is rejected", func(t *testing.T) {
		ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
			"slug": unique("noname"),
			"code": uniqueCode(),
		}, ts.browserHeaders()).expectStatus(t, http.StatusBadRequest)
	})

	t.Run("missing slug is rejected", func(t *testing.T) {
		ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
			"name": "No Slug",
			"code": uniqueCode(),
		}, ts.browserHeaders()).expectStatus(t, http.StatusBadRequest)
	})

	// F8: every project has a code, so every ticket gets a display id.
	t.Run("missing code is rejected with a message that says what a code is", func(t *testing.T) {
		slug := unique("nocode")
		for _, body := range []map[string]any{
			{"name": "No Code", "slug": slug},
			{"name": "No Code", "slug": slug, "code": ""},
		} {
			resp := ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", body, ts.browserHeaders()).
				expectStatus(t, http.StatusBadRequest)
			if got := resp.errorCode(t); got != "BAD_REQUEST" {
				t.Errorf("error code = %q, want BAD_REQUEST", got)
			}
			for _, want := range []string{"code is required", "2 to 10 capital letters and digits"} {
				if !strings.Contains(string(resp.Body), want) {
					t.Errorf("message does not say %q: %s", want, resp.Body)
				}
			}
		}
		// Nothing was created.
		ts.do(http.MethodGet, "/api/v1/projects/"+slug, "", nil).expectStatus(t, http.StatusNotFound)
	})

	t.Run("a code that breaks the rule is rejected", func(t *testing.T) {
		for _, code := range []string{"A", "abc", "1AB", "AB-C", "ABCDEFGHIJK", " AB"} {
			slug := unique("badcode")
			resp := ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
				"name": "Bad Code", "slug": slug, "code": code,
			}, ts.browserHeaders())
			if resp.Status != http.StatusBadRequest || !strings.Contains(string(resp.Body), "is not valid") {
				t.Errorf("code %q: status %d, body %s", code, resp.Status, resp.Body)
			}
		}
	})

	t.Run("the code numbers the project's tickets", func(t *testing.T) {
		slug, code := unique("coded"), uniqueCode()
		var created struct {
			Code   string `json:"code"`
			APIKey string `json:"api_key"`
		}
		ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
			"name": "Coded", "slug": slug, "code": code,
		}, ts.browserHeaders()).expectStatus(t, http.StatusCreated).decodeData(t, &created)
		if created.Code != code {
			t.Errorf("created code = %q, want %q", created.Code, code)
		}
		var ticket struct {
			DisplayID string `json:"display_id"`
		}
		ts.do(http.MethodPost, "/api/v1/projects/"+slug+"/tickets", created.APIKey, map[string]any{
			"title": "First", "description": "has a display id",
		}).expectStatus(t, http.StatusCreated).decodeData(t, &ticket)
		if ticket.DisplayID != code+"-1" {
			t.Errorf("display id = %q, want %q", ticket.DisplayID, code+"-1")
		}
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
