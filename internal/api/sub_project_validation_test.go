package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

type subProjectView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	Path string `json:"path"`
}

// TestSubProjectCreateValidation: a sub-project needs a name and a slug of
// the documented shape, and each refusal is a 400 that names the field.
func TestSubProjectCreateValidation(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	path := "/api/v1/projects/" + project.Slug + "/sub-projects"

	for name, tc := range map[string]struct {
		body map[string]any
		want string
	}{
		"an empty body":                {map[string]any{}, "name is required"},
		"no name":                      {map[string]any{"slug": "api"}, "name is required"},
		"a blank name":                 {map[string]any{"name": "   ", "slug": "api"}, "name is required"},
		"no slug":                      {map[string]any{"name": "API"}, "slug is required"},
		"an empty slug":                {map[string]any{"name": "API", "slug": ""}, "slug is required"},
		"a slug with capitals":         {map[string]any{"name": "API", "slug": "Backend"}, `slug "Backend" is not valid`},
		"a slug with a space":          {map[string]any{"name": "API", "slug": "back end"}, "is not valid"},
		"a slug with a slash":          {map[string]any{"name": "API", "slug": "a/b"}, "is not valid"},
		"a slug with an underscore":    {map[string]any{"name": "API", "slug": "a_b"}, "is not valid"},
		"a slug that starts with a -":  {map[string]any{"name": "API", "slug": "-api"}, "is not valid"},
		"a slug that ends with a -":    {map[string]any{"name": "API", "slug": "api-"}, "is not valid"},
		"a slug with a doubled hyphen": {map[string]any{"name": "API", "slug": "a--b"}, "is not valid"},
		"a slug that is too long":      {map[string]any{"name": "API", "slug": strings.Repeat("s", 101)}, "slug: must be 100 characters or fewer"},
		"a name that is too long":      {map[string]any{"name": strings.Repeat("n", 256), "slug": "api"}, "name: must be 255 characters or fewer"},
		"a path that is too long":      {map[string]any{"name": "API", "slug": "api", "path": strings.Repeat("p", 501)}, "path: must be 500 characters or fewer"},
	} {
		t.Run(name, func(t *testing.T) {
			resp := ts.do(http.MethodPost, path, project.APIKey, tc.body).expectStatus(t, http.StatusBadRequest)
			code, message := errorOf(t, resp)
			if code != "BAD_REQUEST" || !strings.Contains(message, tc.want) {
				t.Errorf("error = %s: %s, want BAD_REQUEST with %q", code, message, tc.want)
			}
			noDatabaseText(t, message)
		})
	}

	t.Run("nothing was stored by the refused requests", func(t *testing.T) {
		var items []subProjectView
		if total := ts.do(http.MethodGet, path, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items); total != 0 {
			t.Errorf("the project has %d sub-projects, want none: %+v", total, items)
		}
	})

	t.Run("a valid one is created, its name trimmed", func(t *testing.T) {
		var sp subProjectView
		ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": "  Backend API ", "slug": "backend-api-2"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &sp)
		if sp.Name != "Backend API" || sp.Slug != "backend-api-2" || sp.ID == "" {
			t.Errorf("sub-project = %+v", sp)
		}
		// The longest slug and name the columns hold are accepted.
		ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": strings.Repeat("n", 255), "slug": strings.Repeat("s", 100)}).
			expectStatus(t, http.StatusCreated)
	})

	t.Run("a slug the project already has is a 409", func(t *testing.T) {
		resp := ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": "Again", "slug": "backend-api-2"}).
			expectStatus(t, http.StatusConflict)
		code, message := errorOf(t, resp)
		if code != "DUPLICATE_SUB_PROJECT_SLUG" || !strings.Contains(message, `slug "backend-api-2"`) {
			t.Errorf("error = %s: %s", code, message)
		}
		noDatabaseText(t, message)
	})

	t.Run("another project may use the same slug", func(t *testing.T) {
		other := ts.newProject()
		ts.do(http.MethodPost, "/api/v1/projects/"+other.Slug+"/sub-projects", other.APIKey, map[string]any{"name": "Theirs", "slug": "backend-api-2"}).
			expectStatus(t, http.StatusCreated)
	})
}

// TestSubProjectUpdateValidation: PATCH cannot empty the name and cannot
// touch the slug.
func TestSubProjectUpdateValidation(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug + "/sub-projects"
	ts.do(http.MethodPost, base, project.APIKey, map[string]any{"name": "Backend", "slug": "backend", "path": "internal/"}).
		expectStatus(t, http.StatusCreated)

	for name, tc := range map[string]struct {
		body map[string]any
		want string
	}{
		"an empty name":           {map[string]any{"name": ""}, "name cannot be empty"},
		"a blank name":            {map[string]any{"name": "  "}, "name cannot be empty"},
		"a name that is too long": {map[string]any{"name": strings.Repeat("n", 256)}, "name: must be 255 characters or fewer"},
		"a path that is too long": {map[string]any{"path": strings.Repeat("p", 501)}, "path: must be 500 characters or fewer"},
		"an empty slug":           {map[string]any{"slug": ""}, "slug"},
		"another slug":            {map[string]any{"slug": "frontend"}, "slug"},
	} {
		t.Run(name, func(t *testing.T) {
			resp := ts.do(http.MethodPatch, base+"/backend", project.APIKey, tc.body).expectStatus(t, http.StatusBadRequest)
			code, message := errorOf(t, resp)
			if code != "BAD_REQUEST" || !strings.Contains(message, tc.want) {
				t.Errorf("error = %s: %s, want BAD_REQUEST with %q", code, message, tc.want)
			}
			noDatabaseText(t, message)
		})
	}

	t.Run("the refused requests changed nothing", func(t *testing.T) {
		var sp subProjectView
		ts.do(http.MethodGet, base+"/backend", project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &sp)
		if sp.Name != "Backend" || sp.Slug != "backend" || sp.Path != "internal/" {
			t.Errorf("sub-project = %+v", sp)
		}
	})

	t.Run("a name is changed and trimmed, and a path may be emptied", func(t *testing.T) {
		var sp subProjectView
		ts.do(http.MethodPatch, base+"/backend", project.APIKey, map[string]any{"name": " Backend API ", "path": ""}).
			expectStatus(t, http.StatusOK).decodeData(t, &sp)
		if sp.Name != "Backend API" || sp.Slug != "backend" || sp.Path != "" {
			t.Errorf("sub-project = %+v", sp)
		}
	})

	t.Run("an unknown sub-project is a 404", func(t *testing.T) {
		ts.do(http.MethodPatch, base+"/missing", project.APIKey, map[string]any{"name": "x"}).expectStatus(t, http.StatusNotFound)
	})

	// A row written before this rule, or on another instance, may have a slug
	// the rule would refuse. It still reads, changes and deletes.
	t.Run("a sub-project with an older slug still works", func(t *testing.T) {
		if _, err := testPool.Exec(context.Background(),
			`INSERT INTO sub_projects (project_id, name, slug) VALUES ($1, 'Old', 'Old_Slug')`, project.ID); err != nil {
			t.Fatal(err)
		}
		var sp subProjectView
		ts.do(http.MethodPatch, base+"/Old_Slug", project.APIKey, map[string]any{"name": "Older"}).
			expectStatus(t, http.StatusOK).decodeData(t, &sp)
		if sp.Name != "Older" || sp.Slug != "Old_Slug" {
			t.Errorf("sub-project = %+v", sp)
		}
		var items []subProjectView
		ts.do(http.MethodGet, base, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items)
		if len(items) != 2 {
			t.Errorf("the list has %d sub-projects, want 2: %+v", len(items), items)
		}
		ts.do(http.MethodDelete, base+"/Old_Slug", project.APIKey, nil).expectStatus(t, http.StatusNoContent)
	})
}

// TestClaimWithoutAgentID: a claim always has a holder. One that names no
// agent is recorded under the key's agent label, or else the key's name.
func TestClaimWithoutAgentID(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug
	var labelled keyView
	ts.do(http.MethodPost, base+"/keys", project.APIKey, map[string]any{"name": "builder", "agent_id": "claude-a"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &labelled)

	type claimed struct {
		AssignedTo    string `json:"assigned_to"`
		AgentProvider string `json:"agent_provider"`
		Status        string `json:"status"`
	}
	claim := func(t *testing.T, key string, body map[string]any) (string, claimed) {
		t.Helper()
		id := ts.readyTicket(project, "A ticket to claim")
		var out claimed
		ts.do(http.MethodPost, base+"/tickets/"+id+"/claim", key, body).expectStatus(t, http.StatusOK).decodeData(t, &out)
		if out.Status != "in_progress" {
			t.Errorf("status = %s, want in_progress", out.Status)
		}
		return id, out
	}
	firstLog := func(t *testing.T, id string) string {
		t.Helper()
		var entries []struct {
			Message string `json:"message"`
		}
		ts.do(http.MethodGet, base+"/tickets/"+id+"/log", project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries)
		if len(entries) == 0 {
			t.Fatal("the claim wrote no log entry")
		}
		return entries[len(entries)-1].Message
	}

	t.Run("an agent_id that is sent is the holder", func(t *testing.T) {
		id, out := claim(t, labelled.Secret, map[string]any{"agent_id": " impl-1 ", "agent_provider": "claude-code"})
		if out.AssignedTo != "impl-1" || out.AgentProvider != "claude-code" {
			t.Errorf("claimed = %+v, want impl-1", out)
		}
		if got := firstLog(t, id); got != "Agent impl-1 (claude-code) claimed ticket" {
			t.Errorf("log = %q", got)
		}
	})
	t.Run("without one, the key's agent label", func(t *testing.T) {
		id, out := claim(t, labelled.Secret, map[string]any{})
		if out.AssignedTo != "claude-a" {
			t.Errorf("assigned_to = %q, want claude-a", out.AssignedTo)
		}
		if got := firstLog(t, id); got != "Agent claude-a claimed ticket" {
			t.Errorf("log = %q", got)
		}
	})
	t.Run("an empty or blank one counts as none", func(t *testing.T) {
		if _, out := claim(t, labelled.Secret, map[string]any{"agent_id": "  ", "agent_provider": "test"}); out.AssignedTo != "claude-a" {
			t.Errorf("assigned_to = %q, want claude-a", out.AssignedTo)
		}
	})
	t.Run("a key with no label gives its name", func(t *testing.T) {
		if _, out := claim(t, project.APIKey, map[string]any{}); out.AssignedTo != "default" {
			t.Errorf("assigned_to = %q, want default", out.AssignedTo)
		}
	})
	t.Run("the web UI, which has no key, is web_ui", func(t *testing.T) {
		id := ts.readyTicket(project, "A ticket to claim from the browser")
		var out claimed
		ts.doWithHeaders(http.MethodPost, base+"/tickets/"+id+"/claim", "", map[string]any{}, ts.browserHeaders()).
			expectStatus(t, http.StatusOK).decodeData(t, &out)
		if out.AssignedTo != "web_ui" {
			t.Errorf("assigned_to = %q, want web_ui", out.AssignedTo)
		}
	})
	t.Run("an agent_id longer than the column is a 400", func(t *testing.T) {
		id := ts.readyTicket(project, "A ticket nobody gets")
		resp := ts.do(http.MethodPost, base+"/tickets/"+id+"/claim", project.APIKey, map[string]any{"agent_id": strings.Repeat("a", 256)}).
			expectStatus(t, http.StatusBadRequest)
		if _, message := errorOf(t, resp); !strings.Contains(message, "agent_id") {
			t.Errorf("message = %s", message)
		}
	})
}

// TestLogEntryNeedsContent: a log entry with neither a message nor metadata
// is refused; either one alone is enough.
func TestLogEntryNeedsContent(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	path := "/api/v1/projects/" + project.Slug + "/tickets/" + ts.newTicket(project, "A ticket with a log") + "/log"

	for name, body := range map[string]map[string]any{
		"an empty body":               {},
		"only an event type":          {"event_type": "progress"},
		"an empty message":            {"event_type": "progress", "message": ""},
		"a blank message":             {"message": " \n "},
		"null metadata":               {"message": "", "metadata": nil},
		"an empty metadata object":    {"metadata": map[string]any{}},
		"an empty metadata list":      {"metadata": []any{}},
		"an empty metadata string":    {"metadata": " "},
		"a kind and nothing to go on": {"kind": "warning"},
	} {
		t.Run(name, func(t *testing.T) {
			resp := ts.do(http.MethodPost, path, project.APIKey, body).expectStatus(t, http.StatusBadRequest)
			code, message := errorOf(t, resp)
			if code != "BAD_REQUEST" || !strings.Contains(message, "message is required") || !strings.Contains(message, "metadata") {
				t.Errorf("error = %s: %s", code, message)
			}
		})
	}

	for name, body := range map[string]map[string]any{
		"a message alone":         {"message": "tests pass"},
		"metadata alone":          {"event_type": "progress", "metadata": map[string]any{"files": 3}},
		"a number as metadata":    {"metadata": 7},
		"a message and its event": {"event_type": "progress", "message": "tests pass", "kind": "info"},
	} {
		t.Run(name, func(t *testing.T) {
			ts.do(http.MethodPost, path, project.APIKey, body).expectStatus(t, http.StatusCreated)
		})
	}

	var entries []struct {
		Message string `json:"message"`
	}
	if total := ts.do(http.MethodGet, path, project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &entries); total != 4 {
		t.Errorf("the log has %d entries, want the 4 that were accepted", total)
	}
}
