package api_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/signin"
)

// doer sends one request as somebody.
type doer func(method, path string, body any) *apiResponse

// recordEverything writes each kind of record that names somebody, and tells
// the server a wrong name wherever a request takes one. people says that a
// person does it, who also does what is an admin's.
func (s *signInServer) recordEverything(p testProject, do doer, name string, people bool) {
	s.t.Helper()
	base := "/api/v1/projects/" + p.Slug
	must := func(method, path string, body map[string]any) (out struct {
		ID        string `json:"id"`
		DisplayID string `json:"display_id"`
	}) {
		s.t.Helper()
		if !strings.HasPrefix(path, "/api") {
			path = base + path
		}
		r := do(method, path, body)
		if r.Status >= 300 {
			s.t.Fatalf("%s %s: %d %s", method, path, r.Status, r.Body)
		}
		if r.Status != http.StatusNoContent && !strings.HasSuffix(path, "/submit") && !strings.HasSuffix(path, "/decide") {
			r.decodeData(s.t, &out)
		}
		return out
	}
	const post = http.MethodPost

	spec := must(post, "/specs", map[string]any{"title": "t", "description": "d", "author": name})
	must(post, "/memories", map[string]any{"body": "b", "author": name})
	must(post, "/api/v1/suggestions", map[string]any{"project_slug": p.Slug, "body": "b", "author": name})

	held := must(post, "/tickets", map[string]any{"title": "held", "description": "d", "ticket_type": "feature", "status": "ready"})
	must(post, "/tickets/"+held.ID+"/claim", map[string]any{"agent_id": name, "agent_provider": "x"})
	must(post, "/tickets/"+held.ID+"/log", map[string]any{"event_type": "progress", "message": "half-way", "metadata": map[string]any{"agent": name}})
	dropped := must(post, "/tickets", map[string]any{"title": "dropped", "description": "d", "ticket_type": "feature"})
	must(post, "/tickets/"+dropped.ID+"/transition", map[string]any{"status": "cancelled", "reason": "r", "agent_id": name})

	must(post, "/decisions", map[string]any{"key": "Q-1", "question": "?", "ticket_id": held.ID, "agent_id": name})
	must(post, "/decisions/Q-1/answer", map[string]any{"chosen": "yes", "decided_by": name, "agent_id": name})

	lane := must(post, "/lanes", map[string]any{"name": "l", "coordinator": name})
	must(post, "/lanes/"+lane.ID+"/transition", map[string]any{"status": "active", "agent_id": name})
	must(post, "/lanes/"+lane.ID+"/log", map[string]any{"message": "note", "metadata": map[string]any{"actor": name}, "agent_id": name})
	gate := must(post, "/lanes/"+lane.ID+"/gates", map[string]any{"title": "g", "agent_id": name})
	item := must(post, "/gates/"+gate.ID+"/items", map[string]any{"text": "x", "agent_id": name})
	must(http.MethodPatch, "/gate-items/"+item.ID, map[string]any{"state": "done", "agent_id": name})
	try := must(post, "/gates/"+gate.ID+"/acceptance", map[string]any{"step": "s", "expect": "e", "agent_id": name})
	must(post, "/gates/"+gate.ID+"/submit", map[string]any{"evidence": "e", "agent_id": name})

	other := must(post, "/lanes", map[string]any{"name": "deploys", "coordinator": name})
	must(post, "/lanes/"+other.ID+"/transition", map[string]any{"status": "active", "agent_id": name})
	wave := must(post, "/lanes/"+other.ID+"/waves", map[string]any{"name": "w"})
	if _, err := testPool.Exec(context.Background(), `UPDATE waves SET status = 'merged' WHERE id = $1`, wave.ID); err != nil {
		s.t.Fatal(err)
	}
	must(post, "/waves/"+wave.ID+"/deploys", map[string]any{"environment": "production", "agent_id": name})

	if people {
		must(http.MethodPut, "/gate-acceptance/"+try.ID+"/mark", map[string]any{"result": "passed", "submission": 1})
		must(post, "/gates/"+gate.ID+"/decide", map[string]any{"decision": "approve"})
		must(post, "/specs/"+spec.ID+"/transition", map[string]any{"status": "review"})
		must(post, "/specs/"+spec.ID+"/transition", map[string]any{"status": "approved", "approved_by": name})
		must(http.MethodDelete, "/specs/"+spec.ID+"?agent_id="+name, nil)
		must(http.MethodDelete, "/tickets/"+dropped.ID+"?agent_id="+name, nil)
	}
}

// namedBy lists who the project's records name, as "table.column name id",
// each once. An id is "-" when there is none.
func (s *signInServer) namedBy(p testProject) (named map[string][]string) {
	s.t.Helper()
	named = map[string][]string{}
	tickets, gates, lanes := `ticket_id IN (SELECT id FROM tickets WHERE project_id = $1)`, `gate_id IN (SELECT id FROM gates WHERE project_id = $1)`, `lane_id IN (SELECT id FROM lanes WHERE project_id = $1)`
	for _, c := range []struct{ table, name, id, where string }{
		{"specs", "author", "author_id", ""}, {"specs", "approved_by", "approved_by_id", ""}, {"specs", "deleted_by", "deleted_by_id", ""},
		{"tickets", "assigned_to", "assigned_to_id", ""}, {"tickets", "closed_by", "closed_by_id", ""}, {"tickets", "deleted_by", "deleted_by_id", ""},
		{"project_memories", "author", "author_id", ""}, {"suggestions", "author", "author_id", ""},
		{"decisions", "asked_by", "asked_by_id", ""}, {"decisions", "recorded_by", "recorded_by_id", ""}, {"decisions", "decided_by", "decided_by_id", ""},
		{"gates", "created_by", "created_by_id", ""}, {"gates", "submitted_by", "submitted_by_id", ""}, {"gates", "decided_by", "decided_by_id", ""},
		{"gate_items", "created_by", "created_by_id", gates}, {"gate_items", "resolved_by", "resolved_by_id", gates},
		{"gate_acceptance_items", "created_by", "created_by_id", gates},
		{"gate_acceptance_marks", "marked_by", "marked_by_id", `item_id IN (SELECT id FROM gate_acceptance_items WHERE ` + gates + `)`},
		{"deploys", "started_by", "started_by_id", ""},
		{"execution_log", "metadata->>'agent'", "person_id", tickets}, {"lane_log", "metadata->>'actor'", "person_id", lanes},
	} {
		if c.where == "" {
			c.where = "project_id = $1"
		}
		rows, err := testPool.Query(context.Background(), fmt.Sprintf(
			`SELECT DISTINCT %s || ' ' || COALESCE(%s::text, '-') FROM %s WHERE %s IS NOT NULL AND %s`, c.name, c.id, c.table, c.name, c.where), p.ID)
		if err != nil {
			s.t.Fatal(err)
		}
		for rows.Next() {
			var who string
			if err := rows.Scan(&who); err != nil {
				s.t.Fatal(err)
			}
			named[c.table+"."+c.name] = append(named[c.table+"."+c.name], who)
		}
		if err := rows.Err(); err != nil {
			s.t.Fatal(err)
		}
	}
	return named
}

func (s *signInServer) expectNamed(p testProject, want string, except map[string]string, records int) {
	s.t.Helper()
	named := s.namedBy(p)
	if len(named) != records {
		s.t.Errorf("%d kinds of record name somebody, want %d: %v", len(named), records, named)
	}
	for record, who := range named {
		expected := want
		if other, is := except[record]; is {
			expected = other
		}
		if !slices.Equal(who, []string{expected}) {
			s.t.Errorf("%s names %q, want %q", record, who, expected)
		}
	}
}

// ac-1 and ac-2 of HDN-150: what a person does in the web UI names them,
// whatever name the request sends. An agent with a personal key is named as
// theirs, and one with a key of the project as before.
func TestRecordsNameThePerson(t *testing.T) {
	for _, mode := range []signin.Mode{signin.ModeOptional, signin.ModeRequired} {
		t.Run(string(mode), func(t *testing.T) {
			s := newSignInServerIn(t, mode)

			project := s.newProject()
			ada, who := s.member(project, "admin")
			s.recordEverything(project, func(method, path string, body any) *apiResponse { return ada.send(method, path, body, nil) }, "Mallory", true)
			s.expectNamed(project, who.Name+" "+who.ID, nil, 21)

			project = s.newProject()
			bob, who := s.member(project, "contributor")
			key := bob.personalKey(project, nil).Secret
			s.recordEverything(project, func(method, path string, body any) *apiResponse { return s.do(method, path, key, body) }, "scout", false)
			// Who decided is somebody else, of whom only the name is known.
			s.expectNamed(project, "scout for "+who.Name+" "+who.ID, map[string]string{"decisions.decided_by": "scout -"}, 16)

			project = s.newProject()
			s.recordEverything(project, func(method, path string, body any) *apiResponse { return s.do(method, path, project.APIKey, body) }, "scout", false)
			s.expectNamed(project, "scout -", nil, 16)
		})
	}
}

// ac-2 over MCP, and what an agent sees of its own work.
func TestMCPNamesWhoseAgentItIs(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	bob, who := s.member(project, "contributor")
	c := s.mcp(bob.personalKey(project, map[string]any{"tool_set": "coordinator"}).Secret)
	me := "itest-client for " + who.Name

	c.call(t, "hadron_file", map[string]any{"title": "Show the queue", "description": "d", "ready": true})
	c.call(t, "hadron_take", nil)
	mustContain(t, c.call(t, "hadron_brief", nil), "You are "+me, "Yours in progress (1)")
	var task struct {
		DisplayID string `json:"display_id"`
	}
	r := bob.send(http.MethodGet, "/api/v1/projects/"+project.Slug+"/tickets?assigned_to=itest-client", nil, nil).expectStatus(t, http.StatusOK)
	var page struct {
		Items []struct {
			DisplayID string `json:"display_id"`
		}
	}
	r.decodeData(t, &page)
	if len(page.Items) != 1 {
		t.Fatalf("the agent's own name finds %d tickets", len(page.Items))
	}
	task.DisplayID = page.Items[0].DisplayID
	c.call(t, "hadron_report", map[string]any{"task": task.DisplayID, "message": "Half-way"})
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": task.DisplayID}), "held by "+me)
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": task.DisplayID, "part": "log"}), me+" [progress] Half-way")

	// A sub-agent is hers as well, and sending the name back adds nothing.
	c.call(t, "hadron_file", map[string]any{"title": "Another thing entirely", "description": "d", "ready": true})
	mustContain(t, c.call(t, "hadron_take", map[string]any{"agent": "impl-2"}), "impl-2 for "+who.Name)
	lane := strings.Fields(c.call(t, "hadron_lane", map[string]any{"name": "Queue", "status": "active"}))[0]
	c.call(t, "hadron_lane", map[string]any{"lane": lane, "coordinator": me, "next": "n"})
	text := c.call(t, "hadron_read", map[string]any{"ref": lane})
	mustContain(t, text, "coordinator "+me)
	mustNotContain(t, text, me+" for")

	// A briefing over REST knows the agent by the name it gives itself.
	brief := string(s.do(http.MethodGet, "/api/v1/projects/"+project.Slug+"/ignite?agent=itest-client&format=text", c.key, nil).expectStatus(t, http.StatusOK).Body)
	mustContain(t, brief, "Coordinator: "+me+" (you)", me+" (you)")
}

// A new answer keeps who asked, with their id.
func TestASupersededAnswerKeepsTheAsker(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	ada, asker := s.member(project, "contributor")
	bob, decider := s.member(project, "contributor")
	base := "/api/v1/projects/" + project.Slug
	ada.send(http.MethodPost, base+"/decisions", map[string]any{"key": "Q", "question": "?", "ticket_id": s.newTicket(project, "t"), "chosen": "a", "decided_by": "x"}, nil).expectStatus(t, http.StatusCreated)
	bob.send(http.MethodPost, base+"/decisions/Q/answer", map[string]any{"chosen": "b", "decided_by": "x", "supersede": true}, nil).expectStatus(t, http.StatusCreated)
	var asked, decided string
	if err := testPool.QueryRow(context.Background(), `SELECT asked_by || ' ' || asked_by_id, decided_by || ' ' || decided_by_id FROM decisions WHERE project_id = $1 AND superseded_at IS NULL`, project.ID).Scan(&asked, &decided); err != nil {
		t.Fatal(err)
	}
	if asked != asker.Name+" "+asker.ID || decided != decider.Name+" "+decider.ID {
		t.Errorf("asked by %s, decided by %s", asked, decided)
	}
}

// ac-3 of HDN-150: a record from before the change is not touched, by a
// migration or by being read, and shows as it did.
func TestOldRecordsKeepTheirNames(t *testing.T) {
	s := newSignInServer(t)
	project := s.newProject()
	ada, _ := s.member(project, "viewer")
	if _, err := testPool.Exec(context.Background(), `INSERT INTO project_memories (project_id, body, author) VALUES ($1, 'old', 'claude')`, project.ID); err != nil {
		t.Fatal(err)
	}
	var notes []struct{ Author string }
	ada.send(http.MethodGet, "/api/v1/projects/"+project.Slug+"/memories", nil, nil).expectStatus(t, http.StatusOK).decodeData(t, &notes)
	if len(notes) != 1 || notes[0].Author != "claude" {
		t.Errorf("%+v", notes)
	}
}
