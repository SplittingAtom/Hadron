package api_test

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
)

type bulkResult struct {
	Ref       string    `json:"ref"`
	TicketID  string    `json:"ticket_id"`
	DisplayID string    `json:"display_id"`
	OK        bool      `json:"ok"`
	Status    string    `json:"status"`
	Labels    *[]string `json:"labels"`
	Error     *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type bulkResponse struct {
	Results   []bulkResult `json:"results"`
	Succeeded int          `json:"succeeded"`
	Failed    int          `json:"failed"`
}

// bulk posts to a bulk endpoint and expects per-ticket results.
func (l *lifecycle) bulk(t *testing.T, action string, body map[string]any) bulkResponse {
	t.Helper()
	var out bulkResponse
	l.ts.do(http.MethodPost, l.base+"/bulk/"+action, l.project.APIKey, body).expectStatus(t, http.StatusOK).decodeData(t, &out)
	if out.Succeeded+out.Failed != len(out.Results) {
		t.Errorf("succeeded %d + failed %d does not add up to %d results", out.Succeeded, out.Failed, len(out.Results))
	}
	return out
}

// refused posts a bulk request that is itself wrong and returns the message.
func (l *lifecycle) refused(t *testing.T, action string, body any) string {
	t.Helper()
	resp := l.ts.do(http.MethodPost, l.base+"/bulk/"+action, l.project.APIKey, body).expectStatus(t, http.StatusBadRequest)
	if code := resp.errorCode(t); code != "BAD_REQUEST" {
		t.Errorf("code = %s, want BAD_REQUEST", code)
	}
	return resp.errorMessage(t)
}

func (l *lifecycle) delete(t *testing.T, id string) {
	t.Helper()
	l.ts.do(http.MethodDelete, l.base+"/"+id, l.project.APIKey, nil).expectStatus(t, http.StatusNoContent)
}

// wantResult checks one result: the reference as sent, the ticket it named,
// and either success or the error code with a message containing wantMessage.
func wantResult(t *testing.T, got bulkResult, ref, ticketID, wantCode, wantMessage string) {
	t.Helper()
	if got.Ref != ref {
		t.Errorf("ref = %q, want %q", got.Ref, ref)
	}
	if got.TicketID != ticketID {
		t.Errorf("%s: ticket_id = %q, want %q", ref, got.TicketID, ticketID)
	}
	if wantCode == "" {
		if !got.OK || got.Error != nil {
			t.Errorf("%s: result = %+v (error %+v), want ok", ref, got, got.Error)
		}
		return
	}
	if got.OK || got.Error == nil {
		t.Fatalf("%s: result = %+v, want a %s error", ref, got, wantCode)
	}
	if got.Error.Code != wantCode || !strings.Contains(got.Error.Message, wantMessage) {
		t.Errorf("%s: error = %s %q, want %s containing %q", ref, got.Error.Code, got.Error.Message, wantCode, wantMessage)
	}
}

const unknownUUID = "00000000-0000-4000-8000-000000000000"

func TestBulkTransition(t *testing.T) {
	l := newLifecycle(t)

	t.Run("each ticket gets its own result and a failure does not stop the others", func(t *testing.T) {
		first := l.get(t, l.ticketIn(t, "backlog"))
		second := l.ticketIn(t, "backlog")
		done := l.ticketIn(t, "done")
		deleted := l.get(t, l.ticketIn(t, "backlog"))
		l.delete(t, deleted.ID)
		last := l.ticketIn(t, "backlog")

		lower := strings.ToLower(first.DisplayID)
		out := l.bulk(t, "transition", map[string]any{
			"status":  "ready",
			"tickets": []string{lower, done, "ZZZ-999", second, unknownUUID, deleted.DisplayID, first.ID, last},
		})

		// first.ID repeats the first entry, so there are seven results.
		if len(out.Results) != 7 || out.Succeeded != 3 || out.Failed != 4 {
			t.Fatalf("results %d, succeeded %d, failed %d; want 7, 3, 4: %+v", len(out.Results), out.Succeeded, out.Failed, out.Results)
		}
		wantResult(t, out.Results[0], lower, first.ID, "", "")
		wantResult(t, out.Results[1], done, done, "BAD_REQUEST", "invalid transition from done to ready: a done ticket is closed")
		wantResult(t, out.Results[2], "ZZZ-999", "", "NOT_FOUND", "invalid or unknown ticket ID")
		wantResult(t, out.Results[3], second, second, "", "")
		wantResult(t, out.Results[4], unknownUUID, "", "NOT_FOUND", "invalid or unknown ticket ID")
		wantResult(t, out.Results[5], deleted.DisplayID, deleted.ID, "DELETED", "was deleted")
		wantResult(t, out.Results[6], last, last, "", "")

		if out.Results[0].DisplayID != first.DisplayID || out.Results[0].Status != "ready" {
			t.Errorf("first result = %+v, want display id %s and status ready", out.Results[0], first.DisplayID)
		}
		for _, id := range []string{first.ID, second, last} {
			if got := l.get(t, id).Status; got != "ready" {
				t.Errorf("ticket %s is %s, want ready", id, got)
			}
		}
		if got := l.get(t, done).Status; got != "done" {
			t.Errorf("done ticket is %s, want it untouched", got)
		}
		if got := l.get(t, deleted.ID).Status; got != "backlog" {
			t.Errorf("deleted ticket is %s, want it untouched", got)
		}
	})

	t.Run("a refusal carries the message of the single endpoint", func(t *testing.T) {
		for _, status := range []string{"done", "cancelled", "in_progress"} {
			single, bulk := l.ticketIn(t, status), l.ticketIn(t, status)
			want := l.transition(t, single, map[string]any{"status": "ready"}).expectStatus(t, http.StatusBadRequest).errorMessage(t)
			out := l.bulk(t, "transition", map[string]any{"status": "ready", "tickets": []string{bulk}})
			wantResult(t, out.Results[0], bulk, bulk, "BAD_REQUEST", want)
			if out.Results[0].Error != nil && out.Results[0].Error.Message != want {
				t.Errorf("%s: bulk message %q, single message %q", status, out.Results[0].Error.Message, want)
			}
		}
	})

	t.Run("a closed ticket cannot be reopened in bulk", func(t *testing.T) {
		for _, closed := range []string{"done", "cancelled"} {
			id := l.ticketIn(t, closed)
			for _, target := range []string{"backlog", "ready", "in_progress", "in_review", "changes_requested"} {
				out := l.bulk(t, "transition", map[string]any{"status": target, "tickets": []string{id}, "reason": "reopen", "agent_id": "owner"})
				wantResult(t, out.Results[0], id, id, "BAD_REQUEST", "ticket is closed")
			}
			if got := l.get(t, id).Status; got != closed {
				t.Errorf("%s ticket is now %s", closed, got)
			}
		}
	})

	t.Run("cancelling needs a reason and records who and why", func(t *testing.T) {
		a, b := l.ticketIn(t, "ready"), l.ticketIn(t, "in_progress")

		out := l.bulk(t, "transition", map[string]any{"status": "cancelled", "tickets": []string{a, b}})
		for i, id := range []string{a, b} {
			wantResult(t, out.Results[i], id, id, "BAD_REQUEST", "reason is required to cancel a ticket")
		}
		if l.get(t, a).Status != "ready" || l.get(t, b).Status != "in_progress" {
			t.Error("a cancel without a reason changed a ticket")
		}

		out = l.bulk(t, "transition", map[string]any{
			"status": "cancelled", "reason": "superseded by the rewrite", "agent_id": "planner-1", "tickets": []string{a, b},
		})
		if out.Succeeded != 2 {
			t.Fatalf("results = %+v, want both cancelled", out.Results)
		}
		for _, id := range []string{a, b} {
			got := l.get(t, id)
			if got.Status != "cancelled" || got.ClosedBy != "planner-1" || got.ClosedAt == nil {
				t.Errorf("ticket = %+v, want cancelled by planner-1", got)
			}
			if log := strings.Join(l.logMessages(t, id), "\n"); !strings.Contains(log, "Cancelled by planner-1: superseded by the rewrite") {
				t.Errorf("log does not record the cancel: %s", log)
			}
		}
	})

	t.Run("closed_by is the key when the request names nobody", func(t *testing.T) {
		id := l.ticketIn(t, "in_review")
		l.bulk(t, "transition", map[string]any{"status": "done", "tickets": []string{id}})
		if got := l.get(t, id); got.Status != "done" || got.ClosedBy != "default" {
			t.Errorf("ticket = %+v, want done, closed by the key's name", got)
		}
	})

	t.Run("a request that is itself wrong is 400 and changes nothing", func(t *testing.T) {
		id := l.ticketIn(t, "backlog")
		tooMany := make([]string, 101)
		for i := range tooMany {
			tooMany[i] = id
		}
		cases := []struct {
			name string
			body any
			want string
		}{
			{"no tickets", map[string]any{"status": "ready"}, "tickets: expected a list"},
			{"an empty list", map[string]any{"status": "ready", "tickets": []string{}}, "tickets: expected a list"},
			{"too many tickets", map[string]any{"status": "ready", "tickets": tooMany}, "at most 100 tickets in one request, got 101"},
			{"no status", map[string]any{"tickets": []string{id}}, "status: expected one of backlog, ready"},
			{"an unknown status", map[string]any{"status": "reopened", "tickets": []string{id}}, `status: "reopened" is not a valid ticket status; valid values are backlog, ready, `},
			{"an unknown field", map[string]any{"status": "ready", "ticket": []string{id}}, "ticket: unknown field; accepted fields are tickets, status, reason, agent_id"},
			{"a list that is not strings", map[string]any{"status": "ready", "tickets": []int{1}}, "tickets[0]: expected a string, got a number"},
			{"a body that is not an object", []string{id}, "the request body: expected a JSON object {tickets, status, reason?, agent_id?}, got a list"},
			{"an agent_id too long to record", map[string]any{"status": "ready", "tickets": []string{id}, "agent_id": strings.Repeat("a", 256)}, "agent_id must be 255 characters or fewer"},
		}
		for _, tc := range cases {
			if msg := l.refused(t, "transition", tc.body); !strings.Contains(msg, tc.want) {
				t.Errorf("%s: message %q, want it to contain %q", tc.name, msg, tc.want)
			}
		}
		if got := l.get(t, id).Status; got != "backlog" {
			t.Errorf("ticket is %s after refused requests, want backlog", got)
		}
	})

	t.Run("exactly 100 tickets are accepted", func(t *testing.T) {
		id := l.ticketIn(t, "backlog")
		refs := make([]string, 100)
		for i := range refs {
			refs[i] = id
		}
		out := l.bulk(t, "transition", map[string]any{"status": "ready", "tickets": refs})
		if len(out.Results) != 1 || out.Succeeded != 1 {
			t.Errorf("results = %+v, want the one ticket handled once", out.Results)
		}
	})

	t.Run("a ticket of another project is unknown", func(t *testing.T) {
		other := l.ts.newTicket(l.ts.newProject(), "Someone else's ticket")
		out := l.bulk(t, "transition", map[string]any{"status": "ready", "tickets": []string{other}})
		wantResult(t, out.Results[0], other, "", "NOT_FOUND", "invalid or unknown ticket ID")
	})
}

type labelledTicket struct {
	Labels    []string `json:"labels"`
	UpdatedAt string   `json:"updated_at"`
}

func (l *lifecycle) labelled(t *testing.T, id string) labelledTicket {
	t.Helper()
	var out labelledTicket
	l.ts.do(http.MethodGet, l.base+"/"+id, l.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (l *lifecycle) ticketWithLabels(t *testing.T, labels ...string) string {
	t.Helper()
	var out struct {
		ID string `json:"id"`
	}
	l.ts.do(http.MethodPost, l.base, l.project.APIKey, map[string]any{
		"title": "Labelled ticket", "description": "d", "labels": labels,
	}).expectStatus(t, http.StatusCreated).decodeData(t, &out)
	return out.ID
}

func TestBulkLabel(t *testing.T) {
	l := newLifecycle(t)

	t.Run("adds and removes on every ticket, keeping the others", func(t *testing.T) {
		a := l.ticketWithLabels(t, "p1", "backend", "stale")
		b := l.ts.newTicket(l.project, "No labels yet")
		done := l.ticketIn(t, "done")
		deleted := l.ticketWithLabels(t, "stale")
		l.delete(t, deleted)

		out := l.bulk(t, "label", map[string]any{
			"tickets": []string{a, b, "NOPE-1", deleted, done},
			"add":     []string{"v0.2", " backend ", "v0.2"},
			"remove":  []string{"stale", "never-there"},
		})
		if out.Succeeded != 3 || out.Failed != 2 {
			t.Fatalf("results = %+v, want 3 ok and 2 failed", out.Results)
		}
		wantResult(t, out.Results[0], a, a, "", "")
		wantResult(t, out.Results[1], b, b, "", "")
		wantResult(t, out.Results[2], "NOPE-1", "", "NOT_FOUND", "invalid or unknown ticket ID")
		wantResult(t, out.Results[3], deleted, deleted, "DELETED", "was deleted")
		wantResult(t, out.Results[4], done, done, "", "")

		if got := strings.Join(l.labelled(t, a).Labels, ","); got != "p1,backend,v0.2" {
			t.Errorf("labels of a = %s, want p1,backend,v0.2", got)
		}
		if out.Results[0].Labels == nil || strings.Join(*out.Results[0].Labels, ",") != "p1,backend,v0.2" {
			t.Errorf("result labels = %v, want the labels after the change", out.Results[0].Labels)
		}
		for _, id := range []string{b, done} {
			if got := strings.Join(l.labelled(t, id).Labels, ","); got != "v0.2,backend" {
				t.Errorf("labels of %s = %s, want v0.2,backend", id, got)
			}
		}
		if got := strings.Join(l.labelled(t, deleted).Labels, ","); got != "stale" {
			t.Errorf("labels of the deleted ticket = %s, want them untouched", got)
		}
	})

	t.Run("sending it again changes nothing", func(t *testing.T) {
		id := l.ticketWithLabels(t, "p1")
		body := map[string]any{"tickets": []string{id}, "add": []string{"v0.2"}, "remove": []string{"gone"}}
		l.bulk(t, "label", body)
		before := l.labelled(t, id)

		out := l.bulk(t, "label", body)
		after := l.labelled(t, id)
		if out.Succeeded != 1 || strings.Join(after.Labels, ",") != "p1,v0.2" {
			t.Errorf("second call: results %+v, labels %v", out.Results, after.Labels)
		}
		if after.UpdatedAt != before.UpdatedAt {
			t.Errorf("updated_at moved from %s to %s on a call that changed nothing", before.UpdatedAt, after.UpdatedAt)
		}
	})

	t.Run("removing the last label leaves an empty list", func(t *testing.T) {
		id := l.ticketWithLabels(t, "only")
		out := l.bulk(t, "label", map[string]any{"tickets": []string{id}, "remove": []string{"only"}})
		if out.Results[0].Labels == nil || len(*out.Results[0].Labels) != 0 {
			t.Errorf("result labels = %v, want an empty list", out.Results[0].Labels)
		}
		if got := l.labelled(t, id).Labels; len(got) != 0 {
			t.Errorf("labels = %v, want none", got)
		}
	})

	t.Run("edits made at the same moment are all kept", func(t *testing.T) {
		id := l.ticketWithLabels(t, "base")
		const writers = 24
		var wg sync.WaitGroup
		for i := 0; i < writers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				resp := l.ts.do(http.MethodPost, l.base+"/bulk/label", l.project.APIKey,
					map[string]any{"tickets": []string{id}, "add": []string{fmt.Sprintf("w%02d", i)}})
				if resp.Status != http.StatusOK {
					t.Errorf("writer %d: status %d: %s", i, resp.Status, resp.Body)
				}
			}(i)
		}
		wg.Wait()

		got := l.labelled(t, id).Labels
		sort.Strings(got)
		if len(got) != writers+1 {
			t.Fatalf("ticket has %d labels, want %d: an edit was lost: %v", len(got), writers+1, got)
		}
	})

	t.Run("a request that is itself wrong is 400", func(t *testing.T) {
		id := l.ticketWithLabels(t, "p1")
		cases := []struct {
			name string
			body map[string]any
			want string
		}{
			{"no tickets", map[string]any{"add": []string{"x"}}, "tickets: expected a list"},
			{"nothing to add or remove", map[string]any{"tickets": []string{id}}, "add: expected labels to add, labels to remove, or both"},
			{"an empty label", map[string]any{"tickets": []string{id}, "add": []string{"x", "  "}}, "add[1]: expected a label"},
			{"an empty label to remove", map[string]any{"tickets": []string{id}, "remove": []string{""}}, "remove[0]: expected a label"},
			{"a label too long", map[string]any{"tickets": []string{id}, "add": []string{strings.Repeat("x", 256)}}, "add[0]: a label is 255 characters or fewer"},
			{"a label both added and removed", map[string]any{"tickets": []string{id}, "add": []string{"a", "b"}, "remove": []string{"b"}}, `add[1]: "b" is also in remove`},
			{"the field of PATCH", map[string]any{"tickets": []string{id}, "labels": []string{"x"}}, "labels: unknown field; accepted fields are tickets, add, remove"},
		}
		for _, tc := range cases {
			if msg := l.refused(t, "label", tc.body); !strings.Contains(msg, tc.want) {
				t.Errorf("%s: message %q, want it to contain %q", tc.name, msg, tc.want)
			}
		}
		if got := strings.Join(l.labelled(t, id).Labels, ","); got != "p1" {
			t.Errorf("labels = %s after refused requests, want p1", got)
		}
	})
}

type linkedTicket struct {
	Links []struct {
		Type      string `json:"type"`
		Direction string `json:"direction"`
		TicketID  string `json:"ticket_id"`
	} `json:"links"`
}

func (l *lifecycle) links(t *testing.T, id string) linkedTicket {
	t.Helper()
	var out linkedTicket
	l.ts.do(http.MethodGet, l.base+"/"+id, l.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func TestBulkLink(t *testing.T) {
	l := newLifecycle(t)

	t.Run("links every listed ticket to the target", func(t *testing.T) {
		epic := l.get(t, l.ts.newTicket(l.project, "The epic"))
		a, b := l.ts.newTicket(l.project, "Part one"), l.ts.newTicket(l.project, "Part two")
		deleted := l.ts.newTicket(l.project, "Dropped part")
		l.delete(t, deleted)

		out := l.bulk(t, "link", map[string]any{
			"tickets":   []string{a, epic.ID, "NOPE-7", deleted, b},
			"ticket_id": strings.ToLower(epic.DisplayID),
			"link_type": "related",
		})
		if out.Succeeded != 2 || out.Failed != 3 {
			t.Fatalf("results = %+v, want 2 ok and 3 failed", out.Results)
		}
		wantResult(t, out.Results[0], a, a, "", "")
		wantResult(t, out.Results[1], epic.ID, epic.ID, "BAD_REQUEST", "a ticket cannot be linked to itself")
		wantResult(t, out.Results[2], "NOPE-7", "", "NOT_FOUND", "invalid or unknown ticket ID")
		wantResult(t, out.Results[3], deleted, deleted, "DELETED", "was deleted")
		wantResult(t, out.Results[4], b, b, "", "")

		for _, id := range []string{a, b} {
			links := l.links(t, id).Links
			if len(links) != 1 || links[0].Type != "related" || links[0].Direction != "out" || links[0].TicketID != epic.ID {
				t.Errorf("links of %s = %+v, want one related link out to the epic", id, links)
			}
			if log := strings.Join(l.logMessages(t, id), "\n"); !strings.Contains(log, "Linked as related to "+epic.DisplayID) {
				t.Errorf("log of %s does not record the link: %s", id, log)
			}
		}
		if links := l.links(t, epic.ID).Links; len(links) != 2 {
			t.Errorf("the epic has %d links, want 2 coming in: %+v", len(links), links)
		}
		if links := l.links(t, deleted).Links; len(links) != 0 {
			t.Errorf("the deleted ticket was linked: %+v", links)
		}

		// Sending it again leaves one link per ticket.
		l.bulk(t, "link", map[string]any{"tickets": []string{a, b}, "ticket_id": epic.ID, "link_type": "related"})
		if links := l.links(t, a).Links; len(links) != 1 {
			t.Errorf("a has %d links after a repeat, want 1", len(links))
		}
	})

	t.Run("a target that cannot be linked to fails the request", func(t *testing.T) {
		a := l.ts.newTicket(l.project, "Source")
		deleted := l.ts.newTicket(l.project, "Deleted target")
		l.delete(t, deleted)

		resp := l.ts.do(http.MethodPost, l.base+"/bulk/link", l.project.APIKey,
			map[string]any{"tickets": []string{a}, "ticket_id": "NOPE-1", "link_type": "related"}).expectStatus(t, http.StatusNotFound)
		if msg := resp.errorMessage(t); msg != "invalid or unknown target ticket ID" {
			t.Errorf("unknown target: message %q", msg)
		}
		resp = l.ts.do(http.MethodPost, l.base+"/bulk/link", l.project.APIKey,
			map[string]any{"tickets": []string{a}, "ticket_id": deleted, "link_type": "related"}).expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "DELETED" {
			t.Errorf("deleted target: code %s, want DELETED", code)
		}

		target := l.ts.newTicket(l.project, "Target")
		cases := []struct {
			name string
			body map[string]any
			want string
		}{
			{"no tickets", map[string]any{"ticket_id": target, "link_type": "related"}, "tickets: expected a list"},
			{"no target", map[string]any{"tickets": []string{a}, "link_type": "related"}, "ticket_id: expected the display id or UUID"},
			{"no link type", map[string]any{"tickets": []string{a}, "ticket_id": target}, "link_type: expected duplicates, supersedes or related"},
			{"an unknown link type", map[string]any{"tickets": []string{a}, "ticket_id": target, "link_type": "blocks"}, `link_type: "blocks" is not a valid link type; valid values are duplicates, supersedes, related`},
		}
		for _, tc := range cases {
			if msg := l.refused(t, "link", tc.body); !strings.Contains(msg, tc.want) {
				t.Errorf("%s: message %q, want it to contain %q", tc.name, msg, tc.want)
			}
		}
		if links := l.links(t, a).Links; len(links) != 0 {
			t.Errorf("refused requests linked the ticket: %+v", links)
		}
	})
}

func TestBulkClose(t *testing.T) {
	l := newLifecycle(t)
	const pr = "https://github.com/example/repo/pull/12"

	t.Run("closes tickets in progress and in review with shared evidence", func(t *testing.T) {
		working := l.ticketIn(t, "in_progress")
		reviewed, before := l.inReviewWithEvidence(t)

		out := l.bulk(t, "close", map[string]any{
			"tickets": []string{working, reviewed},
			"summary": "Merged in pull request #12", "branch": "hdn-1-thing", "pr_url": pr,
			"commit_sha": "0123abcd", "verification": "pull request #12 is merged", "agent_id": "closer-1",
		})
		if out.Succeeded != 2 {
			t.Fatalf("results = %+v (%+v), want both closed", out.Results, out.Results[0].Error)
		}
		for i, id := range []string{working, reviewed} {
			wantResult(t, out.Results[i], id, id, "", "")
			if out.Results[i].Status != "done" {
				t.Errorf("result status = %q, want done", out.Results[i].Status)
			}
			got := l.evidence(t, id)
			if got.Status != "done" || got.ClosedBy != "closer-1" || got.ClosedAt == nil {
				t.Errorf("ticket = %+v, want done and closed by closer-1", got)
			}
			if got.CompletionSummary != "Merged in pull request #12" || got.PullRequestURL != pr || got.CommitSHA != "0123abcd" ||
				got.Branch != "hdn-1-thing" || got.Verification != "pull request #12 is merged" || got.CompletedAt == nil {
				t.Errorf("evidence = %+v, want what the close sent", got)
			}
			if log := strings.Join(l.logMessages(t, id), "\n"); !strings.Contains(log, "Closed by closer-1: commit 0123abcd ("+pr+")") {
				t.Errorf("log does not record the close: %s", log)
			}
		}
		// The ticket in review was completed earlier: that moment stands, and
		// so do its criteria.
		after := l.evidence(t, reviewed)
		if !after.CompletedAt.Equal(*before.CompletedAt) || len(after.CriteriaResults) != 1 {
			t.Errorf("completed_at %v (was %v), criteria %+v", after.CompletedAt, before.CompletedAt, after.CriteriaResults)
		}
	})

	t.Run("a ticket's own evidence wins over the shared evidence", func(t *testing.T) {
		a, b := l.ticketIn(t, "in_progress"), l.ticketIn(t, "in_progress")
		out := l.bulk(t, "close", map[string]any{
			"tickets": []any{
				a,
				map[string]any{"ticket": b, "commit_sha": "bbbb2222", "pr_url": "https://github.com/example/repo/pull/13", "summary": "its own summary"},
			},
			"summary": "shared summary", "pr_url": pr, "commit_sha": "aaaa1111",
		})
		if out.Succeeded != 2 {
			t.Fatalf("results = %+v, want both closed", out.Results)
		}
		if got := l.evidence(t, a); got.CommitSHA != "aaaa1111" || got.PullRequestURL != pr || got.CompletionSummary != "shared summary" {
			t.Errorf("a = %+v, want the shared evidence", got)
		}
		if got := l.evidence(t, b); got.CommitSHA != "bbbb2222" || got.PullRequestURL != "https://github.com/example/repo/pull/13" || got.CompletionSummary != "its own summary" {
			t.Errorf("b = %+v, want its own evidence", got)
		}
		if got := l.evidence(t, b); got.ClosedBy != "default" {
			t.Errorf("closed_by = %q, want the key's name", got.ClosedBy)
		}
	})

	t.Run("missing evidence refuses that ticket only and leaves it as it was", func(t *testing.T) {
		good := l.ticketIn(t, "in_progress")
		noCommit := l.ticketIn(t, "in_progress")
		noSummary := l.ticketIn(t, "in_progress")
		reviewed, before := l.inReviewWithEvidence(t)
		noPR, _ := l.inReviewWithEvidence(t)
		badURL := l.ticketIn(t, "in_progress")

		out := l.bulk(t, "close", map[string]any{
			"tickets": []any{
				map[string]any{"ticket": good, "summary": "done", "commit_sha": "cafe0001", "pr_url": pr},
				map[string]any{"ticket": noCommit, "summary": "done", "pr_url": pr},
				map[string]any{"ticket": noSummary, "commit_sha": "cafe0002", "pr_url": pr},
				// In review, so the summary of its completion stands.
				map[string]any{"ticket": reviewed, "commit_sha": "cafe0003", "pr_url": pr},
				// The pull request recorded on the ticket is not taken as evidence of the close.
				map[string]any{"ticket": noPR, "commit_sha": "cafe0004"},
				map[string]any{"ticket": badURL, "summary": "done", "commit_sha": "cafe0005", "pr_url": "12"},
			},
		})
		if out.Succeeded != 2 || out.Failed != 4 {
			t.Fatalf("results = %+v, want 2 ok and 4 failed", out.Results)
		}
		wantResult(t, out.Results[0], good, good, "", "")
		wantResult(t, out.Results[1], noCommit, noCommit, "BAD_REQUEST", "was not closed: commit_sha required")
		wantResult(t, out.Results[2], noSummary, noSummary, "BAD_REQUEST", "was not closed: summary required")
		wantResult(t, out.Results[3], reviewed, reviewed, "", "")
		wantResult(t, out.Results[4], noPR, noPR, "BAD_REQUEST", "was not closed: pr_url required")
		wantResult(t, out.Results[5], badURL, badURL, "BAD_REQUEST", "pr_url must be the URL of the pull request")

		for _, id := range []string{noCommit, noSummary, badURL} {
			if got := l.evidence(t, id); got.Status != "in_progress" || got.CommitSHA != "" || got.PullRequestURL != "" || got.CompletedAt != nil {
				t.Errorf("refused ticket = %+v, want it in progress with no evidence", got)
			}
		}
		if got := l.evidence(t, noPR); got.Status != "in_review" || got.CommitSHA != "feedbeef" {
			t.Errorf("refused ticket in review = %+v, want it untouched", got)
		}
		if got := l.evidence(t, reviewed); got.Status != "done" || got.CompletionSummary != before.CompletionSummary || got.CommitSHA != "cafe0003" {
			t.Errorf("reviewed ticket = %+v, want done with its summary kept and the new commit", got)
		}
	})

	t.Run("only a ticket in progress or in review can be closed", func(t *testing.T) {
		evidence := func(refs ...string) map[string]any {
			return map[string]any{"tickets": refs, "summary": "done", "commit_sha": "cafe0001", "pr_url": pr}
		}
		for _, status := range []string{"backlog", "ready", "assigned", "blocked", "changes_requested", "cancelled"} {
			tk := l.get(t, l.ticketIn(t, status))
			out := l.bulk(t, "close", evidence(tk.ID))
			wantResult(t, out.Results[0], tk.ID, tk.ID, "BAD_REQUEST",
				tk.DisplayID+" is "+status+": only a ticket that is in progress or in review can be closed")
			if got := l.evidence(t, tk.ID); got.Status != status || got.CommitSHA != "" {
				t.Errorf("%s ticket = %+v, want it untouched", status, got)
			}
		}

		done := l.get(t, l.ticketIn(t, "done"))
		closedAt := done.ClosedAt
		deleted := l.ticketIn(t, "in_progress")
		l.delete(t, deleted)
		out := l.bulk(t, "close", evidence(done.ID, deleted, "NOPE-3"))
		wantResult(t, out.Results[0], done.ID, done.ID, "BAD_REQUEST", done.DisplayID+" is already done")
		wantResult(t, out.Results[1], deleted, deleted, "DELETED", "was deleted")
		wantResult(t, out.Results[2], "NOPE-3", "", "NOT_FOUND", "invalid or unknown ticket ID")
		if got := l.evidence(t, done.ID); got.CommitSHA != "" || !got.ClosedAt.Equal(*closedAt) {
			t.Errorf("done ticket = %+v, want it untouched", got)
		}
		if got := l.evidence(t, deleted); got.Status != "in_progress" {
			t.Errorf("deleted ticket is %s, want in_progress", got.Status)
		}
	})

	t.Run("a ticket listed twice is closed once", func(t *testing.T) {
		tk := l.get(t, l.ticketIn(t, "in_progress"))
		out := l.bulk(t, "close", map[string]any{
			"tickets": []any{tk.DisplayID, map[string]any{"ticket": tk.ID, "commit_sha": "second"}},
			"summary": "done", "commit_sha": "first", "pr_url": pr,
		})
		if len(out.Results) != 1 || out.Succeeded != 1 {
			t.Fatalf("results = %+v, want one", out.Results)
		}
		if got := l.evidence(t, tk.ID); got.CommitSHA != "first" {
			t.Errorf("commit = %s, want the first entry's", got.CommitSHA)
		}
	})

	t.Run("a request that is itself wrong is 400 and changes nothing", func(t *testing.T) {
		id := l.ticketIn(t, "in_progress")
		cases := []struct {
			name string
			body map[string]any
			want string
		}{
			{"no tickets", map[string]any{"summary": "done", "commit_sha": "c", "pr_url": pr}, "tickets: expected a list"},
			{"an entry that is neither a reference nor an object", map[string]any{"tickets": []any{7}}, "tickets[0]: expected a ticket reference or {ticket, summary"},
			{"an unknown field in an entry", map[string]any{"tickets": []any{map[string]any{"ticket": id, "pr": pr}}}, `tickets[0]: expected a ticket reference or {ticket, summary, branch, pr_url, commit_sha, verification, evidence}: json: unknown field "pr"`},
			{"an unknown field", map[string]any{"tickets": []string{id}, "pull_request_url": pr}, "pull_request_url: unknown field; accepted fields are tickets, summary, branch, pr_url, commit_sha, verification, evidence, agent_id"},
			{"an agent_id too long to record", map[string]any{"tickets": []string{id}, "summary": "done", "commit_sha": "c", "pr_url": pr, "agent_id": strings.Repeat("a", 256)}, "agent_id must be 255 characters or fewer"},
		}
		for _, tc := range cases {
			if msg := l.refused(t, "close", tc.body); !strings.Contains(msg, tc.want) {
				t.Errorf("%s: message %q, want it to contain %q", tc.name, msg, tc.want)
			}
		}
		if got := l.evidence(t, id); got.Status != "in_progress" || got.CommitSHA != "" {
			t.Errorf("ticket = %+v after refused requests, want it untouched", got)
		}
	})
}

// TestBulkNeedsAKey: the bulk endpoints are writes like any other.
func TestBulkNeedsAKey(t *testing.T) {
	l := newLifecycle(t)
	id := l.ticketIn(t, "backlog")
	for _, action := range []string{"transition", "label", "link", "close"} {
		l.ts.do(http.MethodPost, l.base+"/bulk/"+action, "", map[string]any{"tickets": []string{id}, "status": "ready"}).
			expectStatus(t, http.StatusUnauthorized)
	}
	if got := l.get(t, id).Status; got != "backlog" {
		t.Errorf("ticket is %s, want backlog", got)
	}

	// From the web UI, which sends no key, the actor is web_ui.
	review := l.ticketIn(t, "in_review")
	var out bulkResponse
	l.ts.doWithHeaders(http.MethodPost, l.base+"/bulk/transition", "",
		map[string]any{"tickets": []string{review}, "status": "done"}, l.ts.browserHeaders()).
		expectStatus(t, http.StatusOK).decodeData(t, &out)
	if got := l.get(t, review); got.Status != "done" || got.ClosedBy != "web_ui" {
		t.Errorf("ticket = %+v, want done, closed by web_ui", got)
	}
}
