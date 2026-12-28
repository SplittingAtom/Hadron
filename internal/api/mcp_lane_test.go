package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// coordinator returns an MCP caller with a key that has the coordinator tools.
func (f *laneFixture) coordinator(t *testing.T) *mcpCaller {
	t.Helper()
	return f.ts.mcp(f.ts.createKey(t, f.project, map[string]any{"name": unique("coord"), "agent_id": "coord-1", "tool_set": "coordinator"}))
}

// planned is a lane's plan as REST reads it: its waves with their tickets.
func (f *laneFixture) planned(t *testing.T, lane string) string {
	t.Helper()
	var waves []string
	for _, w := range f.getLane(t, lane).Waves {
		var tickets []string
		for _, ticket := range w.Tickets {
			tickets = append(tickets, ticket.DisplayID)
		}
		waves = append(waves, w.Name+" ["+w.Status+"]: "+strings.Join(tickets, " "))
	}
	return strings.Join(waves, "; ")
}

func (f *laneFixture) laneLog(t *testing.T, lane string) string {
	t.Helper()
	return string(f.do(http.MethodGet, "/lanes/"+lane+"/log", nil).expectStatus(t, http.StatusOK).Body)
}

// ac-1 and ac-2 of HDN-120 with the tools there are: the list follows the
// key, and a call outside its set names the set.
func TestMCPToolSetOfAKey(t *testing.T) {
	f := newLaneFixture(t)
	has := func(c *mcpCaller, tool string) bool {
		var out mcpToolList
		c.request(t, "tools/list", nil, nil).result(t, &out)
		for _, listed := range out.Tools {
			if listed.Name == tool {
				return true
			}
		}
		return false
	}
	worker, lead := f.ts.mcp(f.project.APIKey), f.coordinator(t)
	if has(worker, "hadron_lane") || !has(worker, "hadron_brief") || !has(lead, "hadron_lane") || !has(lead, "hadron_brief") {
		t.Error("the lists do not follow the keys")
	}
	worker.refuse(t, "hadron_lane", map[string]any{"name": "x"}, "hadron_lane is in the coordinator tool set and this key has core")
	if lanes := f.do(http.MethodGet, "/lanes", nil); strings.Contains(string(lanes.Body), `"name":"x"`) {
		t.Error("the refused call made a lane")
	}
	// The set follows a change of the key at once.
	key := f.ts.listKeys(f.project)[0].ID
	f.do(http.MethodPatch, "/keys/"+key, map[string]any{"tool_set": "coordinator"}).expectStatus(t, http.StatusOK)
	if !has(worker, "hadron_lane") {
		t.Error("the changed key does not see the new tools")
	}
}

// ac-1 and ac-2 of HDN-121.
func TestMCPLanePlan(t *testing.T) {
	f := newLaneFixture(t)
	c := f.coordinator(t)
	var tasks []string
	for i := range 5 {
		tasks = append(tasks, f.ticket(t, fmt.Sprintf("Task %d", i), map[string]any{"status": "ready"}).DisplayID)
	}
	spec := f.ts.newNamedSpec(f.project, "The plan")
	text := c.call(t, "hadron_lane", map[string]any{"name": "Phase two", "goal": "Everything works", "spec": spec.DisplayID, "waves": []map[string]any{
		{"name": "Schema", "tasks": tasks[:2]}, {"name": "Screens", "tasks": tasks[2:4]}}, "next": "Start wave 1"})
	lane := f.code + "-L1"
	mustContain(t, text, lane+" [planned] Phase two", lane+"-W1 [planned] Schema 0/2 done: "+tasks[0]+", "+tasks[1], lane+"-W2 [planned] Screens 0/2 done", "Next: Start wave 1")

	// The same plan made over REST reads the same.
	other := f.lane(t, "By REST").DisplayID
	f.wave(t, other, "Schema")
	f.wave(t, other, "Screens")
	if got, want := f.planned(t, lane), fmt.Sprintf("Schema [planned]: %s %s; Screens [planned]: %s %s", tasks[0], tasks[1], tasks[2], tasks[3]); got != want {
		t.Fatalf("plan: %s\nwant: %s", got, want)
	}
	for i, name := range []string{"W1", "W2"} {
		f.setTickets(t, other+"-"+name, "plan", tasks[2*i], tasks[2*i+1])
	}
	if got := f.planned(t, other); got != fmt.Sprintf("Schema [planned]: %s %s; Screens [planned]: %s %s", tasks[0], tasks[1], tasks[2], tasks[3]) {
		t.Fatalf("plan over REST: %s", got)
	}
	stored := f.getLane(t, lane)
	if stored.Goal != "Everything works" || stored.Coordinator != "coord-1" || stored.SpecID != spec.ID {
		t.Fatalf("lane: %+v", stored)
	}

	// A change of the plan without a reason changes nothing, the rest of the
	// call included.
	before := f.planned(t, lane)
	for _, waves := range []map[string]any{{"wave": lane + "-W1", "tasks": tasks[:1]}, {"name": "Third"}, {"name": "Third", "tasks": tasks[4:]}} {
		c.refuse(t, "hadron_lane", map[string]any{"lane": lane, "name": "Renamed", "waves": []map[string]any{waves}}, "reason")
	}
	if after := f.planned(t, lane); after != before || f.getLane(t, lane).Name != "Phase two" {
		t.Fatalf("a refused change changed the lane: %s", after)
	}
	c.call(t, "hadron_lane", map[string]any{"lane": lane, "reason": "The screens need it first", "waves": []map[string]any{
		{"wave": lane + "-W1", "name": "Groundwork", "tasks": []string{tasks[4], tasks[0]}}, {"name": "Later"}}})
	if got, want := f.planned(t, lane), fmt.Sprintf("Groundwork [planned]: %s %s; Screens [planned]: ; Later [planned]: ", tasks[4], tasks[0]); got != want {
		t.Fatalf("plan: %s\nwant: %s", got, want)
	}
	mustContain(t, f.laneLog(t, lane), "The screens need it first", "planned with the lane", lane+"-W3: added, without tickets", `"actor":"coord-1"`)

	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{}, "name"},
		{map[string]any{"lane": lane}, "nothing to change"},
		{map[string]any{"lane": "Nowhere", "next": "x"}, "lane: "},
		{map[string]any{"lane": tasks[0], "next": "x"}, "is not a lane"},
		{map[string]any{"name": "x", "spec": "Nowhere"}, "spec: "},
		{map[string]any{"name": "x", "spec": lane}, "is not a spec"},
		{map[string]any{"lane": lane, "reason": "r", "waves": []map[string]any{{"wave": other + "-W1", "tasks": []string{}}}}, "no wave " + other + "-W1 in lane " + lane},
		{map[string]any{"lane": lane, "reason": "r", "waves": []map[string]any{{"name": "x", "tasks": []string{"NOPE-1"}}}}, "no ticket NOPE-1"},
		{map[string]any{"lane": lane, "waves": []map[string]any{{"tickets": []string{}}}}, "wave, name, tasks"},
		{map[string]any{"lane": lane, "agent_cap": 9}, "agent_cap"},
	} {
		c.refuse(t, "hadron_lane", tc.args, tc.want)
	}
	if n := len(f.getLane(t, lane).Waves); n != 3 {
		t.Errorf("a refused call left a wave behind: %d", n)
	}
}

// Each move of a lane, the refusals, what is next and the log.
func TestMCPLaneMoves(t *testing.T) {
	f := newLaneFixture(t)
	c := f.coordinator(t)
	c.call(t, "hadron_lane", map[string]any{"name": "One"})
	lane := f.code + "-L1"
	move := func(status string, more map[string]any) map[string]any {
		args := map[string]any{"lane": lane, "status": status}
		for k, v := range more {
			args[k] = v
		}
		return args
	}
	c.refuse(t, "hadron_lane", move("closed", nil), "from planned a lane can move to")
	mustContain(t, c.call(t, "hadron_lane", move("active", map[string]any{"note": "Kick-off", "next": "Build"})), lane+" [active]", "Next: Build")
	// The lane is found by its name too.
	mustContain(t, c.call(t, "hadron_lane", map[string]any{"lane": "One", "coordinator": "coord-2"}), lane)
	if got := f.getLane(t, lane); got.Coordinator != "coord-2" {
		t.Errorf("coordinator %q", got.Coordinator)
	}
	mustContain(t, c.call(t, "hadron_lane", move("at_gate", nil)), "[at_gate]")
	mustContain(t, c.call(t, "hadron_lane", move("active", nil)), "[active]")
	mustContain(t, c.call(t, "hadron_lane", move("closed", map[string]any{"note": "All done"})), "[closed]")
	c.refuse(t, "hadron_lane", move("active", nil), "final")
	c.refuse(t, "hadron_lane", map[string]any{"lane": lane, "next": "More"}, "finished lane has no next")
	c.refuse(t, "hadron_lane", map[string]any{"lane": lane, "reason": "r", "waves": []map[string]any{{"name": "x"}}}, "takes no new wave")
	mustContain(t, f.laneLog(t, lane), "Kick-off", "All done", "planned -\\u003e active")

	c.call(t, "hadron_lane", map[string]any{"name": "Two"})
	lane = f.code + "-L2"
	c.refuse(t, "hadron_lane", move("abandoned", nil), "reason")
	mustContain(t, c.call(t, "hadron_lane", move("abandoned", map[string]any{"reason": "Not needed"})), "[abandoned]")
	mustContain(t, f.laneLog(t, lane), "Not needed")
}

// ac-3 of HDN-121: a lane of two waves and five tasks is resumed in 800
// tokens, whatever its texts are, and the brief says what waits for what.
func TestMCPLaneBrief(t *testing.T) {
	r := newResumeLane(t)
	f := r.laneFixture
	c := f.coordinator(t)
	brief := func(lane string) string {
		text := c.call(t, "hadron_brief", map[string]any{"lane": lane})
		if n := tokensIn(t, text); n > 800 {
			t.Errorf("the brief of %s is %d tokens:\n%s", lane, n, text)
		}
		return text
	}
	mustContain(t, brief(r.lane.DisplayID), r.lane.DisplayID+" Phase two", "active", "0 of 3 agents", "Next (now): Merge",
		r.first.DisplayID+" [merged]", r.second.DisplayID+" [planned]", r.blocked.DisplayID+" [ready, blocked by "+r.ready.DisplayID+"]", "PR #56")

	c.call(t, "hadron_report", map[string]any{"task": r.building.DisplayID, "blocked": "The owner has to choose a region"})
	mustContain(t, brief(r.lane.DisplayID), r.building.DisplayID+" [blocked]", "blocked: The owner has to choose a region")

	long := strings.Repeat("Every message that fails is kept, tried again and shown to whoever sent it. ", 30)
	var tasks []string
	for i := range 5 {
		tasks = append(tasks, f.ticket(t, fmt.Sprintf("Task %d %s", i, long[:180]), map[string]any{"status": "ready"}).DisplayID)
	}
	c.call(t, "hadron_lane", map[string]any{"name": "Reliable delivery", "goal": long, "next": long, "status": "active",
		"waves": []map[string]any{{"name": long[:100], "tasks": tasks[:3]}, {"name": "Second", "tasks": tasks[3:]}}})
	lane := f.code + "-L2"
	f.moveWave(t, lane+"-W1", "active")
	for _, task := range tasks[:3] {
		f.do(http.MethodPost, "/runs", map[string]any{"ticket": task, "wave": lane + "-W1", "role": "implementer", "label": long[:90], "model": "a-model-name"}).expectStatus(t, http.StatusCreated)
	}
	for i := range 3 {
		f.ts.ask(f.project, map[string]any{"key": fmt.Sprintf("D-%d", i), "question": long, "lane_id": lane})
	}
	f.gate(t, lane, "The owner looks at it")
	text := brief(lane)
	mustContain(t, text, append(tasks, "3 of 3 agents", "Next (now)", "Goal: ", "Running", "Open decisions", "Gate "+lane+"-G1")...)

	c.refuse(t, "hadron_brief", map[string]any{"lane": tasks[0]}, "is not a lane")
	c.refuse(t, "hadron_brief", map[string]any{"lane": "Nowhere"}, "lane: ")
}
