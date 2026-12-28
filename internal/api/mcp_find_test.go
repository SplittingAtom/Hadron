package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tiktoken-go/tokenizer"
)

// tokensIn counts the tokens of a text as the targets do.
func tokensIn(t *testing.T, text string) int {
	t.Helper()
	codec, err := tokenizer.Get(tokenizer.O200kBase)
	if err != nil {
		t.Fatal(err)
	}
	n, err := codec.Count(text)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// ac-1 of HDN-117: with no filter, a project of 300 tasks answers 20 lines
// and a cursor, under the cap.
func TestMCPFindInALargeProject(t *testing.T) {
	f := newLaneFixture(t)
	if _, err := testPool.Exec(t.Context(), `
		INSERT INTO tickets (project_id, display_id, title, description, ticket_type, priority, status, created_at)
		SELECT p.id, p.code || '-' || (1000 + n), repeat('A fairly long title of a task ', 4) || n, repeat('words ', 400), 'feature', 'medium', 'backlog', now() + n * interval '1 second'
		  FROM projects p, generate_series(1, 300) n WHERE p.slug = $1`, f.project.Slug); err != nil {
		t.Fatal(err)
	}
	c := f.ts.mcp(f.project.APIKey)
	text := c.call(t, "hadron_find", nil)
	lines := strings.Split(text, "\n")
	if len(lines) != 22 || lines[0] != "Tasks (300)" || lines[21] != `(280 more: same call with cursor "20")` {
		t.Fatalf("%d lines:\n%s", len(lines), text)
	}
	if n := tokensIn(t, text); n > 2000 {
		t.Fatalf("%d tokens", n)
	}
	mustContain(t, lines[1], f.code+"-1300 [backlog, medium, feature]")
	mustContain(t, c.call(t, "hadron_find", map[string]any{"cursor": "20"}), f.code+"-1280 ", `cursor "40"`)
	last := c.call(t, "hadron_find", map[string]any{"cursor": "290"})
	mustContain(t, last, f.code+"-1001 ")
	mustNotContain(t, last, "cursor")
}

func TestMCPFindTasks(t *testing.T) {
	f := newLaneFixture(t)
	c := f.ts.mcp(f.project.APIKey)
	var spec referenced
	f.do(http.MethodPost, "/specs", map[string]any{"title": "Caching", "description": "x", "author": "a"}).expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	lane := laneWithGoal(t, f, "Cache lane", "Faster reads")
	evict := f.ticket(t, "Cache eviction drops live entries", map[string]any{"ticket_type": "bug", "priority": "high", "labels": []string{"cache", "mcp"}, "spec_id": spec.ID}).DisplayID
	other := f.ticket(t, "Write the user guide", map[string]any{"description": "Mentions the cache eviction once, in passing", "labels": []string{"docs"}}).DisplayID
	planned := f.ticket(t, "Warm the cache", nil).DisplayID
	wave := f.wave(t, lane.DisplayID, "First")
	f.setTickets(t, wave.DisplayID, "The plan", planned)
	mine := f.takenTask(t, "Being built")

	find := func(args map[string]any) string { return c.call(t, "hadron_find", args) }
	text := find(map[string]any{"text": "cache eviction"})
	if a, b := strings.Index(text, evict+" "), strings.Index(text, other+" "); a < 0 || b < 0 || a > b {
		t.Fatalf("the better match is not first:\n%s", text)
	}
	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"text and filters": {map[string]any{"text": "cache", "labels": []string{"cache", "mcp"}, "type": "bug", "priority": "high"}, evict},
		"a spec":           {map[string]any{"under": spec.DisplayID}, evict},
		"a lane":           {map[string]any{"under": lane.DisplayID}, planned},
		"a lane's name":    {map[string]any{"under": "cache LANE"}, planned},
		"a spec's name":    {map[string]any{"under": "Caching"}, evict},
		"a wave":           {map[string]any{"under": wave.DisplayID}, planned},
		"a status":         {map[string]any{"status": []string{"in_progress"}}, mine},
		"an assignee":      {map[string]any{"assignee": "itest-client"}, mine},
	} {
		text := find(tc.args)
		if !strings.HasPrefix(text, "Tasks (1)\n"+tc.want+" ") {
			t.Errorf("%s: %s", name, text)
		}
	}
	mustContain(t, find(map[string]any{"status": []string{"open"}}), "Tasks (4)")
	f.do(http.MethodPost, "/tickets/"+other+"/transition", map[string]any{"status": "cancelled", "reason": "x"}).expectStatus(t, http.StatusOK)
	mustContain(t, find(map[string]any{"status": []string{"open"}}), "Tasks (3)")
	mustContain(t, find(map[string]any{"status": []string{"cancelled", "in_progress"}}), "Tasks (2)")
	if text := find(map[string]any{"text": "zzzz qqqq"}); text != "Tasks: none. Try fewer or other words." {
		t.Errorf("nothing found reads %q", text)
	}
	c.refuse(t, "hadron_find", map[string]any{"status": []string{"finished"}}, `"finished" is not one`, "in_review", "or open")
	c.refuse(t, "hadron_find", map[string]any{"under": f.code + "-L9"}, "under: no record")
	c.refuse(t, "hadron_find", map[string]any{"under": "lane"}, "under: no record", "by that name there is "+lane.DisplayID+` "Cache lane"`)
	f.do(http.MethodPost, "/tickets/"+evict+"/dependencies", map[string]any{"blocked_by": []string{planned}}).expectStatus(t, http.StatusOK)
	mustContain(t, find(map[string]any{"under": spec.DisplayID}), evict+" [backlog, blocked by "+planned+", high, bug]")
	c.refuse(t, "hadron_find", map[string]any{"under": mine}, "under: tasks are listed under a spec, a lane or a wave")
	c.refuse(t, "hadron_find", map[string]any{"in": "people"}, "tasks, decisions, lanes, specs, notes")
	c.refuse(t, "hadron_find", map[string]any{"cursor": "x"}, "cursor")
}

func TestMCPFindOtherKinds(t *testing.T) {
	f := newLaneFixture(t)
	c := f.ts.mcp(f.project.APIKey)
	find := func(args map[string]any) string { return c.call(t, "hadron_find", args) }
	for _, s := range []struct{ title, status string }{{"The cache design", "draft"}, {"Sign-in", "review"}} {
		var spec referenced
		f.do(http.MethodPost, "/specs", map[string]any{"title": s.title, "author": "a", "description": "100% new_words"}).expectStatus(t, http.StatusCreated).decodeData(t, &spec)
		if s.status != "draft" {
			f.do(http.MethodPost, "/specs/"+spec.DisplayID+"/transition", map[string]any{"status": s.status}).expectStatus(t, http.StatusOK)
		}
	}
	f.do(http.MethodPost, "/specs", map[string]any{"title": "Late events", "author": "a", "description": "# Rules\n\nnew_words\n\n## Order\n\nBy time.\n\n## The limit\n\nThe cut-off is 72 hours.\n\n# Storage\n\nA table."}).expectStatus(t, http.StatusCreated)
	first := laneWithGoal(t, f, "Cache lane", "Faster reads").DisplayID
	laneWithGoal(t, f, "Docs lane", "Words")
	task := f.ticket(t, "Decide", nil).DisplayID
	c.call(t, "hadron_decision", map[string]any{"key": "Q-1", "question": "Which cache?", "about": task})
	c.call(t, "hadron_decision", map[string]any{"key": "Q-2", "question": "Which lane?", "about": first, "chosen": "this one", "decided_by": "The owner"})
	c.call(t, "hadron_decision", map[string]any{"key": "Q-3", "question": "Which spec?", "about": f.code + "-S1"})
	for i := range 23 {
		c.call(t, "hadron_remember", map[string]any{"note": fmt.Sprintf("Note %d: the cache holds 100%% of reads\nand a second line", i)})
	}

	for name, tc := range map[string]struct {
		args map[string]any
		want []string
	}{
		"specs":                {map[string]any{"in": "specs"}, []string{"Specs (3)", f.code + "-S1 [draft] The cache design"}},
		"specs by words":       {map[string]any{"in": "specs", "text": "design CACHE"}, []string{"Specs (1)", "-S1 "}},
		"a part of a spec":     {map[string]any{"in": "specs", "text": "cut-off hours"}, []string{"Specs (1)", f.code + "-S3 [draft] Late events, in part 3 The limit"}},
		"specs by status":      {map[string]any{"in": "specs", "status": []string{"review", "approved"}}, []string{"Specs (1)", "-S2 [review] Sign-in"}},
		"open specs":           {map[string]any{"in": "specs", "status": []string{"open"}}, []string{"Specs (3)"}},
		"a % is not a pattern": {map[string]any{"in": "specs", "text": "%zz"}, []string{"Specs: none."}},
		"an _ is not one":      {map[string]any{"in": "specs", "text": "new_words"}, []string{"Specs (3)"}},
		"lanes":                {map[string]any{"in": "lanes", "text": "reads"}, []string{"Lanes (1)", first + " [planned] Cache lane: Faster reads"}},
		"open lanes":           {map[string]any{"in": "lanes", "status": []string{"open"}}, []string{"Lanes (2)"}},
		"closed lanes":         {map[string]any{"in": "lanes", "status": []string{"closed"}}, []string{"Lanes: none."}},
		"decisions":            {map[string]any{"in": "decisions"}, []string{"Decisions (3)", "Q-1 [open, " + task + "] Which cache?", "Q-2 [decided, " + first + "] Which lane? -> this one by The owner"}},
		"open decisions":       {map[string]any{"in": "decisions", "status": []string{"open"}}, []string{"Decisions (2)"}},
		"decisions by words":   {map[string]any{"in": "decisions", "text": "one lane"}, []string{"Decisions (1)", "Q-2"}},
		"decisions on a task":  {map[string]any{"in": "decisions", "under": task}, []string{"Decisions (1)", "Q-1"}},
		"decisions on a spec":  {map[string]any{"in": "decisions", "under": f.code + "-S1"}, []string{"Decisions (1)", "Q-3"}},
		"decisions on a lane":  {map[string]any{"in": "decisions", "under": first}, []string{"Decisions (1)", "Q-2"}},
		"notes":                {map[string]any{"in": "notes"}, []string{"Notes, newest first (23)", "- Note 22: the cache holds 100% of reads\nand a second line (itest-client, now)", `cursor "20"`}},
		"notes by words":       {map[string]any{"in": "notes", "text": "7: 100%"}, []string{"(2)", "Note 17", "Note 7"}},
	} {
		text := find(tc.args)
		for _, want := range tc.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: no %q in\n%s", name, want, text)
			}
		}
	}
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"in": "notes", "status": []string{"open"}}, "status: notes have none"},
		{map[string]any{"in": "lanes", "labels": []string{"x"}}, "filters of tasks, not of lanes"},
		{map[string]any{"in": "specs", "under": task}, "not of specs"},
		{map[string]any{"in": "specs", "status": []string{"done"}}, "draft, review"},
		{map[string]any{"in": "lanes", "status": []string{"done"}}, "at_gate"},
		{map[string]any{"in": "decisions", "status": []string{"done"}}, "open, decided"},
		{map[string]any{"in": "decisions", "status": []string{"open", "decided"}}, "one status at a time"},
	} {
		c.refuse(t, "hadron_find", tc.args, tc.want)
	}
}

// ac-2 and ac-3 of HDN-117: a question asked through MCP is where the web UI
// and the next briefing read it, and an answer is not replaced by accident.
func TestMCPDecision(t *testing.T) {
	f := newLaneFixture(t)
	c := f.ts.mcp(f.project.APIKey)
	task := f.ticket(t, "Needs an answer", nil).DisplayID
	ask := map[string]any{"key": "CR-4", "question": "Which database?", "about": task, "options": []string{"one", "two"}}
	mustContain(t, c.call(t, "hadron_decision", ask), "CR-4 asked about "+task, "hadron_read CR-4")

	listed := func(query string) []struct {
		Key, Status, Chosen string
		AskedBy             string `json:"asked_by"`
		DecidedBy           string `json:"decided_by"`
	} {
		t.Helper()
		var items []struct {
			Key, Status, Chosen string
			AskedBy             string `json:"asked_by"`
			DecidedBy           string `json:"decided_by"`
		}
		f.do(http.MethodGet, "/decisions"+query, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items)
		return items
	}
	if items := listed("?status=open"); len(items) != 1 || items[0].Key != "CR-4" || items[0].AskedBy != "itest-client" {
		t.Fatalf("open decisions over REST: %+v", items)
	}
	mustContain(t, c.call(t, "hadron_brief", nil), "Open decisions (1)", "CR-4 ["+task+"] Which database?")
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": "CR-4"}), "Which database?", "one", "two")

	c.refuse(t, "hadron_decision", ask, "there is a decision CR-4 already", "supersede")
	c.refuse(t, "hadron_decision", map[string]any{"key": "CR-4"}, "send question to ask")
	c.refuse(t, "hadron_decision", map[string]any{"key": "CR-4", "chosen": "two"}, "decided_by")
	c.refuse(t, "hadron_decision", map[string]any{"key": "CR-4", "chosen": "two", "decided_by": "x", "about": task}, "go with a question")
	c.refuse(t, "hadron_decision", map[string]any{"key": "CR-5", "chosen": "two", "decided_by": "x"}, "no decision CR-5")
	c.refuse(t, "hadron_decision", map[string]any{"key": "CR-5", "question": "What?"}, "about: is required")
	c.refuse(t, "hadron_decision", map[string]any{"key": "CR-5", "question": "What?", "about": "CR-4"}, "about: a decision is about")
	c.refuse(t, "hadron_decision", map[string]any{"key": "CR-5", "question": "What?", "about": f.code + "-99"}, "about: no record")
	c.refuse(t, "hadron_decision", map[string]any{"key": "a b", "question": "What?", "about": task}, "key: must start with")

	answer := map[string]any{"key": "cr-4", "chosen": "two", "decided_by": "The owner", "note": "It is smaller"}
	if text := c.call(t, "hadron_decision", answer); text != "CR-4 answered." {
		t.Fatalf("answer %q", text)
	}
	c.refuse(t, "hadron_decision", map[string]any{"key": "CR-4", "chosen": "one", "decided_by": "Another"}, "was answered on", "The owner", `"two"`, "supersede")
	mustContain(t, c.call(t, "hadron_decision", map[string]any{"key": "CR-4", "chosen": "one", "decided_by": "Another", "supersede": true}), "answered anew")
	if items := listed(""); len(items) != 1 || items[0].Chosen != "one" || items[0].DecidedBy != "Another" {
		t.Fatalf("after superseding: %+v", items)
	}
	mustContain(t, c.call(t, "hadron_decision", map[string]any{"key": "CR-4", "question": "Which one, again?", "about": task, "supersede": true}), "CR-4 asked")
	if items := listed("?status=superseded"); len(items) != 2 {
		t.Fatalf("history: %+v", items)
	}
	mustContain(t, c.call(t, "hadron_decision", map[string]any{"key": "CR-6", "question": "Made?", "about": task, "chosen": "yes", "decided_by": "The owner"}), "CR-6 recorded about "+task)
}

func laneWithGoal(t *testing.T, f *laneFixture, name, goal string) laneView {
	t.Helper()
	var lane laneView
	f.do(http.MethodPost, "/lanes", map[string]any{"name": name, "goal": goal}).expectStatus(t, http.StatusCreated).decodeData(t, &lane)
	return lane
}
