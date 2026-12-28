package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// reportedTicket is what a report leaves on a ticket.
type reportedTicket struct {
	Status          string `json:"status"`
	Stage           string `json:"stage"`
	CriteriaResults []struct {
		CriterionID string `json:"criterion_id"`
		Passed      bool   `json:"passed"`
		Notes       string `json:"notes"`
	} `json:"criteria_results"`
	Cost *struct {
		TokensIn int64                  `json:"tokens_in"`
		Dollars  float64                `json:"dollars"`
		Measured struct{ Tokens int64 } `json:"measured"`
	} `json:"cost"`
	CompletionSummary string   `json:"completion_summary"`
	CommitSHA         string   `json:"commit_sha"`
	PullRequestURL    string   `json:"pull_request_url"`
	Evidence          []string `json:"evidence"`
}

type loggedEntry struct {
	EventType string         `json:"event_type"`
	Kind      string         `json:"kind"`
	Message   string         `json:"message"`
	Metadata  map[string]any `json:"metadata"`
}

func (f *laneFixture) reported(t *testing.T, id string) (reportedTicket, []loggedEntry) {
	t.Helper()
	var ticket reportedTicket
	var log []loggedEntry
	f.do(http.MethodGet, "/tickets/"+id, nil).expectStatus(t, http.StatusOK).decodeData(t, &ticket)
	f.do(http.MethodGet, "/tickets/"+id+"/log", nil).expectStatus(t, http.StatusOK).decodeItems(t, &log)
	return ticket, log
}

// takenTask makes a task with three criteria and takes it.
func (f *laneFixture) takenTask(t *testing.T, title string) string {
	t.Helper()
	id := f.ticket(t, title, map[string]any{"status": "ready", "acceptance_criteria": []map[string]any{
		{"id": "ac-1", "description": "One"}, {"id": "ac-2", "description": "Two"}, {"id": "ac-3", "description": "Three"}}}).DisplayID
	f.ts.mcp(f.project.APIKey).call(t, "hadron_take", map[string]any{"task": id})
	return id
}

// ac-1 of HDN-116: one call carries a message, two criteria and cost, and all
// of them are stored or none.
func TestMCPReport(t *testing.T) {
	f := newLaneFixture(t)
	c := f.ts.mcp(f.project.APIKey)
	task := f.takenTask(t, "Reported on")
	call := func(more map[string]any) map[string]any {
		args := map[string]any{"task": task, "message": "Half way", "kind": "warning",
			"criteria": []map[string]any{{"id": "ac-1", "passed": true, "notes": "seen"}, {"id": "ac-2", "passed": false}},
			"cost":     map[string]any{"tokens_in": 1000, "tokens_out": 200, "dollars": 0.5, "model": "m", "measured": true}}
		for k, v := range more {
			args[k] = v
		}
		return args
	}

	// Each of these fails at another step, the last ones after everything
	// else has been written.
	_, before := f.reported(t, task)
	for name, tc := range map[string]struct {
		more map[string]any
		want []string
	}{
		"an unknown criterion": {map[string]any{"criteria": []map[string]any{{"id": "ac-1", "passed": true}, {"id": "ac-9", "passed": true}}}, []string{"ac-9", "ac-1, ac-2, ac-3"}},
		"no result":            {map[string]any{"criteria": []map[string]any{{"id": "ac-1"}}}, []string{"criteria[0].passed"}},
		"no criterion id":      {map[string]any{"criteria": []map[string]any{{"id": "", "passed": true}}}, []string{"criteria[0].id"}},
		"a negative cost":      {map[string]any{"cost": map[string]any{"tokens_in": -1}}, []string{"tokens_in"}},
		"an event's field":     {map[string]any{"event": map[string]any{"type": "ci", "result": "green"}}, []string{"event.result", "pass, fail"}},
		"an unknown run":       {map[string]any{"run": f.code + "-R99"}, []string{"run: no run"}},
		"a move not allowed":   {map[string]any{"resumed": true}, []string{"in_progress", "can move to"}},
		"both at once":         {map[string]any{"resumed": true, "blocked": "x"}, []string{"blocked and resumed"}},
		"a kind":               {map[string]any{"kind": "shout"}, []string{"kind", "info, warning"}},
	} {
		text := c.refuse(t, "hadron_report", call(tc.more), tc.want...)
		if ticket, log := f.reported(t, task); len(ticket.CriteriaResults) != 0 || ticket.Cost != nil || len(log) != len(before) {
			t.Fatalf("%s (%s) stored something: %+v %+v", name, text, ticket, log)
		}
	}
	c.refuse(t, "hadron_report", map[string]any{"task": task}, "nothing to report")
	c.refuse(t, "hadron_report", map[string]any{"task": f.code + "-999", "message": "x"}, "no record")
	c.refuse(t, "hadron_report", map[string]any{"message": "x"}, "task: is required")

	var run referenced
	f.do(http.MethodPost, "/runs", map[string]any{"role": "implementer", "ticket": task}).expectStatus(t, http.StatusCreated).decodeData(t, &run)
	text := c.call(t, "hadron_report", call(map[string]any{"run": run.DisplayID}))
	if text != task+" recorded: message, 2 criteria, cost." {
		t.Fatalf("answer %q", text)
	}
	ticket, log := f.reported(t, task)
	if len(ticket.CriteriaResults) != 2 || !ticket.CriteriaResults[0].Passed || ticket.CriteriaResults[0].Notes != "seen" || ticket.CriteriaResults[1].Passed ||
		ticket.Cost == nil || ticket.Cost.TokensIn != 1000 || ticket.Cost.Dollars != 0.5 {
		t.Fatalf("stored %+v", ticket)
	}
	if log[0].Message != "Half way" || log[0].Kind != "warning" || log[0].Metadata["agent"] != "itest-client" || log[0].Metadata["run"] != run.DisplayID {
		t.Fatalf("logged %+v", log[0])
	}
}

func TestMCPReportBlocked(t *testing.T) {
	f := newLaneFixture(t)
	c := f.ts.mcp(f.project.APIKey)
	task := f.takenTask(t, "Stuck")
	if text := c.call(t, "hadron_report", map[string]any{"task": task, "blocked": "the certificate"}); text != task+". Now blocked." {
		t.Fatalf("answer %q", text)
	}
	ticket, log := f.reported(t, task)
	if ticket.Status != "blocked" || log[0].Message != "Blocked: the certificate" || log[0].Kind != "warning" {
		t.Fatalf("%+v %+v", ticket, log)
	}
	c.refuse(t, "hadron_complete", map[string]any{"task": task, "summary": "Done"}, "in_progress", "current: blocked")
	mustContain(t, c.call(t, "hadron_report", map[string]any{"task": task, "resumed": true, "message": "It came"}), "recorded: message.", "Now in_progress.")
}

// ac-2 of HDN-116: every milestone type is taken with its fields, and a wrong
// field is named.
func TestMCPReportEvents(t *testing.T) {
	f := newLaneFixture(t)
	c := f.ts.mcp(f.project.APIKey)
	task := f.takenTask(t, "Goes through the pipeline")
	var run referenced
	f.do(http.MethodPost, "/runs", map[string]any{"role": "reviewer", "ticket": task}).expectStatus(t, http.StatusCreated).decodeData(t, &run)
	for _, tc := range []struct {
		event  map[string]any
		stage  string
		wrong  map[string]any
		refuse string
	}{
		{map[string]any{"type": "pr_opened", "pr_number": 7, "pr_url": "https://example.com/pull/7", "branch": "b"}, "in_ci",
			map[string]any{"type": "pr_opened", "pr_number": 7}, "event.pr_url: is required for a pr_opened event"},
		{map[string]any{"type": "ci", "result": "pass", "minutes": 4.5}, "in_review",
			map[string]any{"type": "ci", "result": "pass", "minutes": -1}, "event.minutes: expected 0 or more"},
		{map[string]any{"type": "review", "verdict": "changes_requested", "fix_now": 2, "run_id": run.DisplayID}, "",
			map[string]any{"type": "review", "verdict": "approved", "run_id": f.code + "-R99"}, "event.run_id: no run"},
		{map[string]any{"type": "fix_round", "round": 1, "reason": "review"}, "",
			map[string]any{"type": "fix_round", "round": 0}, "event.round: expected 1 or more"},
		{map[string]any{"type": "merge_queued", "pr_number": 7}, "in_merge_queue",
			map[string]any{"type": "merge_queued", "pr": 7}, "event.pr: unknown field; accepted fields are pr_number"},
		{map[string]any{"type": "merge_dropped", "reason": "flaky"}, "",
			map[string]any{"type": "merge_dropped", "reason": "bored"}, "event.reason"},
		{map[string]any{"type": "flaky_test", "test": "TestX"}, "",
			map[string]any{"type": "flaky_test", "test": 5}, "event.test: expected a string"},
		{map[string]any{"type": "merged", "pr_number": 7, "commit_sha": "abc1234"}, "merged",
			map[string]any{"type": "merged", "pr_number": 1.5, "commit_sha": "abc1234"}, "event.pr_number: expected an integer"},
		{map[string]any{"type": "deployed", "deploy_id": "rev-3"}, "deployed",
			map[string]any{"type": "deployed"}, "event.deploy_id: is required"},
	} {
		name := tc.event["type"].(string)
		c.refuse(t, "hadron_report", map[string]any{"task": task, "event": tc.wrong}, tc.refuse)
		text := c.call(t, "hadron_report", map[string]any{"task": task, "event": tc.event, "run": run.DisplayID})
		mustContain(t, text, task+" recorded: "+name+" event.")
		if tc.stage != "" {
			mustContain(t, text, "Stage "+tc.stage+".")
		}
	}
	mustContain(t, c.call(t, "hadron_report", map[string]any{"task": task, "event": map[string]any{"type": "merged", "pr_number": 7, "commit_sha": "abc1234"}}), "merged event (already known)")
	c.refuse(t, "hadron_report", map[string]any{"task": task, "event": map[string]any{"type": "party"}}, `event.type: "party"`, "pr_opened", "deployed")
	c.refuse(t, "hadron_report", map[string]any{"task": task, "event": map[string]any{}}, "event.type")
	// The log reads without the reviewer's UUID, which the event keeps.
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": task, "part": "log"}), "review: verdict=changes_requested")
}

// ac-3 of HDN-116.
func TestMCPComplete(t *testing.T) {
	f := newLaneFixture(t)
	c := f.ts.mcp(f.project.APIKey)
	task := f.takenTask(t, "Finished")
	table := "| Figure | Value |\n|---|---|\n| tokens | 12 |"
	args := func(more map[string]any) map[string]any {
		out := map[string]any{"task": task, "summary": "Built it", "evidence": []string{"https://example.com/run/1", table},
			"pr_url": "https://example.com/pull/7", "commit": "abc1234", "criteria": []map[string]any{{"id": "ac-1", "passed": true}},
			"cost": map[string]any{"tokens_in": 10}}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	for name, tc := range map[string]struct {
		more map[string]any
		want string
	}{
		"no summary":      {map[string]any{"summary": ""}, "summary: is required"},
		"a blank summary": {map[string]any{"summary": "  "}, "summary: is required"},
		"empty evidence":  {map[string]any{"evidence": []string{"x", " "}}, "evidence[1]: is empty"},
		"long evidence":   {map[string]any{"evidence": []string{strings.Repeat("x", 20001)}}, "evidence[0]: must be 20000"},
		"much evidence":   {map[string]any{"evidence": strings.Split(strings.Repeat("x,", 21)+"x", ",")}, "at most 20 items"},
		"a criterion":     {map[string]any{"criteria": []map[string]any{{"id": "nope", "passed": true}}}, `no criterion "nope"`},
	} {
		c.refuse(t, "hadron_complete", args(tc.more), tc.want)
		if ticket, _ := f.reported(t, task); ticket.Status != "in_progress" || len(ticket.CriteriaResults) != 0 || ticket.Cost != nil {
			t.Fatalf("%s stored something: %+v", name, ticket)
		}
	}
	text := c.call(t, "hadron_complete", args(nil))
	if text != task+" is in_review. 1 of 3 criteria passed. No result yet for ac-2, ac-3: send them with hadron_report." {
		t.Fatalf("answer %q", text)
	}
	ticket, _ := f.reported(t, task)
	if ticket.Status != "in_review" || ticket.CompletionSummary != "Built it" || len(ticket.Evidence) != 2 || ticket.Evidence[1] != table ||
		ticket.CommitSHA != "abc1234" || ticket.PullRequestURL != "https://example.com/pull/7" || len(ticket.CriteriaResults) != 1 {
		t.Fatalf("stored %+v", ticket)
	}
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": task, "part": "evidence"}), "Built it", "https://example.com/run/1", "| tokens | 12 |")

	// Once more in review: evidence that is sent replaces, the rest stays.
	if text := c.call(t, "hadron_complete", map[string]any{"task": task, "summary": "Built and merged", "criteria": []map[string]any{{"id": "ac-2", "passed": true}, {"id": "ac-3", "passed": false, "notes": "slower"}}}); text != task+" is in_review. 2 of 3 criteria passed, failed: ac-3." {
		t.Fatalf("answer %q", text)
	}
	if ticket, _ = f.reported(t, task); ticket.CompletionSummary != "Built and merged" || len(ticket.Evidence) != 2 || ticket.CommitSHA != "abc1234" {
		t.Fatalf("updated %+v", ticket)
	}
	f.do(http.MethodPost, "/tickets/"+task+"/transition", map[string]any{"status": "done"}).expectStatus(t, http.StatusOK)
	c.refuse(t, "hadron_complete", map[string]any{"task": task, "summary": "Again"}, "current: done")
}

// REST takes the evidence items too, for one ticket and in a bulk close.
func TestCompleteWithEvidenceItems(t *testing.T) {
	f := newLaneFixture(t)
	first, second := f.takenTask(t, "One"), f.takenTask(t, "Two")
	f.do(http.MethodPost, "/tickets/"+first+"/complete", map[string]any{"summary": "s", "evidence": []string{""}}).expectStatus(t, http.StatusBadRequest)
	f.do(http.MethodPost, "/tickets/"+first+"/complete", map[string]any{"summary": "s", "evidence": []string{"a"}}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/tickets/"+first+"/complete", map[string]any{"evidence": []string{"b", "c"}}).expectStatus(t, http.StatusOK)
	f.do(http.MethodPost, "/tickets/bulk/close", map[string]any{"tickets": []any{first, map[string]any{"ticket": second, "evidence": []string{"own"}}},
		"summary": "s", "pr_url": "https://example.com/pull/1", "commit_sha": "abc1234", "evidence": []string{"shared"}}).expectStatus(t, http.StatusOK)
	for id, want := range map[string]string{first: "[shared]", second: "[own]"} {
		if ticket, _ := f.reported(t, id); ticket.Status != "done" || fmt.Sprint(ticket.Evidence) != want {
			t.Errorf("%s: %+v", id, ticket)
		}
	}
}

// Results of different criteria that arrive together are all kept.
func TestCriteriaReportedConcurrently(t *testing.T) {
	f := newLaneFixture(t)
	const n = 12
	var criteria []map[string]any
	for i := range n {
		criteria = append(criteria, map[string]any{"id": fmt.Sprintf("ac-%d", i), "description": "x"})
	}
	task := f.ticket(t, "Many", map[string]any{"status": "ready", "acceptance_criteria": criteria}).DisplayID
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			f.do(http.MethodPost, fmt.Sprintf("/tickets/%s/criteria/ac-%d", task, i), map[string]any{"passed": true})
		}()
	}
	close(start)
	wg.Wait()
	if ticket, _ := f.reported(t, task); len(ticket.CriteriaResults) != n {
		t.Fatalf("%d of %d results kept", len(ticket.CriteriaResults), n)
	}
}
