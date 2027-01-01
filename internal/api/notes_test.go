package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/signin"
)

type noteView struct {
	ID            string
	DisplayID     string `json:"display_id"`
	Title         string
	Body          string
	Author        string
	Type          string
	Status        string
	Pinned        bool
	ReviewOn      string `json:"review_on"`
	OutOfDate     bool   `json:"out_of_date"`
	Version       int
	UpdatedBy     string    `json:"updated_by"`
	RemovalReason string    `json:"removal_reason"`
	CreatedAt     time.Time `json:"created_at"`
}

// notes is a project's memories as one caller uses them.
type notes struct {
	t    *testing.T
	send func(method, path string, body any) *apiResponse
}

func memoriesPath(p testProject) string { return "/api/v1/projects/" + p.Slug + "/memories" }

func (ts *testServer) notesWith(p testProject, key string) notes {
	return notes{ts.t, func(method, path string, body any) *apiResponse {
		return ts.do(method, memoriesPath(p)+path, key, body)
	}}
}

func (b *browser) notes(p testProject) notes {
	return notes{b.s.t, func(method, path string, body any) *apiResponse {
		return b.send(method, memoriesPath(p)+path, body, nil)
	}}
}

// newNotesProject is a project with coordinator's notes, and its default key's
// hand on them.
func (ts *testServer) newNotesProject() (testProject, notes) {
	ts.t.Helper()
	p := ts.newProject()
	ts.setNotes(p, true)
	return p, ts.notesWith(p, p.APIKey)
}

func (ts *testServer) setNotes(p testProject, on bool) {
	ts.t.Helper()
	ts.do(http.MethodPatch, "/api/v1/projects/"+p.Slug, p.APIKey, map[string]any{"settings": map[string]any{"coordinator_notes": on}}).
		expectStatus(ts.t, http.StatusOK)
}

func (n notes) note(method, path string, body map[string]any) (note noteView) {
	n.t.Helper()
	resp := n.send(method, path, body)
	if resp.Status != http.StatusOK && resp.Status != http.StatusCreated {
		n.t.Fatalf("%s %s: %d %s", method, path, resp.Status, resp.Body)
	}
	resp.decodeData(n.t, &note)
	return note
}

func (n notes) add(body map[string]any) noteView {
	n.t.Helper()
	return n.note(http.MethodPost, "", body)
}

// act accepts, pins, unpins or restores a note as the coordinator.
func (n notes) act(id, action string) noteView {
	n.t.Helper()
	return n.note(http.MethodPost, "/"+id+"/"+action, map[string]any{"as_coordinator": true})
}

func (n notes) refused(method, path string, body any, status int, code string) string {
	n.t.Helper()
	resp := n.send(method, path, body)
	if resp.Status != status || resp.errorCode(n.t) != code {
		n.t.Errorf("%s %s %v: %d %s, want %d %s", method, path, body, resp.Status, resp.Body, status, code)
	}
	return resp.errorMessage(n.t)
}

func (n notes) list(query string) (ids []string) {
	n.t.Helper()
	var list []noteView
	n.send(http.MethodGet, query, nil).expectStatus(n.t, http.StatusOK).decodeData(n.t, &list)
	for _, note := range list {
		ids = append(ids, note.DisplayID[strings.LastIndex(note.DisplayID, "N")+1:])
	}
	return ids
}

func (n notes) expectList(query, want string) {
	n.t.Helper()
	if got := strings.Join(n.list(query), " "); got != want {
		n.t.Errorf("GET /memories%s = %q, want %q", query, got, want)
	}
}

const secretText = "hdn_proj_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// holding lists the tables of a database that have a text anywhere.
func holding(t *testing.T, pool *pgxpool.Pool, text string) (tables []string) {
	t.Helper()
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		all = append(all, name)
	}
	rows.Close()
	for _, name := range all {
		var found bool
		if err := pool.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %q t WHERE t::text LIKE '%%' || $1 || '%%')`, name), text).Scan(&found); err != nil {
			t.Fatal(err)
		}
		if found {
			tables = append(tables, name)
		}
	}
	return tables
}

// With the setting off a memory is what it was before there were notes: the
// same fields, the same refusals, and the same text in both briefings and over
// MCP. A deleted one is gone from all of them, and is kept.
func TestMemoriesWithoutNotes(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	off := ts.notesWith(p, p.APIKey)

	expectFields := func(raw json.RawMessage, want string) {
		t.Helper()
		var memory map[string]any
		if err := json.Unmarshal(raw, &memory); err != nil {
			t.Fatal(err)
		}
		var fields []string
		for name := range memory {
			fields = append(fields, name)
		}
		sort.Strings(fields)
		if got := strings.Join(fields, " "); got != want {
			t.Errorf("a memory has %q, want %q", got, want)
		}
	}
	var made json.RawMessage
	off.send(http.MethodPost, "", map[string]any{"body": "  walrus deploys on Friday " + secretText, "author": "scout"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &made)
	expectFields(made, "author body created_at id project_id")
	var memory noteView
	if err := json.Unmarshal(made, &memory); err != nil {
		t.Fatal(err)
	}
	if memory.Body != "walrus deploys on Friday "+secretText || memory.Author != "scout" {
		t.Errorf("stored as %+v", memory)
	}
	var anonymous json.RawMessage
	off.send(http.MethodPost, "", map[string]any{"body": "nobody's"}).expectStatus(t, http.StatusCreated).decodeData(t, &anonymous)
	expectFields(anonymous, "body created_at id project_id")
	var nobodys noteView
	_ = json.Unmarshal(anonymous, &nobodys)

	var list []json.RawMessage
	off.send(http.MethodGet, "", nil).expectStatus(t, http.StatusOK).decodeData(t, &list)
	if len(list) != 2 {
		t.Fatalf("the list has %d memories, want 2", len(list))
	}
	expectFields(list[1], "author body created_at id project_id")
	var limited []json.RawMessage
	off.send(http.MethodGet, "?limit=1", nil).expectStatus(t, http.StatusOK).decodeData(t, &limited)
	if len(limited) != 1 || string(limited[0]) != string(list[0]) {
		t.Errorf("limit=1 gave %s", limited)
	}

	// The refusals of before, word for word.
	for _, c := range []struct {
		body    any
		message string
	}{
		{map[string]any{"body": " "}, "body is required"},
		{map[string]any{"body": strings.Repeat("x", 4001)}, "body must be 4000 characters or fewer — memories should be concise"},
	} {
		if got := off.refused(http.MethodPost, "", c.body, http.StatusBadRequest, "BAD_REQUEST"); got != c.message {
			t.Errorf("message %q, want %q", got, c.message)
		}
	}
	for _, field := range []string{"title", "type", "review_on", "nonsense"} {
		got := off.refused(http.MethodPost, "", map[string]any{"body": "b", field: "fact"}, http.StatusBadRequest, "BAD_REQUEST")
		if !strings.Contains(got, field) || !strings.Contains(got, "body, author") || strings.Contains(got, "review_on, ") {
			t.Errorf("%s: %q does not name the two fields there are", field, got)
		}
	}
	if got := off.refused(http.MethodDelete, "/HDN-N1", nil, http.StatusBadRequest, "BAD_REQUEST"); got != "invalid memory ID" {
		t.Errorf("a reference gives %q", got)
	}
	if got := off.refused(http.MethodDelete, "/"+p.ID, nil, http.StatusNotFound, "NOT_FOUND"); got != "memory not found" {
		t.Errorf("an unknown id gives %q", got)
	}

	// What takes notes says so.
	for _, c := range []struct{ method, path string }{
		{"GET", "/counts"}, {"GET", "/" + memory.ID}, {"GET", "/" + memory.ID + "/history"}, {"PATCH", "/" + memory.ID},
		{"POST", "/" + memory.ID + "/accept"}, {"POST", "/" + memory.ID + "/pin"}, {"POST", "/" + memory.ID + "/unpin"},
		{"GET", "?status=accepted"}, {"GET", "?out_of_date=true"}, {"DELETE", "/" + memory.ID + "?reason=wrong"},
	} {
		if got := off.refused(c.method, c.path, map[string]any{}, http.StatusConflict, "NOTES_OFF"); !strings.Contains(got, "coordinator_notes") {
			t.Errorf("%s %s: %q does not name the setting", c.method, c.path, got)
		}
	}

	places := func() map[string]string {
		t.Helper()
		ignite := ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug+"/ignite", p.APIKey, nil).expectStatus(t, http.StatusOK)
		found, _ := ts.mcp(p.APIKey).try(t, "hadron_find", map[string]any{"in": "notes", "text": "walrus"})
		brief, _ := ts.mcp(p.APIKey).try(t, "hadron_brief", nil)
		return map[string]string{
			"list": string(off.send(http.MethodGet, "", nil).Body), "ignite": string(ignite.Body), "MCP find": found, "MCP brief": brief,
		}
	}
	rest, mcp := ts.briefings(p)
	if want := "\n\n## Project notes (remembered)\n- nobody's\n- walrus deploys on Friday " + secretText + "\n\n## Ready now"; !strings.Contains(rest, want) {
		t.Errorf("the briefing lacks %q:\n%s", want, rest)
	}
	if want := "\n\nNotes (newest first)\n- nobody's\n- walrus deploys on Friday " + secretText + "\n\nNothing is ready"; !strings.Contains(mcp, want) {
		t.Errorf("the MCP brief lacks %q:\n%s", want, mcp)
	}
	for place, text := range places() {
		if !strings.Contains(text, "walrus") {
			t.Errorf("%s does not have the memory: %s", place, text)
		}
		for _, added := range []string{"unreviewed", "-N1", "display_id", "out_of_date"} {
			if strings.Contains(text, added) {
				t.Errorf("%s has %q, which it did not before notes: %s", place, added, text)
			}
		}
	}

	resp := off.send(http.MethodDelete, "/"+memory.ID, nil)
	if resp.Status != http.StatusNoContent || len(resp.Body) != 0 {
		t.Errorf("delete: %d %q", resp.Status, resp.Body)
	}
	off.refused(http.MethodDelete, "/"+memory.ID, nil, http.StatusNotFound, "NOT_FOUND")
	for place, text := range places() {
		if strings.Contains(text, "walrus deploys") {
			t.Errorf("%s still has the deleted memory: %s", place, text)
		}
	}

	// It is kept, in any project.
	var removed []json.RawMessage
	off.send(http.MethodGet, "?status=removed", nil).expectStatus(t, http.StatusOK).decodeData(t, &removed)
	if len(removed) != 1 || !strings.Contains(string(removed[0]), memory.ID) {
		t.Fatalf("removed: %s", removed)
	}
	expectFields(removed[0], "author body created_at id project_id")
	off.refused(http.MethodPost, "/"+memory.ID+"/restore", map[string]any{}, http.StatusForbidden, "COORDINATOR_REQUIRED")
	if back := off.act(memory.ID, "restore"); back.DisplayID != "" || !strings.HasPrefix(back.Body, "walrus") || !back.CreatedAt.Equal(memory.CreatedAt) {
		t.Errorf("restored as %+v", back)
	}
	for place, text := range places() {
		if !strings.Contains(text, "walrus") {
			t.Errorf("%s does not have the restored memory", place)
		}
	}
	ts.notesWith(p, ts.newOwnerKey(p, "owner")).send(http.MethodPost, "/"+nobodys.ID+"/erase", nil).expectStatus(t, http.StatusNoContent)
}

// A new note is a suggestion, with a reference, a title, a type and a review
// date of its own or worked out.
func TestSuggestANote(t *testing.T) {
	ts := newTestServer(t)
	p, n := ts.newNotesProject()
	first := n.add(map[string]any{"body": "Use the chart.\nNothing else deploys.", "author": "scout"})
	if !strings.HasSuffix(first.DisplayID, "-N1") || first.Title != "Use the chart." || first.Type != "fact" || first.Status != "unreviewed" ||
		first.Pinned || first.ReviewOn != "" || first.OutOfDate || first.Version != 1 || first.Author != "scout" || first.UpdatedBy != "scout" {
		t.Errorf("the first note is %+v", first)
	}
	if long := n.add(map[string]any{"body": strings.Repeat("é", 300)}); long.Title != strings.Repeat("é", 120) || long.Author != "default" {
		t.Errorf("a long line gives the title %q, author %q", long.Title, long.Author)
	}
	plan := n.add(map[string]any{"body": "Lanes this week", "title": " This \n week ", "type": "plan"})
	if want := plan.CreatedAt.UTC().AddDate(0, 0, 14).Format(time.DateOnly); plan.ReviewOn != want || plan.Title != "This week" {
		t.Errorf("a plan is %+v, want it reviewed on %s", plan, want)
	}
	if got := n.add(map[string]any{"body": "b", "type": "plan", "review_on": "2031-02-03"}); got.ReviewOn != "2031-02-03" {
		t.Errorf("a plan with a date has %q", got.ReviewOn)
	}
	for _, kind := range []string{"definition", "convention", "howto", "warning"} {
		if got := n.add(map[string]any{"body": "b", "type": kind}); got.Type != kind || got.ReviewOn != "" {
			t.Errorf("%s: %+v", kind, got)
		}
	}
	for _, c := range []struct {
		body map[string]any
		say  string
	}{
		{map[string]any{"body": "b", "title": strings.Repeat("x", 121)}, "title: must be 120 characters"},
		{map[string]any{"body": "b", "type": "poem"}, "valid values are fact, definition"},
		{map[string]any{"body": "b", "review_on": "soon"}, "review_on: expected a date"},
		{map[string]any{"body": "b", "review_on": "2026-02-30"}, "review_on: expected a date"},
		{map[string]any{"body": "b", "author": strings.Repeat("x", 256)}, "255"},
		{map[string]any{"body": strings.Repeat("x", 4001)}, "4000"},
		{map[string]any{"title": "no text"}, "body is required"},
	} {
		if got := n.refused(http.MethodPost, "", c.body, http.StatusBadRequest, "BAD_REQUEST"); !strings.Contains(got, c.say) {
			t.Errorf("refused with %q, want %q", got, c.say)
		}
	}
	// Each project counts for itself, and both ids name the note, in any case.
	_, other := ts.newNotesProject()
	if got := other.add(map[string]any{"body": "b"}); !strings.HasSuffix(got.DisplayID, "-N1") {
		t.Errorf("another project starts at %s", got.DisplayID)
	}
	for _, id := range []string{first.ID, first.DisplayID, strings.ToLower(first.DisplayID)} {
		if got := n.note(http.MethodGet, "/"+id, nil); got.ID != first.ID {
			t.Errorf("%s is %+v", id, got)
		}
	}
	n.refused(http.MethodGet, "/"+strings.TrimSuffix(first.DisplayID, "1")+"999", nil, http.StatusNotFound, "NOT_FOUND")
	n.refused(http.MethodGet, "/"+p.ID, nil, http.StatusNotFound, "NOT_FOUND")
	n.refused(http.MethodGet, "/nonsense", nil, http.StatusBadRequest, "BAD_REQUEST")
	other.refused(http.MethodGet, "/"+first.ID, nil, http.StatusNotFound, "NOT_FOUND")
}

// Who may do what: an agent its own suggestion, a coordinator or a person any.
func TestWhoMayChangeANote(t *testing.T) {
	ts := newTestServer(t)
	p, n := ts.newNotesProject()
	note := n.add(map[string]any{"body": "first", "author": "scout"})
	edit := func(more map[string]any) map[string]any {
		body := map[string]any{"version": note.Version, "body": "second"}
		for k, v := range more {
			body[k] = v
		}
		return body
	}
	for _, body := range []map[string]any{edit(nil), edit(map[string]any{"agent_id": "somebody"}), edit(map[string]any{"as_coordinator": false})} {
		if got := n.refused(http.MethodPatch, "/"+note.ID, body, http.StatusForbidden, "COORDINATOR_REQUIRED"); !strings.Contains(got, `"as_coordinator": true`) || !strings.Contains(got, "--coordinator") {
			t.Errorf("the refusal does not say how to state it: %q", got)
		}
	}
	for _, action := range []string{"accept", "pin", "unpin", "restore"} {
		n.refused(http.MethodPost, "/"+note.ID+"/"+action, map[string]any{"agent_id": "scout"}, http.StatusForbidden, "COORDINATOR_REQUIRED")
	}

	// The agent's own, while nobody has reviewed it.
	note = n.note(http.MethodPatch, "/"+note.ID, edit(map[string]any{"agent_id": "scout"}))
	if note.Body != "second" || note.Status != "unreviewed" || note.Version != 2 || note.UpdatedBy != "scout" || note.Title != "first" {
		t.Errorf("after its author's edit: %+v", note)
	}
	// The coordinator's edit accepts it, and then it is not the agent's any more.
	note = n.note(http.MethodPatch, "/"+note.ID, edit(map[string]any{"agent_id": "lead", "as_coordinator": true, "title": "", "type": "plan"}))
	if note.Status != "accepted" || note.Version != 3 || note.UpdatedBy != "lead" || note.Author != "scout" || note.Title != "second" ||
		note.ReviewOn != note.CreatedAt.UTC().AddDate(0, 0, 14).Format(time.DateOnly) {
		t.Errorf("after the coordinator's edit: %+v", note)
	}
	n.refused(http.MethodPatch, "/"+note.ID, edit(map[string]any{"agent_id": "scout"}), http.StatusForbidden, "COORDINATOR_REQUIRED")

	// The web UI, with nobody signed in, needs no claim.
	web := notes{t, func(method, path string, body any) *apiResponse {
		return ts.doWithHeaders(method, memoriesPath(p)+path, "", body, ts.browserHeaders())
	}}
	second := n.add(map[string]any{"body": "another"})
	if got := web.note(http.MethodPost, "/"+second.ID+"/accept", map[string]any{}); got.Status != "accepted" {
		t.Errorf("accepted in the web UI: %+v", got)
	}
	// Accepting again changes nothing.
	if got := n.act(second.ID, "accept"); got.Version != 2 {
		t.Errorf("accepted twice: %+v", got)
	}

	for _, c := range []struct {
		body map[string]any
		say  string
	}{
		{map[string]any{"body": "x", "as_coordinator": true}, "version: is required"},
		{map[string]any{"version": 3, "as_coordinator": true}, "title, body, type or review_on"},
		{edit(map[string]any{"as_coordinator": true, "body": " "}), "body is required"},
		{edit(map[string]any{"as_coordinator": true, "title": strings.Repeat("x", 121)}), "title: must be 120"},
		{edit(map[string]any{"as_coordinator": true, "review_on": "soon"}), "review_on: expected"},
		{edit(map[string]any{"agent_id": strings.Repeat("x", 256)}), "agent_id"},
	} {
		if got := n.refused(http.MethodPatch, "/"+note.ID, c.body, http.StatusBadRequest, "BAD_REQUEST"); !strings.Contains(got, c.say) {
			t.Errorf("refused with %q, want %q", got, c.say)
		}
	}
	n.refused(http.MethodPost, "/"+note.ID+"/accept", map[string]any{"agent_id": strings.Repeat("x", 256)}, http.StatusBadRequest, "BAD_REQUEST")
	n.refused(http.MethodPost, "/"+p.ID+"/accept", map[string]any{"as_coordinator": true}, http.StatusNotFound, "NOT_FOUND")
}

// An edit that started from an older version is refused, and of two at once
// one is made.
func TestAStaleEditIsRefused(t *testing.T) {
	ts := newTestServer(t)
	_, n := ts.newNotesProject()
	note := n.add(map[string]any{"body": "first"})
	change := func(version int, body string) map[string]any {
		return map[string]any{"version": version, "body": body, "as_coordinator": true}
	}
	n.note(http.MethodPatch, "/"+note.ID, change(1, "second"))
	if got := n.refused(http.MethodPatch, "/"+note.ID, change(1, "lost"), http.StatusConflict, "NOTE_CHANGED"); !strings.Contains(got, "version 2") {
		t.Errorf("message %q", got)
	}
	n.refused(http.MethodPost, "/"+note.ID+"/accept", map[string]any{"version": 1, "as_coordinator": true}, http.StatusConflict, "NOTE_CHANGED")

	var wg sync.WaitGroup
	statuses := make([]int, 6)
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = n.send(http.MethodPatch, "/"+note.ID, change(2, fmt.Sprint("racer ", i))).Status
		}()
	}
	wg.Wait()
	sort.Ints(statuses)
	if statuses[0] != http.StatusOK || statuses[1] != http.StatusConflict {
		t.Errorf("edits at once answered %v, want one 200", statuses)
	}
	if got := n.note(http.MethodGet, "/"+note.ID, nil); got.Version != 3 {
		t.Errorf("the note is at version %d, want 3", got.Version)
	}
}

// Only an accepted note is pinned, and ten of them, also when two are pinned
// at once.
func TestPins(t *testing.T) {
	ts := newTestServer(t)
	_, n := ts.newNotesProject()
	var ids []string
	for i := range 12 {
		ids = append(ids, n.add(map[string]any{"body": fmt.Sprint("note ", i)}).ID)
	}
	n.refused(http.MethodPost, "/"+ids[0]+"/pin", map[string]any{"as_coordinator": true}, http.StatusConflict, "NOTE_NOT_ACCEPTED")
	for _, id := range ids {
		n.act(id, "accept")
	}
	for _, id := range ids[:9] {
		if got := n.act(id, "pin"); !got.Pinned {
			t.Errorf("not pinned: %+v", got)
		}
	}
	n.act(ids[0], "pin") // again: no change
	var wg sync.WaitGroup
	for _, id := range ids[9:] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n.send(http.MethodPost, "/"+id+"/pin", map[string]any{"as_coordinator": true})
		}()
	}
	wg.Wait()
	var counts map[string]int
	n.send(http.MethodGet, "/counts", nil).expectStatus(t, http.StatusOK).decodeData(t, &counts)
	if counts["pinned"] != 10 {
		t.Errorf("%d pinned, want 10", counts["pinned"])
	}
	n.act(ids[0], "unpin")
	n.act(ids[0], "unpin")
	n.act(ids[0], "pin")
	n.refused(http.MethodPost, "/"+ids[11]+"/pin", map[string]any{"as_coordinator": true, "version": 99}, http.StatusConflict, "NOTE_CHANGED")
	last := ""
	for _, id := range ids {
		if !n.note(http.MethodGet, "/"+id, nil).Pinned {
			last = id
		}
	}
	if got := n.refused(http.MethodPost, "/"+last+"/pin", map[string]any{"as_coordinator": true}, http.StatusConflict, "PIN_LIMIT_REACHED"); !strings.Contains(got, "10") {
		t.Errorf("message %q", got)
	}
	// Removing a pinned note makes room, and it comes back accepted and not pinned.
	n.send(http.MethodDelete, "/"+ids[1], nil).expectStatus(t, http.StatusNoContent)
	n.act(last, "pin")
	if got := n.act(ids[1], "restore"); got.Pinned || got.Status != "accepted" {
		t.Errorf("restored: %+v", got)
	}
}

// Anybody who may write removes a note, which leaves every place notes are
// read; restoring it is the coordinator's.
func TestRemoveAndRestoreANote(t *testing.T) {
	ts := newTestServer(t)
	p, n := ts.newNotesProject()
	note := n.add(map[string]any{"body": "walrus", "author": "scout"})
	n.refused(http.MethodDelete, "/"+note.ID+"?reason=bored", nil, http.StatusBadRequest, "BAD_REQUEST")
	n.refused(http.MethodDelete, "/"+note.ID+"?agent_id="+strings.Repeat("x", 256), nil, http.StatusBadRequest, "BAD_REQUEST")
	n.send(http.MethodDelete, "/"+note.DisplayID+"?reason=out_of_date&agent_id=sweeper", nil).expectStatus(t, http.StatusNoContent)

	gone := n.note(http.MethodGet, "/"+note.ID, nil)
	if gone.Status != "removed" || gone.RemovalReason != "out_of_date" || gone.UpdatedBy != "sweeper" {
		t.Errorf("removed: %+v", gone)
	}
	ignite := ts.do(http.MethodGet, "/api/v1/projects/"+p.Slug+"/ignite", p.APIKey, nil)
	found, _ := ts.mcp(p.APIKey).try(t, "hadron_find", map[string]any{"in": "notes", "text": "walrus"})
	brief, _ := ts.mcp(p.APIKey).try(t, "hadron_brief", nil)
	for place, text := range map[string]string{"ignite": string(ignite.Body), "find": strings.ReplaceAll(found, `"walrus"`, ""), "brief": brief} {
		if strings.Contains(text, "walrus") {
			t.Errorf("%s has the removed note: %s", place, text)
		}
	}
	n.expectList("", "")
	n.expectList("?status=removed", "1")

	n.refused(http.MethodDelete, "/"+note.ID, nil, http.StatusNotFound, "NOT_FOUND")
	n.refused(http.MethodPatch, "/"+note.ID, map[string]any{"version": 2, "body": "x", "as_coordinator": true}, http.StatusConflict, "DELETED")
	for _, action := range []string{"accept", "pin", "unpin"} {
		n.refused(http.MethodPost, "/"+note.ID+"/"+action, map[string]any{"as_coordinator": true}, http.StatusConflict, "DELETED")
	}
	if got := n.act(note.ID, "restore"); got.Status != "unreviewed" || got.RemovalReason != "" || got.Version != 3 || got.Author != "scout" {
		t.Errorf("restored: %+v", got)
	}
	if got := n.act(note.ID, "restore"); got.Version != 3 {
		t.Errorf("restored twice: %+v", got)
	}
}

// The history has every version, who made it, and what they claimed.
func TestNoteHistory(t *testing.T) {
	ts := newTestServer(t)
	p, n := ts.newNotesProject()
	note := n.add(map[string]any{"body": "first", "author": "scout"})
	n.note(http.MethodPatch, "/"+note.ID, map[string]any{"version": 1, "body": "second", "title": "T", "agent_id": "scout"})
	n.note(http.MethodPost, "/"+note.ID+"/accept", map[string]any{"as_coordinator": true, "agent_id": "lead"})
	n.act(note.ID, "pin")
	n.act(note.ID, "unpin")
	n.send(http.MethodDelete, "/"+note.ID+"?reason=duplicate", nil).expectStatus(t, http.StatusNoContent)
	n.act(note.ID, "restore")

	var history []struct {
		Version                           int
		Change, Title, Body, Status, Type string
		ChangedBy                         string    `json:"changed_by"`
		ChangedAt                         time.Time `json:"changed_at"`
		AsCoordinator                     bool      `json:"as_coordinator"`
		Pinned                            bool
		RemovalReason                     string `json:"removal_reason"`
	}
	n.send(http.MethodGet, "/"+note.DisplayID+"/history", nil).expectStatus(t, http.StatusOK).decodeData(t, &history)
	var got []string
	for i, v := range history {
		got = append(got, fmt.Sprintf("%d %s by %s %t: %s/%s %s %t%s", v.Version, v.Change, v.ChangedBy, v.AsCoordinator, v.Title, v.Body, v.Status, v.Pinned, v.RemovalReason))
		if i > 0 && v.ChangedAt.After(history[i-1].ChangedAt) {
			t.Errorf("version %d is later than the one after it", v.Version)
		}
	}
	want := `7 restored by default true: T/second accepted false
6 removed by default false: T/second removed falseduplicate
5 unpinned by default true: T/second accepted false
4 pinned by default true: T/second accepted true
3 accepted by lead true: T/second accepted false
2 edited by scout false: T/second unreviewed false
1 created by scout false: first/first unreviewed false`
	if strings.Join(got, "\n") != want {
		t.Errorf("history:\n%s\nwant:\n%s", strings.Join(got, "\n"), want)
	}
	if !history[len(history)-1].ChangedAt.Equal(note.CreatedAt) {
		t.Error("the first version is not as old as the note")
	}
	n.refused(http.MethodGet, "/"+p.ID+"/history", nil, http.StatusNotFound, "NOT_FOUND")
}

// Whether a note is out of date is worked out when it is read.
func TestOutOfDateNotes(t *testing.T) {
	ts := newTestServer(t)
	_, n := ts.newNotesProject()
	day := func(days int) string { return time.Now().UTC().AddDate(0, 0, days).Format(time.DateOnly) }
	late := n.add(map[string]any{"body": "late", "review_on": day(-2)})
	n.add(map[string]any{"body": "in time", "review_on": day(2)})
	n.add(map[string]any{"body": "no date"})
	removed := n.add(map[string]any{"body": "late and gone", "review_on": day(-2)})
	n.send(http.MethodDelete, "/"+removed.ID, nil).expectStatus(t, http.StatusNoContent)
	n.act(n.add(map[string]any{"body": "accepted"}).ID, "accept")
	if !late.OutOfDate {
		t.Errorf("not out of date: %+v", late)
	}
	n.expectList("?out_of_date=true", "1")
	n.expectList("?out_of_date=false", "5 3 2")
	n.expectList("?out_of_date=true&status=removed", "4")
	n.expectList("?out_of_date=true&status=accepted", "")
	n.expectList("?status=accepted", "5")
	n.expectList("?status=unreviewed", "3 2 1")
	n.expectList("?limit=2&page=2", "2 1")
	n.refused(http.MethodGet, "?status=lost", nil, http.StatusBadRequest, "BAD_REQUEST")
	n.refused(http.MethodGet, "?out_of_date=maybe", nil, http.StatusBadRequest, "BAD_REQUEST")

	if got := string(n.send(http.MethodGet, "/counts", nil).expectStatus(t, http.StatusOK).Body); !strings.Contains(got, `{"unreviewed":3,"accepted":1,"removed":1,"pinned":0,"out_of_date":1}`) {
		t.Errorf("counts: %s", got)
	}
	// An empty date takes it away.
	if got := n.note(http.MethodPatch, "/"+late.ID, map[string]any{"version": 1, "review_on": "", "as_coordinator": true}); got.ReviewOn != "" || got.OutOfDate {
		t.Errorf("without its date: %+v", got)
	}
}

// Hadron's keys do not get into a note's text, nor stay in the history of a
// memory that had one.
func TestNotesHoldNoKeys(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	n := ts.notesWith(p, p.APIKey)
	old := n.add(map[string]any{"body": "old key " + p.APIKey})
	ts.setNotes(p, true)
	note := n.add(map[string]any{"body": "key " + p.APIKey, "title": "T " + p.APIKey})
	n.note(http.MethodPatch, "/"+note.ID, map[string]any{"version": 1, "title": "again " + p.APIKey, "body": "again " + p.APIKey, "as_coordinator": true})
	n.act(old.ID, "accept")
	if tables := holding(t, testPool, p.APIKey); len(tables) != 0 {
		t.Errorf("the key is in %v", tables)
	}
	if got := n.note(http.MethodGet, "/"+note.ID, nil); !strings.Contains(got.Body, "(removed)") || !strings.Contains(got.Title, "(removed)") {
		t.Errorf("stored as %+v", got)
	}
}

// Switching the setting off and on again loses nothing.
func TestSwitchingNotesOffLosesNothing(t *testing.T) {
	ts := newTestServer(t)
	p, n := ts.newNotesProject()
	note := n.add(map[string]any{"body": "b", "title": "T", "type": "warning"})
	n.act(note.ID, "accept")
	before := string(n.send(http.MethodGet, "/"+note.ID, nil).Body)
	ts.setNotes(p, false)
	if got := string(n.send(http.MethodGet, "", nil).Body); strings.Contains(got, "display_id") || !strings.Contains(got, note.ID) {
		t.Errorf("with the setting off: %s", got)
	}
	n.add(map[string]any{"body": "made meanwhile"})
	ts.setNotes(p, true)
	data := func(raw string) string { return raw[strings.Index(raw, `"data"`):strings.Index(raw, `"meta"`)] }
	if got := string(n.send(http.MethodGet, "/"+note.ID, nil).Body); data(got) != data(before) {
		t.Errorf("came back as %s, want %s", got, before)
	}
	n.expectList("", "2 1")
}

// Erasing is the owner's, and leaves the text nowhere in the database.
func TestEraseANote(t *testing.T) {
	ts := newTestServer(t)
	p, n := ts.newNotesProject()
	marker := unique("zebra")
	note := n.add(map[string]any{"body": marker + " one", "title": marker + " title"})
	n.note(http.MethodPatch, "/"+note.ID, map[string]any{"version": 1, "body": marker + " two", "as_coordinator": true})
	kept := n.add(map[string]any{"body": "stays"})
	if tables := strings.Join(holding(t, testPool, marker), " "); tables != "project_memories project_memory_versions" {
		t.Fatalf("the text is in %q before it is erased", tables)
	}
	expectOwnerKeyRequired(t, n.send(http.MethodPost, "/"+note.ID+"/erase", nil))
	expectOwnerKeyRequired(t, ts.doWithHeaders(http.MethodPost, memoriesPath(p)+"/"+note.ID+"/erase", "", nil, ts.browserHeaders()))

	owner := ts.notesWith(p, ts.newOwnerKey(p, "owner"))
	n.send(http.MethodDelete, "/"+note.ID, nil).expectStatus(t, http.StatusNoContent)
	owner.send(http.MethodPost, "/"+note.DisplayID+"/erase", nil).expectStatus(t, http.StatusNoContent)
	if tables := holding(t, testPool, marker); len(tables) != 0 {
		t.Errorf("the erased text is still in %v", tables)
	}
	owner.refused(http.MethodPost, "/"+note.ID+"/erase", nil, http.StatusNotFound, "NOT_FOUND")
	owner.refused(http.MethodPost, "/nonsense/erase", nil, http.StatusBadRequest, "BAD_REQUEST")
	n.expectList("", "2")
	// Its number is not given out again, nor is the newest one's.
	owner.send(http.MethodPost, "/"+kept.ID+"/erase", nil).expectStatus(t, http.StatusNoContent)
	if got := n.add(map[string]any{"body": "next"}); !strings.HasSuffix(got.DisplayID, "-N3") {
		t.Errorf("the next note is %s, want N3", got.DisplayID)
	}
}

// Who is who when people sign in: a read-only key and a Viewer change nothing
// whatever they claim, a Contributor needs no claim, an agent's key does, and
// only a Project Admin erases.
func TestNotesWherePeopleSignIn(t *testing.T) {
	for _, mode := range []signin.Mode{signin.ModeOptional, signin.ModeRequired} {
		t.Run(string(mode), func(t *testing.T) {
			s := newSignInServerIn(t, mode)
			p := s.newProject()
			admin, adminIs := s.member(p, "admin")
			admin.send(http.MethodPatch, "/api/v1/projects/"+p.Slug, map[string]any{"settings": map[string]any{"coordinator_notes": true}}, nil).
				expectStatus(t, http.StatusOK)
			agent := s.notesWith(p, p.APIKey)
			note := agent.add(map[string]any{"body": "b", "author": "scout"})

			contributor, who := s.member(p, "contributor")
			viewer, _ := s.member(p, "viewer")
			stranger, _ := s.member(p, "")
			var readOnly struct {
				Secret string `json:"api_key"`
			}
			admin.makeKey(p, map[string]any{"name": "reader", "access": "viewer"}).expectStatus(t, http.StatusCreated).decodeData(t, &readOnly)
			if readOnly.Secret == "" {
				t.Fatal("no read-only key")
			}
			claim := map[string]any{"as_coordinator": true}
			changes := []struct{ method, path string }{
				{"POST", ""}, {"PATCH", "/" + note.ID}, {"DELETE", "/" + note.ID}, {"POST", "/" + note.ID + "/accept"}, {"POST", "/" + note.ID + "/pin"},
				{"POST", "/" + note.ID + "/unpin"}, {"POST", "/" + note.ID + "/restore"}, {"POST", "/" + note.ID + "/erase"},
			}
			reads := []string{"", "/counts", "/" + note.ID, "/" + note.ID + "/history"}
			for name, caller := range map[string]notes{"a read-only key": s.notesWith(p, readOnly.Secret), "a viewer": viewer.notes(p), "a stranger": stranger.notes(p)} {
				for _, c := range changes {
					if resp := caller.send(c.method, c.path, claim); resp.Status != http.StatusForbidden && (name != "a stranger" || resp.Status != http.StatusNotFound) {
						t.Errorf("%s: %s %s: %d %s", name, c.method, c.path, resp.Status, resp.Body)
					}
				}
				for _, path := range reads {
					if resp := caller.send(http.MethodGet, path, nil); (resp.Status == http.StatusOK) != (name != "a stranger") {
						t.Errorf("%s: GET %s: %d %s", name, path, resp.Status, resp.Body)
					}
				}
			}
			// Without a session or a key: nothing where sign-in is required.
			if mode == signin.ModeRequired {
				for _, c := range changes {
					s.doWithHeaders(c.method, memoriesPath(p)+c.path, "", claim, s.browserHeaders()).expectStatus(t, http.StatusUnauthorized)
				}
				for _, path := range reads {
					s.do(http.MethodGet, memoriesPath(p)+path, "", nil).expectStatus(t, http.StatusUnauthorized)
				}
			}

			agent.refused("POST", "/"+note.ID+"/accept", map[string]any{}, http.StatusForbidden, "COORDINATOR_REQUIRED")
			mine := contributor.personalKey(p, nil)
			personal := s.notesWith(p, mine.Secret)
			personal.refused("POST", "/"+note.ID+"/accept", map[string]any{}, http.StatusForbidden, "COORDINATOR_REQUIRED")
			// Somebody else's agent by the same name is not the author.
			personal.refused("PATCH", "/"+note.ID, map[string]any{"version": 1, "body": "x", "agent_id": "scout"}, http.StatusForbidden, "COORDINATOR_REQUIRED")
			own := personal.add(map[string]any{"body": "own", "author": "scout"})
			if got := personal.note("PATCH", "/"+own.ID, map[string]any{"version": 1, "body": "own 2", "agent_id": "scout"}); got.Status != "unreviewed" {
				t.Errorf("a personal key's own note: %+v", got)
			}
			if got := contributor.notes(p).note("POST", "/"+note.ID+"/accept", map[string]any{}); got.Status != "accepted" || got.UpdatedBy != who.Name {
				t.Errorf("accepted by a contributor: %+v", got)
			}

			// Erasing: an owner key counts only where sign-in is not required.
			first := agent.add(map[string]any{"body": "to erase"})
			for name, caller := range map[string]notes{"an agent's key": agent, "a personal key": personal, "a contributor": contributor.notes(p)} {
				if resp := caller.send("POST", "/"+first.ID+"/erase", nil); resp.Status != http.StatusForbidden {
					t.Errorf("%s erases: %d %s", name, resp.Status, resp.Body)
				}
			}
			owner := s.notesWith(p, s.newOwnerKey(p, "owner"))
			if mode == signin.ModeRequired {
				owner.refused("POST", "/"+first.ID+"/erase", nil, http.StatusForbidden, "SIGN_IN_REQUIRED")
			} else {
				owner.send("POST", "/"+first.ID+"/erase", nil).expectStatus(t, http.StatusNoContent)
				expectOwnerKeyRequired(t, s.doWithHeaders("POST", memoriesPath(p)+"/"+note.ID+"/erase", "", nil, s.browserHeaders()))
			}
			marker := unique("quagga")
			secret := agent.add(map[string]any{"body": marker})
			admin.notes(p).send("POST", "/"+secret.DisplayID+"/erase", nil).expectStatus(t, http.StatusNoContent)
			if tables := holding(t, testPool, marker); len(tables) != 0 {
				t.Errorf("the erased text is in %v", tables)
			}
			// The audit log has which note it was, and who erased it.
			var erased []auditEntry
			for _, e := range admin.auditLog(projectAudit(p), "") {
				if e.Action == "note_erased" {
					erased = append(erased, e)
				}
			}
			if len(erased) != 1 || erased[0].UserID != adminIs.ID || fmt.Sprint(erased[0].Detail) != fmt.Sprint(map[string]any{"note": secret.DisplayID, "note_id": secret.ID}) {
				t.Errorf("the audit log has %+v", erased)
			}
		})
	}
}
