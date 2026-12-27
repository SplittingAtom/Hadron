package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The tests in this file cover the merged_means_done project setting
// (HDN-23, spec 3.5 and D9): with it on, a pr_opened and a merged event move
// their ticket; with it off, no event does.

type movedTicket struct {
	ID        string `json:"id"`
	DisplayID string `json:"display_id"`
	Status    string `json:"status"`
	// The times are kept as text, so that two reads of a ticket compare equal.
	CompletedAt       string `json:"completed_at"`
	ClosedAt          string `json:"closed_at"`
	ClosedBy          string `json:"closed_by"`
	CompletionSummary string `json:"completion_summary"`
	CommitSHA         string `json:"commit_sha"`
	Branch            string `json:"branch"`
	PullRequestURL    string `json:"pull_request_url"`
	Verification      string `json:"verification"`
}

type moveLogEntry struct {
	EventType string            `json:"event_type"`
	Kind      string            `json:"kind"`
	Message   string            `json:"message"`
	Metadata  map[string]string `json:"metadata"`
}

type movedEvent struct {
	ID         string `json:"id"`
	Transition *struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"transition"`
}

// closing drives the events of one project that has merged_means_done on.
type closing struct {
	*events
}

func newClosing(t *testing.T, on bool) *closing {
	c := &closing{events: newEvents(t)}
	c.ts.do(http.MethodPatch, "/api/v1/projects/"+c.project.Slug, c.project.APIKey, map[string]any{
		"settings": map[string]any{"merged_means_done": on},
	}).expectStatus(t, http.StatusOK)
	return c
}

func (c *closing) read(t *testing.T, id string) movedTicket {
	t.Helper()
	var out movedTicket
	c.ts.do(http.MethodGet, c.base+"/"+id, c.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

// send reports an event and returns the answer's status and event.
func (c *closing) send(t *testing.T, id, eventType string, data map[string]any, extra map[string]any) (int, movedEvent) {
	t.Helper()
	body := map[string]any{"type": eventType, "data": data}
	for k, v := range extra {
		body[k] = v
	}
	resp := c.report(t, id, body)
	if resp.Status != http.StatusCreated && resp.Status != http.StatusOK {
		t.Fatalf("%s event: status %d, body %s", eventType, resp.Status, resp.Body)
	}
	var out movedEvent
	resp.decodeData(t, &out)
	return resp.Status, out
}

// moves returns the log entries of moves made by events, oldest first. Each
// carries the id of the event that made it.
func (c *closing) moves(t *testing.T, id string) []moveLogEntry {
	t.Helper()
	var all []struct {
		EventType string         `json:"event_type"`
		Kind      string         `json:"kind"`
		Message   string         `json:"message"`
		Metadata  map[string]any `json:"metadata"`
	}
	c.ts.do(http.MethodGet, c.base+"/"+id+"/log?per_page=100", c.project.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeItems(t, &all)
	var out []moveLogEntry
	for i := len(all) - 1; i >= 0; i-- {
		if _, byEvent := all[i].Metadata["event_id"]; !byEvent {
			continue
		}
		entry := moveLogEntry{EventType: all[i].EventType, Kind: all[i].Kind, Message: all[i].Message, Metadata: map[string]string{}}
		for k, v := range all[i].Metadata {
			entry.Metadata[k], _ = v.(string)
		}
		out = append(out, entry)
	}
	return out
}

const (
	closePR     = "https://example.com/pulls/63"
	closeCommit = "ec639f9a1b2c3d4e5f60718293a4b5c6d7e8f901"
)

// The ordinary path: the pull request opens, then merges.
func TestMergedMeansDoneMovesAndFillsEvidence(t *testing.T) {
	c := newClosing(t, true)
	id := c.ticketIn(t, "in_progress")
	actor := "default" // the project's first key has no agent label, so its name

	// pr_opened: in_progress to in_review, with the pull request as evidence.
	status, opened := c.send(t, id, "pr_opened", map[string]any{"pr_number": 63, "pr_url": closePR, "branch": "hdn-23-settings"}, nil)
	if status != http.StatusCreated || opened.Transition == nil || opened.Transition.From != "in_progress" || opened.Transition.To != "in_review" {
		t.Fatalf("pr_opened answered %d with transition %+v, want 201 in_progress -> in_review", status, opened.Transition)
	}
	got := c.read(t, id)
	if got.Status != "in_review" || got.PullRequestURL != closePR || got.Branch != "hdn-23-settings" || got.CompletedAt == "" {
		t.Errorf("after pr_opened: %+v, want in_review with the pull request, its branch and completed_at", got)
	}
	if got.ClosedAt != "" || got.ClosedBy != "" || got.CompletionSummary != "" {
		t.Errorf("after pr_opened: closed_at %q, closed_by %q, summary %q, want none", got.ClosedAt, got.ClosedBy, got.CompletionSummary)
	}

	// merged: in_review to done, with the merge as evidence.
	status, merged := c.send(t, id, "merged", map[string]any{"pr_number": 63, "commit_sha": closeCommit}, nil)
	if status != http.StatusCreated || merged.Transition == nil || merged.Transition.From != "in_review" || merged.Transition.To != "done" {
		t.Fatalf("merged answered %d with transition %+v, want 201 in_review -> done", status, merged.Transition)
	}
	got = c.read(t, id)
	want := movedTicket{
		ID: got.ID, DisplayID: got.DisplayID, Status: "done", CompletedAt: got.CompletedAt, ClosedAt: got.ClosedAt,
		ClosedBy: actor, CompletionSummary: "Merged in pull request #63 (ec639f9a1b2c)", CommitSHA: closeCommit,
		Branch: "hdn-23-settings", PullRequestURL: closePR,
	}
	if got != want {
		t.Errorf("after merged:\n got  %+v\n want %+v", got, want)
	}
	if at, err := time.Parse(time.RFC3339Nano, got.ClosedAt); err != nil || time.Since(at) > time.Minute || time.Since(at) < -time.Minute {
		t.Errorf("closed_at = %q, want now", got.ClosedAt)
	}

	// Each move is logged as a manual completion and close are: a completed
	// entry, marked with the event that made it.
	moves := c.moves(t, id)
	if len(moves) != 2 {
		t.Fatalf("%d move entries, want 2: %+v", len(moves), moves)
	}
	wantMoves := []struct {
		message  string
		metadata map[string]string
	}{
		{"Moved to in_review by a pr_opened event from default: pull request #63 opened (" + closePR + ")", map[string]string{
			"from_status": "in_progress", "to_status": "in_review", "event_id": opened.ID, "event_type": "pr_opened",
			"moved_by": actor, "setting": "merged_means_done", "pr_number": "63", "pr_url": closePR, "branch": "hdn-23-settings",
		}},
		{"Closed by a merged event from default: pull request #63 merged as " + closeCommit + " (" + closePR + ")", map[string]string{
			"from_status": "in_review", "to_status": "done", "event_id": merged.ID, "event_type": "merged",
			"moved_by": actor, "setting": "merged_means_done", "pr_number": "63", "pr_url": closePR,
			"commit_sha": closeCommit, "closed_by": actor,
		}},
	}
	for i, w := range wantMoves {
		m := moves[i]
		if m.EventType != "completed" || m.Kind != "info" || m.Message != w.message {
			t.Errorf("move %d = %s/%s %q, want completed/info %q", i, m.EventType, m.Kind, m.Message, w.message)
		}
		if fmt.Sprint(m.Metadata) != fmt.Sprint(w.metadata) {
			t.Errorf("move %d metadata:\n got  %v\n want %v", i, m.Metadata, w.metadata)
		}
	}

	// The moves reach the activity feed, as every log entry does.
	var feed struct {
		Events []struct {
			TicketID  string `json:"ticket_id"`
			EventType string `json:"event_type"`
			Message   string `json:"message"`
		} `json:"events"`
	}
	c.ts.do(http.MethodGet, "/api/v1/activity?projects="+c.project.Slug, c.project.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeData(t, &feed)
	inFeed := 0
	for _, e := range feed.Events {
		if e.TicketID == id && e.EventType == "completed" && (strings.HasPrefix(e.Message, "Closed by a merged event") || strings.HasPrefix(e.Message, "Moved to in_review by")) {
			inFeed++
		}
	}
	if inFeed != 2 {
		t.Errorf("%d of the 2 moves are in the activity feed", inFeed)
	}
}

// A repeat of an event the ticket has is not stored and moves nothing, also
// after an owner reopened a ticket the event had closed.
func TestMergedMeansDoneRepeatedEventMovesNothing(t *testing.T) {
	c := newClosing(t, true)
	owner := c.ts.newOwnerKey(c.project, "owner")
	id := c.ticketIn(t, "in_progress")
	opened := map[string]any{"pr_number": 7, "pr_url": "https://example.com/pulls/7"}
	merged := map[string]any{"pr_number": 7, "commit_sha": "abc1234"}

	c.send(t, id, "pr_opened", opened, nil)
	// Sent back to the agent, then the same pr_opened reported by the sync.
	c.transition(t, id, map[string]any{"status": "changes_requested"}).expectStatus(t, http.StatusOK)
	c.post(t, id, "claim", map[string]any{"agent_id": "agent-1", "agent_provider": "test"}).expectStatus(t, http.StatusOK)
	status, again := c.send(t, id, "pr_opened", opened, map[string]any{"source": "github_sync"})
	if status != http.StatusOK || again.Transition != nil {
		t.Errorf("repeated pr_opened answered %d with transition %+v, want 200 and none", status, again.Transition)
	}
	if got := c.read(t, id).Status; got != "in_progress" {
		t.Errorf("after a repeated pr_opened the ticket is %s, want in_progress", got)
	}

	c.send(t, id, "merged", merged, nil)
	closed := c.read(t, id)
	status, again = c.send(t, id, "merged", merged, map[string]any{"source": "github_sync"})
	if status != http.StatusOK || again.Transition != nil {
		t.Errorf("repeated merged answered %d with transition %+v, want 200 and none", status, again.Transition)
	}
	if got := c.read(t, id); got != closed {
		t.Errorf("a repeated merged changed the ticket:\n before %+v\n after  %+v", closed, got)
	}

	// A wrong close is undone by the owner, and the event does not redo it.
	c.ts.do(http.MethodPost, c.base+"/"+id+"/reopen", owner, map[string]any{"reason": "merged by mistake"}).expectStatus(t, http.StatusOK)
	status, again = c.send(t, id, "merged", merged, nil)
	if status != http.StatusOK || again.Transition != nil {
		t.Errorf("merged after a reopen answered %d with transition %+v, want 200 and none", status, again.Transition)
	}
	if got := c.read(t, id); got.Status != "ready" || got.ClosedAt != "" || got.ClosedBy != "" {
		t.Errorf("after a reopen and a repeated merged: %+v, want ready and not closed", got)
	}
	if n := len(c.moves(t, id)); n != 2 {
		t.Errorf("%d move entries, want 2 (one pr_opened, one merged)", n)
	}
}

// What each event does from every status a ticket can be in.
func TestMergedMeansDoneFromEveryStatus(t *testing.T) {
	c := newClosing(t, true)
	statuses := append(append([]string{}, openStatuses...), "done", "cancelled")

	for _, from := range statuses {
		t.Run("pr_opened on "+from, func(t *testing.T) {
			id := c.ticketIn(t, from)
			before := c.read(t, id)
			_, event := c.send(t, id, "pr_opened", map[string]any{"pr_number": 5, "pr_url": "https://example.com/pulls/5"}, nil)
			after := c.read(t, id)
			if from == "in_progress" {
				if after.Status != "in_review" || event.Transition == nil {
					t.Errorf("status %s, transition %+v, want in_review", after.Status, event.Transition)
				}
				return
			}
			if after != before || event.Transition != nil || len(c.moves(t, id)) != 0 {
				t.Errorf("pr_opened moved a ticket that was %s:\n before %+v\n after  %+v", from, before, after)
			}
		})

		t.Run("merged on "+from, func(t *testing.T) {
			id := c.ticketIn(t, from)
			before := c.read(t, id)
			_, event := c.send(t, id, "merged", map[string]any{"pr_number": 5, "commit_sha": "abc1234"}, nil)
			after := c.read(t, id)
			moves := c.moves(t, id)

			if from == "done" || from == "cancelled" {
				if after != before || event.Transition != nil || len(moves) != 0 {
					t.Errorf("merged changed a %s ticket:\n before %+v\n after  %+v", from, before, after)
				}
				return
			}
			if after.Status != "done" || after.ClosedAt == "" || after.ClosedBy != "default" || after.CommitSHA != "abc1234" || after.CompletedAt == "" {
				t.Errorf("merged on a %s ticket left %+v, want done, closed by default, with the commit", from, after)
			}
			if event.Transition == nil || event.Transition.From != from || event.Transition.To != "done" {
				t.Errorf("transition = %+v, want %s -> done", event.Transition, from)
			}
			// A summary the agent wrote is kept; an empty one is filled.
			wantSummary := "Merged in pull request #5 (abc1234)"
			if before.CompletionSummary != "" {
				wantSummary = before.CompletionSummary
			}
			if after.CompletionSummary != wantSummary {
				t.Errorf("summary = %q, want %q", after.CompletionSummary, wantSummary)
			}
			if len(moves) != 1 || moves[0].Metadata["from_status"] != from {
				t.Fatalf("moves = %+v, want one from %s", moves, from)
			}
			// The log says so when the ticket was not in review.
			if said := strings.Contains(moves[0].Message, "; the ticket was "+from); said != (from != "in_review") {
				t.Errorf("message %q: names the earlier status = %v", moves[0].Message, said)
			}
		})
	}
}

// A merge is a fact: it closes a ticket that an unfinished ticket blocks, and
// one whose acceptance criteria have no recorded result, and says so.
func TestMergedMeansDoneClosesBlockedAndUnverifiedTickets(t *testing.T) {
	c := newClosing(t, true)

	var blocker struct {
		ID        string `json:"id"`
		DisplayID string `json:"display_id"`
	}
	c.ts.do(http.MethodPost, c.base, c.project.APIKey, map[string]any{
		"title": "Unfinished work", "description": "blocks the other",
	}).expectStatus(t, http.StatusCreated).decodeData(t, &blocker)
	var blocked struct {
		ID string `json:"id"`
	}
	c.ts.do(http.MethodPost, c.base, c.project.APIKey, map[string]any{
		"title": "Blocked work", "description": "has criteria and a blocker",
		"acceptance_criteria": []map[string]any{{"id": "ac-1", "description": "It works"}},
		"blocked_by":          []string{blocker.ID},
	}).expectStatus(t, http.StatusCreated).decodeData(t, &blocked)

	// It cannot be claimed while it is blocked.
	c.transition(t, blocked.ID, map[string]any{"status": "ready"}).expectStatus(t, http.StatusOK)
	if resp := c.post(t, blocked.ID, "claim", map[string]any{"agent_id": "agent-1", "agent_provider": "test"}); resp.Status == http.StatusOK {
		t.Fatalf("a blocked ticket was claimed: %s", resp.Body)
	}

	_, event := c.send(t, blocked.ID, "merged", map[string]any{"pr_number": 9, "commit_sha": "abc1234"}, map[string]any{"source": "github_sync"})
	if event.Transition == nil || event.Transition.To != "done" {
		t.Fatalf("transition = %+v, want to done", event.Transition)
	}
	got := c.read(t, blocked.ID)
	// An event from the GitHub sync is recorded as closed by github_sync.
	if got.Status != "done" || got.ClosedBy != "github_sync" {
		t.Errorf("ticket = %+v, want done, closed by github_sync", got)
	}
	moves := c.moves(t, blocked.ID)
	if len(moves) != 1 {
		t.Fatalf("moves = %+v, want one", moves)
	}
	wantBlockers := blocker.DisplayID + " (backlog)"
	if !strings.HasSuffix(moves[0].Message, "; closed while blocked by "+wantBlockers) || moves[0].Metadata["open_blockers"] != wantBlockers {
		t.Errorf("move = %q with open_blockers %q, want the blocker %s named", moves[0].Message, moves[0].Metadata["open_blockers"], wantBlockers)
	}
	if !strings.HasPrefix(moves[0].Message, "Closed by a merged event from github_sync: pull request #9 merged as abc1234; the ticket was ready") {
		t.Errorf("move message = %q", moves[0].Message)
	}
}

// A merged event for a pull request with no pr_opened event keeps the pull
// request URL the ticket had; one with a pr_opened event takes that event's.
func TestMergedMeansDoneTakesThePullRequestThatMerged(t *testing.T) {
	c := newClosing(t, true)

	// Completed by the agent with one pull request, merged as another whose
	// pr_opened event is on the ticket.
	id := c.ticketIn(t, "in_progress")
	c.post(t, id, "complete", map[string]any{
		"summary": "built it", "pr_url": "https://example.com/pulls/1", "branch": "first", "commit_sha": "0000001", "verification": "ran the tests",
	}).expectStatus(t, http.StatusOK)
	c.send(t, id, "pr_opened", map[string]any{"pr_number": 2, "pr_url": "https://example.com/pulls/2", "branch": "second"}, nil)
	if got := c.read(t, id); got.PullRequestURL != "https://example.com/pulls/1" {
		t.Errorf("pr_opened on a ticket in review changed its pull request to %s", got.PullRequestURL)
	}
	c.send(t, id, "merged", map[string]any{"pr_number": 2, "commit_sha": "0000002"}, nil)
	got := c.read(t, id)
	if got.PullRequestURL != "https://example.com/pulls/2" || got.Branch != "second" || got.CommitSHA != "0000002" ||
		got.CompletionSummary != "built it" || got.Verification != "ran the tests" {
		t.Errorf("after merged: %+v, want pull request 2, its branch and commit, and the agent's summary and verification", got)
	}

	// No pr_opened event for the pull request that merged.
	id = c.ticketIn(t, "in_progress")
	c.post(t, id, "complete", map[string]any{"summary": "built it", "pr_url": "https://example.com/pulls/3", "branch": "third"}).expectStatus(t, http.StatusOK)
	c.send(t, id, "merged", map[string]any{"pr_number": 4, "commit_sha": "0000004"}, nil)
	got = c.read(t, id)
	if got.PullRequestURL != "https://example.com/pulls/3" || got.Branch != "third" || got.CommitSHA != "0000004" {
		t.Errorf("after merged with no pr_opened: %+v, want the recorded pull request and the merge commit", got)
	}
}

// With the setting off, which is the default, no event of any type changes a
// ticket's status, whatever status it is in.
func TestEventsNeverChangeStatusWithMergedMeansDoneOff(t *testing.T) {
	for name, c := range map[string]*closing{
		"never set":  {events: newEvents(t)},
		"turned off": newClosing(t, false),
		"turned on and off again": func() *closing {
			c := newClosing(t, true)
			c.ts.do(http.MethodPatch, "/api/v1/projects/"+c.project.Slug, c.project.APIKey, map[string]any{
				"settings": map[string]any{"merged_means_done": false},
			}).expectStatus(t, http.StatusOK)
			return c
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			statuses := []string{"in_progress", "in_review"}
			if name == "never set" {
				statuses = append(append([]string{}, openStatuses...), "done", "cancelled")
			}
			for _, from := range statuses {
				id := c.ticketIn(t, from)
				before := c.read(t, id)
				for eventType, data := range validEventData() {
					status, event := c.send(t, id, eventType, data, nil)
					if status != http.StatusCreated || event.Transition != nil {
						t.Errorf("%s on a %s ticket answered %d with transition %+v, want 201 and none", eventType, from, status, event.Transition)
					}
				}
				if after := c.read(t, id); after != before {
					t.Errorf("events changed a %s ticket:\n before %+v\n after  %+v", from, before, after)
				}
				if moves := c.moves(t, id); len(moves) != 0 {
					t.Errorf("events on a %s ticket logged moves: %+v", from, moves)
				}
			}
		})
	}
}

// With the setting on, the event types other than pr_opened and merged still
// move nothing.
func TestMergedMeansDoneOtherEventTypesMoveNothing(t *testing.T) {
	c := newClosing(t, true)
	for _, from := range []string{"in_progress", "in_review"} {
		id := c.ticketIn(t, from)
		before := c.read(t, id)
		for eventType, data := range validEventData() {
			if eventType == "pr_opened" || eventType == "merged" {
				continue
			}
			if _, event := c.send(t, id, eventType, data, nil); event.Transition != nil {
				t.Errorf("%s on a %s ticket made the transition %+v", eventType, from, event.Transition)
			}
		}
		if after := c.read(t, id); after != before {
			t.Errorf("events changed a %s ticket:\n before %+v\n after  %+v", from, before, after)
		}
	}
}
