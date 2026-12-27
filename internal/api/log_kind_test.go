package api_test

import (
	"net/http"
	"strings"
	"testing"
)

type logKindEntry struct {
	EventType string `json:"event_type"`
	Kind      string `json:"kind"`
	Message   string `json:"message"`
}

// A6: a log entry carries a kind, and the log can be filtered by it.
func TestLogEntryKinds(t *testing.T) {
	l := newLifecycle(t)
	id := l.ticketIn(t, "in_progress") // claiming writes an entry of Hadron's own

	logPath := l.base + "/" + id + "/log"
	read := func(t *testing.T, query string) ([]logKindEntry, int) {
		t.Helper()
		var entries []logKindEntry
		total := l.ts.do(http.MethodGet, logPath+query, l.project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeItems(t, &entries)
		return entries, total
	}

	// Every kind is accepted and comes back on the entry.
	for _, kind := range []string{"info", "warning", "decision", "queue_drop", "flake"} {
		var created logKindEntry
		l.post(t, id, "log", map[string]any{"event_type": "progress", "kind": kind, "message": "a " + kind}).
			expectStatus(t, http.StatusCreated).decodeData(t, &created)
		if created.Kind != kind || created.EventType != "progress" {
			t.Errorf("created %+v, want kind %s on a progress event", created, kind)
		}
	}

	// An entry that sends no kind is info, and its event type is untouched.
	var plain logKindEntry
	l.post(t, id, "log", map[string]any{"event_type": "thought", "message": "no kind sent"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &plain)
	if plain.Kind != "info" || plain.EventType != "thought" {
		t.Errorf("entry without a kind = %+v, want info and thought", plain)
	}

	t.Run("the unfiltered log holds every entry, each with a kind", func(t *testing.T) {
		entries, total := read(t, "")
		// Five kinds, one without, and the claim.
		if total != 7 || len(entries) != 7 {
			t.Fatalf("total = %d, entries = %d, want 7", total, len(entries))
		}
		for _, e := range entries {
			if e.Kind == "" {
				t.Errorf("entry %+v has no kind", e)
			}
			if e.EventType == "claimed" && e.Kind != "info" {
				t.Errorf("the claim entry is %s, want info", e.Kind)
			}
		}
	})

	t.Run("one kind", func(t *testing.T) {
		entries, total := read(t, "?kind=warning")
		if total != 1 || len(entries) != 1 || entries[0].Message != "a warning" {
			t.Fatalf("total = %d, entries = %+v", total, entries)
		}
	})

	t.Run("info includes entries that sent no kind", func(t *testing.T) {
		entries, total := read(t, "?kind=info")
		if total != 3 || len(entries) != 3 {
			t.Fatalf("total = %d, entries = %+v, want the info entry, the plain one and the claim", total, entries)
		}
	})

	t.Run("several kinds, and the total follows the filter across pages", func(t *testing.T) {
		entries, total := read(t, "?kind=queue_drop,flake,decision&per_page=2")
		if total != 3 || len(entries) != 2 {
			t.Fatalf("total = %d, entries = %+v", total, entries)
		}
		for _, e := range entries {
			if e.Kind != "queue_drop" && e.Kind != "flake" && e.Kind != "decision" {
				t.Errorf("unexpected kind %s", e.Kind)
			}
		}
	})

	t.Run("a kind with no entries gives an empty list", func(t *testing.T) {
		other := l.ticketIn(t, "ready")
		var entries []logKindEntry
		total := l.ts.do(http.MethodGet, l.base+"/"+other+"/log?kind=flake", l.project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeItems(t, &entries)
		if total != 0 || entries == nil || len(entries) != 0 {
			t.Fatalf("total = %d, entries = %v", total, entries)
		}
	})
}

// A6 and A1: an invalid kind is refused, and the refusal lists the valid ones.
func TestInvalidLogKindIsRefused(t *testing.T) {
	l := newLifecycle(t)
	id := l.ticketIn(t, "ready")
	const valid = "info, warning, decision, queue_drop, flake"

	refused := func(t *testing.T, resp *apiResponse, bad string) {
		t.Helper()
		resp.expectStatus(t, http.StatusBadRequest)
		if code := resp.errorCode(t); code != "BAD_REQUEST" {
			t.Errorf("code = %s", code)
		}
		body := string(resp.Body)
		if !strings.Contains(body, valid) || !strings.Contains(body, bad) || !strings.Contains(body, "kind") {
			t.Errorf("refusal does not name the field, the value and the valid kinds: %s", body)
		}
	}

	t.Run("on append", func(t *testing.T) {
		refused(t, l.post(t, id, "log", map[string]any{"event_type": "progress", "kind": "urgent", "message": "x"}), "urgent")
		// Kinds are exact: no other case.
		refused(t, l.post(t, id, "log", map[string]any{"kind": "Warning", "message": "x"}), "Warning")

		var entries []logKindEntry
		if total := l.ts.do(http.MethodGet, l.base+"/"+id+"/log", l.project.APIKey, nil).
			expectStatus(t, http.StatusOK).decodeItems(t, &entries); total != 0 {
			t.Errorf("a refused entry was written: %+v", entries)
		}
	})

	t.Run("on the filter", func(t *testing.T) {
		get := func(query string) *apiResponse {
			return l.ts.do(http.MethodGet, l.base+"/"+id+"/log"+query, l.project.APIKey, nil)
		}
		refused(t, get("?kind=urgent"), "urgent")
		refused(t, get("?kind=warning,urgent"), "urgent")
		refused(t, get("?kind=warning,"), `\"\"`)
	})
}

// A deleted ticket takes no new entry, whatever its kind, and its log stays
// readable and filterable like the rest of the ticket.
func TestLogKindsOnADeletedTicket(t *testing.T) {
	s := newSoftDelete(t)
	gone := s.create(t, "Gone", nil)
	s.post(gone.ID, "log", map[string]any{"kind": "warning", "message": "before the delete"}).expectStatus(t, http.StatusCreated)
	s.delete(t, gone.ID)

	resp := s.post(gone.ID, "log", map[string]any{"kind": "flake", "message": "after the delete"})
	if resp.Status != http.StatusConflict || resp.errorCode(t) != "DELETED" {
		t.Errorf("status %d, code %q; want 409 DELETED; body: %s", resp.Status, resp.errorCode(t), resp.Body)
	}
	// An invalid kind is still the first thing refused.
	s.post(gone.ID, "log", map[string]any{"kind": "urgent", "message": "x"}).expectStatus(t, http.StatusBadRequest)

	var entries []logKindEntry
	total := s.ts.do(http.MethodGet, s.base+"/"+gone.ID+"/log?kind=warning,flake", s.project.APIKey, nil).
		expectStatus(t, http.StatusOK).decodeItems(t, &entries)
	if total != 1 || len(entries) != 1 || entries[0].Kind != "warning" {
		t.Errorf("total = %d, entries = %+v", total, entries)
	}
}
