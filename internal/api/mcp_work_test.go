package api_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// taken is the reference a hadron_take result starts with.
var taken = regexp.MustCompile(`^[A-Z][A-Z0-9]+-[0-9]+`)

// ac-1 of HDN-115: calls that arrive together never take the same task, and
// none of them fails while there are tasks left.
func TestMCPTakeConcurrently(t *testing.T) {
	f := newLaneFixture(t)
	const agents, tasks = 12, 8
	for i := range tasks {
		f.ticket(t, fmt.Sprintf("Task %d", i), map[string]any{"status": "ready"})
	}
	c := f.ts.mcp(f.project.APIKey)
	results := make([]string, agents)
	refused := make([]bool, agents)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range agents {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i], refused[i] = c.try(t, "hadron_take", map[string]any{"agent": fmt.Sprintf("agent-%d", i)})
		}()
	}
	close(start)
	wg.Wait()

	seen := map[string]int{}
	none := 0
	for i, text := range results {
		if refused[i] {
			none++
			mustContain(t, text, "nothing is ready to take")
			continue
		}
		ref := taken.FindString(text)
		if other, twice := seen[ref]; twice || ref == "" {
			t.Fatalf("agents %d and %d both took %q", other, i, ref)
		}
		seen[ref] = i
		mustContain(t, text, "in_progress", fmt.Sprintf("held by agent-%d", i))
	}
	if len(seen) != tasks || none != agents-tasks {
		t.Fatalf("%d tasks taken, %d refused; want %d and %d", len(seen), none, tasks, agents-tasks)
	}
}

// Calls that name the same task: one gets it, the others are told who has it.
func TestMCPTakeNamedConcurrently(t *testing.T) {
	f := newLaneFixture(t)
	task := f.ticket(t, "Wanted", map[string]any{"status": "ready"}).DisplayID
	c := f.ts.mcp(f.project.APIKey)
	results := make([]string, 6)
	refused := make([]bool, len(results))
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], refused[i] = c.try(t, "hadron_take", map[string]any{"task": task, "agent": fmt.Sprintf("agent-%d", i)})
		}()
	}
	wg.Wait()
	won := 0
	for i := range results {
		if !refused[i] {
			won++
			continue
		}
		mustContain(t, results[i], "claimed by")
	}
	if won != 1 {
		t.Fatalf("%d calls took %s: %q", won, task, results)
	}
}

func TestMCPTake(t *testing.T) {
	r := newResumeLane(t)
	f := r.laneFixture
	spec := f.ts.newNamedSpec(f.project, "The plan")
	f.do(http.MethodPatch, "/tickets/"+r.ready.DisplayID, map[string]any{
		"spec_id": spec.DisplayID, "description": "Do it well.",
		"acceptance_criteria": []map[string]any{{"id": "ac-1", "description": "It works"}},
	}).expectStatus(t, http.StatusOK)
	f.ts.ask(f.project, map[string]any{"key": "Q-1", "question": "Red or blue?", "ticket_id": r.ready.DisplayID, "options": []string{"red", "blue"}})
	c := f.ts.mcp(f.project.APIKey)

	t.Run("one named, with all that bears on it", func(t *testing.T) {
		text := c.call(t, "hadron_take", map[string]any{"task": strings.ToLower(r.ready.DisplayID)})
		mustContain(t, text, r.ready.DisplayID+" Work to start", "in_progress", "stage", "wave "+r.second.DisplayID+" #3", "held by itest-client",
			"spec "+spec.DisplayID+" The plan", "Do it well.", "ac-1 It works", "Q-1 [open", "Red or blue?", "blocks "+r.blocked.DisplayID)
		var stored struct {
			AssignedTo    string `json:"assigned_to"`
			AgentProvider string `json:"agent_provider"`
			Attempts      int    `json:"attempts"`
		}
		f.do(http.MethodGet, "/tickets/"+r.ready.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &stored)
		if stored.AssignedTo != "itest-client" || stored.AgentProvider != "itest-client" || stored.Attempts != 1 {
			t.Fatalf("stored: %+v", stored)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		c.refuse(t, "hadron_take", map[string]any{"task": r.ready.DisplayID}, "already claimed by itest-client")
		c.refuse(t, "hadron_take", map[string]any{"task": r.blocked.DisplayID}, "blocked", r.ready.DisplayID+" (in_progress)")
		// Neither ready nor unblocked: the answer says both.
		waiting := f.ticket(t, "Not yet ready", nil).DisplayID
		f.do(http.MethodPost, "/tickets/"+waiting+"/dependencies", map[string]any{"blocked_by": []string{r.ready.DisplayID}}).expectStatus(t, http.StatusOK)
		c.refuse(t, "hadron_take", map[string]any{"task": waiting}, "ready", "current: backlog", "also blocked by", r.ready.DisplayID)
		c.refuse(t, "hadron_take", map[string]any{"task": r.deployed.DisplayID}, "current: done")
		c.refuse(t, "hadron_take", map[string]any{"task": f.code + "-9999"}, "no record", "9999")
		c.refuse(t, "hadron_take", map[string]any{"task": spec.DisplayID}, "is a spec, not a task")
		c.refuse(t, "hadron_take", map[string]any{"task": r.ready.DisplayID, "agent": strings.Repeat("a", 300)}, "agent:")
		c.refuse(t, "hadron_take", map[string]any{"ticket": r.ready.DisplayID}, "ticket", "task")
	})
	t.Run("the next one, in the order they are offered", func(t *testing.T) {
		mustContain(t, c.call(t, "hadron_take", nil), r.outside.DisplayID+" Work outside the lane")
	})
	t.Run("nothing left", func(t *testing.T) {
		c.call(t, "hadron_take", nil) // the gate ticket
		c.refuse(t, "hadron_take", nil, "nothing is ready to take: 1 ready ticket waits")
	})
}

func TestMCPBrief(t *testing.T) {
	ts := newTestServer(t)
	empty := ts.newProject()
	mustContain(t, ts.mcp(empty.APIKey).call(t, "hadron_brief", nil), "You are itest-client.", "Nothing is ready to take.")

	r := newResumeLane(t)
	f := r.laneFixture
	c := f.ts.mcp(f.project.APIKey)
	for i := range 9 {
		c.call(t, "hadron_remember", map[string]any{"note": fmt.Sprintf("Convention %d: %s", i, strings.Repeat("always say what you did and why. ", 30))})
	}
	for i := range 30 {
		f.ticket(t, fmt.Sprintf("Filler %d %s", i, strings.Repeat("with a long title ", 8)), map[string]any{"status": "ready", "priority": "low"})
	}
	f.ts.ask(f.project, map[string]any{"key": "Q-1", "question": "Red or blue?", "ticket_id": r.ready.DisplayID})
	c.call(t, "hadron_take", map[string]any{"task": r.outside.DisplayID})
	text := c.call(t, "hadron_brief", nil)
	mustContain(t, text, "Convention 8", "older: hadron_find in notes", r.lane.DisplayID+" [active", r.second.DisplayID, "agents",
		"Open decisions (1)", "Q-1 ["+r.ready.DisplayID+"]", "Yours in progress (1)", r.outside.DisplayID+" [building, ", "Others in progress (1)", r.building.DisplayID,
		"Ready, in the order hadron_take gives them (", "Blocked (1)", r.blocked.DisplayID+" by "+r.ready.DisplayID, "In review: 1")
	mustNotContain(t, text, "Convention 0")
	if n := len(text); n > 800*4 {
		t.Errorf("the brief is %d characters:\n%s", n, text)
	}
	c.refuse(t, "hadron_brief", map[string]any{"project": "x"}, "project")
}

func TestMCPReadTask(t *testing.T) {
	f := newLaneFixture(t)
	c := f.ts.mcp(f.project.APIKey)
	long := strings.Repeat("The description goes on at length. ", 600)
	task := f.ticket(t, "Big", map[string]any{"status": "ready", "description": long + "THE END",
		"acceptance_criteria": []map[string]any{{"id": "ac-1", "description": strings.Repeat("must hold ", 80) + "indeed"}}}).DisplayID
	read := func(part string) string { return c.call(t, "hadron_read", map[string]any{"ref": task, "part": part}) }

	mustContain(t, read(""), task+" Big", "more characters: hadron_read "+task+` part "description"`)
	// The whole description, page by page.
	cursor, pages := "", ""
	for i := 0; ; i++ {
		text := c.call(t, "hadron_read", map[string]any{"ref": task, "part": "description", "cursor": cursor})
		pages += text
		m := regexp.MustCompile(`same call with cursor "([0-9]+)"`).FindStringSubmatch(text)
		if m == nil {
			break
		}
		if cursor = m[1]; i > 20 {
			t.Fatal("the cursor does not advance")
		}
	}
	if strings.Count(pages, "length.") != 600 || !strings.Contains(pages, "THE END") {
		t.Fatalf("%d of 600 sentences", strings.Count(pages, "length."))
	}

	mustContain(t, read("notes"), "has no notes")
	mustContain(t, read("evidence"), "has no evidence")
	mustContain(t, read("runs"), "none")
	c.call(t, "hadron_take", map[string]any{"task": task})
	f.do(http.MethodPost, "/tickets/"+task+"/criteria/ac-1", map[string]any{"passed": true, "notes": "seen on staging"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/tickets/"+task+"/notes", map[string]any{"notes": "Careful with the cache"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/runs", map[string]any{"role": "implementer", "ticket": task, "label": "impl-1"}).expectStatus(t, http.StatusCreated)
	f.do(http.MethodPost, "/tickets/"+task+"/complete", map[string]any{"summary": "Built it", "verification": "Ran it", "commit_sha": "abc1234"}).expectStatus(t, http.StatusOK)
	mustContain(t, read("criteria"), "ac-1 [passed]", "indeed", "seen on staging")
	mustContain(t, read("notes"), "Careful with the cache")
	mustContain(t, read("evidence"), "Built it", "Verified: Ran it", "commit abc1234")
	mustContain(t, read("runs"), "(1)", "R1 [running, implementer", "impl-1")
	mustContain(t, read("log"), "log, newest first (", "completed", "claimed ticket")

	// A log longer than a page, from a cursor that is not a page's start.
	for i := range 45 {
		f.do(http.MethodPost, "/tickets/"+task+"/log", map[string]any{"event_type": "progress", "message": fmt.Sprintf("line-%02d.", i)}).expectStatus(t, http.StatusCreated)
	}
	first := c.call(t, "hadron_read", map[string]any{"ref": task, "part": "log"})
	mustContain(t, first, "line-44.", "line-25.", `cursor "20"`)
	middle := c.call(t, "hadron_read", map[string]any{"ref": task, "part": "log", "cursor": "7"})
	mustContain(t, middle, "line-37.", "line-18.")
	mustNotContain(t, middle, "line-38.", "line-17.")

	c.refuse(t, "hadron_read", map[string]any{"ref": task, "part": "colour"}, `no part "colour"`, "description, criteria, notes, evidence, log, runs")
	c.refuse(t, "hadron_read", map[string]any{"ref": task, "cursor": "abc"}, "cursor:")
	c.refuse(t, "hadron_read", map[string]any{"ref": task, "part": "description", "cursor": "9999999"}, "cursor:")
	c.refuse(t, "hadron_read", map[string]any{"ref": "nothing"}, `no record "nothing"`, "HDN-S3")
	c.refuse(t, "hadron_read", nil, "ref")
}

// ac-3 of HDN-115: a spec of about 12,000 tokens answers with its outline,
// and a section when asked.
func TestMCPReadSpec(t *testing.T) {
	f := newLaneFixture(t)
	c := f.ts.mcp(f.project.APIKey)
	var text strings.Builder
	text.WriteString("What this is about.\n")
	for i := range 12 {
		fmt.Fprintf(&text, "\n## Part %d\n\n%s\n\n### Detail %d\n\nThe fine print of %d.\n", i, strings.Repeat("Some words that say what is wanted here. ", 110), i, i)
	}
	var spec struct {
		ID        string `json:"id"`
		DisplayID string `json:"display_id"`
	}
	f.do(http.MethodPost, "/specs", map[string]any{"title": "The big one", "description": text.String(), "goals": []string{"Be done"}, "author": "itest"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &spec)

	outline := c.call(t, "hadron_read", map[string]any{"ref": spec.DisplayID})
	mustContain(t, outline, spec.DisplayID+" The big one", "Outline", "1 Opening", "2 Part 0", "3 Detail 0", "Goals")
	mustNotContain(t, outline, "Some words", "fine print")
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": spec.DisplayID, "part": "5"}), "section 5", "Detail 1", "The fine print of 1.")
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": spec.DisplayID, "part": "Part 3"}), "Some words", "fine print of 3.")
	c.refuse(t, "hadron_read", map[string]any{"ref": spec.DisplayID, "part": "99"}, "sections 1 to")

	small := f.ts.newNamedSpec(f.project, "Small")
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": strings.ToLower(small.DisplayID)}), "Small")
	c.refuse(t, "hadron_read", map[string]any{"ref": f.code + "-S99"}, "no record")
}

func TestMCPReadLane(t *testing.T) {
	r := newResumeLane(t)
	f := r.laneFixture
	c := f.ts.mcp(f.project.APIKey)
	read := func(ref, part string) string {
		return c.call(t, "hadron_read", map[string]any{"ref": ref, "part": part})
	}
	lane, wave := r.lane.DisplayID, r.second.DisplayID
	spec := f.ts.newNamedSpec(f.project, "The lane's plan")
	f.do(http.MethodPatch, "/lanes/"+lane, map[string]any{"spec_id": spec.DisplayID}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/lanes/"+lane+"/next", map[string]any{"next": "Merge the briefing"}).expectStatus(t, http.StatusOK)
	f.ts.ask(f.project, map[string]any{"key": "Lane.Q", "question": "Ship today?", "lane_id": lane, "options": []string{"yes", "no"}})
	f.ts.ask(f.project, map[string]any{"key": "Other.Q", "question": "Elsewhere?", "ticket_id": r.outside.DisplayID})
	gate := f.gate(t, lane, "Owner looks at it")
	f.item(t, gate.DisplayID, map[string]any{"text": "Check the figures", "kind": "check"})
	f.do(http.MethodPost, "/runs", map[string]any{"role": "implementer", "ticket": r.building.DisplayID, "label": "impl-2"}).expectStatus(t, http.StatusCreated)
	f.moveWave(t, wave, "active")
	f.do(http.MethodPost, "/waves/"+r.first.DisplayID+"/deploys", map[string]any{"environment": "staging", "version": "1.2.3"}).expectStatus(t, http.StatusCreated)

	mustContain(t, read(lane, ""), lane+" Phase two", "active", "coordinator coord-1", "1 of 3 agents", "spec "+spec.DisplayID, "Next (now): Merge the briefing",
		"Goal: ", r.first.DisplayID+" [merged]", "2/2 done", wave+" [active]", r.inReview.DisplayID, "PR #56", r.later.DisplayID,
		"Running", "Lane.Q", "Ship today?", "Gate "+gate.DisplayID+" [open, 1 of 1 items open] Owner looks at it")
	mustNotContain(t, read(lane, ""), "Other.Q")
	mustContain(t, read(lane, "goal"), "goal")
	mustContain(t, read(lane, "log"), "[plan_change]", "Reason: plan")
	mustContain(t, read(lane, "runs"), "runs, newest first", "[running, ")
	mustContain(t, read(lane, "deploys"), "deploys, newest first (1)", r.first.DisplayID+" [running, now] 1.2.3, to staging")
	mustContain(t, read(lane, "telemetry"), "tasks:", "plan:", "rework:", "cost:", "agents:")
	c.refuse(t, "hadron_read", map[string]any{"ref": lane, "part": "waves"}, "goal, log, runs, deploys, telemetry")

	mustContain(t, read(strings.ToLower(wave), ""), wave+" [active] Briefing", r.building.DisplayID+" [", "Work being built")
	c.refuse(t, "hadron_read", map[string]any{"ref": wave, "part": "log"}, "no parts")
	mustContain(t, read(gate.DisplayID, ""), "[open, 1 of 1 items open]", "1 [open, check] Check the figures")
	mustContain(t, read(gate.DisplayID, "evidence"), "has no evidence")
	c.refuse(t, "hadron_read", map[string]any{"ref": gate.DisplayID, "part": "items"}, "it has evidence")
	run := regexp.MustCompile(f.code + `-R\d+`).FindString(read(lane, "runs"))
	mustContain(t, read(run, ""), run+" [running")

	mustContain(t, read("Lane.Q", ""), "Lane.Q [open, "+lane, "Ship today?", "option 1: yes")
	f.do(http.MethodPost, "/decisions/Lane.Q/answer", map[string]any{"chosen": "yes", "decided_by": "the owner", "note": "after lunch"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/decisions/Lane.Q/answer", map[string]any{"chosen": "no", "decided_by": "the owner", "supersede": true})
	mustContain(t, read("Lane.Q", ""), "Answer by the owner (now): no", "before: Ship today? -> yes")
	c.refuse(t, "hadron_read", map[string]any{"ref": "Lane.Q", "part": "history"}, "a decision has no parts")
}
