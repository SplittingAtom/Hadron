package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// prEvents reports events on one ticket and reads the answers.
type prEvents struct {
	*events
	ticket string
}

func newPREvents(t *testing.T) *prEvents {
	e := newEvents(t)
	return &prEvents{events: e, ticket: e.ticketIn(t, "in_progress")}
}

// send reports an event and returns it with the status: 201 for a new event,
// 200 for one the ticket already had.
func (p *prEvents) send(t *testing.T, eventType string, data map[string]any, at ...time.Time) (eventView, int) {
	t.Helper()
	body := map[string]any{"type": eventType, "data": data}
	if len(at) == 1 {
		body["occurred_at"] = at[0].UTC().Format(time.RFC3339Nano)
	}
	resp := p.report(t, p.ticket, body)
	if resp.Status != http.StatusOK && resp.Status != http.StatusCreated {
		t.Fatalf("%s %v: %d %s", eventType, data, resp.Status, resp.Body)
	}
	var out eventView
	resp.decodeData(t, &out)
	return out, resp.Status
}

func (p *prEvents) opened(t *testing.T, number int, at ...time.Time) {
	t.Helper()
	data := map[string]any{"pr_number": number, "pr_url": fmt.Sprintf("https://example.com/pulls/%d", number)}
	if _, status := p.send(t, "pr_opened", data, at...); status != http.StatusCreated {
		t.Fatalf("pr_opened %d: %d", number, status)
	}
}

func (p *prEvents) count(t *testing.T, eventType string) int {
	t.Helper()
	_, total := p.list(t, p.ticket, "?type="+eventType)
	return total
}

// TestCIEventsOfTwoPullRequests is HDN-103 ac-1 as it happened in HDN-101: a
// ticket's first pull request (61) records ci pass, 7 minutes, attempt 1; its
// second (65) reports the very same result, minutes and attempt, and that is
// its own event. The client sends no pr_number, as clients did: the server
// takes it from the ticket's latest pr_opened event. A repeat is stored once,
// with or without the number.
func TestCIEventsOfTwoPullRequests(t *testing.T) {
	p := newPREvents(t)
	run := map[string]any{"result": "pass", "minutes": 7, "attempt": 1}
	with := func(number int) map[string]any {
		return map[string]any{"result": "pass", "minutes": 7, "attempt": 1, "pr_number": number}
	}

	p.opened(t, 61)
	first, status := p.send(t, "ci", run)
	if status != http.StatusCreated || first.Data["pr_number"] != float64(61) {
		t.Fatalf("round 1: %d %+v, want 201 with pr_number 61", status, first.Data)
	}

	p.opened(t, 65)
	second, status := p.send(t, "ci", run)
	if status != http.StatusCreated || second.Data["pr_number"] != float64(65) || second.ID == first.ID {
		t.Fatalf("round 2, the same result, minutes and attempt on another pull request: %d %+v, want 201 with pr_number 65", status, second.Data)
	}

	// An exact repeat is stored once, whether or not it names the pull request.
	for name, data := range map[string]map[string]any{"without pr_number": run, "with pr_number": with(65)} {
		if again, status := p.send(t, "ci", data); status != http.StatusOK || again.ID != second.ID {
			t.Errorf("repeat %s: %d, event %s, want 200 and %s", name, status, again.ID, second.ID)
		}
	}
	// The first pull request's attempt is still told by its number.
	if again, status := p.send(t, "ci", with(61)); status != http.StatusOK || again.ID != first.ID {
		t.Errorf("repeat of round 1 by number: %d, event %s, want 200 and %s", status, again.ID, first.ID)
	}
	// The next attempt of either is new.
	if _, status := p.send(t, "ci", map[string]any{"result": "pass", "attempt": 2, "pr_number": 61}); status != http.StatusCreated {
		t.Errorf("attempt 2 of the first pull request: %d, want 201", status)
	}
	if n := p.count(t, "ci"); n != 3 {
		t.Errorf("%d ci events, want 3", n)
	}

	// The log entry that mirrors the event names the pull request.
	mirrored := false
	for _, entry := range p.log(t, p.ticket, "") {
		mirrored = mirrored || entry.Message == "ci: result=pass, minutes=7, attempt=1, pr_number=65"
	}
	if !mirrored {
		t.Error("no log entry reads ci: result=pass, minutes=7, attempt=1, pr_number=65")
	}

	// A fix round carries the pull request too, and is never a duplicate.
	fix, status := p.send(t, "fix_round", map[string]any{"round": 1, "reason": "lint"})
	if status != http.StatusCreated || fix.Data["pr_number"] != float64(65) {
		t.Errorf("fix_round: %d %+v, want 201 with pr_number 65", status, fix.Data)
	}
	if _, status := p.send(t, "fix_round", map[string]any{"round": 1, "reason": "lint"}); status != http.StatusCreated {
		t.Errorf("the same fix_round again: %d, want 201", status)
	}
	if named, _ := p.send(t, "fix_round", map[string]any{"round": 1, "pr_number": 61}); named.Data["pr_number"] != float64(61) {
		t.Errorf("fix_round that names its pull request = %+v", named.Data)
	}
}

// A ticket with no pull request opened keeps ci as it was: no pr_number, and
// the attempt alone tells runs apart.
func TestCIEventWithoutAPullRequest(t *testing.T) {
	p := newPREvents(t)
	first, status := p.send(t, "ci", map[string]any{"result": "fail", "attempt": 1})
	if _, filled := first.Data["pr_number"]; status != http.StatusCreated || filled {
		t.Fatalf("ci on a ticket with no pull request: %d %+v, want 201 and no pr_number", status, first.Data)
	}
	if again, status := p.send(t, "ci", map[string]any{"result": "fail", "attempt": 1, "minutes": 3}); status != http.StatusOK || again.ID != first.ID {
		t.Errorf("the same attempt: %d, want 200", status)
	}
	if fix, _ := p.send(t, "fix_round", map[string]any{"round": 1}); len(fix.Data) != 1 {
		t.Errorf("fix_round on a ticket with no pull request = %+v, want round alone", fix.Data)
	}
	// A run that names a pull request the ticket never opened is its own.
	if _, status := p.send(t, "ci", map[string]any{"result": "fail", "attempt": 1, "pr_number": 9}); status != http.StatusCreated {
		t.Errorf("attempt 1 of a named pull request: %d, want 201", status)
	}

	for _, tc := range []struct {
		data map[string]any
		want string
	}{
		{map[string]any{"result": "pass", "pr_number": 0}, "data.pr_number: expected 1 or more, got 0"},
		{map[string]any{"result": "pass", "pr_number": "65"}, "data.pr_number: expected an integer, got a string"},
		{map[string]any{"round": 1, "pr_number": -2}, "data.pr_number: expected 1 or more, got -2"},
	} {
		eventType := "ci"
		if _, fix := tc.data["round"]; fix {
			eventType = "fix_round"
		}
		resp := p.report(t, p.ticket, map[string]any{"type": eventType, "data": tc.data}).expectStatus(t, http.StatusBadRequest)
		if got := resp.errorMessage(t); !strings.Contains(got, tc.want) {
			t.Errorf("%v: %q, want %q", tc.data, got, tc.want)
		}
	}
}

// A ci event stored before ci carried pr_number has the key "attempt:1" and
// no pull request. It counts for the pull request the ticket had opened last
// when it occurred: a repeat of it stores nothing, with or without the
// number, and the same attempt of a later pull request is new.
func TestCIEventStoredBeforePullRequestNumbers(t *testing.T) {
	p := newPREvents(t)
	p.opened(t, 61, time.Now().Add(-2*time.Hour))

	var legacy string
	if err := testPool.QueryRow(context.Background(),
		`INSERT INTO ticket_events (ticket_id, type, occurred_at, source, data, dedupe_key)
		 VALUES ($1, 'ci', NOW() - INTERVAL '90 minutes', 'coordinator', '{"result":"pass","minutes":7,"attempt":1}', 'attempt:1')
		 RETURNING id`, p.ticket).Scan(&legacy); err != nil {
		t.Fatal(err)
	}

	run := map[string]any{"result": "pass", "minutes": 7, "attempt": 1}
	if again, status := p.send(t, "ci", run); status != http.StatusOK || again.ID != legacy {
		t.Errorf("repeat without pr_number: %d, event %s, want 200 and the older event %s", status, again.ID, legacy)
	}
	if again, status := p.send(t, "ci", map[string]any{"result": "pass", "attempt": 1, "pr_number": 61}); status != http.StatusOK || again.ID != legacy {
		t.Errorf("repeat with pr_number: %d, event %s, want 200 and the older event %s", status, again.ID, legacy)
	}
	// Another pull request's attempt 1 is not that event.
	if _, status := p.send(t, "ci", map[string]any{"result": "pass", "attempt": 1, "pr_number": 60}); status != http.StatusCreated {
		t.Errorf("attempt 1 of another pull request: %d, want 201", status)
	}

	p.opened(t, 65, time.Now().Add(-time.Hour))
	second, status := p.send(t, "ci", run)
	if status != http.StatusCreated || second.Data["pr_number"] != float64(65) {
		t.Errorf("attempt 1 of the second pull request: %d %+v, want 201 with pr_number 65", status, second.Data)
	}

	// An event reported late takes the pull request that was open then: 61
	// was the latest 100 minutes ago, and its attempt 1 is the older event.
	late, status := p.send(t, "ci", run, time.Now().Add(-100*time.Minute))
	if status != http.StatusOK || late.ID != legacy {
		t.Errorf("a late report of the first pull request's run: %d, event %s, want 200 and %s", status, late.ID, legacy)
	}
	// Before any pull request was opened there is none to take.
	early, status := p.send(t, "ci", map[string]any{"result": "fail"}, time.Now().Add(-3*time.Hour))
	if _, filled := early.Data["pr_number"]; status != http.StatusCreated || filled {
		t.Errorf("a run from before the first pull request: %d %+v, want no pr_number", status, early.Data)
	}
}
