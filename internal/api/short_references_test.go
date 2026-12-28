package api_test

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
)

type referenced struct {
	ID        string `json:"id"`
	DisplayID string `json:"display_id"`
}

func (ts *testServer) newNamedSpec(p testProject, title string) referenced {
	ts.t.Helper()
	var spec referenced
	ts.do(http.MethodPost, "/api/v1/projects/"+p.Slug+"/specs", p.APIKey, map[string]any{
		"title": title, "description": "What and why", "author": "itest",
	}).expectStatus(ts.t, http.StatusCreated).decodeData(ts.t, &spec)
	return spec
}

// A spec's and a run's short reference work wherever the UUID does.
func TestShortReferences(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	base := "/api/v1/projects/" + p.Slug
	var project struct {
		Code string `json:"code"`
	}
	ts.do(http.MethodGet, base, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &project)
	code := project.Code

	first, second := ts.newNamedSpec(p, "First"), ts.newNamedSpec(p, "Second")
	if first.DisplayID != code+"-S1" || second.DisplayID != code+"-S2" {
		t.Fatalf("specs are %s and %s", first.DisplayID, second.DisplayID)
	}

	t.Run("specs in paths", func(t *testing.T) {
		for _, ref := range []string{first.ID, first.DisplayID, strings.ToLower(first.DisplayID), "S1"} {
			var got referenced
			ts.do(http.MethodGet, base+"/specs/"+ref, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeData(t, &got)
			if got != first {
				t.Errorf("%s read %+v", ref, got)
			}
		}
		ts.do(http.MethodPatch, base+"/specs/"+first.DisplayID, p.APIKey, map[string]any{"title": "Renamed"}).expectStatus(t, http.StatusOK)
		ts.do(http.MethodPost, base+"/specs/"+first.DisplayID+"/transition", p.APIKey, map[string]any{"status": "review"}).expectStatus(t, http.StatusOK)

		for ref, want := range map[string]int{code + "-S9": 404, "ZZ-S1": 404, code + "-R1": 400, "nonsense": 400} {
			resp := ts.do(http.MethodGet, base+"/specs/"+ref, p.APIKey, nil).expectStatus(t, want)
			mustContain(t, resp.errorMessage(t), ref)
		}
	})

	t.Run("specs in bodies and queries", func(t *testing.T) {
		var ticket struct {
			DisplayID string `json:"display_id"`
			SpecID    string `json:"spec_id"`
		}
		ts.do(http.MethodPost, base+"/tickets", p.APIKey, map[string]any{"title": "Of the first", "description": "x", "spec_id": first.DisplayID}).
			expectStatus(t, http.StatusCreated).decodeData(t, &ticket)
		if ticket.SpecID != first.ID {
			t.Fatalf("the ticket is of spec %s", ticket.SpecID)
		}
		ts.do(http.MethodPatch, base+"/tickets/"+ticket.DisplayID, p.APIKey, map[string]any{"spec_id": second.DisplayID}).
			expectStatus(t, http.StatusOK).decodeData(t, &ticket)
		if ticket.SpecID != second.ID {
			t.Fatalf("the ticket moved to spec %s", ticket.SpecID)
		}
		var tickets []referenced
		ts.do(http.MethodGet, base+"/tickets?spec_id="+second.DisplayID, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &tickets)
		if len(tickets) != 1 {
			t.Fatalf("%d tickets of the second spec", len(tickets))
		}

		var decision struct {
			SpecID        string `json:"spec_id"`
			SpecDisplayID string `json:"spec_display_id"`
		}
		ts.do(http.MethodPost, base+"/decisions", p.APIKey, map[string]any{"key": "Q-1", "question": "Which?", "spec_id": second.DisplayID}).
			expectStatus(t, http.StatusCreated).decodeData(t, &decision)
		if decision.SpecID != second.ID || decision.SpecDisplayID != second.DisplayID {
			t.Fatalf("decision: %+v", decision)
		}
		var decisions []referenced
		ts.do(http.MethodGet, base+"/decisions?spec_id="+second.DisplayID, p.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &decisions)
		if len(decisions) != 1 {
			t.Fatalf("%d decisions of the second spec", len(decisions))
		}
		ts.do(http.MethodPost, base+"/lanes", p.APIKey, map[string]any{"name": "Lane", "spec_id": second.DisplayID}).expectStatus(t, http.StatusCreated)

		resp := ts.do(http.MethodPost, base+"/tickets", p.APIKey, map[string]any{"title": "x", "description": "x", "spec_id": code + "-S9"}).
			expectStatus(t, http.StatusBadRequest)
		mustContain(t, resp.errorMessage(t), "spec_id: no spec "+code+"-S9 in this project")
		for _, path := range []string{"/tickets", "/decisions"} {
			resp = ts.do(http.MethodGet, base+path+"?spec_id=nonsense", p.APIKey, nil).expectStatus(t, http.StatusBadRequest)
			mustContain(t, resp.errorMessage(t), "spec_id: expected a spec's display id (such as HDN-S3) or UUID")
		}
	})

	t.Run("runs", func(t *testing.T) {
		start := func(body map[string]any) referenced {
			var run referenced
			ts.do(http.MethodPost, base+"/runs", p.APIKey, body).expectStatus(t, http.StatusCreated).decodeData(t, &run)
			return run
		}
		one := start(map[string]any{"label": "one"})
		if one.DisplayID != code+"-R1" {
			t.Fatalf("the run is %s", one.DisplayID)
		}
		start(map[string]any{"label": "two", "parent_run_id": one.DisplayID})
		ts.do(http.MethodPatch, base+"/runs/"+one.DisplayID, p.APIKey, map[string]any{"tokens_in": 5}).expectStatus(t, http.StatusOK)
		ts.do(http.MethodPost, base+"/runs/"+one.DisplayID+"/end", p.APIKey, map[string]any{"status": "succeeded"}).expectStatus(t, http.StatusOK)
		start(map[string]any{"label": "three", "resumed_from": one.DisplayID})

		var runs []struct {
			DisplayID   string `json:"display_id"`
			ParentRunID string `json:"parent_run_id"`
			ResumedFrom string `json:"resumed_from"`
		}
		ts.do(http.MethodGet, base+"/runs", p.APIKey, nil).expectStatus(t, http.StatusOK).decodeItems(t, &runs)
		if len(runs) != 3 || runs[0].ResumedFrom != one.ID || runs[1].ParentRunID != one.ID || runs[0].DisplayID != code+"-R3" {
			t.Fatalf("runs: %+v", runs)
		}
		// An event names its run, and a review the reviewer's, the same way.
		ticket := ts.newTicket(p, "Reviewed")
		var event struct {
			RunID string `json:"run_id"`
			Data  struct {
				RunID string `json:"run_id"`
			} `json:"data"`
		}
		ts.do(http.MethodPost, base+"/tickets/"+ticket+"/events", p.APIKey, map[string]any{
			"type": "review", "run_id": one.DisplayID, "data": map[string]any{"verdict": "approved", "run_id": one.DisplayID}}).
			expectStatus(t, http.StatusCreated).decodeData(t, &event)
		if event.RunID != one.ID || event.Data.RunID != one.ID {
			t.Fatalf("event: %+v", event)
		}
		refused := ts.do(http.MethodPost, base+"/tickets/"+ticket+"/events", p.APIKey, map[string]any{
			"type": "review", "data": map[string]any{"verdict": "approved", "run_id": code + "-R99"}}).expectStatus(t, http.StatusBadRequest)
		mustContain(t, refused.errorMessage(t), "data.run_id: no run "+code+"-R99")

		resp := ts.do(http.MethodPost, base+"/runs/"+code+"-R9/end", p.APIKey, map[string]any{"status": "failed"}).expectStatus(t, http.StatusNotFound)
		mustContain(t, resp.errorMessage(t), "no run "+code+"-R9")
	})

	t.Run("another project's reference names nothing here", func(t *testing.T) {
		other := ts.newProject()
		ts.do(http.MethodGet, "/api/v1/projects/"+other.Slug+"/specs/"+first.DisplayID, other.APIKey, nil).expectStatus(t, http.StatusNotFound)
	})
}

// Specs created at once get different numbers, with none left out.
func TestSpecNumbersUnderConcurrency(t *testing.T) {
	ts := newTestServer(t)
	p := ts.newProject()
	refs := make([]string, 12)
	var wg sync.WaitGroup
	for i := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			refs[i] = ts.newNamedSpec(p, "Concurrent").DisplayID
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, ref := range refs {
		_, number, _ := strings.Cut(ref, "-")
		seen[number] = true
	}
	if len(seen) != len(refs) || !seen["S1"] || !seen["S12"] {
		sort.Strings(refs)
		t.Fatalf("references: %v", refs)
	}
}
