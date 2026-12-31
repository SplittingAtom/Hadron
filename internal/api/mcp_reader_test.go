package api_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/signin"
)

var readerTools = []string{"hadron_brief", "hadron_find", "hadron_read"}

// ticking are the counts of seconds that a read works out from the clock.
var ticking = regexp.MustCompile(`"[a-z_]+_seconds":\d+`)

// tools lists the names of the tools the key sees.
func (c *mcpCaller) tools(t *testing.T) (names []string) {
	t.Helper()
	var out mcpToolList
	c.request(t, "tools/list", nil, nil).result(t, &out)
	for _, tool := range out.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

// ac-2 and ac-3 of HDN-149: every tool is called with a Viewer's and a
// Contributor's key, with the same arguments. One reads with three of them and
// changes nothing with the others; the other uses them all.
func TestEveryToolWithAViewersAndAContributorsKey(t *testing.T) {
	for _, mode := range []signin.Mode{signin.ModeOptional, signin.ModeRequired} {
		t.Run(string(mode), func(t *testing.T) {
			s := newSignInServerIn(t, mode)
			project := s.newProject()
			admin, _ := s.member(project, "admin")
			viewer, _ := s.member(project, "viewer")
			contributor, _ := s.member(project, "contributor")

			var shared ownedKey
			admin.makeKey(project, map[string]any{"name": "shared reader", "access": "viewer"}).expectStatus(t, http.StatusCreated).decodeData(t, &shared)
			mine := viewer.personalKey(project, nil)
			for name, k := range map[string]ownedKey{"the project's read-only key": shared, "a Viewer's": mine} {
				if k.ToolSet != "reader" {
					t.Errorf("%s was given %s", name, k.ToolSet)
				}
				if got := s.mcp(k.Secret).tools(t); !slices.Equal(got, readerTools) {
					t.Errorf("%s sees %v", name, got)
				}
			}
			reads := s.mcp(mine.Secret)
			works := s.mcp(contributor.personalKey(project, map[string]any{"tool_set": "coordinator"}).Secret)

			var instructions struct{ Instructions string }
			reads.request(t, "server/discover", nil, nil).result(t, &instructions)
			mustContain(t, instructions.Instructions, "may only read")
			mustNotContain(t, instructions.Instructions, "hadron_take")

			// The records a call could have touched. A session reads them, so that
			// nothing is written by looking.
			records := func() (all string) {
				t.Helper()
				for _, list := range []string{"/tickets", "/lanes", "/specs", "/decisions", "/memories", "/runs"} {
					var data json.RawMessage // the rest of an answer is new each time
					admin.send(http.MethodGet, "/api/v1/projects/"+project.Slug+list, nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &data)
					all += ticking.ReplaceAllString(string(data), "")
				}
				return all
			}

			called := map[string]bool{}
			// both makes one call with each key, and returns the Contributor's answer.
			both := func(tool string, args map[string]any) string {
				t.Helper()
				called[tool] = true
				if slices.Contains(readerTools, tool) {
					reads.call(t, tool, args)
				} else {
					before := records()
					reads.refuse(t, tool, args, tool+" changes the project, and this key may only read it.")
					if records() != before {
						t.Errorf("the refused %s changed something", tool)
					}
				}
				return works.call(t, tool, args)
			}
			first := func(text string) string { return strings.Trim(strings.Fields(text)[0], ".:,") }

			task := first(both("hadron_file", map[string]any{"title": "Show the queue", "description": "d", "criteria": []string{"It shows"}, "ready": true}))
			both("hadron_update", map[string]any{"tasks": []string{task}, "set": map[string]any{"add_labels": []string{"queue"}}})
			both("hadron_spec", map[string]any{"title": "The queue", "text": "## Goal\n\nSee it."})
			lane := first(both("hadron_lane", map[string]any{"name": "Queue", "goal": "g", "status": "active", "waves": []map[string]any{{"name": "Page", "tasks": []string{task}}}}))
			both("hadron_wave", map[string]any{"wave": lane + "-W1", "status": "active"})
			both("hadron_run", map[string]any{"task": task, "role": "implementer", "label": "One"})
			both("hadron_take", map[string]any{"task": task})
			both("hadron_report", map[string]any{"task": task, "message": "Half-way"})
			both("hadron_decision", map[string]any{"key": "Q-1", "question": "Which colour?", "about": task})
			both("hadron_remember", map[string]any{"note": "The queue is slow"})
			both("hadron_complete", map[string]any{"task": task, "summary": "It shows", "evidence": []string{"3 tests pass"}})
			both("hadron_gate", map[string]any{"lane": lane, "title": "The queue shows", "add": []map[string]any{{"text": "Tried it"}}})
			both("hadron_brief", nil)
			both("hadron_brief", map[string]any{"lane": lane})
			both("hadron_find", map[string]any{"text": "queue"})
			for _, ref := range []string{task, lane, lane + "-W1", lane + "-G1"} {
				both("hadron_read", map[string]any{"ref": ref})
			}

			for _, tool := range works.tools(t) {
				if !called[tool] {
					t.Errorf("%s is not tried here", tool)
				}
			}
		})
	}
}

// A personal key sees what its person may do now, whatever set it was given.
func TestToolsFollowThePersonsRole(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	bob, who := s.member(project, "contributor")
	c := s.mcp(bob.personalKey(project, map[string]any{"tool_set": "coordinator"}).Secret)
	if got := c.tools(t); len(got) != 15 {
		t.Fatalf("a Contributor's coordinator key sees %v", got)
	}
	s.setRole(project, who, "viewer")
	if got := c.tools(t); !slices.Equal(got, readerTools) {
		t.Errorf("after the demotion: %v", got)
	}
	c.refuse(t, "hadron_lane", map[string]any{"name": "x"}, "may only read")
	s.setRole(project, who, "contributor")
	if got := c.tools(t); len(got) != 15 {
		t.Errorf("after the promotion: %v", got)
	}
}

func TestReaderToolSetOfAKey(t *testing.T) {
	ts := newTestServer(t)
	project := ts.newProject()
	path := "/api/v1/projects/" + project.Slug + "/keys"
	refused := func(r *apiResponse) {
		t.Helper()
		if message := codeAndMessage(r.expectStatus(t, http.StatusBadRequest)); !strings.Contains(message, "a read-only key has the reader tools") {
			t.Error(message)
		}
	}
	refused(ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": "r", "access": "viewer", "tool_set": "core"}))
	var reader ownedKey
	ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": "r", "access": "viewer", "tool_set": "reader"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &reader)
	refused(ts.do(http.MethodPatch, path+"/"+reader.ID, project.APIKey, map[string]any{"tool_set": "planner"}))

	// A key that may write can be shown the reader tools alone. It says nothing
	// about REST, and is undone as any other set is.
	var quiet ownedKey
	ts.do(http.MethodPost, path, project.APIKey, map[string]any{"name": "quiet", "tool_set": "reader"}).expectStatus(t, http.StatusCreated).decodeData(t, &quiet)
	c := ts.mcp(quiet.Secret)
	if got := c.tools(t); !slices.Equal(got, readerTools) {
		t.Errorf("sees %v", got)
	}
	c.refuse(t, "hadron_remember", map[string]any{"note": "n"}, "hadron_remember is in the core tool set and this key has reader")
	ts.do(http.MethodPost, "/api/v1/projects/"+project.Slug+"/memories", quiet.Secret, map[string]any{"body": "b"}).expectStatus(t, http.StatusCreated)
	ts.do(http.MethodPatch, path+"/"+quiet.ID, project.APIKey, map[string]any{"tool_set": "core"}).expectStatus(t, http.StatusOK)
	c.call(t, "hadron_remember", map[string]any{"note": "n"})
}
