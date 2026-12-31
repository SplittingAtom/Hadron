package mcpserver

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
)

// serveSets serves one tool of each set to a key with the given set.
func serveSets(t *testing.T, set models.ToolSet) string {
	t.Helper()
	answer := func(context.Context, *caller, struct{}) (string, error) { return "ran", nil }
	handler := newHandler([]tool{
		define(reader, policy.Read, "look", "x", hints(true, false, true), answer),
		define(core, policy.Read, "work", "x", hints(true, false, true), answer),
		define(planner, policy.Read, "file", "x", hints(true, false, true), answer),
		define(coordinator, policy.Read, "lead", "x", hints(true, false, true), answer),
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(middleware.WithKey(r.Context(), &models.Project{}, &models.APIKey{Name: "k", ToolSet: set})))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func connect(t *testing.T, url, client string) *mcp.ClientSession {
	t.Helper()
	s, err := mcp.NewClient(&mcp.Implementation{Name: client, Version: "1"}, nil).
		Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: url, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestToolListFollowsTheKey(t *testing.T) {
	for set, want := range map[models.ToolSet][]string{
		reader: {"look"}, core: {"look", "work"}, planner: {"file", "look", "work"}, coordinator: {"file", "lead", "look", "work"},
	} {
		url := serveSets(t, set)
		// Every connection of the key sees the same list, whatever the client is
		// and whatever it did before.
		for _, client := range []string{"one", "two"} {
			s := connect(t, url, client)
			for range 2 {
				list, err := s.ListTools(context.Background(), nil)
				if err != nil {
					t.Fatal(err)
				}
				var names []string
				for _, tool := range list.Tools {
					names = append(names, tool.Name)
				}
				slices.Sort(names)
				if !slices.Equal(names, want) {
					t.Errorf("%s: %v, want %v", set, names, want)
				}
				_, _ = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "lead"})
			}
		}
	}
}

func TestToolOutsideTheSetIsRefused(t *testing.T) {
	for _, tc := range []struct {
		set  models.ToolSet
		tool string
		want string
	}{
		{reader, "look", "ran"},
		{reader, "work", "work is in the core tool set and this key has reader."},
		{core, "look", "ran"},
		{core, "work", "ran"},
		{core, "file", "file is in the planner tool set and this key has core."},
		{core, "lead", "lead is in the coordinator tool set and this key has core."},
		{planner, "file", "ran"},
		{planner, "lead", "lead is in the coordinator tool set and this key has planner."},
		{coordinator, "lead", "ran"},
	} {
		result, err := connect(t, serveSets(t, tc.set), "c").CallTool(context.Background(), &mcp.CallToolParams{Name: tc.tool})
		if err != nil {
			t.Fatal(err)
		}
		if text := result.Content[0].(*mcp.TextContent).Text; !strings.HasPrefix(text, tc.want) || result.IsError != (tc.want != "ran") {
			t.Errorf("%s calls %s: error %v, %q", tc.set, tc.tool, result.IsError, text)
		}
	}
	// A name no set has is still the protocol's own error.
	resp, err := http.Post(serveSets(t, core), "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode < 400 {
		t.Errorf("an empty call: %d %s", resp.StatusCode, body)
	}
}

// What a tool is said to do and what the policy is asked about it are one.
func TestToolsNameTheirAction(t *testing.T) {
	for _, def := range (&tools{}).all() {
		if want := map[bool]policy.Action{true: policy.Read, false: policy.Work}[def.hints.ReadOnlyHint]; def.action != want {
			t.Errorf("%s asks the policy about %s, want %s", def.name, def.action, want)
		}
		if (def.set == reader) != def.hints.ReadOnlyHint {
			t.Errorf("%s is in the set %s", def.name, def.set)
		}
	}
}

// The set decides what an agent is shown. A tool that ends up in the wrong one
// is still held to the policy.
func TestPolicyHoldsWhateverTheSet(t *testing.T) {
	answer := func(context.Context, *caller, struct{}) (string, error) { return "ran", nil }
	for _, tc := range []struct {
		rights models.ProjectRole
		action policy.Action
		want   string
	}{
		{models.RoleViewer, policy.Read, "ran"},
		{models.RoleViewer, policy.Work, "slip changes the project, and this key may only read it."},
		{models.RoleContributor, policy.Work, "ran"},
		{models.RoleContributor, policy.Decide, "slip: " + policy.ErrNoKey.Error()},
	} {
		handler := newHandler([]tool{define(reader, tc.action, "slip", "x", hints(true, false, true), answer)})
		key := &models.APIKey{Name: "k", ToolSet: coordinator, Rights: tc.rights, PeopleDecide: true}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler.ServeHTTP(w, r.WithContext(middleware.WithKey(r.Context(), &models.Project{}, key)))
		}))
		t.Cleanup(srv.Close)
		result, err := connect(t, srv.URL, "c").CallTool(context.Background(), &mcp.CallToolParams{Name: "slip"})
		if err != nil {
			t.Fatal(err)
		}
		if text := result.Content[0].(*mcp.TextContent).Text; text != tc.want || result.IsError != (tc.want != "ran") {
			t.Errorf("%s doing %s: error %v, %q", tc.rights, tc.action, result.IsError, text)
		}
	}
}

func TestInstructionsNameOnlyToolsOfTheSet(t *testing.T) {
	for _, set := range models.ToolSets {
		text := instructionsFor(set)
		for _, def := range (&tools{}).all() {
			if strings.Contains(text, def.name) && !set.Has(def.set) {
				t.Errorf("the instructions of %s name %s", set, def.name)
			}
		}
	}
}
