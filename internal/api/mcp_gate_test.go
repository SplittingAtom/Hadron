package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// ac-1 and ac-2 of HDN-123: a gate opened, filled, resolved and submitted
// through MCP alone is where the web UI reads what waits for the owner.
func TestMCPGate(t *testing.T) {
	f := newLaneFixture(t)
	c := f.coordinator(t)
	tasks := f.readyTasks(t, 1)
	lane := planLane(t, c, "Ends at a gate", tasks)
	wave, gate := lane+"-W1", lane+"-G1"

	c.refuse(t, "hadron_gate", map[string]any{"lane": lane, "done": []int{1}}, "has no gate that is open; send title")
	text := c.call(t, "hadron_gate", map[string]any{"lane": lane, "title": "Phase two works", "add": []map[string]any{
		{"text": "Restore tested", "task": tasks[0]}, {"text": "Which region?", "kind": "decision"}, {"text": "Roll out", "kind": "deploy_step"}}})
	mustContain(t, text, gate+" [open, 3 of 3 items open] Phase two works", "1 [open, check, "+tasks[0]+"] Restore tested", "2 [open, decision] Which region?", "3 [open, deploy_step] Roll out")
	c.refuse(t, "hadron_gate", map[string]any{"lane": lane, "title": "Another"}, "already has gate "+gate)

	// One is done, one waived with its note, and the evidence is not enough
	// while the third is open.
	mustContain(t, c.call(t, "hadron_gate", map[string]any{"lane": lane, "done": []int{1}, "waive": []map[string]any{{"item": 2, "note": "One region only"}}}),
		"1 of 3 items open", "1 [done, ", "2 [waived, decision] Which region?. Waived: One region only")
	refusal := c.refuse(t, "hadron_gate", map[string]any{"lane": lane, "submit": "It works"}, "1 open item", `3. "Roll out"`, "hadron_gate")
	mustNotContain(t, refusal, "PATCH", "Restore tested")
	// A step that is refused at its end leaves nothing of it.
	c.refuse(t, "hadron_gate", map[string]any{"lane": lane, "add": []map[string]any{{"text": "New"}}, "submit": "It works"}, "2 open items")
	if n := len(f.getGate(t, gate).Items); n != 3 {
		t.Errorf("the refused step left %d items, want 3", n)
	}
	c.refuse(t, "hadron_gate", map[string]any{"lane": lane, "done": []int{3}, "submit": "It works"}, wave, "hadron_wave")

	c.call(t, "hadron_wave", map[string]any{"wave": wave, "status": "active"})
	f.merge(t, tasks...)
	c.call(t, "hadron_wave", map[string]any{"wave": wave, "status": "merged"})
	c.call(t, "hadron_wave", map[string]any{"wave": wave, "status": "closed"})
	mustContain(t, c.call(t, "hadron_gate", map[string]any{"lane": lane, "done": []int{3}, "submit": "# Evidence\n\nAll 12 checks pass."}),
		gate+" [submitted, submitted by coord-1 now, 0 of 3 items open]", "Evidence: # Evidence", "The owner decides it in the web UI")

	stored := f.getGate(t, gate)
	if stored.Status != "submitted" || stored.Evidence != "# Evidence\n\nAll 12 checks pass." || stored.SubmittedBy != "coord-1" {
		t.Fatalf("stored gate: %+v", stored)
	}
	if feed := f.ts.do(http.MethodGet, "/api/v1/activity?projects="+f.project.Slug, f.project.APIKey, nil).expectStatus(t, http.StatusOK); !strings.Contains(string(feed.Body), gate) {
		t.Error("the activity page's data does not show the gate that waits")
	}
	mustContain(t, c.call(t, "hadron_brief", nil), "Gates waiting for the owner (1)", gate)

	c.refuse(t, "hadron_gate", map[string]any{"lane": lane, "add": []map[string]any{{"text": "Late"}}}, "with the owner", "Withdraw it with hadron_gate")
	mustContain(t, c.call(t, "hadron_gate", map[string]any{"lane": gate, "withdraw": "One more check", "add": []map[string]any{{"text": "Late"}}}),
		gate+" [open, 1 of 4 items open]", "4 [open, check] Late")
	mustContain(t, f.laneLog(t, lane), "One more check")
	c.refuse(t, "hadron_gate", map[string]any{"lane": lane, "withdraw": "Again"}, "only a submitted gate is withdrawn")

	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"lane": lane}, "nothing to change"},
		{map[string]any{"title": "x"}, "lane"},
		{map[string]any{"lane": wave, "title": "x"}, "is not a lane"},
		{map[string]any{"lane": "Nowhere", "title": "x"}, "lane: "},
		{map[string]any{"lane": lane, "done": []int{9}}, "has no item 9; its items are numbered 1 to 4"},
		{map[string]any{"lane": lane, "waive": []map[string]any{{"item": 4}}}, "a waived item needs a note"},
		{map[string]any{"lane": lane, "add": []map[string]any{{"text": " "}}}, "an item needs a text"},
		{map[string]any{"lane": lane, "add": []map[string]any{{"text": "x", "kind": "wish"}}}, "check, decision, deploy_step"},
		{map[string]any{"lane": lane, "add": []map[string]any{{"text": "x", "task": "NOPE-1"}}}, "no task NOPE-1"},
	} {
		c.refuse(t, "hadron_gate", tc.args, tc.want)
	}
}

// ac-3 of HDN-123, decision 2 of the spec: what is the owner's to do no tool
// does, also not with an owner key that sees every tool.
func TestMCPNoOwnerActions(t *testing.T) {
	f := newLaneFixture(t)
	secret, _, err := runKeys("create", "--project", f.project.Slug, "--name", "boss", "--role", "owner", "--tools", "coordinator")
	if err != nil {
		t.Fatal(err)
	}
	c := f.ts.mcp(strings.TrimSpace(secret))
	tasks := f.readyTasks(t, 1)
	lane := planLane(t, c, "The owner's", tasks)
	c.call(t, "hadron_wave", map[string]any{"wave": lane + "-W1", "status": "active"})
	f.merge(t, tasks...)
	f.markDone(t, tasks...)
	c.call(t, "hadron_wave", map[string]any{"wave": lane + "-W1", "status": "merged"})
	c.call(t, "hadron_wave", map[string]any{"wave": lane + "-W1", "status": "closed"})
	c.call(t, "hadron_gate", map[string]any{"lane": lane, "title": "Done", "submit": "Look"})

	// No argument of any tool is an owner's action.
	var tools mcpToolList
	c.request(t, "tools/list", nil, nil).result(t, &tools)
	for _, tool := range tools.Tools {
		properties, _ := tool.InputSchema["properties"].(map[string]any)
		for _, name := range []string{"decide", "decision", "approve", "reject", "reopen", "agent_cap", "cap", "mark", "pass", "result"} {
			if _, offered := properties[name]; offered {
				t.Errorf("%s takes %s", tool.Name, name)
			}
		}
	}

	for _, args := range []map[string]any{{"decision": "approve"}, {"approve": true}, {"decide": "approve"}, {"mark": []int{1}}} {
		args["lane"] = lane
		c.refuse(t, "hadron_gate", args, "unknown field")
	}
	for _, status := range []string{"closed", "active"} {
		c.refuse(t, "hadron_lane", map[string]any{"lane": lane, "status": status}, "gate")
	}
	if got := f.getGate(t, lane+"-G1").Status; got != "submitted" {
		t.Errorf("the gate is %s", got)
	}

	c.refuse(t, "hadron_take", map[string]any{"task": tasks[0]}, "done")
	c.refuse(t, "hadron_report", map[string]any{"task": tasks[0], "resumed": true}, "only the owner opens it again")
	c.refuse(t, "hadron_report", map[string]any{"task": tasks[0], "blocked": "x"}, "done")
	var ticket struct{ Status, Title string }
	f.do(http.MethodGet, "/tickets/"+tasks[0], nil).decodeData(t, &ticket)
	if ticket.Status != "done" {
		t.Errorf("the closed task is %s", ticket.Status)
	}

	// Changing a task does not open a closed one, by any status or by the way.
	for _, status := range []string{"ready", "in_progress", "in_review", "changes_requested", "blocked"} {
		c.refuse(t, "hadron_update", map[string]any{"tasks": tasks, "status": status, "reason": "x", "set": map[string]any{"title": "Opened"}}, "only the owner opens it again")
	}
	c.refuse(t, "hadron_update", map[string]any{"tasks": tasks, "reopen": true}, "unknown field")
	f.do(http.MethodGet, "/tickets/"+tasks[0], nil).decodeData(t, &ticket)
	if ticket.Status != "done" || ticket.Title == "Opened" {
		t.Errorf("the closed task is %+v", ticket)
	}

	// Approving a spec names the person who did.
	spec := strings.Fields(c.call(t, "hadron_spec", map[string]any{"title": "The plan", "text": "Do it.", "status": "review"}))[0]
	c.refuse(t, "hadron_spec", map[string]any{"spec": spec, "status": "approved"}, "approved_by is required")
	for _, name := range []string{"approve", "delete"} {
		c.refuse(t, "hadron_spec", map[string]any{"spec": spec, name: true}, "unknown field")
	}
	if got := f.spec(t, spec).Status; got != "review" {
		t.Errorf("the spec is %s", got)
	}

	c.refuse(t, "hadron_lane", map[string]any{"lane": lane, "agent_cap": 9}, "unknown field")
	if got := f.getLane(t, lane).AgentCap; got != 3 {
		t.Errorf("the cap is %d", got)
	}
}

// HDN-129: what one call writes reads back in the order it was written.
func TestMCPEntriesKeepTheirOrder(t *testing.T) {
	f := newLaneFixture(t)
	c := f.coordinator(t)
	var waves []map[string]any
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		waves = append(waves, map[string]any{"name": name})
	}
	c.call(t, "hadron_lane", map[string]any{"name": "Order", "waves": waves, "note": "Then this", "next": "At last"})
	log := c.call(t, "hadron_read", map[string]any{"ref": f.code + "-L1", "part": "log"})
	at := len(log)
	for _, want := range []string{"-W1: added", "-W2: added", "-W3: added", "-W4: added", "-W5: added", "-W6: added", "Then this", "At last"} {
		// The newest entry comes first.
		i := strings.Index(log, want)
		if i < 0 || i > at {
			t.Fatalf("%q is out of order in:\n%s", want, log)
		}
		at = i
	}
}

// HDN-162: an agent writes what people try, cannot mark it, and reads what
// they found after a rejection.
func TestMCPGateTryList(t *testing.T) {
	f := newLaneFixture(t)
	c := f.coordinator(t)
	tasks := f.readyTasks(t, 1)
	lane := planLane(t, c, "Changes a page", tasks)
	gate := lane + "-G1"
	try := func(steps ...string) (items []map[string]any) {
		for _, step := range steps {
			items = append(items, map[string]any{"step": step, "expect": "It works"})
		}
		return items
	}

	text := c.call(t, "hadron_gate", map[string]any{"lane": lane, "title": "Page works", "try": []map[string]any{
		{"step": "Open the page", "expect": "The list is there", "url": "https://app.example.com/list", "task": tasks[0]},
		{"step": "Sort it", "expect": "Largest first"}, {"step": "Print it", "expect": "One sheet"}}})
	mustContain(t, text, "0 of 3 to try passed or skipped", "try 1 [not tried, "+tasks[0]+"] Open the page. Expect: The list is there", "try 3 [not tried] Print it")
	// The numbers to take off are those of the list as it was read.
	text = c.call(t, "hadron_gate", map[string]any{"lane": lane, "untry": []int{1, 3, 3}, "try": try("Filter it")})
	mustContain(t, text, "try 1 [not tried] Sort it", "try 2 [not tried] Filter it", "0 of 2 to try")
	mustNotContain(t, text, "Print it", "Open the page")

	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"untry": []int{3}}, "has 2 items to try, and no number 3"},
		{map[string]any{"try": []map[string]any{{"step": "Look"}}}, "what to expect"},
		{map[string]any{"try": []map[string]any{{"step": "Look", "expect": "x", "url": "ftp://example.com"}}}, "http or https"},
		{map[string]any{"try": []map[string]any{{"step": "Look", "expect": "x", "result": "passed"}}}, "unknown field"},
	} {
		tc.args["lane"] = lane
		c.refuse(t, "hadron_gate", tc.args, tc.want)
	}

	c.call(t, "hadron_wave", map[string]any{"wave": lane + "-W1", "status": "active"})
	f.merge(t, tasks...)
	c.call(t, "hadron_wave", map[string]any{"wave": lane + "-W1", "status": "merged"})
	c.call(t, "hadron_wave", map[string]any{"wave": lane + "-W1", "status": "closed"})
	mustContain(t, c.call(t, "hadron_gate", map[string]any{"lane": lane, "submit": "Look"}), "People mark what to try there first")
	for _, args := range []map[string]any{{"try": try("Late")}, {"untry": []int{1}}} {
		args["lane"] = lane
		c.refuse(t, "hadron_gate", args, "its user acceptance list does not change", "hadron_gate")
	}

	items := f.accepted(t, gate).Acceptance.Items
	f.asOwner(http.MethodPut, "/gate-acceptance/"+items[0].ID+"/mark", mark(1, "passed", "")).expectStatus(t, http.StatusOK)
	f.asOwner(http.MethodPut, "/gate-acceptance/"+items[1].ID+"/mark", mark(1, "failed", "The page is blank")).expectStatus(t, http.StatusOK)
	f.asOwner(http.MethodPost, "/gates/"+gate+"/decide", map[string]any{"decision": "reject", "notes": "Fix the filter"}).expectStatus(t, http.StatusOK)
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": gate}),
		"rejected", "1 of 2 to try passed or skipped", "try 1 [passed] Sort it", "try 2 [failed] Filter it. Expect: It works. Note: The page is blank", "Fix the filter")

	// Submitted again, nothing is tried yet, and what was found is still told.
	mustContain(t, c.call(t, "hadron_gate", map[string]any{"lane": lane, "submit": "Fixed"}),
		"0 of 2 to try", "try 2 [not tried] Filter it. Expect: It works. Last time failed. Note: The page is blank")
}
