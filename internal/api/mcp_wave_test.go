package api_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// planLane makes an active lane through MCP, with one wave for each list.
func planLane(t *testing.T, c *mcpCaller, name string, waves ...[]string) string {
	t.Helper()
	var plan []map[string]any
	for i, tasks := range waves {
		plan = append(plan, map[string]any{"name": fmt.Sprintf("Wave %d", i+1), "tasks": tasks})
	}
	text := c.call(t, "hadron_lane", map[string]any{"name": name, "waves": plan, "status": "active"})
	return regexp.MustCompile(`^\S+`).FindString(text)
}

func (f *laneFixture) readyTasks(t *testing.T, n int) []string {
	t.Helper()
	out := make([]string, n)
	for i := range out {
		out[i] = f.ticket(t, fmt.Sprintf("Task %d", i), map[string]any{"status": "ready"}).DisplayID
	}
	return out
}

func (f *laneFixture) merge(t *testing.T, tasks ...string) {
	t.Helper()
	for i, task := range tasks {
		f.event(t, task, "merged", map[string]any{"pr_number": 50 + i, "commit_sha": "abc1234"})
		f.finish(t, task, false)
	}
}

// ac-1 of HDN-122: every move of a wave, and what each refused one waits for.
func TestMCPWaveMoves(t *testing.T) {
	f := newLaneFixture(t)
	c := f.coordinator(t)
	tasks := f.readyTasks(t, 3)
	lane := planLane(t, c, "Moves", tasks[:1], tasks[1:2], tasks[2:])
	w1, w2, w3 := lane+"-W1", lane+"-W2", lane+"-W3"
	move := func(wave, status string) map[string]any { return map[string]any{"wave": wave, "status": status} }

	c.refuse(t, "hadron_wave", move(w1, "merged"), "from planned a wave can move to active")
	c.refuse(t, "hadron_wave", move(w1, "planned"), "active, merged, deployed, closed, cancelled")
	mustContain(t, c.call(t, "hadron_wave", move(w1, "active")), w1+" [active] Wave 1 0/1 done")
	text := c.refuse(t, "hadron_wave", move(w1, "merged"), tasks[0], "hadron_report", "hadron_lane")
	mustNotContain(t, text, "POST ", "PUT ")
	f.merge(t, tasks[0])
	mustContain(t, c.call(t, "hadron_wave", move(w1, "merged")), "[merged]", "1/1 done")
	c.refuse(t, "hadron_wave", move(w1, "cancelled"), "from merged a wave can move to")
	mustContain(t, c.call(t, "hadron_wave", move(w1, "closed")), "[closed]")
	c.refuse(t, "hadron_wave", move(w1, "active"), "final")

	c.refuse(t, "hadron_wave", move(w2, "cancelled"), "reason")
	mustContain(t, c.call(t, "hadron_wave", map[string]any{"wave": w2, "status": "cancelled", "reason": "Not needed"}), "[cancelled]")
	c.call(t, "hadron_wave", move(w3, "active"))
	c.call(t, "hadron_wave", map[string]any{"wave": w3, "status": "cancelled", "reason": "Not needed either"})
	mustContain(t, f.laneLog(t, lane), "Not needed", "Not needed either", `"actor":"coord-1"`)

	waiting := planLaneOf(t, c, f.readyTasks(t, 1))
	c.refuse(t, "hadron_wave", move(waiting+"-W1", "active"), "is planned", "hadron_lane")

	c.refuse(t, "hadron_wave", map[string]any{"wave": w1}, "nothing to change")
	c.refuse(t, "hadron_wave", move(lane, "active"), "is not a wave")
	c.refuse(t, "hadron_wave", move("Nowhere", "active"), "wave: ")
}

// planLaneOf makes a lane that has not started.
func planLaneOf(t *testing.T, c *mcpCaller, tasks []string) string {
	t.Helper()
	text := c.call(t, "hadron_lane", map[string]any{"name": "Waiting", "waves": []map[string]any{{"tasks": tasks}}})
	return regexp.MustCompile(`^\S+`).FindString(text)
}

// ac-2 of HDN-122: a deploy that succeeded moves the wave, and the other ends
// of a deploy do not.
func TestMCPWaveDeploy(t *testing.T) {
	f := newLaneFixture(t)
	c := f.coordinator(t)
	tasks := f.readyTasks(t, 2)
	lane := planLane(t, c, "Deploys", tasks)
	wave := lane + "-W1"
	deploy := func(fields map[string]any) map[string]any { return map[string]any{"wave": wave, "deploy": fields} }

	c.call(t, "hadron_wave", map[string]any{"wave": wave, "status": "active"})
	c.refuse(t, "hadron_wave", deploy(map[string]any{"environment": "staging"}), "is active", "hadron_wave")
	f.merge(t, tasks...)

	// Merged and on its way in one call.
	mustContain(t, c.call(t, "hadron_wave", map[string]any{"wave": wave, "status": "merged",
		"deploy": map[string]any{"environment": "production", "version": "1.4.0", "commit_sha": "abc1234", "notes": "Slowly"}}),
		wave+" [merged]", "deploy "+wave+" [running, now] 1.4.0, to production, abc1234. Slowly")
	c.refuse(t, "hadron_wave", deploy(map[string]any{"environment": "production"}), "has been running since", "hadron_wave")
	c.refuse(t, "hadron_wave", deploy(map[string]any{"version": "2"}), "environment")
	c.refuse(t, "hadron_wave", deploy(map[string]any{"environment": "x", "checks_passed": 3}), "go with the status that ends a deploy")
	c.refuse(t, "hadron_wave", deploy(map[string]any{"status": "running"}), "succeeded, failed or rolled_back")
	c.refuse(t, "hadron_wave", deploy(map[string]any{"env": "x"}), "environment, version, commit_sha, notes, status")

	mustContain(t, c.call(t, "hadron_wave", deploy(map[string]any{"status": "failed", "notes": "No disk"})), wave+" [merged]", "[failed, ", "No disk")
	c.refuse(t, "hadron_wave", deploy(map[string]any{"status": "succeeded"}), "no running deploy to end; start one first")
	c.call(t, "hadron_wave", deploy(map[string]any{"environment": "production", "version": "1.4.1"}))

	// Deployed and closed in one call; the tasks hold the event.
	mustContain(t, c.call(t, "hadron_wave", deploy(map[string]any{"status": "succeeded", "checks_passed": 7, "checks_failed": 0})),
		wave+" [deployed]", "[succeeded, ", "checks 7 passed 0 failed", "marked deployed: "+tasks[0]+", "+tasks[1])
	if got := f.getLane(t, lane).Waves[0].Status; got != "deployed" {
		t.Errorf("REST reads the wave as %s", got)
	}
	// A deploy that succeeded can still be rolled back, though it has ended.
	mustContain(t, c.call(t, "hadron_wave", deploy(map[string]any{"status": "rolled_back", "environment": "production", "notes": "Too slow"})), "[rolled_back, ", "Too slow")
	c.refuse(t, "hadron_wave", deploy(map[string]any{"status": "rolled_back", "environment": "elsewhere"}), "no running deploy to elsewhere")
	c.call(t, "hadron_wave", deploy(map[string]any{"environment": "production"}))
	mustContain(t, c.call(t, "hadron_wave", map[string]any{"wave": wave, "status": "closed", "deploy": map[string]any{"status": "succeeded"}}), "[closed]", "[succeeded, ")

	// Half a step is not taken: the move is refused, so the deploy is not
	// recorded either.
	other := planLane(t, c, "Half", f.readyTasks(t, 1))
	c.refuse(t, "hadron_wave", map[string]any{"wave": other + "-W1", "status": "active", "deploy": map[string]any{"environment": "x"}}, "is active")
	if got := f.getLane(t, other).Waves[0].Status; got != "planned" {
		t.Errorf("the wave of a refused step is %s", got)
	}
}

// ac-3 of HDN-122: a run over the cap is recorded, and the answer warns.
func TestMCPRun(t *testing.T) {
	f := newLaneFixture(t)
	c := f.coordinator(t)
	tasks := f.readyTasks(t, 4)
	lane := planLane(t, c, "Runs", tasks)
	c.call(t, "hadron_wave", map[string]any{"wave": lane + "-W1", "status": "active"})
	start := func(task string) string {
		text := c.call(t, "hadron_run", map[string]any{"task": task, "role": "implementer", "label": "Builds it", "model": "a-model", "branch": "b", "worktree": "/w"})
		return text
	}
	first := start(tasks[0])
	run := regexp.MustCompile(`^\S+`).FindString(first)
	mustContain(t, first, f.code+"-R", "[running, implementer, ", tasks[0], lane+"-W1", "Builds it", "a-model")
	mustNotContain(t, first, "WARNING", "\n")
	mustNotContain(t, start(tasks[1])+start(tasks[2]), "WARNING")
	mustContain(t, start(tasks[3]), "WARNING", "over agent cap 4/3")
	var runs struct{ Items []map[string]any }
	f.do(http.MethodGet, "/runs?lane="+lane+"&status=running", nil).expectStatus(t, http.StatusOK).decodeData(t, &runs)
	if len(runs.Items) != 4 {
		t.Fatalf("%d runs are recorded, want 4", len(runs.Items))
	}
	mustContain(t, f.laneLog(t, lane), "cap_exceeded")

	mustContain(t, c.call(t, "hadron_run", map[string]any{"run": run, "tokens_in": 120000, "tokens_out": 9000, "dollars": 1.5}), run+" [running", "129k tokens $1.50 estimated")
	mustContain(t, c.call(t, "hadron_run", map[string]any{"run": run, "tokens_in": 200000, "measured": true, "status": "succeeded", "outcome": "All tests pass"}),
		run+" [succeeded", "209k tokens", "All tests pass")
	var ticket struct {
		Cost struct {
			TokensIn int64 `json:"tokens_in"`
		} `json:"cost"`
	}
	f.do(http.MethodGet, "/tickets/"+tasks[0], nil).expectStatus(t, http.StatusOK).decodeData(t, &ticket)
	if ticket.Cost.TokensIn != 200000 {
		t.Errorf("the task's cost has %d tokens in, want the run's 200000", ticket.Cost.TokensIn)
	}
	// Correcting the figures of an ended run is not ending it again.
	mustContain(t, c.call(t, "hadron_run", map[string]any{"run": run, "tokens_in": 210000}), "[succeeded")
	// A run recorded after the fact is one call.
	mustContain(t, c.call(t, "hadron_run", map[string]any{"lane": lane, "role": "reviewer", "tokens_in": 5000, "status": "failed", "outcome": "Out of time"}),
		"[failed, reviewer", lane, "5k tokens", "Out of time", "WARNING over agent cap")

	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"run": run, "status": "failed"}, "already ended"},
		{map[string]any{"run": run, "status": "running"}, "succeeded, failed, abandoned"},
		{map[string]any{"run": run}, "nothing to change"},
		{map[string]any{"run": run, "task": tasks[1], "tokens_in": 1}, "leave run out to start another"},
		{map[string]any{"run": run, "outcome": "Fine"}, "outcome"},
		{map[string]any{"run": run, "tokens_in": -1}, "tokens_in"},
		{map[string]any{"run": f.code + "-R999"}, "run: "},
		{map[string]any{"task": "NOPE-1"}, "NOPE-1"},
		{map[string]any{"task": tasks[0], "role": "boss"}, "implementer, reviewer"},
	} {
		text := c.refuse(t, "hadron_run", tc.args, tc.want)
		mustNotContain(t, strings.ToUpper(text), "PATCH /")
	}
}
