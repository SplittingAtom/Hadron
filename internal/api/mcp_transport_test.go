package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// keyHeader sends the project key on every request of an SDK client.
type keyHeader struct{ key string }

func (k keyHeader) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+k.key)
	return http.DefaultTransport.RoundTrip(r)
}

// The official SDK's client works against the endpoint at the current
// revision and at one that opens with a handshake.
func TestMCPServesCurrentAndOlderClients(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	for _, revision := range []string{"2026-07-28", "2025-11-25", "2025-06-18"} {
		t.Run(revision, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			client := mcp.NewClient(&mcp.Implementation{Name: "sdk-client", Version: "1"}, nil)
			session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
				Endpoint:   ts.URL + "/mcp",
				HTTPClient: &http.Client{Transport: keyHeader{p.APIKey}},
			}, &mcp.ClientSessionOptions{ProtocolVersion: revision})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			if got := session.InitializeResult(); got.ProtocolVersion != revision || got.Instructions == "" || got.ServerInfo.Name != "hadron" {
				t.Fatalf("connected as %+v", got)
			}
			list, err := session.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(list.Tools, func(tool *mcp.Tool) bool { return tool.Name == "hadron_remember" }) {
				t.Fatalf("tools: %+v", list.Tools)
			}
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "hadron_remember", Arguments: map[string]any{"note": "From " + revision}})
			if err != nil || result.IsError {
				t.Fatalf("call: %v %+v", err, result)
			}
		})
	}

	var memories []struct{ Body, Author string }
	ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug+"/memories", p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &memories)
	// A client of an older revision names itself in its handshake only, which a
	// server without sessions does not keep, so its key names it.
	if len(memories) != 3 || memories[2].Author != "sdk-client" || memories[0].Author != "default" {
		t.Fatalf("memories: %+v", memories)
	}
}

func TestMCPDiscoverAndList(t *testing.T) {
	ts := newTestServer(t)
	c := ts.mcp(ts.newProject().APIKey)

	var discovered struct {
		ResultType        string                     `json:"resultType"`
		SupportedVersions []string                   `json:"supportedVersions"`
		Capabilities      map[string]json.RawMessage `json:"capabilities"`
		Instructions      string                     `json:"instructions"`
		TTLMs             int                        `json:"ttlMs"`
		CacheScope        string                     `json:"cacheScope"`
	}
	c.request(t, "server/discover", nil, nil).result(t, &discovered)
	if discovered.ResultType != "complete" || !slices.Contains(discovered.SupportedVersions, mcpRevision) ||
		discovered.Instructions == "" || discovered.TTLMs <= 0 || discovered.CacheScope != "private" {
		t.Fatalf("discover: %+v", discovered)
	}
	if _, tools := discovered.Capabilities["tools"]; !tools || len(discovered.Capabilities) != 1 {
		t.Fatalf("capabilities: %v", discovered.Capabilities)
	}

	list := func() (string, mcpToolList) {
		var out mcpToolList
		r := c.request(t, "tools/list", nil, nil)
		r.result(t, &out)
		return string(r.Result), out
	}
	first, tools := list()
	if second, _ := list(); first != second {
		t.Fatalf("the list changed between two requests:\n%s\n%s", first, second)
	}
	if tools.ResultType != "complete" || tools.TTLMs <= 0 || tools.CacheScope != "private" || len(tools.Tools) == 0 {
		t.Fatalf("list: %s", first)
	}
	for _, tool := range tools.Tools {
		if tool.Description == "" || tool.InputSchema["type"] != "object" || tool.Annotations == nil {
			t.Errorf("%s: %+v", tool.Name, tool)
		}
		if tool.OutputSchema != nil {
			t.Errorf("%s has an output schema", tool.Name)
		}
	}
}

type mcpToolList struct {
	ResultType string `json:"resultType"`
	TTLMs      int    `json:"ttlMs"`
	CacheScope string `json:"cacheScope"`
	Tools      []struct {
		Name         string          `json:"name"`
		Description  string          `json:"description"`
		InputSchema  map[string]any  `json:"inputSchema"`
		OutputSchema any             `json:"outputSchema"`
		Annotations  map[string]bool `json:"annotations"`
	} `json:"tools"`
}

func TestMCPAuthentication(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	c := ts.mcp(p.APIKey)

	expired := ts.createKey(t, p, map[string]any{"name": "old", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	if _, err := testPool.Exec(context.Background(),
		`UPDATE project_api_keys SET expires_at = now() - interval '1 hour' WHERE name = 'old' AND project_id = $1`, p.ID); err != nil {
		t.Fatal(err)
	}
	headers := func(set map[string]string) func(*http.Request) {
		return func(r *http.Request) {
			r.Header.Del("Authorization")
			for name, value := range set {
				r.Header.Set(name, value)
			}
		}
	}
	for name, tc := range map[string]struct {
		headers map[string]string
		status  int
		message string
	}{
		"bearer key":           {map[string]string{"Authorization": "Bearer " + p.APIKey}, 200, ""},
		"bearer in lower case": {map[string]string{"Authorization": "bearer " + p.APIKey}, 200, ""},
		"X-API-Key":            {map[string]string{"X-API-Key": p.APIKey}, 200, ""},
		"both, the same":       {map[string]string{"X-API-Key": p.APIKey, "Authorization": "Bearer " + p.APIKey}, 200, ""},
		"both, different":      {map[string]string{"X-API-Key": p.APIKey, "Authorization": "Bearer hdn_proj_other"}, 401, "different keys"},
		"no key":               {nil, 401, "a project API key is required"},
		"empty bearer":         {map[string]string{"Authorization": "Bearer "}, 401, "must be: Bearer"},
		"another scheme":       {map[string]string{"Authorization": "Basic abc"}, 401, "must be: Bearer"},
		"a wrong key":          {map[string]string{"Authorization": "Bearer " + p.APIKey + "x"}, 401, "invalid API key"},
		"not a key":            {map[string]string{"Authorization": "Bearer nonsense"}, 401, "invalid API key"},
		"an expired key":       {map[string]string{"X-API-Key": expired}, 401, "API key expired on"},
	} {
		t.Run(name, func(t *testing.T) {
			r := c.request(t, "tools/list", nil, headers(tc.headers))
			if r.Status != tc.status {
				t.Fatalf("status %d, want %d: %s", r.Status, tc.status, r.Body)
			}
			if tc.status == 200 {
				return
			}
			if r.Error == nil || r.Header.Get("WWW-Authenticate") == "" {
				t.Fatalf("not a JSON-RPC refusal: %v %s", r.Header, r.Body)
			}
			mustContain(t, r.Error.Message, tc.message)
		})
	}

	// REST goes on refusing the header that /mcp reads.
	ts.doWithHeaders(http.MethodGet, "/api/v1/projects/"+p.Slug+"/tickets", "", nil,
		map[string]string{"Authorization": "Bearer " + p.APIKey}).expectStatus(t, http.StatusUnauthorized)
}

// createKey makes a key for the project over REST and returns its secret.
func (ts *testServer) createKey(t *testing.T, p testProject, body map[string]any) string {
	t.Helper()
	var out struct {
		Secret string `json:"api_key"`
	}
	ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/keys", p.APIKey, body).expectStatus(t, http.StatusCreated).decodeData(t, &out)
	return out.Secret
}

func TestMCPRefusesWhatTheTransportForbids(t *testing.T) {
	t.Setenv("CORS_ORIGINS", "https://hadron.example.com")
	ts := newTestServer(t)
	p := ts.newProject()
	c := ts.mcp(p.APIKey)

	for _, method := range []string{http.MethodGet, http.MethodDelete, http.MethodPut} {
		r := c.request(t, "tools/list", nil, func(r *http.Request) { r.Method = method })
		if r.Status != http.StatusMethodNotAllowed || r.Header.Get("Allow") != "POST" {
			t.Errorf("%s: %d %v", method, r.Status, r.Header)
		}
	}
	for origin, want := range map[string]int{
		"https://hadron.example.com": 200, "https://evil.example.com": 403, "null": 403, ts.URL: 403,
	} {
		if r := c.request(t, "tools/list", nil, func(r *http.Request) { r.Header.Set("Origin", origin) }); r.Status != want {
			t.Errorf("Origin %s: %d, want %d", origin, r.Status, want)
		}
	}

	const headerMismatch, unsupportedVersion, methodNotFound, invalidParams = -32020, -32022, -32601, -32602
	set := func(name, value string) func(*http.Request) {
		return func(r *http.Request) {
			if value == "" {
				r.Header.Del(name)
				return
			}
			r.Header.Set(name, value)
		}
	}
	remember := func() map[string]any {
		return map[string]any{"name": "hadron_remember", "arguments": map[string]any{"note": "x"}}
	}
	for name, tc := range map[string]struct {
		method string
		params map[string]any
		edit   func(*http.Request)
		status int
		code   int
	}{
		"Mcp-Method differs":     {"tools/list", nil, set("Mcp-Method", "tools/call"), 400, headerMismatch},
		"Mcp-Method missing":     {"tools/list", nil, set("Mcp-Method", ""), 400, headerMismatch},
		"Mcp-Name differs":       {"tools/call", remember(), set("Mcp-Name", "hadron_take"), 400, headerMismatch},
		"Mcp-Name missing":       {"tools/call", remember(), set("Mcp-Name", ""), 400, headerMismatch},
		"version header differs": {"tools/list", nil, set("MCP-Protocol-Version", "2025-11-25"), 400, headerMismatch},
		"unknown version": {"tools/list", map[string]any{"_meta": map[string]any{
			"io.modelcontextprotocol/protocolVersion": "2099-01-01", "io.modelcontextprotocol/clientCapabilities": map[string]any{},
		}}, set("MCP-Protocol-Version", "2099-01-01"), 400, unsupportedVersion},
		"unknown method":                   {"tools/nonsense", nil, nil, 404, methodNotFound},
		"prompts, which are not offered":   {"prompts/list", nil, nil, 404, methodNotFound},
		"resources, which are not offered": {"resources/list", nil, nil, 404, methodNotFound},
		"a stream of change notifications": {"subscriptions/listen", nil, nil, 404, methodNotFound},
		"unknown tool":                     {"tools/call", map[string]any{"name": "hadron_nonsense", "arguments": map[string]any{}}, nil, 400, invalidParams},
	} {
		t.Run(name, func(t *testing.T) {
			r := c.request(t, tc.method, tc.params, tc.edit)
			if r.Error == nil || r.Status != tc.status || r.Error.Code != tc.code {
				t.Fatalf("status %d (want %d), want code %d: %s", r.Status, tc.status, tc.code, r.Body)
			}
		})
	}
}

func TestMCPRemember(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	labelled := ts.mcp(ts.createKey(t, p, map[string]any{"name": "ci", "agent_id": "impl-7"}))
	labelled.call(t, "hadron_remember", map[string]any{"note": "Run gofmt before pushing"})
	unnamed := ts.mcp(p.APIKey)
	unnamed.client = ""
	unnamed.call(t, "hadron_remember", map[string]any{"note": "Second"})

	labelled.refuse(t, "hadron_remember", nil, "note: is required")
	labelled.refuse(t, "hadron_remember", map[string]any{"note": 7}, "note: expected a string, got a number")
	labelled.refuse(t, "hadron_remember", map[string]any{"note": "x", "body": "y"}, "body: unknown field; accepted fields are note")
	labelled.refuse(t, "hadron_remember", map[string]any{"note": string(make([]byte, 4001))}, "4000 characters or fewer")

	var memories []struct{ Body, Author string }
	ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug+"/memories", p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &memories)
	// The key's label names the agent; a key without one falls back to the
	// client's name, and with neither to the key's own name.
	if len(memories) != 2 || memories[1].Author != "impl-7" || memories[0].Author != "default" {
		t.Fatalf("memories: %+v", memories)
	}
}
