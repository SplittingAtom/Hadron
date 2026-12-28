package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// keyView is an API key as the key endpoints return it.
type keyView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Role      string     `json:"role"`
	AgentID   *string    `json:"agent_id"`
	ExpiresAt *time.Time `json:"expires_at"`
	ToolSet   string     `json:"tool_set"`
	Secret    string     `json:"api_key"`
}

func (ts *testServer) listKeys(p testProject) []keyView {
	ts.t.Helper()
	var keys []keyView
	ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug+"/keys", p.APIKey, nil).
		expectStatus(ts.t, http.StatusOK).decodeData(ts.t, &keys)
	return keys
}

// TestKeyRoleLabelAndExpiry covers what key create accepts and what create,
// list and rotate show.
func TestKeyRoleLabelAndExpiry(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	path := "/api/v1/projects/" + project.Slug + "/keys"

	t.Run("a project's first key is an agent key with no label or expiry", func(t *testing.T) {
		keys := ts.listKeys(project)
		if len(keys) != 1 {
			t.Fatalf("new project has %d keys, want 1", len(keys))
		}
		if k := keys[0]; k.Role != "agent" || k.AgentID != nil || k.ExpiresAt != nil {
			t.Errorf("default key = %+v, want role agent with no label or expiry", k)
		}
	})

	t.Run("a key created with a name only is an agent key", func(t *testing.T) {
		var k keyView
		ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": "plain"}).
			expectStatus(t, http.StatusCreated).decodeData(t, &k)
		if k.Role != "agent" || k.AgentID != nil || k.ExpiresAt != nil {
			t.Errorf("created key = %+v, want role agent with no label or expiry", k)
		}
	})

	expires := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	var labelled keyView

	t.Run("create accepts and returns role, agent label and expiry", func(t *testing.T) {
		ts.do(http.MethodPost, path, project.APIKey, map[string]any{
			"name": "labelled", "role": "agent", "agent_id": "  claude-a  ", "expires_at": expires,
		}).expectStatus(t, http.StatusCreated).decodeData(t, &labelled)

		if labelled.Role != "agent" {
			t.Errorf("role = %q, want agent", labelled.Role)
		}
		if labelled.AgentID == nil || *labelled.AgentID != "claude-a" {
			t.Errorf("agent_id = %v, want the trimmed label claude-a", labelled.AgentID)
		}
		if labelled.ExpiresAt == nil || !labelled.ExpiresAt.Equal(expires) {
			t.Errorf("expires_at = %v, want %v", labelled.ExpiresAt, expires)
		}
		// A key that has not expired yet works.
		ts.do(http.MethodGet, "/api/v1/projects/"+project.Slug+"/tickets", labelled.Secret, nil).
			expectStatus(t, http.StatusOK)
	})

	t.Run("list shows them", func(t *testing.T) {
		for _, k := range ts.listKeys(project) {
			if k.ID != labelled.ID {
				continue
			}
			if k.Role != "agent" || k.AgentID == nil || *k.AgentID != "claude-a" ||
				k.ExpiresAt == nil || !k.ExpiresAt.Equal(expires) {
				t.Errorf("listed key = %+v", k)
			}
			return
		}
		t.Fatal("the created key is not in the list")
	})

	t.Run("rotating keeps role, label and expiry", func(t *testing.T) {
		var rotated keyView
		ts.do(http.MethodPost, path+"/"+labelled.ID+"/rotate", project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeData(t, &rotated)
		if rotated.Role != "agent" || rotated.AgentID == nil || *rotated.AgentID != "claude-a" ||
			rotated.ExpiresAt == nil || !rotated.ExpiresAt.Equal(expires) {
			t.Errorf("rotated key = %+v", rotated)
		}
	})

	t.Run("an agent key cannot create an owner key", func(t *testing.T) {
		before := len(ts.listKeys(project))
		body := map[string]any{"name": "boss", "role": "owner"}

		expectOwnerKeyRequired(t, ts.do(http.MethodPost, path, project.APIKey, body))
		// The web UI is refused the same way.
		expectOwnerKeyRequired(t, ts.doWithHeaders(http.MethodPost, path, "", body, ts.browserHeaders()))

		if after := len(ts.listKeys(project)); after != before {
			t.Errorf("key count went from %d to %d on refused requests", before, after)
		}
	})

	for name, body := range map[string]map[string]any{
		"an unknown role":                 {"name": "x1", "role": "admin"},
		"a role in the wrong case":        {"name": "x2", "role": "Owner"},
		"an expiry in the past":           {"name": "x3", "expires_at": time.Now().Add(-time.Minute)},
		"an expiry that is not a time":    {"name": "x4", "expires_at": "next week"},
		"an agent label that is too long": {"name": "x5", "agent_id": strings.Repeat("a", 101)},
	} {
		t.Run(name+" is a bad request", func(t *testing.T) {
			resp := ts.do(http.MethodPost, path, project.APIKey, body).expectStatus(t, http.StatusBadRequest)
			if got := resp.errorCode(t); got != "BAD_REQUEST" {
				t.Errorf("error code = %q, want BAD_REQUEST", got)
			}
		})
	}
}

// TestExpiredKeyIsRefused covers the expiry check at authentication: once
// expires_at has passed the key gets 401 with a message that says it expired,
// on project routes and on the routes outside any project.
func TestExpiredKeyIsRefused(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	base := "/api/v1/projects/" + project.Slug

	var k keyView
	ts.do(http.MethodPost, base+"/keys", project.APIKey, map[string]any{
		"name": "short-lived", "expires_at": time.Now().Add(time.Hour),
	}).expectStatus(t, http.StatusCreated).decodeData(t, &k)
	ts.do(http.MethodGet, base+"/tickets", k.Secret, nil).expectStatus(t, http.StatusOK)

	// Expiry is computed when the key is read, so moving expires_at into the
	// past is the same as waiting for it.
	if _, err := testPool.Exec(context.Background(),
		`UPDATE project_api_keys SET expires_at = NOW() - INTERVAL '1 minute', last_used_at = NULL WHERE id = $1`,
		k.ID); err != nil {
		t.Fatalf("expire the key: %v", err)
	}

	expectExpired := func(t *testing.T, resp *apiResponse) {
		t.Helper()
		resp.expectStatus(t, http.StatusUnauthorized)
		if got := resp.errorCode(t); got != "KEY_EXPIRED" {
			t.Errorf("error code = %q, want KEY_EXPIRED", got)
		}
		if msg := resp.errorMessage(t); !strings.Contains(msg, "expired") {
			t.Errorf("message %q does not say the key expired", msg)
		}
	}

	t.Run("on a read", func(t *testing.T) {
		expectExpired(t, ts.do(http.MethodGet, base+"/tickets", k.Secret, nil))
	})
	t.Run("on a write", func(t *testing.T) {
		expectExpired(t, ts.do(http.MethodPost, base+"/tickets", k.Secret,
			map[string]any{"title": "from an expired key", "description": "d"}))
	})
	t.Run("on a route outside any project", func(t *testing.T) {
		s := unique("expired")
		expectExpired(t, ts.do(http.MethodPost, "/api/v1/projects", k.Secret,
			map[string]any{"name": s, "slug": s}))
	})
	t.Run("even from the web UI's origin", func(t *testing.T) {
		expectExpired(t, ts.doWithHeaders(http.MethodPost, base+"/tickets", k.Secret,
			map[string]any{"title": "t", "description": "d"}, ts.browserHeaders()))
	})

	t.Run("a refused request does not count as use", func(t *testing.T) {
		var used *time.Time
		if err := testPool.QueryRow(context.Background(),
			`SELECT last_used_at FROM project_api_keys WHERE id = $1`, k.ID).Scan(&used); err != nil {
			t.Fatal(err)
		}
		if used != nil {
			t.Errorf("last_used_at = %v after only refused requests", used)
		}
	})

	t.Run("a wrong secret for an expired key is not told it expired", func(t *testing.T) {
		// Same lookup prefix, different secret.
		forged := k.Secret[:17] + strings.Repeat("x", len(k.Secret)-17)
		resp := ts.do(http.MethodGet, base+"/tickets", forged, nil).expectStatus(t, http.StatusUnauthorized)
		if got := resp.errorCode(t); got != "UNAUTHORIZED" {
			t.Errorf("error code = %q, want UNAUTHORIZED", got)
		}
	})

	t.Run("rotating does not revive it", func(t *testing.T) {
		var rotated keyView
		ts.do(http.MethodPost, base+"/keys/"+k.ID+"/rotate", project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeData(t, &rotated)
		expectExpired(t, ts.do(http.MethodGet, base+"/tickets", rotated.Secret, nil))
	})

	t.Run("the project's other keys still work", func(t *testing.T) {
		ts.do(http.MethodGet, base+"/tickets", project.APIKey, nil).expectStatus(t, http.StatusOK)
	})
}

// TestKeyRoleConstraint checks the database refuses a role outside the two
// the model knows, whatever wrote the row.
func TestKeyRoleConstraint(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	_, err := testPool.Exec(context.Background(),
		`UPDATE project_api_keys SET role = 'admin' WHERE project_id = $1`, project.ID)
	if err == nil || !strings.Contains(err.Error(), "project_api_keys_role_check") {
		t.Fatalf("err = %v, want a violation of project_api_keys_role_check", err)
	}
}

// The MCP tools a key sees are chosen at create and changed later, by any key
// of the project for an agent key and by an owner key for an owner key.
func TestKeyToolSet(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	path := "/api/v1/projects/" + project.Slug + "/keys"

	if first := ts.listKeys(project)[0]; first.ToolSet != "core" {
		t.Errorf("a project's first key has %q, want core", first.ToolSet)
	}
	var k keyView
	ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": "lead", "tool_set": "coordinator"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &k)
	if k.ToolSet != "coordinator" {
		t.Errorf("created with %q, want coordinator", k.ToolSet)
	}
	for _, body := range []map[string]any{{"name": "x", "tool_set": "all"}} {
		if r := ts.do(http.MethodPost, path, project.APIKey, body).expectStatus(t, http.StatusBadRequest); !strings.Contains(string(r.Body), "core, planner, coordinator") {
			t.Errorf("refusal: %s", r.Body)
		}
	}

	// A change keeps the secret, and rotating keeps the set.
	secret := k.Secret
	ts.do(http.MethodPatch, path+"/"+k.ID, project.APIKey, map[string]any{"tool_set": "planner"}).
		expectStatus(t, http.StatusOK).decodeData(t, &k)
	if k.ToolSet != "planner" {
		t.Errorf("changed to %q, want planner", k.ToolSet)
	}
	ts.do(http.MethodGet, "/api/v1/projects/"+project.Slug+"/tickets", secret, nil).expectStatus(t, http.StatusOK)
	ts.do(http.MethodPost, path+"/"+k.ID+"/rotate", project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &k)
	if k.ToolSet != "planner" {
		t.Errorf("after rotating %q, want planner", k.ToolSet)
	}

	for _, bad := range []map[string]any{{}, {"tool_set": "all"}} {
		ts.do(http.MethodPatch, path+"/"+k.ID, project.APIKey, bad).expectStatus(t, http.StatusBadRequest)
	}
	ts.do(http.MethodPatch, path+"/not-an-id", project.APIKey, map[string]any{"tool_set": "core"}).expectStatus(t, http.StatusBadRequest)
	ts.do(http.MethodPatch, path+"/00000000-0000-0000-0000-000000000001", project.APIKey, map[string]any{"tool_set": "core"}).
		expectStatus(t, http.StatusNotFound)

	_, told, err := runKeys("create", "--project", project.Slug, "--name", "boss", "--role", "owner", "--tools", "coordinator")
	if err != nil || !strings.Contains(told, "tools coordinator") {
		t.Fatalf("keys create --tools: %v %s", err, told)
	}
	for _, key := range ts.listKeys(project) {
		if key.Name == "boss" {
			expectOwnerKeyRequired(t, ts.do(http.MethodPatch, path+"/"+key.ID, project.APIKey, map[string]any{"tool_set": "core"}))
		}
	}
}
