package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// briefings are the two briefings of a project: over REST, which the CLI
// prints, and over MCP.
func (ts *testServer) briefings(p testProject) (rest, mcp string) {
	ts.t.Helper()
	rest = string(ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug+"/ignite?format=text", p.APIKey, nil).expectStatus(ts.t, http.StatusOK).Body)
	return rest, ts.tool(p, "hadron_brief", nil)
}

// tool calls an MCP tool that is not to refuse.
func (ts *testServer) tool(p testProject, name string, args map[string]any) string {
	ts.t.Helper()
	text, refused := ts.mcp(p.APIKey).try(ts.t, name, args)
	if refused {
		ts.t.Errorf("%s %v was refused: %s", name, args, text)
	}
	return text
}

// noteRefs writes the reference of the project's note of a number.
func (ts *testServer) noteRefs(p testProject) func(number int) string {
	ts.t.Helper()
	var project struct{ Code string }
	ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug, p.APIKey, nil).expectStatus(ts.t, http.StatusOK).decodeData(ts.t, &project)
	return func(number int) string { return fmt.Sprintf("%s-N%d", project.Code, number) }
}

func expectText(t *testing.T, where, text string, want, not []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s lacks %q:\n%s", where, w, text)
		}
	}
	for _, w := range not {
		if strings.Contains(text, w) {
			t.Errorf("%s has %q:\n%s", where, w, text)
		}
	}
}

func daysFromNow(days int) string { return time.Now().UTC().AddDate(0, 0, days).Format(time.DateOnly) }

const (
	winsOver    = "The code, the spec and the ticket win over a note."
	logEachNote = "In your ticket's work log, name each note you used and each that was wrong."
)

// The briefing has the newest notes until one is pinned, then the pinned ones,
// and never one that may be out of date.
func TestNotesInTheBriefing(t *testing.T) {
	ts := newTestServer(t)
	p, n := ts.newNotesProject()
	ref := ts.noteRefs(p)
	check := func(state string, want, not []string) {
		t.Helper()
		rest, mcp := ts.briefings(p)
		expectText(t, state+", REST", rest, want, not)
		expectText(t, state+", MCP", mcp, want, not)
	}

	check("no note", nil, []string{"otes (", "unreviewed", winsOver})

	plan := n.add(map[string]any{"body": "Run the alpha tickets first", "type": "plan", "author": "scout"})
	n.add(map[string]any{"body": "The beta worker\nowns the queue", "author": "scout"})
	gone := n.add(map[string]any{"body": "gamma is gone"})
	n.send(http.MethodDelete, "/"+gone.ID, nil).expectStatus(t, http.StatusNoContent)
	check("none pinned", []string{winsOver, logEachNote, "none", ref(1) + " [unreviewed] Run the alpha tickets first\n",
		ref(2) + " [unreviewed] The beta worker owns the queue\n", "2 unreviewed, 0 past review"}, []string{"gamma"})

	setReview := func(id string, version, days int) {
		t.Helper()
		n.note(http.MethodPatch, "/"+id, map[string]any{"version": version, "review_on": daysFromNow(days), "as_coordinator": true})
	}
	setReview(plan.ID, 1, -1)
	check("one past its review date", []string{ref(2), "1 unreviewed, 1 past review"}, []string{"alpha"})

	rule := n.add(map[string]any{"title": "Releases", "body": "Delta is the only branch that ships. " + strings.Repeat("More about it. ", 200) + "The end.", "author": "lead"})
	n.act(rule.ID, "accept")
	n.act(rule.ID, "pin")
	n.act(plan.ID, "pin")
	check("pinned", []string{winsOver, logEachNote, "(pinned)", ref(4) + " Releases: Delta is the only branch that ships.", "…\n", "1 unreviewed, 1 past review"},
		[]string{"alpha", "beta", "The end.", ref(1), ref(2)})

	// With every pin out of date it is as if none was pinned.
	setReview(rule.ID, 3, -1)
	check("every pinned one past its review date", []string{"none", ref(2) + " [unreviewed]", "1 unreviewed, 2 past review"}, []string{"alpha", "Delta", ref(4)})

	// And with nothing in date, only the count.
	n.send(http.MethodDelete, "/"+ref(2), nil).expectStatus(t, http.StatusNoContent)
	check("nothing in date", []string{"otes\n", "0 unreviewed, 2 past review"}, []string{winsOver, "alpha", "Delta"})
}

// Ten pinned notes, with the longest title there is, take no more of the
// briefing than the ten full notes of a project without the setting, and no
// more of the MCP brief than it may hold.
func TestPinnedNotesKeepTheBriefingShort(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	n := ts.notesWith(p, p.APIKey)
	for i := range 15 {
		n.add(map[string]any{"body": fmt.Sprintf("Note %d. ", i) + strings.Repeat("How the queue treats a message that fails. ", 11), "author": "scout"})
	}
	for i := range 8 {
		ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/tickets", p.APIKey, map[string]any{"description": "d", "status": "ready",
			"title": fmt.Sprintf("Ticket %d %s", i, strings.Repeat("with a long title ", 8))}).expectStatus(t, http.StatusCreated)
	}
	restBefore, mcpBefore := ts.briefings(p)
	ts.setNotes(p, true)
	ref := ts.noteRefs(p)
	restNewest, mcpNewest := ts.briefings(p)
	for i := 1; i <= 10; i++ {
		n.note(http.MethodPatch, "/"+ref(i), map[string]any{"version": 1, "title": fmt.Sprintf("Title %d ", i) + strings.Repeat("t", 110), "as_coordinator": true})
		n.act(ref(i), "pin")
	}
	rest, mcp := ts.briefings(p)
	t.Logf("bytes: REST %d before, %d newest, %d with 10 pinned; MCP %d, %d, %d", len(restBefore), len(restNewest), len(rest), len(mcpBefore), len(mcpNewest), len(mcp))
	if len(rest) > len(restBefore) {
		t.Errorf("the briefing grew from %d to %d bytes", len(restBefore), len(rest))
	}
	if len(mcp) > 3200 {
		t.Errorf("the MCP brief has %d bytes", len(mcp))
	}
	for i := 1; i <= 10; i++ {
		start := fmt.Sprintf("%s Title %d t", ref(i), i)
		text := fmt.Sprintf(": Note %d. ", i-1)
		expectText(t, "REST", rest, []string{start, text}, nil)
		expectText(t, "MCP", mcp, []string{start, text}, nil)
	}
	expectText(t, "MCP", mcp, []string{"Ready, in the order"}, nil)
}

// hadron_find says what each note is worth, and hadron_read reads one by its
// reference.
func TestNotesOverMCP(t *testing.T) {
	ts := newTestServer(t)
	p, n := ts.newNotesProject()
	ref := ts.noteRefs(p)

	if got := ts.tool(p, "hadron_remember", map[string]any{"note": "The walrus sleeps"}); !strings.Contains(got, ref(1)) || !strings.Contains(got, "unreviewed") {
		t.Errorf("hadron_remember says %q", got)
	}
	n.add(map[string]any{"title": "Order of work", "body": "Seals first.\n\nThen the walrus. " + strings.Repeat("And so on. ", 300) + "The end.", "review_on": daysFromNow(-3), "author": "scout", "type": "plan"})
	n.act(ref(2), "accept")
	n.act(ref(2), "pin")

	list := ts.tool(p, "hadron_find", map[string]any{"in": "notes", "text": "walrus"})
	expectText(t, "find", list, []string{"Notes, newest first (2)", ref(1) + " [unreviewed] The walrus sleeps (", ref(2) + " [accepted, pinned, may be out of date] Order of work: Seals first.",
		"more characters: hadron_read " + ref(2)}, []string{"The end."})
	expectText(t, "find by title", ts.tool(p, "hadron_find", map[string]any{"in": "notes", "text": "order seals"}), []string{"(1)", ref(2)}, nil)
	expectText(t, "find by status", ts.tool(p, "hadron_find", map[string]any{"in": "notes", "status": []string{"unreviewed"}}), []string{"(1)", ref(1)}, []string{ref(2)})
	for _, status := range [][]string{{"open"}, {"accepted", "removed"}} {
		if text, refused := ts.mcp(p.APIKey).try(t, "hadron_find", map[string]any{"in": "notes", "status": status}); !refused {
			t.Errorf("status %v gives %s", status, text)
		}
	}

	read := ts.tool(p, "hadron_read", map[string]any{"ref": strings.ToLower(ref(2))})
	expectText(t, "read", read, []string{ref(2) + " [accepted, pinned, may be out of date] Order of work\n", "plan, by scout, written ", "changed ", "review on " + daysFromNow(-3),
		"\n\nSeals first.\n\nThen the walrus.", "The end."}, nil)
	n.send(http.MethodDelete, "/"+ref(1)+"?reason=out_of_date", nil).expectStatus(t, http.StatusNoContent)
	expectText(t, "read a removed one", ts.tool(p, "hadron_read", map[string]any{"ref": ref(1)}), []string{"[removed]", "removed as out of date"}, nil)
	expectText(t, "find after the removal", ts.tool(p, "hadron_find", map[string]any{"in": "notes"}), nil, []string{ref(1)})

	refusal := func(name string, args map[string]any, want string) {
		t.Helper()
		if text, refused := ts.mcp(p.APIKey).try(t, name, args); !refused || !strings.Contains(text, want) {
			t.Errorf("%s %v: %s, want a refusal with %q", name, args, text, want)
		}
	}
	refusal("hadron_read", map[string]any{"ref": ref(99)}, "HDN-N12 (note)")
	refusal("hadron_read", map[string]any{"ref": ref(2), "part": "log"}, "a note has no parts")
	refusal("hadron_take", map[string]any{"task": ref(2)}, "is a note, not a task")

	// Without the setting there are no references and no statuses.
	ts.setNotes(p, false)
	if text, refused := ts.mcp(p.APIKey).try(t, "hadron_read", map[string]any{"ref": ref(2)}); !refused || strings.Contains(text, "note") {
		t.Errorf("read with the setting off: %s", text)
	}
	refusal("hadron_find", map[string]any{"in": "notes", "status": []string{"accepted"}}, "status: notes have none")
	expectText(t, "find with the setting off", ts.tool(p, "hadron_find", map[string]any{"in": "notes", "text": "order"}), []string{"none"}, nil)
	if got := ts.tool(p, "hadron_remember", map[string]any{"note": "b"}); got != "Remembered. The next briefings show it." {
		t.Errorf("hadron_remember says %q", got)
	}
}
