package api_test

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// The tests in this file cover the derived stage (HDN-75, requirement R3):
// a ticket's stage follows its latest milestone event, shows
// waiting_on_owner while the ticket has an open decision, cannot be written,
// and filters GET /tickets, /tickets/count and /tickets/summary.

// stageOf reads a ticket by id and returns its stage, and whether the field
// was there at all.
func (e *events) stageOf(t *testing.T, ticket string) (stage string, present bool) {
	t.Helper()
	var out map[string]json.RawMessage
	e.ts.do(http.MethodGet, e.base+"/"+ticket, e.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	raw, present := out["stage"]
	if present {
		if err := json.Unmarshal(raw, &stage); err != nil {
			t.Fatalf("stage is not a string: %s", raw)
		}
	}
	return stage, present
}

func (e *events) wantStage(t *testing.T, ticket, when, want string) {
	t.Helper()
	if got, _ := e.stageOf(t, ticket); got != want {
		t.Errorf("%s: stage = %q, want %q", when, got, want)
	}
}

// idsIn lists the tickets a query selects, sorted.
func (e *events) idsIn(t *testing.T, query string) []string {
	t.Helper()
	var items []struct {
		ID    string `json:"id"`
		Stage string `json:"stage"`
	}
	e.ts.do(http.MethodGet, e.base+"?"+query, e.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items)
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	sort.Strings(ids)
	return ids
}

// TestStageFollowsMilestoneEvents (ac-1): the stage is absent before work
// starts, building once the ticket is claimed, and then whatever the latest
// event says, along a whole pipeline with a failure, a review round and a
// drop from the merge queue in it.
func TestStageFollowsMilestoneEvents(t *testing.T) {
	e := newEvents(t)
	ticket := e.ts.newTicket(e.project, "A ticket through the pipeline")

	if stage, present := e.stageOf(t, ticket); present {
		t.Errorf("a ticket in backlog has stage %q; want the field left out", stage)
	}
	e.transition(t, ticket, map[string]any{"status": "ready"}).expectStatus(t, http.StatusOK)
	if stage, present := e.stageOf(t, ticket); present {
		t.Errorf("a ready ticket has stage %q; want the field left out", stage)
	}

	// The claim answers with the ticket, already building.
	var claimed struct {
		Stage string `json:"stage"`
	}
	e.post(t, ticket, "claim", map[string]any{"agent_id": "agent-1", "agent_provider": "test"}).
		expectStatus(t, http.StatusOK).decodeData(t, &claimed)
	if claimed.Stage != "building" {
		t.Errorf("the claim's ticket has stage %q, want building", claimed.Stage)
	}
	e.wantStage(t, ticket, "claimed, no events", "building")

	pr := map[string]any{"pr_number": 41}
	steps := []struct {
		eventType string
		data      map[string]any
		want      string
	}{
		{"pr_opened", map[string]any{"pr_number": 41, "pr_url": "https://example.com/pulls/41"}, "in_ci"},
		{"ci", map[string]any{"result": "fail", "attempt": 1}, "building"},
		{"flaky_test", map[string]any{"test": "TestSometimes"}, "building"},
		{"ci", map[string]any{"result": "pass", "attempt": 2}, "in_review"},
		{"review", map[string]any{"verdict": "changes_requested", "fix_now": 2}, "building"},
		{"fix_round", map[string]any{"round": 1}, "building"},
		{"ci", map[string]any{"result": "pass", "attempt": 3}, "in_review"},
		{"review", map[string]any{"verdict": "rejected"}, "building"},
		{"review", map[string]any{"verdict": "approved"}, "in_review"},
		{"merge_queued", pr, "in_merge_queue"},
		{"flaky_test", map[string]any{"test": "TestSometimes"}, "in_merge_queue"},
		{"merge_dropped", map[string]any{"reason": "flaky"}, "building"},
		{"merge_queued", pr, "in_merge_queue"},
		{"merged", map[string]any{"pr_number": 41, "commit_sha": "abc1234"}, "merged"},
		{"flaky_test", map[string]any{"test": "TestSometimes"}, "merged"},
		{"deployed", map[string]any{"deploy_id": "deploy-9"}, "deployed"},
	}
	for i, step := range steps {
		e.stored(t, ticket, step.eventType, step.data)
		e.wantStage(t, ticket, "after step "+string(rune('a'+i))+" "+step.eventType, step.want)
	}

	// Events never change the status, and the status does not change the
	// stage of a ticket that has events.
	if got := e.get(t, ticket); got.Status != "in_progress" {
		t.Errorf("status = %q after the events, want in_progress", got.Status)
	}
	e.post(t, ticket, "complete", map[string]any{"summary": "built it"}).expectStatus(t, http.StatusOK)
	e.wantStage(t, ticket, "completed", "deployed")
}

// TestStageCannotBeWritten (ac-1): no request sets the stage. A body that
// names it is refused as an unknown field, and the ticket keeps the stage of
// its events.
func TestStageCannotBeWritten(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "in_progress")
	e.stored(t, ticket, "pr_opened", map[string]any{"pr_number": 5, "pr_url": "https://example.com/pulls/5"})

	refused := func(what string, resp *apiResponse) {
		t.Helper()
		resp.expectStatus(t, http.StatusBadRequest)
		if msg := resp.errorMessage(t); !strings.HasPrefix(msg, "stage: unknown field; accepted fields are ") {
			t.Errorf("%s: message = %q", what, msg)
		}
	}
	refused("create", e.ts.do(http.MethodPost, e.base, e.project.APIKey, map[string]any{
		"title": "A ticket that names its stage", "description": "d", "stage": "merged",
	}))
	refused("patch", e.ts.do(http.MethodPatch, e.base+"/"+ticket, e.project.APIKey, map[string]any{"stage": "merged"}))
	refused("patch with another field", e.ts.do(http.MethodPatch, e.base+"/"+ticket, e.project.APIKey,
		map[string]any{"title": "Renamed", "stage": "merged"}))
	refused("transition", e.transition(t, ticket, map[string]any{"status": "blocked", "stage": "merged"}))
	refused("complete", e.post(t, ticket, "complete", map[string]any{"summary": "s", "stage": "merged"}))
	refused("bulk transition", e.ts.do(http.MethodPost, e.base+"/bulk/transition", e.project.APIKey,
		map[string]any{"tickets": []string{ticket}, "status": "blocked", "stage": "merged"}))

	e.wantStage(t, ticket, "after the refused writes", "in_ci")
	if got := e.get(t, ticket); got.Status != "in_progress" {
		t.Errorf("a refused write changed the status to %q", got.Status)
	}
	if n := e.ts.do(http.MethodGet, e.base+"/count?stage=merged", e.project.APIKey, nil).expectStatus(t, http.StatusOK); !strings.Contains(string(n.Body), `"count":0`) {
		t.Errorf("a ticket reached stage merged: %s", n.Body)
	}
}

// TestStageWaitingOnOwner (ac-2): an open decision about the ticket shows as
// waiting_on_owner whatever its events say, until it is answered. A decision
// about the ticket's spec does not.
func TestStageWaitingOnOwner(t *testing.T) {
	e := newEvents(t)
	ticket := e.ticketIn(t, "in_progress")
	idle := e.ts.newTicket(e.project, "A ticket nobody has started")
	e.stored(t, ticket, "pr_opened", map[string]any{"pr_number": 6, "pr_url": "https://example.com/pulls/6"})
	e.wantStage(t, ticket, "before the question", "in_ci")

	e.ts.ask(e.project, map[string]any{"key": "CR-1", "question": "Keep the old endpoint?", "ticket_id": ticket})
	e.ts.ask(e.project, map[string]any{"key": "CR-2", "question": "Start this at all?", "ticket_id": idle})
	e.wantStage(t, ticket, "with an open decision", "waiting_on_owner")
	e.wantStage(t, idle, "a backlog ticket with an open decision", "waiting_on_owner")

	// Events still arrive and are kept; the stage waits.
	e.stored(t, ticket, "ci", map[string]any{"result": "pass"})
	e.wantStage(t, ticket, "an event while waiting", "waiting_on_owner")
	if got := e.idsIn(t, "stage=waiting_on_owner"); len(got) != 2 {
		t.Errorf("stage=waiting_on_owner selects %v, want both tickets", got)
	}
	if got := e.idsIn(t, "stage=in_review,in_ci"); len(got) != 0 {
		t.Errorf("a waiting ticket is also selected by its events' stage: %v", got)
	}

	answer := func(key string) {
		t.Helper()
		e.ts.do(http.MethodPost, decisionsPath(e.project)+"/"+key+"/answer", e.project.APIKey,
			map[string]any{"chosen": "yes", "decided_by": "owner"}).expectStatus(t, http.StatusOK)
	}
	answer("CR-1")
	e.wantStage(t, ticket, "answered", "in_review")
	answer("CR-2")
	if stage, present := e.stageOf(t, idle); present {
		t.Errorf("the backlog ticket has stage %q once answered; want none", stage)
	}

	// A decision about the ticket's spec is not the ticket's.
	var spec struct {
		ID string `json:"id"`
	}
	e.ts.do(http.MethodPost, "/api/v1/projects/"+e.project.Slug+"/specs", e.project.APIKey, map[string]any{
		"title": "A spec with a question", "description": "d", "author": "test",
	}).expectStatus(t, http.StatusCreated).decodeData(t, &spec)
	e.ts.do(http.MethodPatch, e.base+"/"+ticket, e.project.APIKey, map[string]any{"spec_id": spec.ID}).expectStatus(t, http.StatusOK)
	e.ts.ask(e.project, map[string]any{"key": "CR-3", "question": "Is the spec right?", "spec_id": spec.ID})
	e.wantStage(t, ticket, "an open decision on its spec", "in_review")
}

// TestTicketsFilterByStage (ac-3): the list, the count and the summary select
// by stage, several values match any of them, the filter combines with the
// others, and every listed ticket carries its stage.
func TestTicketsFilterByStage(t *testing.T) {
	e := newEvents(t)
	untouched := e.ts.newTicket(e.project, "Nothing has happened")
	building := e.ticketIn(t, "in_progress")
	inCI := e.ticketIn(t, "in_progress")
	merged := e.ticketIn(t, "in_review")
	e.stored(t, inCI, "pr_opened", map[string]any{"pr_number": 1, "pr_url": "https://example.com/pulls/1"})
	e.stored(t, merged, "merged", map[string]any{"pr_number": 2, "commit_sha": "abc1234"})

	sorted := func(ids ...string) []string { sort.Strings(ids); return ids }
	cases := []struct {
		query string
		want  []string
	}{
		{"stage=building", sorted(building)},
		{"stage=in_ci", sorted(inCI)},
		{"stage=merged", sorted(merged)},
		{"stage=in_ci,merged", sorted(inCI, merged)},
		{"stage=in_ci, merged ,", sorted(inCI, merged)},
		{"stage=deployed", nil},
		{"stage=building,in_ci,merged&status=in_progress", sorted(building, inCI)},
		{"stage=merged&status=in_progress", nil},
		{"stage=", sorted(untouched, building, inCI, merged)},
	}
	for _, tc := range cases {
		query := strings.ReplaceAll(tc.query, " ", "%20")
		got := e.idsIn(t, query)
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("GET /tickets?%s = %v, want %v", tc.query, got, tc.want)
		}

		var count struct {
			Count int `json:"count"`
		}
		e.ts.do(http.MethodGet, e.base+"/count?"+query, e.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &count)
		var summary struct {
			Total    int            `json:"total"`
			ByStatus map[string]int `json:"by_status"`
		}
		e.ts.do(http.MethodGet, e.base+"/summary?"+query, e.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &summary)
		if count.Count != len(tc.want) || summary.Total != len(tc.want) {
			t.Errorf("?%s: count = %d, summary total = %d, want %d", tc.query, count.Count, summary.Total, len(tc.want))
		}
	}

	// The total and the pages are those of the filtered set.
	var page []struct {
		ID string `json:"id"`
	}
	total := e.ts.do(http.MethodGet, e.base+"?stage=in_ci,merged,building&per_page=2&page=2", e.project.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeItems(t, &page)
	if total != 3 || len(page) != 1 {
		t.Errorf("page 2 of 3 filtered tickets: total %d, %d items", total, len(page))
	}

	// Every listed ticket carries its stage; one without a stage leaves it out.
	var items []map[string]any
	e.ts.do(http.MethodGet, e.base, e.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &items)
	want := map[string]any{untouched: nil, building: "building", inCI: "in_ci", merged: "merged"}
	for _, item := range items {
		id := item["id"].(string)
		if item["stage"] != want[id] {
			t.Errorf("listed ticket %s has stage %v, want %v", id, item["stage"], want[id])
		}
	}

	// A stage that does not exist is refused, with the ones that do.
	for _, endpoint := range []string{"", "/count", "/summary"} {
		resp := e.ts.do(http.MethodGet, e.base+endpoint+"?stage=in_merge", e.project.APIKey, nil).expectStatus(t, http.StatusBadRequest)
		msg := resp.errorMessage(t)
		for _, mention := range []string{"stage: ", "building", "in_ci", "in_review", "in_merge_queue", "merged", "deployed", "waiting_on_owner", `"in_merge"`} {
			if !strings.Contains(msg, mention) {
				t.Errorf("GET %s?stage=in_merge: message %q does not mention %q", endpoint, msg, mention)
			}
		}
	}
}

// The OpenAPI document describes the field and the filter, and the agent API
// reference explains the stage.
func TestStageIsDocumented(t *testing.T) {
	ts := newTestServer(t)
	body := string(ts.do(http.MethodGet, "/api/v1/openapi.json", "", nil).expectStatus(t, http.StatusOK).Body)
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name   string          `json:"name"`
				Schema json.RawMessage `json:"schema"`
			} `json:"parameters"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Enum       json.RawMessage            `json:"enum"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	if stage := string(doc.Components.Schemas["Ticket"].Properties["stage"]); !strings.Contains(stage, "Stage") {
		t.Errorf("the Ticket schema's stage is %q", stage)
	}
	for _, value := range []string{"building", "in_ci", "in_review", "in_merge_queue", "merged", "deployed", "waiting_on_owner"} {
		if !strings.Contains(string(doc.Components.Schemas["Stage"].Enum), `"`+value+`"`) {
			t.Errorf("the Stage schema does not list %s: %s", value, doc.Components.Schemas["Stage"].Enum)
		}
	}
	for name, schema := range doc.Components.Schemas {
		if name == "Ticket" || !strings.Contains(name, "Request") {
			continue
		}
		if _, ok := schema.Properties["stage"]; ok {
			t.Errorf("request schema %s takes a stage", name)
		}
	}
	for _, path := range []string{"/tickets", "/tickets/count", "/tickets/summary"} {
		found := false
		for _, p := range doc.Paths["/api/v1/projects/{slug}"+path]["get"].Parameters {
			if p.Name == "stage" {
				found = true
				if !strings.Contains(string(p.Schema), "#/components/schemas/Stage") {
					t.Errorf("GET %s: the stage parameter is not a list of stages: %s", path, p.Schema)
				}
			}
		}
		if !found {
			t.Errorf("GET %s has no stage parameter", path)
		}
	}

	reference := string(ts.do(http.MethodGet, "/api/v1/agent-api", "", nil).expectStatus(t, http.StatusOK).Body)
	for _, want := range []string{"### Stage", "waiting_on_owner", "in_merge_queue", "stage=in_review,in_merge_queue"} {
		if !strings.Contains(reference, want) {
			t.Errorf("the agent API reference does not mention %q", want)
		}
	}
	if strings.Contains(reference, "`stage`, `wave` and `lane` are not available yet") {
		t.Error("the agent API reference still says the stage filter is not available")
	}
}

// TestStageCombinesWithLaneAndWave: stage, lane and wave are all conditions
// on the same ticket, so together they select the tickets that meet all
// three, on the list, the count and the summary. The wave's ticket entries
// are references (id, title, status, position) and carry no stage.
func TestStageCombinesWithLaneAndWave(t *testing.T) {
	e := newEvents(t)
	f := laneFixtureFor(t, e.ts, e.project)
	lane := f.lane(t, "A lane")
	other := f.lane(t, "Another lane")
	first := f.wave(t, lane.DisplayID, "First")
	second := f.wave(t, lane.DisplayID, "Second")
	elsewhere := f.wave(t, other.DisplayID, "Elsewhere")

	pr := 0
	inCI := func(title string) string {
		id := e.ts.newTicket(e.project, title)
		pr++
		e.stored(t, id, "pr_opened", map[string]any{"pr_number": pr, "pr_url": "https://example.com/pulls/1"})
		return id
	}
	firstCI := inCI("In CI, first wave")
	firstMerged := e.ts.newTicket(e.project, "Merged, first wave")
	e.stored(t, firstMerged, "merged", map[string]any{"pr_number": 90, "commit_sha": "abc1234"})
	firstIdle := e.ts.newTicket(e.project, "No stage, first wave")
	secondCI := inCI("In CI, second wave")
	otherCI := inCI("In CI, another lane")
	looseCI := inCI("In CI, no wave")

	f.setTickets(t, first.DisplayID, "plan", firstCI, firstMerged, firstIdle)
	f.setTickets(t, second.DisplayID, "plan", secondCI)
	f.setTickets(t, elsewhere.DisplayID, "plan", otherCI)

	sorted := func(ids ...string) []string { sort.Strings(ids); return ids }
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"stage=in_ci", sorted(firstCI, secondCI, otherCI, looseCI)},
		{"stage=in_ci&lane=" + lane.DisplayID, sorted(firstCI, secondCI)},
		{"stage=in_ci&wave=" + first.DisplayID, sorted(firstCI)},
		{"stage=in_ci&lane=" + lane.DisplayID + "&wave=" + first.DisplayID, sorted(firstCI)},
		{"stage=in_ci,merged&lane=" + lane.ID + "&wave=" + first.ID, sorted(firstCI, firstMerged)},
		{"stage=merged&lane=" + lane.DisplayID + "&wave=" + second.DisplayID, nil},
		// A wave of another lane than the one asked for holds none of its tickets.
		{"stage=in_ci&lane=" + other.DisplayID + "&wave=" + first.DisplayID, nil},
		{"lane=" + lane.DisplayID + "&wave=" + first.DisplayID, sorted(firstCI, firstMerged, firstIdle)},
	} {
		if got := e.idsIn(t, tc.query); strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("GET /tickets?%s = %v, want %v", tc.query, got, tc.want)
		}
		var count struct {
			Count int `json:"count"`
		}
		e.ts.do(http.MethodGet, e.base+"/count?"+tc.query, e.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &count)
		var summary struct {
			Total  int            `json:"total"`
			ByWave map[string]int `json:"by_wave"`
		}
		e.ts.do(http.MethodGet, e.base+"/summary?"+tc.query, e.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &summary)
		if count.Count != len(tc.want) || summary.Total != len(tc.want) {
			t.Errorf("?%s: count = %d, summary total = %d, want %d", tc.query, count.Count, summary.Total, len(tc.want))
		}
	}

	// The summary of one stage counts by wave only the tickets in that stage.
	var summary struct {
		ByLane map[string]int `json:"by_lane"`
		ByWave map[string]int `json:"by_wave"`
	}
	e.ts.do(http.MethodGet, e.base+"/summary?stage=in_ci", e.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &summary)
	if summary.ByLane[lane.DisplayID] != 2 || summary.ByLane[other.DisplayID] != 1 ||
		summary.ByWave[first.DisplayID] != 1 || summary.ByWave[second.DisplayID] != 1 {
		t.Errorf("summary of stage in_ci: by_lane %v, by_wave %v", summary.ByLane, summary.ByWave)
	}

	// A lane's wave lists its tickets in rank order as before, and each
	// entry carries the stage the ticket's own read gives (none for a ticket
	// without one).
	var detail struct {
		Waves []struct {
			DisplayID string           `json:"display_id"`
			Tickets   []map[string]any `json:"tickets"`
		} `json:"waves"`
	}
	f.do(http.MethodGet, "/lanes/"+lane.DisplayID, nil).expectStatus(t, http.StatusOK).decodeData(t, &detail)
	if len(detail.Waves) != 2 || len(detail.Waves[0].Tickets) != 3 {
		t.Fatalf("lane detail = %+v", detail)
	}
	stages := []any{"in_ci", "merged", nil}
	for i, want := range []string{firstCI, firstMerged, firstIdle} {
		entry := detail.Waves[0].Tickets[i]
		if entry["ticket_id"] != want || entry["position"] != float64(i+1) {
			t.Errorf("wave entry %d = %v, want ticket %s at position %d", i, entry, want, i+1)
		}
		if entry["stage"] != stages[i] {
			t.Errorf("wave entry %d has stage %v, want %v: %v", i, entry["stage"], stages[i], entry)
		}
	}
}
