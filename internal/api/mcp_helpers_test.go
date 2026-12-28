package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

const mcpRevision = "2026-07-28"

var anyUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// mcpCaller speaks MCP revision 2026-07-28 to the real endpoint, with the
// headers and the per-request metadata the revision asks for.
type mcpCaller struct {
	ts     *testServer
	key    string
	client string // the client's name in clientInfo
}

func (ts *testServer) mcp(key string) *mcpCaller {
	return &mcpCaller{ts: ts, key: key, client: "itest-client"}
}

type mcpResponse struct {
	Status int
	Header http.Header
	Body   []byte
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	} `json:"error"`
}

// request sends one JSON-RPC request. edit, when given, changes the HTTP
// request before it goes, for the tests of what the server refuses.
func (c *mcpCaller) request(t *testing.T, method string, params map[string]any, edit func(*http.Request)) *mcpResponse {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	if _, set := params["_meta"]; !set {
		params["_meta"] = map[string]any{
			"io.modelcontextprotocol/protocolVersion":    mcpRevision,
			"io.modelcontextprotocol/clientInfo":         map[string]any{"name": c.client, "version": "1"},
			"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		}
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, c.ts.URL+"/mcp", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", mcpRevision)
	req.Header.Set("Mcp-Method", method)
	if name, named := params["name"].(string); named {
		req.Header.Set("Mcp-Name", name)
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	if edit != nil {
		edit(req)
	}
	resp, err := c.ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := &mcpResponse{Status: resp.StatusCode, Header: resp.Header, Body: raw}
	_ = json.Unmarshal(raw, out)
	return out
}

// result decodes the result of a request that must have succeeded.
func (r *mcpResponse) result(t *testing.T, into any) {
	t.Helper()
	if r.Status != http.StatusOK || r.Error != nil || len(r.Result) == 0 {
		t.Fatalf("status %d, body %s", r.Status, r.Body)
	}
	if err := json.Unmarshal(r.Result, into); err != nil {
		t.Fatal(err)
	}
}

// try calls a tool and returns its text and whether it was a refusal.
func (c *mcpCaller) try(t *testing.T, tool string, args map[string]any) (text string, refused bool) {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	var out struct {
		ResultType string `json:"resultType"`
		IsError    bool   `json:"isError"`
		Content    []struct{ Type, Text string }
	}
	c.request(t, "tools/call", map[string]any{"name": tool, "arguments": args}, nil).result(t, &out)
	if out.ResultType != "complete" || len(out.Content) != 1 || out.Content[0].Type != "text" {
		t.Fatalf("%s: not one text result: %+v", tool, out)
	}
	// Whatever has a reference is named by it: no tool answers a UUID.
	if id := anyUUID.FindString(out.Content[0].Text); id != "" && !strings.Contains(fmt.Sprint(args), id) {
		t.Errorf("%s %v answered a UUID, %s:\n%s", tool, args, id, out.Content[0].Text)
	}
	return out.Content[0].Text, out.IsError
}

// call is try for a call that must succeed.
func (c *mcpCaller) call(t *testing.T, tool string, args map[string]any) string {
	t.Helper()
	text, refused := c.try(t, tool, args)
	if refused {
		t.Fatalf("%s %v was refused: %s", tool, args, text)
	}
	return text
}

// refuse is try for a call that must be refused, with an answer that holds
// each of the texts.
func (c *mcpCaller) refuse(t *testing.T, tool string, args map[string]any, want ...string) string {
	t.Helper()
	text, refused := c.try(t, tool, args)
	if !refused {
		t.Fatalf("%s %v was not refused: %s", tool, args, text)
	}
	mustContain(t, text, want...)
	return text
}

func mustContain(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Fatalf("missing %q in:\n%s", w, text)
		}
	}
}

func mustNotContain(t *testing.T, text string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(text, w) {
			t.Fatalf("%q should not be in:\n%s", w, text)
		}
	}
}
