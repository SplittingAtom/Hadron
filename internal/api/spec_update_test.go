package api_test

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
)

// Changes of one spec that overlap are all kept (HDN-133): each writes the
// whole row back, and used to restore what it had read of the other fields.
func TestSpecChangesAtOnce(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	base := "/api/v1/projects/" + p.Slug + "/specs"
	type stored struct {
		ID           string   `json:"id"`
		Title        string   `json:"title"`
		Description  string   `json:"description"`
		Architecture string   `json:"architecture"`
		Goals        []string `json:"goals"`
		Constraints  []string `json:"constraints"`
	}
	var spec stored
	ts.do(http.MethodPost, base, p.APIKey, map[string]any{"title": "Shared", "description": "First", "author": "sam"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	path := base + "/" + spec.ID

	for round := range 10 {
		want := fmt.Sprintf("round %d", round)
		var wg sync.WaitGroup
		for field, value := range map[string]any{"title": want, "description": want, "architecture": want,
			"goals": []string{want}, "constraints": []string{want}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if r := ts.do(http.MethodPatch, path, p.APIKey, map[string]any{field: value}); r.Status != http.StatusOK {
					t.Errorf("%s: status %d, body %s", field, r.Status, r.Body)
				}
			}()
		}
		wg.Wait()
		var got stored
		ts.do(http.MethodGet, path, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &got)
		if got.Title != want || got.Description != want || got.Architecture != want ||
			len(got.Goals) != 1 || got.Goals[0] != want || len(got.Constraints) != 1 || got.Constraints[0] != want {
			t.Fatalf("a change of %q was lost: %+v", want, got)
		}
	}
}

// A spec keeps its title (HDN-167), as a ticket does.
func TestSpecTitleCannotBeBlank(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	base := "/api/v1/projects/" + p.Slug + "/specs"

	for _, title := range []string{"", " \t\n"} {
		msg := ts.do(http.MethodPost, base, p.APIKey, map[string]any{"title": title, "description": "Why", "author": "sam"}).
			expectStatus(t, http.StatusBadRequest).errorMessage(t)
		if msg != "title is required" {
			t.Errorf("create with title %q: %q", title, msg)
		}
	}

	type stored struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		UpdatedAt   string `json:"updated_at"`
	}
	var before, after stored
	ts.do(http.MethodPost, base, p.APIKey, map[string]any{"title": "Keeps its title", "description": "Why", "author": "sam"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &before)
	path := base + "/" + before.ID
	ts.do(http.MethodGet, path, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &before)

	for _, title := range []string{"", "   ", "\t\n"} {
		resp := ts.do(http.MethodPatch, path, p.APIKey, map[string]any{"title": title, "description": "Changed"}).
			expectStatus(t, http.StatusBadRequest)
		if code, msg := resp.errorCode(t), resp.errorMessage(t); code != "BAD_REQUEST" || msg != "title: cannot be empty" {
			t.Errorf("title %q: %s %q", title, code, msg)
		}
	}
	ts.do(http.MethodGet, path, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &after)
	if after != before {
		t.Errorf("refused patches changed the spec: %+v, was %+v", after, before)
	}

	// Leaving the title out, or sending null, keeps it.
	for _, body := range []map[string]any{{"description": "New"}, {"title": nil, "description": "New"}} {
		ts.do(http.MethodPatch, path, p.APIKey, body).expectStatus(t, http.StatusOK).decodeData(t, &after)
	}
	if after.Title != before.Title || after.Description != "New" {
		t.Errorf("stored %+v, want the title kept", after)
	}
}
