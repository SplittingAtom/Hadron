package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// errorOf returns the code and message of an error response.
func errorOf(t *testing.T, r *apiResponse) (code, message string) {
	t.Helper()
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(r.Body, &envelope); err != nil {
		t.Fatalf("decode error envelope: %v; body: %s", err, r.Body)
	}
	return envelope.Error.Code, envelope.Error.Message
}

// noDatabaseText fails when an error message carries the database's wording.
func noDatabaseText(t *testing.T, message string) {
	t.Helper()
	for _, leak := range []string{"SQLSTATE", "constraint", "duplicate key", "projects_", "violates"} {
		if strings.Contains(message, leak) {
			t.Errorf("message carries database text (%q): %s", leak, message)
		}
	}
}

// TestProjectUpdate covers PATCH /projects/{slug}: what it changes, what it
// refuses, and the status of each refusal.
func TestProjectUpdate(t *testing.T) {
	ts := newTestServer(t)

	type projectBody struct {
		Name          string `json:"name"`
		Code          string `json:"code"`
		Description   string `json:"description"`
		Repository    string `json:"repository"`
		DefaultBranch string `json:"default_branch"`
	}
	create := func(t *testing.T) (path, code, key string) {
		t.Helper()
		slug, code := unique("upd"), uniqueCode()
		var created struct {
			APIKey string `json:"api_key"`
		}
		ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
			"name": "Update me", "slug": slug, "code": code,
		}, ts.browserHeaders()).expectStatus(t, http.StatusCreated).decodeData(t, &created)
		return "/api/v1/projects/" + slug, code, created.APIKey
	}
	get := func(t *testing.T, path, key string) (p projectBody) {
		t.Helper()
		ts.do(http.MethodGet, path, key, nil).expectStatus(t, http.StatusOK).decodeData(t, &p)
		return p
	}

	t.Run("the fields a request names change and the rest stay", func(t *testing.T) {
		path, code, key := create(t)
		var updated projectBody
		ts.do(http.MethodPatch, path, key, map[string]any{
			"name": "Renamed", "description": "new", "repository": "example.com/org/repo", "default_branch": "trunk",
		}).expectStatus(t, http.StatusOK).decodeData(t, &updated)
		want := projectBody{Name: "Renamed", Code: code, Description: "new", Repository: "example.com/org/repo", DefaultBranch: "trunk"}
		if updated != want {
			t.Errorf("updated = %+v, want %+v", updated, want)
		}
		if got := get(t, path, key); got != want {
			t.Errorf("stored = %+v, want %+v", got, want)
		}
		// The same code again is not a change.
		ts.do(http.MethodPatch, path, key, map[string]any{"code": code}).expectStatus(t, http.StatusOK)
	})

	t.Run("the code cannot be removed", func(t *testing.T) {
		path, code, key := create(t)
		resp := ts.do(http.MethodPatch, path, key, map[string]any{"code": "", "name": "Not applied"}).
			expectStatus(t, http.StatusBadRequest)
		errCode, message := errorOf(t, resp)
		if errCode != "BAD_REQUEST" || !strings.Contains(message, "code cannot be removed") {
			t.Errorf("error = %s: %s", errCode, message)
		}
		if got := get(t, path, key); got.Code != code || got.Name != "Update me" {
			t.Errorf("the refused update changed the project: %+v", got)
		}
	})

	t.Run("a code that breaks the rule is refused", func(t *testing.T) {
		path, code, key := create(t)
		for _, bad := range []string{"A", "abc", "1AB", "AB-C", "ABCDEFGHIJK", " AB"} {
			resp := ts.do(http.MethodPatch, path, key, map[string]any{"code": bad})
			errCode, message := errorOf(t, resp)
			if resp.Status != http.StatusBadRequest || errCode != "BAD_REQUEST" ||
				!strings.Contains(message, "code") || !strings.Contains(message, "is not valid") ||
				!strings.Contains(message, "2 to 10 capital letters and digits") {
				t.Errorf("code %q: status %d, body %s", bad, resp.Status, resp.Body)
			}
		}
		if got := get(t, path, key); got.Code != code {
			t.Errorf("code = %q, want %q", got.Code, code)
		}
	})

	t.Run("a code changes while the project has no tickets", func(t *testing.T) {
		path, _, key := create(t)
		next := uniqueCode()
		ts.do(http.MethodPatch, path, key, map[string]any{"code": next}).expectStatus(t, http.StatusOK)
		if got := get(t, path, key); got.Code != next {
			t.Errorf("code = %q, want %q", got.Code, next)
		}
		var ticket struct {
			DisplayID string `json:"display_id"`
		}
		ts.do(http.MethodPost, path+"/tickets", key, map[string]any{"title": "First", "description": "d"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &ticket)
		if ticket.DisplayID != next+"-1" {
			t.Errorf("display id = %q, want %q", ticket.DisplayID, next+"-1")
		}
	})

	t.Run("a code does not change once the project has a ticket", func(t *testing.T) {
		path, code, key := create(t)
		var ticket struct {
			ID string `json:"id"`
		}
		ts.do(http.MethodPost, path+"/tickets", key, map[string]any{"title": "First", "description": "d"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &ticket)

		refused := func(t *testing.T) {
			t.Helper()
			resp := ts.do(http.MethodPatch, path, key, map[string]any{"code": uniqueCode()}).
				expectStatus(t, http.StatusConflict)
			errCode, message := errorOf(t, resp)
			if errCode != "PROJECT_CODE_IN_USE" || !strings.Contains(message, "code cannot change") ||
				!strings.Contains(message, "the project has tickets") || !strings.Contains(message, code+"-1") {
				t.Errorf("error = %s: %s", errCode, message)
			}
			if got := get(t, path, key); got.Code != code {
				t.Errorf("code = %q, want %q", got.Code, code)
			}
		}
		refused(t)

		// A deleted ticket keeps its display id, so it still holds the code.
		ts.do(http.MethodDelete, path+"/tickets/"+ticket.ID, key, nil).expectStatus(t, http.StatusNoContent)
		refused(t)

		// The other fields, and the same code, are still accepted.
		ts.do(http.MethodPatch, path, key, map[string]any{"code": code, "name": "Still editable"}).
			expectStatus(t, http.StatusOK)
	})

	// A project created before codes were required has none. It may be given
	// its first code through the API even with tickets: they have no display
	// ids, so there is no prefix to split.
	t.Run("a project that has no code can be given one", func(t *testing.T) {
		path, _, key := create(t)
		ts.do(http.MethodPost, path+"/tickets", key, map[string]any{"title": "First", "description": "d"}).
			expectStatus(t, http.StatusCreated)
		slug := strings.TrimPrefix(path, "/api/v1/projects/")
		if _, err := testPool.Exec(t.Context(), `UPDATE projects SET code = NULL WHERE slug = $1`, slug); err != nil {
			t.Fatal(err)
		}
		first := uniqueCode()
		ts.do(http.MethodPatch, path, key, map[string]any{"code": first}).expectStatus(t, http.StatusOK)
		if got := get(t, path, key); got.Code != first {
			t.Errorf("code = %q, want %q", got.Code, first)
		}
		// From then on it is a code like any other.
		ts.do(http.MethodPatch, path, key, map[string]any{"code": uniqueCode()}).expectStatus(t, http.StatusConflict)
	})

	t.Run("a code another project has is a conflict that names it", func(t *testing.T) {
		path, code, key := create(t)
		_, taken, _ := create(t)
		resp := ts.do(http.MethodPatch, path, key, map[string]any{"code": taken}).expectStatus(t, http.StatusConflict)
		errCode, message := errorOf(t, resp)
		if errCode != "DUPLICATE_PROJECT_CODE" || !strings.Contains(message, "code") || !strings.Contains(message, taken) {
			t.Errorf("error = %s: %s", errCode, message)
		}
		noDatabaseText(t, message)
		if got := get(t, path, key); got.Code != code {
			t.Errorf("code = %q, want %q", got.Code, code)
		}
	})

	t.Run("an empty or over-long value is a 400 that names the field", func(t *testing.T) {
		path, _, key := create(t)
		for field, body := range map[string]map[string]any{
			"name":           {"name": "  "},
			"name ":          {"name": strings.Repeat("n", 256)},
			"repository":     {"repository": strings.Repeat("r", 501)},
			"default_branch": {"default_branch": strings.Repeat("b", 101)},
		} {
			resp := ts.do(http.MethodPatch, path, key, body)
			errCode, message := errorOf(t, resp)
			if resp.Status != http.StatusBadRequest || errCode != "BAD_REQUEST" || !strings.Contains(message, strings.TrimSpace(field)) {
				t.Errorf("%s: status %d, body %s", field, resp.Status, resp.Body)
			}
			noDatabaseText(t, message)
		}
		if got := get(t, path, key); got.Name != "Update me" {
			t.Errorf("name = %q", got.Name)
		}
	})

	t.Run("a body that is not JSON is a 400", func(t *testing.T) {
		path, _, key := create(t)
		ts.do(http.MethodPatch, path, key, "not an object").expectStatus(t, http.StatusBadRequest)
	})

	t.Run("an unknown project is a 404", func(t *testing.T) {
		ts.doWithHeaders(http.MethodPatch, "/api/v1/projects/"+unique("missing"), "", map[string]any{"name": "x"}, ts.browserHeaders()).
			expectStatus(t, http.StatusNotFound)
	})
}

// TestProjectCreateConflicts: a slug or a code that another project has is
// refused with 409 and a message that names the field and the value.
func TestProjectCreateConflicts(t *testing.T) {
	ts := newTestServer(t)
	slug, code := unique("dup"), uniqueCode()
	ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", map[string]any{
		"name": "First", "slug": slug, "code": code,
	}, ts.browserHeaders()).expectStatus(t, http.StatusCreated)

	for _, tc := range []struct {
		field, value, wantCode string
		body                   map[string]any
	}{
		{"slug", slug, "DUPLICATE_PROJECT_SLUG", map[string]any{"name": "Second", "slug": slug, "code": uniqueCode()}},
		{"code", code, "DUPLICATE_PROJECT_CODE", map[string]any{"name": "Second", "slug": unique("dup"), "code": code}},
	} {
		t.Run(tc.field, func(t *testing.T) {
			resp := ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", tc.body, ts.browserHeaders()).
				expectStatus(t, http.StatusConflict)
			errCode, message := errorOf(t, resp)
			if errCode != tc.wantCode || !strings.Contains(message, tc.field) || !strings.Contains(message, tc.value) {
				t.Errorf("error = %s: %s", errCode, message)
			}
			noDatabaseText(t, message)
		})
	}

	t.Run("an over-long name or slug is a 400", func(t *testing.T) {
		for field, body := range map[string]map[string]any{
			"name": {"name": strings.Repeat("n", 256), "slug": unique("long"), "code": uniqueCode()},
			"slug": {"name": "Long", "slug": strings.Repeat("s", 101), "code": uniqueCode()},
		} {
			resp := ts.doWithHeaders(http.MethodPost, "/api/v1/projects", "", body, ts.browserHeaders())
			_, message := errorOf(t, resp)
			if resp.Status != http.StatusBadRequest || !strings.Contains(message, field+" is too long") {
				t.Errorf("%s: status %d, body %s", field, resp.Status, resp.Body)
			}
		}
	})

	// The first project is untouched and there is still one of it.
	var first struct {
		Name string `json:"name"`
	}
	ts.do(http.MethodGet, "/api/v1/projects/"+slug, "", nil).expectStatus(t, http.StatusOK).decodeData(t, &first)
	if first.Name != "First" {
		t.Errorf("name = %q, want First", first.Name)
	}
}

// TestProjectDeleteUnknown: deleting a project that does not exist is a 404.
func TestProjectDeleteUnknown(t *testing.T) {
	ts := newTestServer(t)
	ts.doWithHeaders(http.MethodDelete, "/api/v1/projects/"+unique("missing"), "", nil, ts.browserHeaders()).
		expectStatus(t, http.StatusNotFound)
}
