package mcp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/splittingatom/hadron/internal/cli"
)

// hadron_update_status is how an MCP client cancels a ticket: the status is in
// the tool's list and the reason it gives reaches the API.
func TestUpdateStatusCarriesTheCancelReason(t *testing.T) {
	var path string
	var got map[string]string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		got = map[string]string{}
		_ = json.Unmarshal(raw, &got)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"status":"cancelled"}}`))
	}))
	defer api.Close()
	s := &Server{client: cli.NewClientWithConfig(api.URL, "hdn_proj_test")}

	if _, err := s.toolUpdateStatus("/api/v1/projects/p", map[string]string{
		"ticket_id": "HDN-1", "status": "cancelled", "reason": "not needed",
	}); err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/projects/p/tickets/HDN-1/transition" {
		t.Errorf("path = %s", path)
	}
	if got["status"] != "cancelled" || got["reason"] != "not needed" {
		t.Errorf("body = %v", got)
	}

	// An ordinary move sends no reason.
	if _, err := s.toolUpdateStatus("/api/v1/projects/p", map[string]string{"ticket_id": "HDN-1", "status": "ready"}); err != nil {
		t.Fatal(err)
	}
	if _, has := got["reason"]; has || got["status"] != "ready" {
		t.Errorf("body = %v", got)
	}

	if _, err := s.toolUpdateStatus("/api/v1/projects/p", map[string]string{"status": "ready"}); err == nil {
		t.Error("a call with no ticket was accepted")
	}

	tools, err := toolsForProfile("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Name != "hadron_update_status" {
			continue
		}
		if !slices.Contains(tool.InputSchema.Properties["status"].Enum, "cancelled") {
			t.Error("cancelled is not a status the tool offers")
		}
		if _, has := tool.InputSchema.Properties["reason"]; !has {
			t.Error("the tool takes no reason")
		}
		return
	}
	t.Error("hadron_update_status is not in the default toolset")
}
