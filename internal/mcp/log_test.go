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

// hadron_log passes an optional kind to the API and sends none when the
// caller gives none, so the API's default applies.
func TestLogToolCarriesTheKind(t *testing.T) {
	var got map[string]string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = map[string]string{}
		_ = json.Unmarshal(raw, &got)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{}}`))
	}))
	defer api.Close()
	s := &Server{client: cli.NewClientWithConfig(api.URL, "hdn_proj_test")}

	if _, err := s.toolLog("/api/v1/projects/p", map[string]string{
		"ticket_id": "HDN-1", "message": "flaky again", "kind": "flake",
	}); err != nil {
		t.Fatal(err)
	}
	if got["kind"] != "flake" || got["event_type"] != "progress" || got["message"] != "flaky again" {
		t.Errorf("body = %v", got)
	}

	if _, err := s.toolLog("/api/v1/projects/p", map[string]string{"ticket_id": "HDN-1", "message": "note"}); err != nil {
		t.Fatal(err)
	}
	if _, has := got["kind"]; has {
		t.Errorf("a kind was sent when none was given: %v", got)
	}

	if _, err := s.toolLog("/api/v1/projects/p", map[string]string{"ticket_id": "HDN-1"}); err == nil {
		t.Error("a call with no message was accepted")
	}

	tools, err := toolsForProfile("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Name != "hadron_log" {
			continue
		}
		kind, has := tool.InputSchema.Properties["kind"]
		if !has || !slices.Contains(kind.Enum, "queue_drop") || len(kind.Enum) != 5 {
			t.Errorf("kind property = %+v", kind)
		}
		if slices.Contains(tool.InputSchema.Required, "kind") {
			t.Error("kind is required; it must stay optional")
		}
		return
	}
	t.Error("hadron_log is not in the default toolset")
}
