package api_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// planner returns an MCP caller with a key that has the planner tools.
func (f *laneFixture) planner(t *testing.T, agent string) *mcpCaller {
	t.Helper()
	return f.ts.mcp(f.ts.createKey(t, f.project, map[string]any{"name": unique("plan"), "agent_id": agent, "tool_set": "planner"}))
}

// plannedTask is a task as REST reads it after a planner's call.
type plannedTask struct {
	reportedTicket
	Title       string                             `json:"title"`
	Description string                             `json:"description"`
	Type        string                             `json:"ticket_type"`
	Priority    string                             `json:"priority"`
	SpecID      string                             `json:"spec_id"`
	ClosedBy    string                             `json:"closed_by"`
	AC          []struct{ ID, Description string } `json:"acceptance_criteria"`
	Labels      []string                           `json:"labels"`
	Links       []struct {
		Type      string `json:"type"`
		Direction string `json:"direction"`
		DisplayID string `json:"display_id"`
	} `json:"links"`
	Dependencies []struct {
		Direction string `json:"direction"`
		DisplayID string `json:"display_id"`
	} `json:"dependencies"`
}

// ties lists a task's links and dependencies, sorted.
func (p *plannedTask) ties() string {
	var out []string
	for _, l := range p.Links {
		out = append(out, l.Direction+" "+l.Type+" "+l.DisplayID)
	}
	for _, d := range p.Dependencies {
		out = append(out, d.Direction+" "+d.DisplayID)
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

func (f *laneFixture) task(t *testing.T, id string) plannedTask {
	t.Helper()
	var out plannedTask
	f.do(http.MethodGet, "/tickets/"+id, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (f *laneFixture) tasks(t *testing.T) int {
	t.Helper()
	return f.count(t, `SELECT COUNT(*) FROM tickets WHERE project_id = (SELECT id FROM projects WHERE slug = $1)`, f.project.Slug)
}

func TestMCPFile(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	spec := f.ts.newNamedSpec(f.project, "The plan")
	lane := f.lane(t, "Phase two").DisplayID
	f.wave(t, lane, "One")
	var others []string
	for _, title := range []string{"Schema for receivers", "Dashboard of queues", "Old note on retries"} {
		others = append(others, f.ticket(t, title, nil).DisplayID)
	}
	text := c.call(t, "hadron_file", map[string]any{"title": " Retry failed webhook deliveries ", "description": "They are dropped.", "type": "bug", "priority": "high",
		"criteria": []string{"Tried four times", "Kept in order"}, "labels": []string{"queue"}, "spec": spec.DisplayID, "wave": lane + "-W1", "ready": true,
		"links": map[string]any{"blocked_by": others[:1], "blocks": others[1:2], "related": others[2:]}})
	id := strings.Fields(text)[0]
	if want := fmt.Sprintf("%s [ready] filed: spec %s; wave %s-W1; blocked by %s; blocks %s; related to %s; criteria 2.", id, spec.DisplayID, lane, others[0], others[1], others[2]); text != want {
		t.Fatalf("answer %q", text)
	}
	got := f.task(t, id)
	if got.Title != "Retry failed webhook deliveries" || got.Description != "They are dropped." || got.Type != "bug" || got.Priority != "high" ||
		got.Status != "ready" || got.SpecID != spec.ID || !slices.Equal(got.Labels, []string{"queue"}) ||
		fmt.Sprint(got.AC) != "[{ac-1 Tried four times} {ac-2 Kept in order}]" {
		t.Fatalf("stored %+v", got)
	}
	if want := fmt.Sprintf("blocked_by %s, blocks %s, out related %s", others[0], others[1], others[2]); got.ties() != want {
		t.Fatalf("ties %q, want %q", got.ties(), want)
	}
	if plan := f.planned(t, lane); !strings.Contains(plan, id) {
		t.Errorf("not in the wave: %s", plan)
	}
	mustContain(t, c.call(t, "hadron_file", map[string]any{"title": "Something else", "description": "x"}), "[backlog] filed")

	before := f.tasks(t)
	deleted := f.ticket(t, "Gone soon", nil).DisplayID
	f.do(http.MethodDelete, "/tickets/"+deleted, nil)
	for _, tc := range []struct {
		more map[string]any
		want string
	}{
		{map[string]any{"title": nil}, "title: is required"},
		{map[string]any{"title": "  "}, "title is required"},
		{map[string]any{"description": nil}, "description: is required"},
		{map[string]any{"description": "  "}, "description is required"},
		{map[string]any{"type": "chore"}, "feature, enhancement"},
		{map[string]any{"priority": "urgent"}, "critical, high, medium, low"},
		{map[string]any{"criteria": []string{"x", " "}}, "criteria[1]: expected a statement"},
		{map[string]any{"spec": "Nowhere"}, "spec: no record"},
		{map[string]any{"spec": lane}, "is not a spec"},
		{map[string]any{"wave": lane + "-W9"}, "wave: no wave"},
		{map[string]any{"links": map[string]any{"blocked_by": []string{"NOPE-1"}}}, "blocked_by[0]: no task NOPE-1"},
		{map[string]any{"links": map[string]any{"related": []string{others[0], "NOPE-1"}}}, "related[1]: no task NOPE-1"},
		{map[string]any{"links": map[string]any{"related": []string{deleted}}}, "was deleted"},
		{map[string]any{"links": map[string]any{"blocked_by": others[:1], "blocks": others[:1]}}, "cannot both block"},
		{map[string]any{"links": map[string]any{"needs": others[:1]}}, "blocked_by, blocks, related"},
		{map[string]any{"status": "done"}, "unknown field"},
	} {
		args := map[string]any{"title": "A refused filing of its own", "description": "x"}
		for k, v := range tc.more {
			args[k] = v
		}
		mustNotContain(t, c.refuse(t, "hadron_file", args, tc.want), "ticket_id")
	}
	if after := f.tasks(t); after != before+1 {
		t.Errorf("a refused call filed something: %d, then %d", before, after)
	}
	f.ts.mcp(f.project.APIKey).refuse(t, "hadron_file", map[string]any{"title": "x", "description": "x"}, "in the planner tool set and this key has core")
}

// ac-1 of HDN-125, with titles on both sides of the threshold.
func TestMCPFileCloseMatch(t *testing.T) {
	const existing = "Retry failed webhook deliveries"
	for title, matches := range map[string]bool{
		existing:                               true,
		"retry FAILED webhook deliveries":      true,
		"Retry webhook deliveries that failed": true,
		"Retry failing webhook delivery":       true,
		"Webhook deliveries are not retried":   true,  // 0.57
		"Sign webhook deliveries":              false, // 0.51
		"Show webhook failures on a page":      false,
		// In the description of the task there is, which is not its title.
		"Exponential backoff": false,
	} {
		t.Run(title, func(t *testing.T) {
			f := newLaneFixture(t)
			c := f.planner(t, "plan-1")
			first := f.ticket(t, existing, map[string]any{"description": "Exponential backoff"}).DisplayID
			args := map[string]any{"title": title, "description": "Mine"}
			text := c.call(t, "hadron_file", args)
			if !matches {
				mustContain(t, text, "filed.")
				if near := strings.Contains(text, "Is it one of these?") && strings.Contains(text, first); near != (title == "Sign webhook deliveries") {
					t.Errorf("mentions the task that is a little like it: %v in %s", near, text)
				}
				return
			}
			mustContain(t, text, "Nothing was created", first+" [backlog, medium, feature] "+existing, "anyway true")
			if n := f.tasks(t); n != 1 {
				t.Fatalf("%d tasks after a match", n)
			}
			args["anyway"] = true
			mustContain(t, c.call(t, "hadron_file", args), "filed.")
			if n := f.tasks(t); n != 2 {
				t.Fatalf("%d tasks after anyway", n)
			}
		})
	}
}

// A finished task is a match too and is shown as finished; a deleted one is
// none.
func TestMCPFileMatchesClosedTasks(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	done, cancelled, deleted := f.ticket(t, "Rotate the signing keys", nil).DisplayID, f.ticket(t, "Rotate signing keys", nil).DisplayID, f.ticket(t, "Rotate the signing key", nil).DisplayID
	f.markDone(t, done)
	f.do(http.MethodPost, "/tickets/"+cancelled+"/transition", map[string]any{"status": "cancelled", "reason": "x"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodDelete, "/tickets/"+deleted, nil)
	text := c.call(t, "hadron_file", map[string]any{"title": "Rotate the signing keys", "description": "x"})
	mustContain(t, text, done+" [done, ", cancelled+" [cancelled, ", "(closed)")
	mustNotContain(t, text, deleted+" ")
}

// ac-2 of HDN-125.
func TestMCPFileAgain(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	args := map[string]any{"title": "Compress the archive", "description": "It is large.", "labels": []string{"ops"}}
	id := strings.Fields(c.call(t, "hadron_file", args))[0]
	for _, anyway := range []bool{false, true} {
		args["anyway"] = anyway
		mustContain(t, c.call(t, "hadron_file", args), id+" [backlog] was filed by this same call before")
	}
	// Another content, or another agent, is another filing.
	args["description"], args["anyway"] = "It is very large.", false
	mustContain(t, c.call(t, "hadron_file", args), "Nothing was created", id)
	args["description"] = "It is large."
	other := f.planner(t, "plan-2")
	mustContain(t, other.call(t, "hadron_file", args), "Nothing was created", id)
	args["anyway"] = true
	second := strings.Fields(other.call(t, "hadron_file", args))[0]
	if second == id {
		t.Fatal("two agents share a filing")
	}
	mustContain(t, other.call(t, "hadron_file", args), second+" [backlog] was filed")

	f.do(http.MethodDelete, "/tickets/"+id, nil)
	c.refuse(t, "hadron_file", args, "this same call filed "+id+", which was deleted; change the title")
}

// The same filing sent many times at once makes one task, and every answer
// names it.
func TestMCPFileAtOnce(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	texts := make([]string, 8)
	var wg sync.WaitGroup
	for i := range texts {
		wg.Go(func() {
			texts[i], _ = c.try(t, "hadron_file", map[string]any{"title": "Compress the archive", "description": "x", "anyway": i%2 == 0})
		})
	}
	wg.Wait()
	created := 0
	for _, text := range texts {
		mustContain(t, text, f.code+"-1 [backlog]")
		if strings.HasSuffix(text, "filed.") {
			created++
		}
	}
	if n := f.tasks(t); n != 1 || created != 1 {
		t.Errorf("%d tasks, %d answers say created: %q", n, created, texts)
	}
}

// ac-3 of HDN-125.
func TestMCPCloseMergedTasks(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	tasks := []string{f.takenTask(t, "First of them"), f.takenTask(t, "Second one"), f.ticket(t, "And a third", map[string]any{"status": "ready"}).DisplayID}
	f.finish(t, tasks[2], true)
	args := map[string]any{"tasks": tasks, "status": "done", "summary": "All merged", "commit": "abc1234", "pr_url": "https://example.com/pull/7",
		"evidence": []string{"https://example.com/run/1"}, "reason": "Shipped together"}

	// What the close needs is asked for, and nothing is half closed.
	for _, field := range []string{"commit", "pr_url"} {
		short := map[string]any{}
		for k, v := range args {
			if k != field {
				short[k] = v
			}
		}
		mustNotContain(t, c.refuse(t, "hadron_update", short, "0 of 3 changed.", tasks[0]+" not changed: "+field+" required"), "commit_sha")
	}
	if got := f.task(t, tasks[0]); got.Status != "in_progress" || got.CompletionSummary != "" {
		t.Fatalf("a refused close left %+v", got)
	}

	mustContain(t, c.call(t, "hadron_update", args), "3 of 3 changed.", tasks[0]+" [done] First of them", tasks[1]+" [done]", tasks[2]+" [done]")
	for _, id := range tasks {
		got := f.task(t, id)
		if got.Status != "done" || got.ClosedBy != "plan-1" || got.CommitSHA != "abc1234" || got.PullRequestURL != "https://example.com/pull/7" ||
			got.CompletionSummary != "All merged" || !slices.Equal(got.Evidence, []string{"https://example.com/run/1"}) {
			t.Errorf("%s: %+v", id, got)
		}
		_, log := f.reported(t, id)
		if log[0].Message != "Moved to done: Shipped together" {
			t.Errorf("%s: the reason is not in the log: %+v", id, log[0])
		}
	}
	c.refuse(t, "hadron_update", args, "0 of 3 changed.", "is already done")
}

func TestMCPUpdateOneTask(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	spec := f.ts.newNamedSpec(f.project, "The plan")
	id := f.takenTask(t, "Before")
	blocker, twin, wide := f.ticket(t, "Blocker", nil).DisplayID, f.ticket(t, "Twin", nil).DisplayID, f.ticket(t, "Wide", nil).DisplayID
	f.ts.mcp(f.project.APIKey).call(t, "hadron_report", map[string]any{"task": id, "criteria": []map[string]any{{"id": "ac-2", "passed": true}}})
	update := func(more map[string]any) map[string]any {
		args := map[string]any{"tasks": []string{id}}
		for k, v := range more {
			args[k] = v
		}
		return args
	}

	text := c.call(t, "hadron_update", update(map[string]any{
		"set": map[string]any{"title": "After", "description": "New", "type": "bug", "priority": "low", "spec": spec.DisplayID,
			"add_criteria": []string{"One", "Four"}, "add_labels": []string{"a", "b"}},
		"links": map[string]any{"blocked_by": []string{blocker}, "duplicates": []string{twin}, "supersedes": []string{wide}, "related": []string{wide}},
	}))
	if want := fmt.Sprintf("%s [in_progress] After; labels a, b; added ac-4\nSet: priority low; spec %s; blocked by %s; duplicates %s; supersedes %s; related to %s",
		id, spec.DisplayID, blocker, twin, wide, wide); text != want {
		t.Fatalf("answer %q", text)
	}
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": id}), "\nlinks: ", "duplicates "+twin, "supersedes "+wide)
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": twin}), "has the duplicate "+id)
	got := f.task(t, id)
	if got.Title != "After" || got.Description != "New" || got.Type != "bug" || got.Priority != "low" || got.SpecID != spec.ID ||
		fmt.Sprint(got.AC) != "[{ac-1 One} {ac-2 Two} {ac-3 Three} {ac-4 Four}]" || len(got.CriteriaResults) != 1 || got.CriteriaResults[0].CriterionID != "ac-2" {
		t.Fatalf("stored %+v", got)
	}
	if want := fmt.Sprintf("blocked_by %s, out duplicates %s, out related %s, out supersedes %s", blocker, twin, wide, wide); got.ties() != want {
		t.Fatalf("ties %q, want %q", got.ties(), want)
	}

	// Whole or not at all: each of these is refused after something else of
	// the call has been written.
	set := map[string]any{"title": "Never", "add_labels": []string{"never"}, "add_criteria": []string{"Never"}}
	for want, more := range map[string]map[string]any{
		"blocked_by[1]: no task NOPE-1":                    {"links": map[string]any{"blocked_by": []string{twin, "NOPE-1"}}},
		"unblock[0]: no task NOPE-1":                       {"links": map[string]any{"unblock": []string{"NOPE-1"}}},
		"cannot depend on itself":                          {"links": map[string]any{"blocked_by": []string{id}}},
		"cannot be linked to itself":                       {"links": map[string]any{"related": []string{id}}},
		"from in_progress a task can move to":              {"status": "ready"},
		"reason is required to cancel":                     {"status": "cancelled"},
		"commit and pr_url required":                       {"status": "done", "summary": "x"},
		"pr_url must be the URL":                           {"status": "done", "summary": "x", "commit": "abc", "pr_url": "7"},
		"evidence[0]: is empty":                            {"status": "done", "summary": "x", "commit": "abc", "pr_url": "https://example.com/7", "evidence": []string{" "}},
		"from in_progress a task can move to in_review, b": {"status": "done"},
	} {
		more["set"] = set
		mustNotContain(t, c.refuse(t, "hadron_update", update(more), want), "0 of 1", "POST ")
		if now := f.task(t, id); now.Title != "After" || len(now.Labels) != 2 || len(now.AC) != 4 || now.ties() != got.ties() || now.Status != "in_progress" {
			t.Fatalf("%s: something was stored: %+v", want, now)
		}
	}

	// A lane's brief finds why a task is blocked in the log of the move.
	c.call(t, "hadron_update", update(map[string]any{"status": "blocked", "reason": "The certificate"}))
	if _, log := f.reported(t, id); log[0].Message != "Blocked: The certificate" || log[0].Kind != "warning" || log[0].Metadata["agent"] != "plan-1" {
		t.Errorf("logged %+v", log[0])
	}
	c.refuse(t, "hadron_update", update(map[string]any{"status": "in_progress"}), "blocked by unfinished work: "+blocker)
	// Unblocked and started in one call, and out of its spec.
	mustContain(t, c.call(t, "hadron_update", update(map[string]any{"status": "in_progress", "reason": "Go on",
		"links": map[string]any{"unblock": []string{blocker}}, "set": map[string]any{"spec": "", "remove_labels": []string{"a"}}})), "[in_progress] After; labels b")
	if got := f.task(t, id); got.SpecID != "" || strings.Contains(got.ties(), "blocked_by") {
		t.Errorf("stored %+v", got)
	}
	if _, log := f.reported(t, id); log[0].Message != "Moved to in_progress: Go on" {
		t.Errorf("logged %+v", log[0])
	}
	c.call(t, "hadron_update", update(map[string]any{"status": "in_review"}))
	c.call(t, "hadron_update", update(map[string]any{"status": "done", "reason": "Nothing to merge"}))
	if _, log := f.reported(t, id); log[0].Message != "Marked done by plan-1: Nothing to merge" {
		t.Errorf("logged %+v", log[0])
	}
}

func TestMCPUpdateSeveralTasks(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	a, b, closed, deleted := f.ticket(t, "Aa", nil).DisplayID, f.ticket(t, "Bb", nil).DisplayID, f.ticket(t, "Cc", nil).DisplayID, f.ticket(t, "Dd", nil).DisplayID
	f.markDone(t, closed)
	f.do(http.MethodDelete, "/tickets/"+deleted, nil)

	// One that is refused stops no other, and one named twice is changed once.
	text := c.call(t, "hadron_update", map[string]any{"tasks": []string{a, closed, "NOPE-1", deleted, strings.ToLower(a), b}, "status": "ready",
		"set": map[string]any{"priority": "high", "add_labels": []string{"next"}}})
	mustContain(t, text, "2 of 5 changed.\n", closed+" not changed: invalid transition from done to ready", "only the owner opens it again",
		"NOPE-1 not changed: no such task", deleted+" not changed: task "+deleted+" was deleted", a+" [ready] Aa; labels next", b+" [ready] Bb")
	if got := f.task(t, a); got.Priority != "high" || got.Status != "ready" {
		t.Errorf("%+v", got)
	}
	if got := f.task(t, closed); got.Priority == "high" || len(got.Labels) > 0 || got.Status != "done" {
		t.Errorf("the refused one was changed: %+v", got)
	}
	c.refuse(t, "hadron_update", map[string]any{"tasks": []string{closed, "NOPE-1"}, "status": "ready"}, "0 of 2 changed.")
	mustContain(t, c.call(t, "hadron_update", map[string]any{"tasks": []string{a, b}, "status": "cancelled", "reason": "Dropped"}), a+" [cancelled]")
	if _, log := f.reported(t, a); !strings.Contains(log[0].Message, "Cancelled by plan-1: Dropped") {
		t.Errorf("logged %+v", log[0])
	}

	many := make([]string, 101)
	for i := range many {
		many[i] = fmt.Sprintf("NOPE-%d", i)
	}
	// What is wrong with the call itself changes no task.
	fresh := []string{f.ticket(t, "Ee", nil).DisplayID, f.ticket(t, "Ff", nil).DisplayID}
	for want, more := range map[string]map[string]any{
		"tasks: is required":                        {"tasks": nil},
		"tasks: expected a list":                    {"tasks": []string{}},
		"tasks: at most 100":                        {"tasks": many},
		"nothing to change":                         {"set": map[string]any{}},
		"title: is changed on one task at a time":   {"set": map[string]any{"title": "x"}},
		"description: is changed on one task":       {"set": map[string]any{"description": "x"}},
		"title: cannot be empty":                    {"tasks": fresh[:1], "set": map[string]any{"title": " "}},
		"add_criteria[0]: expected a statement":     {"set": map[string]any{"add_criteria": []string{""}}},
		"add_labels[0]: expected a label":           {"set": map[string]any{"add_labels": []string{""}}},
		"remove_labels[0]: expected a label":        {"set": map[string]any{"remove_labels": []string{""}}},
		`add_labels[0]: "x" is also in remove_la`:   {"set": map[string]any{"add_labels": []string{"x"}, "remove_labels": []string{"x"}}},
		"related[0]: no task NOPE-1":                {"links": map[string]any{"related": []string{"NOPE-1"}}},
		"with status done":                          {"commit": "abc"},
		"reason: goes with the status":              {"reason": "x", "set": map[string]any{"priority": "low"}},
		"spec: no record":                           {"set": map[string]any{"spec": "Nowhere"}},
		"is not a spec":                             {"set": map[string]any{"spec": a}},
		"critical, high, medium, low":               {"set": map[string]any{"priority": "urgent"}},
		"ready, assigned, in_progress":              {"status": "backlog"},
		"title, description, type, priority, spec,": {"set": map[string]any{"status": "ready"}},
	} {
		args := map[string]any{"tasks": fresh}
		for k, v := range more {
			args[k] = v
		}
		c.refuse(t, "hadron_update", args, want)
	}
	if got := f.task(t, fresh[0]); got.Title != "Ee" || got.Priority != "medium" || len(got.Labels) > 0 {
		t.Errorf("a refused call changed %+v", got)
	}
}
