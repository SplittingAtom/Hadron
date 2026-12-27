package mcp

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestBriefingNamesRealTools is HDN-101, fault 7 for MCP: every MCP tool the
// ignite briefing names is a tool this server has. The briefing is built in
// internal/service, so the names are read from its source.
func TestBriefingNamesRealTools(t *testing.T) {
	defined := map[string]bool{}
	for _, tool := range defineTools() {
		defined[tool.Name] = true
	}
	files, err := filepath.Glob("../service/ignite*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no briefing source found: %v", err)
	}
	named := map[string]bool{}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range regexp.MustCompile(`hadron_[a-z_]+`).FindAllString(string(src), -1) {
			named[name] = true
			if !defined[name] {
				t.Errorf("%s names the MCP tool %s, which does not exist", file, name)
			}
		}
	}
	// search, link, claim, complete, remember, next.
	if len(named) != 6 {
		t.Errorf("the briefing names %d MCP tools, want 6: %v", len(named), named)
	}
}
