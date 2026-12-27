package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

type reopenTicket struct {
	ID                string     `json:"id"`
	DisplayID         string     `json:"display_id"`
	Status            string     `json:"status"`
	ClosedAt          *time.Time `json:"closed_at"`
	ClosedBy          string     `json:"closed_by"`
	CompletedAt       *time.Time `json:"completed_at"`
	StartedAt         *time.Time `json:"started_at"`
	AssignedTo        string     `json:"assigned_to"`
	AgentProvider     string     `json:"agent_provider"`
	Attempts          int        `json:"attempts"`
	CompletionSummary string     `json:"completion_summary"`
	CommitSHA         string     `json:"commit_sha"`
	CriteriaResults   []struct {
		CriterionID string `json:"criterion_id"`
		Passed      bool   `json:"passed"`
	} `json:"criteria_results"`
}

type reopenLogEntry struct {
	EventType string            `json:"event_type"`
	Message   string            `json:"message"`
	Metadata  map[string]string `json:"metadata"`
}

// reopening drives one project's tickets to a closed status and back.
type reopening struct {
	*lifecycle
	owner string
}

func newReopening(t *testing.T) *reopening {
	l := newLifecycle(t)
	return &reopening{lifecycle: l, owner: l.ts.newOwnerKey(l.project, "owner")}
}

func (r *reopening) read(t *testing.T, id string) reopenTicket {
	t.Helper()
	var out reopenTicket
	r.ts.do(http.MethodGet, r.base+"/"+id, r.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (r *reopening) reopen(id, key string, body map[string]any) *apiResponse {
	return r.ts.do(http.MethodPost, r.base+"/"+id+"/reopen", key, body)
}

// reopenedEntries returns the ticket's log entries of type "reopened".
func (r *reopening) reopenedEntries(t *testing.T, id string) []reopenLogEntry {
	t.Helper()
	var all, out []reopenLogEntry
	r.ts.do(http.MethodGet, r.base+"/"+id+"/log?per_page=100", r.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &all)
	for _, e := range all {
		if e.EventType == "reopened" {
			out = append(out, e)
		}
	}
	return out
}

// TestOwnerReopensDoneTicket: an owner key returns a done ticket to ready. The
// close fields and the assignment are cleared, the earlier values are in the
// log with the reason, and the evidence of the earlier attempt is kept.
func TestOwnerReopensDoneTicket(t *testing.T) {
	r := newReopening(t)
	id := r.ts.newTicket(r.project, "Shipped, then found wanting")
	step := func(action string, body map[string]any) {
		t.Helper()
		r.post(t, id, action, body).expectStatus(t, http.StatusOK)
	}
	step("transition", map[string]any{"status": "ready"})
	step("claim", map[string]any{"agent_id": "agent-1", "agent_provider": "test"})
	step("criteria/ac-1", map[string]any{"passed": true, "notes": "checked"})
	step("complete", map[string]any{"summary": "built it", "commit_sha": "abc1234"})
	step("transition", map[string]any{"status": "done", "agent_id": "reviewer-1"})

	before := r.read(t, id)
	if before.Status != "done" || before.ClosedAt == nil || before.ClosedBy != "reviewer-1" || before.CompletedAt == nil || before.AssignedTo != "agent-1" {
		t.Fatalf("before the reopen: %+v", before)
	}

	var answered reopenTicket
	r.reopen(id, r.owner, map[string]any{"reason": "  the fix did not hold in production  "}).
		expectStatus(t, http.StatusOK).decodeData(t, &answered)
	after := r.read(t, id)
	for name, got := range map[string]reopenTicket{"the response": answered, "the ticket": after} {
		if got.Status != "ready" {
			t.Errorf("%s: status = %s, want ready", name, got.Status)
		}
		if got.ClosedAt != nil || got.ClosedBy != "" {
			t.Errorf("%s: closed_at = %v, closed_by = %q; want both cleared", name, got.ClosedAt, got.ClosedBy)
		}
		if got.CompletedAt != nil {
			t.Errorf("%s: completed_at = %v, want it cleared", name, got.CompletedAt)
		}
		if got.AssignedTo != "" || got.AgentProvider != "" {
			t.Errorf("%s: still assigned to %q (%q)", name, got.AssignedTo, got.AgentProvider)
		}
		// The record of the earlier attempt stays.
		if got.CompletionSummary != "built it" || got.CommitSHA != "abc1234" || got.Attempts != 1 ||
			len(got.CriteriaResults) != 1 || !got.CriteriaResults[0].Passed {
			t.Errorf("%s: the earlier attempt's record changed: %+v", name, got)
		}
	}

	entries := r.reopenedEntries(t, id)
	if len(entries) != 1 {
		t.Fatalf("log has %d reopened entries, want 1", len(entries))
	}
	entry := entries[0]
	if !strings.Contains(entry.Message, "Reopened by owner: the fix did not hold in production") ||
		!strings.Contains(entry.Message, "was done") || !strings.Contains(entry.Message, "by reviewer-1") {
		t.Errorf("log message = %q", entry.Message)
	}
	want := map[string]string{
		"reason":       "the fix did not hold in production",
		"reopened_by":  "owner",
		"from_status":  "done",
		"closed_at":    before.ClosedAt.UTC().Format(time.RFC3339),
		"closed_by":    "reviewer-1",
		"completed_at": before.CompletedAt.UTC().Format(time.RFC3339),
		"assigned_to":  "agent-1",
	}
	for k, v := range want {
		if entry.Metadata[k] != v {
			t.Errorf("log metadata %s = %q, want %q", k, entry.Metadata[k], v)
		}
	}

	// It is ordinary ready work again: offered by next, claimed, completed and
	// closed, with new close fields.
	var next reopenTicket
	r.ts.do(http.MethodGet, r.base+"/next", r.project.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &next)
	if next.ID != id {
		t.Errorf("next = %s, want the reopened ticket", next.ID)
	}
	step("claim", map[string]any{"agent_id": "agent-2", "agent_provider": "test"})
	step("complete", map[string]any{"summary": "fixed properly"})
	step("transition", map[string]any{"status": "done", "agent_id": "reviewer-2"})
	again := r.read(t, id)
	if again.Status != "done" || again.ClosedBy != "reviewer-2" || again.ClosedAt == nil || again.ClosedAt.Before(*before.ClosedAt) ||
		again.Attempts != 2 || again.CompletionSummary != "fixed properly" {
		t.Errorf("closed a second time: %+v", again)
	}
	// And it can be reopened again; the log keeps both.
	r.reopen(id, r.owner, map[string]any{"reason": "once more", "agent_id": "chris"}).expectStatus(t, http.StatusOK)
	entries = r.reopenedEntries(t, id)
	if len(entries) != 2 {
		t.Fatalf("log has %d reopened entries after the second reopen, want 2", len(entries))
	}
	// The log is newest first.
	if entries[0].Metadata["reopened_by"] != "chris" || entries[0].Metadata["closed_by"] != "reviewer-2" || entries[1].Metadata["closed_by"] != "reviewer-1" {
		t.Errorf("the log does not keep each close: %+v", entries)
	}
}

// TestOwnerReopensCancelledTicket: a cancelled ticket comes back the same
// way, by display id, and blocks again what waited on it.
func TestOwnerReopensCancelledTicket(t *testing.T) {
	r := newReopening(t)
	id := r.ticketIn(t, "cancelled")
	before := r.read(t, id)

	var waiting reopenTicket
	r.ts.do(http.MethodPost, r.base, r.project.APIKey, map[string]any{
		"title": "Waits on it", "description": "d", "blocked_by": []string{id},
	}).expectStatus(t, http.StatusCreated).decodeData(t, &waiting)
	r.transition(t, waiting.ID, map[string]any{"status": "ready"}).expectStatus(t, http.StatusOK)

	var after reopenTicket
	r.reopen(strings.ToLower(before.DisplayID), r.owner, map[string]any{"reason": "wanted after all"}).
		expectStatus(t, http.StatusOK).decodeData(t, &after)
	if after.Status != "ready" || after.ClosedAt != nil || after.ClosedBy != "" {
		t.Fatalf("after the reopen: %+v", after)
	}
	entries := r.reopenedEntries(t, id)
	if len(entries) != 1 || entries[0].Metadata["from_status"] != "cancelled" ||
		entries[0].Metadata["closed_at"] != before.ClosedAt.UTC().Format(time.RFC3339) ||
		entries[0].Metadata["closed_by"] != before.ClosedBy || entries[0].Metadata["completed_at"] != "" {
		t.Errorf("log = %+v, want the cancelled ticket's close recorded", entries)
	}

	// Open again, it holds up the ticket that waits on it.
	r.post(t, waiting.ID, "claim", map[string]any{"agent_id": "agent-1", "agent_provider": "test"}).
		expectStatus(t, http.StatusBadRequest)
}

// TestReopenNeedsAnOwnerKey: an agent key and the web UI get 403 and change
// nothing, and neither transition nor PATCH is another way to the same result.
func TestReopenNeedsAnOwnerKey(t *testing.T) {
	r := newReopening(t)
	other := r.ts.newProject()
	otherOwner := r.ts.newOwnerKey(other, "owner")
	body := map[string]any{"reason": "let me back in"}

	for _, status := range []string{"done", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			id := r.ticketIn(t, status)
			before := r.read(t, id)

			expectOwnerKeyRequired(t, r.reopen(id, r.project.APIKey, body))
			expectOwnerKeyRequired(t, r.ts.doWithHeaders(http.MethodPost, r.base+"/"+id+"/reopen", "", body, r.ts.browserHeaders()))
			expectOwnerKeyRequired(t, r.ts.doWithHeaders(http.MethodPost, r.base+"/"+id+"/reopen", r.project.APIKey, body, r.ts.browserHeaders()))
			// Neither a key nor a browser: not let in at all.
			r.reopen(id, "", body).expectStatus(t, http.StatusUnauthorized)
			// An owner of some other project is not an owner here.
			r.reopen(id, otherOwner, body).expectStatus(t, http.StatusForbidden)

			// The other ways to change a status stay shut, for an owner key too.
			for _, key := range []string{r.project.APIKey, r.owner} {
				for _, to := range []string{"ready", "backlog", "in_progress"} {
					resp := r.ts.do(http.MethodPost, r.base+"/"+id+"/transition", key, map[string]any{"status": to, "reason": "x"}).
						expectStatus(t, http.StatusBadRequest)
					if msg := resp.errorMessage(t); !strings.Contains(msg, "reopen") {
						t.Errorf("transition refusal %q does not point to reopen", msg)
					}
				}
				r.ts.do(http.MethodPatch, r.base+"/"+id, key, map[string]any{"status": "ready"}).expectStatus(t, http.StatusBadRequest)
				r.ts.do(http.MethodPost, r.base+"/"+id+"/claim", key, map[string]any{"agent_id": "a"}).expectStatus(t, http.StatusBadRequest)
			}

			after := r.read(t, id)
			if after.Status != status || after.ClosedAt == nil || !after.ClosedAt.Equal(*before.ClosedAt) || after.ClosedBy != before.ClosedBy {
				t.Errorf("the refused requests changed the ticket: before %+v, after %+v", before, after)
			}
			if entries := r.reopenedEntries(t, id); len(entries) != 0 {
				t.Errorf("a refused reopen was logged: %+v", entries)
			}
		})
	}
}

// TestReopenRefusals covers what an owner key is refused.
func TestReopenRefusals(t *testing.T) {
	r := newReopening(t)

	t.Run("a reason is required", func(t *testing.T) {
		id := r.ticketIn(t, "done")
		for _, body := range []map[string]any{{}, {"reason": ""}, {"reason": "   "}, {"agent_id": "chris"}} {
			resp := r.reopen(id, r.owner, body).expectStatus(t, http.StatusBadRequest)
			if msg := resp.errorMessage(t); !strings.Contains(msg, "reason is required") {
				t.Errorf("message = %q", msg)
			}
		}
		r.reopen(id, r.owner, nil).expectStatus(t, http.StatusBadRequest)
		r.reopen(id, r.owner, map[string]any{"reason": 7}).expectStatus(t, http.StatusBadRequest)
		r.reopen(id, r.owner, map[string]any{"reason": "ok", "agent_id": strings.Repeat("a", 256)}).expectStatus(t, http.StatusBadRequest)
		if got := r.read(t, id); got.Status != "done" || got.ClosedAt == nil {
			t.Errorf("a refused reopen changed the ticket: %+v", got)
		}
	})

	t.Run("an open ticket is not reopened", func(t *testing.T) {
		for _, status := range openStatuses {
			id := r.ticketIn(t, status)
			resp := r.reopen(id, r.owner, map[string]any{"reason": "x"}).expectStatus(t, http.StatusBadRequest)
			if msg := resp.errorMessage(t); !strings.Contains(msg, "current: "+status) {
				t.Errorf("%s: message = %q", status, msg)
			}
			if got := r.read(t, id).Status; got != status {
				t.Errorf("%s ticket became %s", status, got)
			}
		}
	})

	t.Run("a deleted ticket is not reopened", func(t *testing.T) {
		id := r.ticketIn(t, "done")
		r.ts.do(http.MethodDelete, r.base+"/"+id, r.project.APIKey, nil).expectStatus(t, http.StatusNoContent)
		resp := r.reopen(id, r.owner, map[string]any{"reason": "x"}).expectStatus(t, http.StatusConflict)
		if code := resp.errorCode(t); code != "DELETED" {
			t.Errorf("error code = %q, want DELETED", code)
		}
		if got := r.read(t, id); got.Status != "done" || got.ClosedAt == nil {
			t.Errorf("the deleted ticket changed: %+v", got)
		}
	})

	t.Run("an unknown ticket is 404", func(t *testing.T) {
		r.reopen("NOPE-999", r.owner, map[string]any{"reason": "x"}).expectStatus(t, http.StatusNotFound)
		r.reopen("00000000-0000-4000-8000-000000000000", r.owner, map[string]any{"reason": "x"}).expectStatus(t, http.StatusNotFound)
	})
}

// TestBulkTransitionDoesNotReopen: the bulk transition applies the single
// transition's rules, so it is no way around the reopen endpoint, for an
// owner key as little as for an agent key.
func TestBulkTransitionDoesNotReopen(t *testing.T) {
	r := newReopening(t)
	done := r.ticketIn(t, "done")

	for name, key := range map[string]string{"agent key": r.project.APIKey, "owner key": r.owner} {
		var out struct {
			Succeeded int `json:"succeeded"`
			Failed    int `json:"failed"`
		}
		r.ts.do(http.MethodPost, r.base+"/bulk/transition", key, map[string]any{"tickets": []string{done}, "status": "ready"}).
			expectStatus(t, http.StatusOK).decodeData(t, &out)
		if out.Succeeded != 0 || out.Failed != 1 {
			t.Errorf("%s: bulk transition of a done ticket to ready: %+v, want it refused", name, out)
		}
		if got := r.read(t, done); got.Status != "done" {
			t.Errorf("%s: the ticket is %s after the refused bulk transition", name, got.Status)
		}
	}
}
