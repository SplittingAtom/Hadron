package api_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/splittingatom/hadron/internal/signin"
)

// HDN-160: what people try in the running application before a gate is
// approved.

type acceptanceMark struct {
	Submission int    `json:"submission"`
	Result     string `json:"result"`
	Note       string `json:"note"`
	MarkedBy   string `json:"marked_by"`
}

type acceptanceItem struct {
	ID       string          `json:"id"`
	Step     string          `json:"step"`
	Expect   string          `json:"expect"`
	URL      string          `json:"url"`
	Ticket   string          `json:"source_ticket_display_id"`
	By       string          `json:"created_by"`
	Mark     *acceptanceMark `json:"mark"`
	Previous *acceptanceMark `json:"previous"`
}

type acceptedGate struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Round      int    `json:"round"`
	Submission int    `json:"submission"`
	OpenItems  int    `json:"open_items"`
	Acceptance struct {
		Total, Passed, Failed, Skipped, Unmarked int
		Complete                                 bool
		Items                                    []acceptanceItem
	} `json:"acceptance"`
}

func (f *laneFixture) accepted(t *testing.T, gate string) acceptedGate {
	t.Helper()
	var out acceptedGate
	f.do(http.MethodGet, "/gates/"+gate, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (f *laneFixture) accept(t *testing.T, gate, step string) acceptanceItem {
	t.Helper()
	var item acceptanceItem
	f.do(http.MethodPost, "/gates/"+gate+"/acceptance", map[string]any{"step": step, "expect": "It works"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &item)
	return item
}

func mark(submission int, result, note string) map[string]any {
	return map[string]any{"submission": submission, "result": result, "note": note}
}

func expectCode(t *testing.T, r *apiResponse, status int, code string, says ...string) {
	t.Helper()
	r.expectStatus(t, status)
	got := codeAndMessage(r)
	if !strings.HasPrefix(got, code+": ") {
		t.Errorf("answer = %s, want %s", got, code)
	}
	for _, s := range says {
		if !strings.Contains(got, s) {
			t.Errorf("answer = %s, want it to say %q", got, s)
		}
	}
}

func TestAcceptanceListIsWrittenBeforeTheSubmission(t *testing.T) {
	f := newLaneFixture(t)
	gate := f.gate(t, f.activeLane(t, "List").ID, "Gate").ID
	path := "/gates/" + gate + "/acceptance"
	ticket := f.ts.newTicket(f.project, "Source")

	for _, tc := range []struct {
		body map[string]any
		says string
	}{
		{map[string]any{"step": " ", "expect": "x"}, "step: an item needs a step"},
		{map[string]any{"step": "x"}, "expect: "},
		{map[string]any{"step": "x", "expect": strings.Repeat("y", 2001)}, "2000 characters or fewer"},
		{map[string]any{"step": "x", "expect": "y", "url": "javascript:alert(1)"}, "url: expected an http or https address"},
		{map[string]any{"step": "x", "expect": "y", "url": "/projects"}, "url: expected an http or https address"},
		{map[string]any{"step": "x", "expect": "y", "url": "https://me:secret@example.com"}, "password"},
		{map[string]any{"step": "x", "expect": "y", "source_ticket": f.code + "-999"}, "source_ticket: "},
		{map[string]any{"step": "x", "expect": "y", "agent_id": strings.Repeat("a", 300)}, "agent_id: "},
	} {
		refusedWith(t, f.do(http.MethodPost, path, tc.body), tc.says)
	}
	f.do(http.MethodPost, "/gates/"+f.code+"-L9-G9/acceptance", map[string]any{"step": "x", "expect": "y"}).expectStatus(t, http.StatusNotFound)

	var item acceptanceItem
	f.do(http.MethodPost, path, map[string]any{"step": " Open the page ", "expect": "A list", "url": "https://example.com/a", "source_ticket": ticket, "agent_id": "agent-1"}).
		expectStatus(t, http.StatusCreated).decodeData(t, &item)
	if item.Step != "Open the page" || item.URL != "https://example.com/a" || item.Ticket == "" || item.By != "agent-1" || item.Mark != nil {
		t.Errorf("item = %+v", item)
	}
	second := f.accept(t, gate, "Second")
	one := "/gate-acceptance/" + item.ID
	refusedWith(t, f.do(http.MethodPatch, one, map[string]any{}), "nothing to change")
	refusedWith(t, f.do(http.MethodPatch, one, map[string]any{"expect": ""}), "expect: ")
	refusedWith(t, f.do(http.MethodPatch, one, map[string]any{"url": "ftp://example.com"}), "url: ")
	var changed acceptanceItem
	f.do(http.MethodPatch, one, map[string]any{"step": "Open it", "url": ""}).expectStatus(t, http.StatusOK).decodeData(t, &changed)
	if changed.Step != "Open it" || changed.Expect != "A list" || changed.URL != "" {
		t.Errorf("changed item = %+v", changed)
	}

	// It is not the agent's checklist: it holds back no submission.
	f.submit(t, gate, "evidence")
	if got := f.accepted(t, gate); got.OpenItems != 0 || got.Acceptance.Total != 2 || got.Acceptance.Unmarked != 2 || got.Acceptance.Complete ||
		got.Acceptance.Items[0].ID != item.ID || got.Acceptance.Items[1].ID != second.ID {
		t.Errorf("submitted gate = %+v", got)
	}
	expectCode(t, f.do(http.MethodPost, path, map[string]any{"step": "x", "expect": "y"}), 409, "GATE_NOT_EDITABLE", "user acceptance list")
	expectCode(t, f.do(http.MethodPatch, one, map[string]any{"step": "x"}), 409, "GATE_NOT_EDITABLE")
	expectCode(t, f.do(http.MethodDelete, one, nil), 409, "GATE_NOT_EDITABLE")

	// Another project's key does not reach it, and no such item is 404.
	stranger := laneFixtureFor(t, f.ts, f.ts.newProject())
	for _, id := range []string{item.ID, "nonsense"} {
		stranger.do(http.MethodPatch, "/gate-acceptance/"+id, map[string]any{"step": "x"}).expectStatus(t, http.StatusNotFound)
		stranger.do(http.MethodDelete, "/gate-acceptance/"+id, nil).expectStatus(t, http.StatusNotFound)
		stranger.asOwner(http.MethodPut, "/gate-acceptance/"+id+"/mark", mark(1, "passed", "")).expectStatus(t, http.StatusNotFound)
		stranger.asOwner(http.MethodDelete, "/gate-acceptance/"+id+"/mark?submission=1", nil).expectStatus(t, http.StatusNotFound)
	}
}

// ac-2 and ac-3: who marks, and who skips.
func TestAcceptanceIsMarkedByPeople(t *testing.T) {
	s := newSignInServer(t)
	f := laneFixtureFor(t, s.testServer, s.newProject())
	gate := f.gate(t, f.activeLane(t, "People").ID, "Gate").ID
	item := f.accept(t, gate, "Try it")
	f.submit(t, gate, "evidence")
	path := f.base + "/gate-acceptance/" + item.ID + "/mark"
	clear := path + "?submission=1"
	viewer, _ := s.member(f.project, "viewer")
	contributor, who := s.member(f.project, "contributor")
	admin, _ := s.member(f.project, "admin")

	for _, r := range []*apiResponse{
		f.ts.do(http.MethodPut, path, f.project.APIKey, mark(1, "passed", "")),
		f.ts.do(http.MethodDelete, clear, f.project.APIKey, nil),
		f.ts.doWithHeaders(http.MethodPut, path, "", mark(1, "passed", ""), f.ts.browserHeaders()),
	} {
		expectOwnerKeyRequired(t, r)
	}
	f.ts.do(http.MethodPut, path, "", mark(1, "passed", "")).expectStatus(t, http.StatusUnauthorized)
	expectCode(t, viewer.send(http.MethodPut, path, mark(1, "passed", ""), nil), 403, "ROLE_REQUIRED", "Contributor")
	expectCode(t, contributor.send(http.MethodPut, path, mark(1, "skipped", "No phone"), nil), 403, "ROLE_REQUIRED", "Project Admin")
	refusedWith(t, contributor.send(http.MethodPut, path, mark(1, "failed", " "), nil), "note: a failed item needs a note")
	refusedWith(t, contributor.send(http.MethodPut, path, map[string]any{"submission": 1}, nil), "result: ")
	refusedWith(t, admin.send(http.MethodPut, path, mark(1, "skipped", ""), nil), "note: a skipped item needs a note")

	read := func(want string) *acceptanceMark {
		t.Helper()
		got := f.accepted(t, gate).Acceptance.Items[0].Mark
		if result := map[bool]string{true: ""}[got == nil]; got != nil && got.Result != want || got == nil && want != result {
			t.Fatalf("mark = %+v, want %q", got, want)
		}
		return got
	}
	contributor.send(http.MethodPut, path, mark(1, "failed", "Blank page"), nil).expectStatus(t, http.StatusOK)
	if got := read("failed"); got.Note != "Blank page" || got.MarkedBy != who.Name || got.Submission != 1 {
		t.Errorf("mark = %+v, want it by %s", got, who.Name)
	}
	refusedWith(t, contributor.send(http.MethodDelete, path, nil, nil), "submission: ")
	contributor.send(http.MethodDelete, clear, nil, nil).expectStatus(t, http.StatusOK)
	read("")
	admin.send(http.MethodPut, path, mark(1, "skipped", "No phone here"), nil).expectStatus(t, http.StatusOK)
	read("skipped")
	f.asOwner(http.MethodPut, "/gate-acceptance/"+item.ID+"/mark", mark(1, "passed", "")).expectStatus(t, http.StatusOK)
	read("passed")
}

func TestAcceptanceHoldsBackTheApproval(t *testing.T) {
	f := newLaneFixture(t)
	owner := f.ts.newOwnerKey(f.project, "the-owner")
	lane := f.activeLane(t, "Approval")
	gate := f.gate(t, lane.ID, "Gate").ID
	a, b, c := f.accept(t, gate, "First"), f.accept(t, gate, "Second"), f.accept(t, gate, "Third")
	put := func(item acceptanceItem, submission int, result, note string) *apiResponse {
		return f.ts.do(http.MethodPut, f.base+"/gate-acceptance/"+item.ID+"/mark", owner, mark(submission, result, note))
	}
	approve, reject := map[string]any{"decision": "approve"}, map[string]any{"decision": "reject", "notes": "Second is broken"}

	expectCode(t, put(a, 1, "passed", ""), 409, "GATE_NOT_SUBMITTED")
	f.submit(t, gate, "evidence")
	put(a, 1, "passed", "").expectStatus(t, http.StatusOK)
	put(b, 1, "failed", "Blank page").expectStatus(t, http.StatusOK)
	expectCode(t, f.decide(owner, gate, approve), 409, "ACCEPTANCE_INCOMPLETE", `2. "Second" (failed: Blank page)`, `3. "Third" (not marked)`, "2 of its 3")
	f.decide(owner, gate, reject).expectStatus(t, http.StatusOK)
	expectCode(t, put(a, 1, "passed", ""), 409, "GATE_NOT_SUBMITTED")
	log := f.gateLog(t, lane.ID)[0]
	if !strings.Contains(log.Message, "user acceptance: 1 of 3 passed, 1 failed, 0 skipped, 1 not marked") {
		t.Errorf("the rejection's entry = %+v", log)
	}
	if got := f.accepted(t, gate); got.Acceptance.Items[1].Mark == nil || got.Acceptance.Items[1].Mark.Note != "Blank page" {
		t.Errorf("a rejected gate does not say what failed: %+v", got)
	}

	// The next submission starts unmarked, with what was found before.
	f.submit(t, gate, "fixed")
	got := f.accepted(t, gate)
	if got.Submission != 2 || got.Acceptance.Unmarked != 3 || got.Acceptance.Items[1].Previous == nil || got.Acceptance.Items[1].Previous.Result != "failed" {
		t.Errorf("second submission = %+v", got)
	}
	expectCode(t, put(a, 1, "passed", ""), 409, "SUBMISSION_CHANGED", "submission 2")
	put(a, 2, "passed", "").expectStatus(t, http.StatusOK)

	// A withdrawal takes the round back and not the submission.
	f.do(http.MethodPost, "/gates/"+gate+"/withdraw", map[string]any{"reason": "One more fix"}).expectStatus(t, http.StatusOK)
	f.do(http.MethodDelete, "/gate-acceptance/"+c.ID, nil).expectStatus(t, http.StatusNoContent)
	f.submit(t, gate, "fixed again")
	got = f.accepted(t, gate)
	if got.Round != 2 || got.Submission != 3 || got.Acceptance.Total != 2 || got.Acceptance.Unmarked != 2 || got.Acceptance.Items[0].Previous.Submission != 2 {
		t.Errorf("after a withdrawal = %+v", got)
	}
	put(a, 3, "passed", "").expectStatus(t, http.StatusOK)
	put(b, 3, "skipped", "Needs a printer").expectStatus(t, http.StatusOK)
	f.decide(owner, gate, approve).expectStatus(t, http.StatusOK)
	entries := f.gateLog(t, lane.ID)
	if !strings.Contains(entries[0].Message, "1 of 2 passed, 0 failed, 1 skipped") {
		t.Errorf("the approval's entry = %+v", entries[0])
	}
	removed := false
	for _, e := range entries {
		removed = removed || e.Metadata.Event == "gate_acceptance_removed" && strings.HasSuffix(e.Message, "Third")
	}
	if !removed {
		t.Error("the lane log does not say that an item was removed")
	}
}

// A mark that turns to failed and an approval, sent at once: never both.
func TestAcceptanceMarkRacesTheApproval(t *testing.T) {
	f := newLaneFixture(t)
	owner := f.ts.newOwnerKey(f.project, "the-owner")
	for range 8 {
		gate := f.gate(t, f.activeLane(t, unique("Race")).ID, "Gate").ID
		item := f.accept(t, gate, "Try it")
		f.submit(t, gate, "evidence")
		path := f.base + "/gate-acceptance/" + item.ID + "/mark"
		f.ts.do(http.MethodPut, path, owner, mark(1, "passed", "")).expectStatus(t, http.StatusOK)
		var failed, approved *apiResponse
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); failed = f.ts.do(http.MethodPut, path, owner, mark(1, "failed", "Broke")) }()
		go func() { defer wg.Done(); approved = f.decide(owner, gate, map[string]any{"decision": "approve"}) }()
		wg.Wait()
		if (failed.Status == http.StatusOK) == (approved.Status == http.StatusOK) {
			t.Fatalf("the failed mark got %d and the approval %d: want one of them", failed.Status, approved.Status)
		}
	}
}

// Where everybody signs in, no key marks: neither an agent's nor an owner's.
func TestAcceptanceTakesNoKeyWhereSignInIsRequired(t *testing.T) {
	s := newSignInServerIn(t, signin.ModeRequired)
	f := laneFixtureFor(t, s.testServer, s.newProject())
	gate := f.gate(t, f.activeLane(t, "Required").ID, "Gate").ID
	item := f.accept(t, gate, "Try it")
	f.submit(t, gate, "evidence")
	path := "/gate-acceptance/" + item.ID + "/mark"
	expectCode(t, f.do(http.MethodPut, path, mark(1, "passed", "")), 403, "SIGN_IN_REQUIRED")
	expectCode(t, f.asOwner(http.MethodPut, path, mark(1, "passed", "")), 403, "SIGN_IN_REQUIRED")
	contributor, _ := s.member(f.project, "contributor")
	contributor.send(http.MethodPut, f.base+path, mark(1, "passed", ""), nil).expectStatus(t, http.StatusOK)
}
