package mcp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/cli"
)

// hadron_report_cost marks a report estimated only when asked to, and its
// description says that reports add up.
func TestReportCostToolCarriesEstimated(t *testing.T) {
	var got map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = map[string]any{}
		_ = json.Unmarshal(raw, &got)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"status":"ok"}}`))
	}))
	defer api.Close()
	s := &Server{client: cli.NewClientWithConfig(api.URL, "hdn_proj_test")}

	out, err := s.toolReportCost("/api/v1/projects/p", map[string]string{
		"ticket_id": "HDN-1", "tokens_in": "100", "tokens_out": "10", "dollars": "0.5", "estimated": "true", "model": "m",
	})
	if err != nil {
		t.Fatal(err)
	}
	// "true" and a call that does not say are both estimates: the field is
	// left out and the server counts the report as one.
	if _, has := got["estimated"]; has || got["dollars"] != 0.5 || got["model"] != "m" || !strings.Contains(out, "estimated") {
		t.Errorf("body = %v, result = %s", got, out)
	}
	out, err = s.toolReportCost("/api/v1/projects/p", map[string]string{
		"ticket_id": "HDN-1", "tokens_in": "100", "tokens_out": "10", "dollars": "0.5",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, has := got["estimated"]; has || !strings.Contains(out, "estimated") {
		t.Errorf("no estimated argument: body = %v, result = %s", got, out)
	}

	// Only an explicit "false" claims measured figures.
	out, err = s.toolReportCost("/api/v1/projects/p", map[string]string{
		"ticket_id": "HDN-1", "tokens_in": "100", "tokens_out": "10", "dollars": "0.5", "estimated": "false",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["estimated"] != false || !strings.Contains(out, "measured") {
		t.Errorf("estimated=false: body = %v, result = %s", got, out)
	}

	if _, err := s.toolReportCost("/api/v1/projects/p", map[string]string{"dollars": "1"}); err == nil {
		t.Error("a call with no ticket was accepted")
	}

	tools, err := toolsForProfile("")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Name != "hadron_report_cost" {
			continue
		}
		if _, has := tool.InputSchema.Properties["estimated"]; !has || slices.Contains(tool.InputSchema.Required, "estimated") {
			t.Error("estimated must be an optional argument of the tool")
		}
		if !strings.Contains(tool.Description, "adds to the ticket's total") {
			t.Errorf("description = %s", tool.Description)
		}
		return
	}
	t.Error("hadron_report_cost is not in the default toolset")
}
