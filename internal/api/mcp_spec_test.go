package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// writtenSpec is a spec as REST reads it after a planner's call.
type writtenSpec struct {
	DisplayID    string                             `json:"display_id"`
	Title        string                             `json:"title"`
	Description  string                             `json:"description"`
	Architecture string                             `json:"architecture"`
	Goals        []string                           `json:"goals"`
	Constraints  []string                           `json:"constraints"`
	AC           []struct{ ID, Description string } `json:"acceptance_criteria"`
	Status       string                             `json:"status"`
	Author       string                             `json:"author"`
	ApprovedBy   string                             `json:"approved_by"`
}

func (f *laneFixture) spec(t *testing.T, ref string) writtenSpec {
	t.Helper()
	var out writtenSpec
	f.do(http.MethodGet, "/specs/"+ref, nil).expectStatus(t, http.StatusOK).decodeData(t, &out)
	return out
}

func (f *laneFixture) specs(t *testing.T) int {
	t.Helper()
	return f.count(t, `SELECT COUNT(*) FROM specs WHERE project_id = (SELECT id FROM projects WHERE slug = $1)`, f.project.Slug)
}

const planText = "What it is for.\n\n## Storage\n\nTables.\n\n### Index\n\nOne.\n\n## Transport\n\nHTTP.\n"

// fullSpec has text in every field: 1 Opening, 2 Storage, 3 Index,
// 4 Transport, 5 Goals, 6 Architecture, 7 Layers, 8 Constraints, 9 criteria.
func (f *laneFixture) fullSpec(t *testing.T) string {
	t.Helper()
	var out writtenSpec
	f.do(http.MethodPost, "/specs", map[string]any{"title": "The plan", "description": planText, "author": "rest", "goals": []string{"Fast", "Small"},
		"architecture": "One binary.\n\n# Layers\n\nThree.", "constraints": []string{"No workers"},
		"acceptance_criteria": []map[string]any{{"id": "ac-1", "description": "It is fast"}, {"id": "ac-2", "description": "It is small"}},
	}).expectStatus(t, http.StatusCreated).decodeData(t, &out)
	return out.DisplayID
}

// ac-1 of HDN-126.
func TestMCPSpecFromDraftToComplete(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	text := c.call(t, "hadron_spec", map[string]any{"title": " Retry queue ", "text": planText})
	id := strings.Fields(text)[0]
	if text != id+" [draft] Retry queue; created" {
		t.Fatalf("answer %q", text)
	}
	if got := f.spec(t, id); got.Title != "Retry queue" || got.Description != planText || got.Author != "plan-1" || got.Status != "draft" {
		t.Fatalf("stored %+v", got)
	}

	if text = c.call(t, "hadron_spec", map[string]any{"spec": id, "section": "4", "text": "## Transport\n\nA stream."}); text != id+" [draft] Retry queue; section 4 Transport replaced" {
		t.Fatalf("answer %q", text)
	}
	if got, want := f.spec(t, id).Description, strings.Replace(planText, "HTTP.", "A stream.", 1); got != want {
		t.Fatalf("stored %q", got)
	}
	mustContain(t, c.call(t, "hadron_read", map[string]any{"ref": id, "part": "4"}), "A stream.")

	if text = c.call(t, "hadron_spec", map[string]any{"spec": id, "status": "review"}); text != id+" [review] Retry queue; moved from draft" {
		t.Fatalf("answer %q", text)
	}
	// Revised and moved in one call.
	mustContain(t, c.call(t, "hadron_spec", map[string]any{"spec": id, "title": "Retries", "section": "Index", "text": "Two.", "status": "approved", "approved_by": " sam "}),
		id+" [approved] Retries; title changed; section 3 Index replaced; moved from review")
	if got := f.spec(t, id); got.ApprovedBy != "sam" || got.Title != "Retries" || !strings.Contains(got.Description, "### Index\n\nTwo.\n\n## Transport") {
		t.Fatalf("stored %+v", got)
	}
	// An approved spec can be revised, as over REST, and stays approved.
	mustContain(t, c.call(t, "hadron_spec", map[string]any{"spec": id, "text": "Do it."}), "[approved] Retries; text replaced")
	c.call(t, "hadron_spec", map[string]any{"spec": id, "status": "in_progress"})
	mustContain(t, c.call(t, "hadron_spec", map[string]any{"spec": id, "status": "complete"}), "[complete]")
	c.refuse(t, "hadron_spec", map[string]any{"spec": id, "status": "draft"}, "a complete spec does not change status")

	mustContain(t, c.call(t, "hadron_spec", map[string]any{"title": "Another", "text": "x", "status": "review"}), "[review] Another; created")
}

// Each kind of section is written back to its own field, and only that.
func TestMCPSpecSections(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	id := f.fullSpec(t)
	want := f.spec(t, id)
	for _, step := range []struct {
		section, text, answer string
		change                func()
	}{
		{"1", "Why.", "section 1 Opening replaced", func() { want.Description = strings.Replace(want.Description, "What it is for.", "Why.", 1) }},
		{"goals", "## Goals\n- Fast\n- Cheap", "section 5 Goals replaced", func() { want.Goals = []string{"Fast", "Cheap"} }},
		{"7 Layers", "# Layers\n\nFour.", "section 7 Layers replaced", func() { want.Architecture = "One binary.\n\n# Layers\n\nFour." }},
		{"Constraints", "- No queue\n- No cache", "section 8 Constraints replaced", func() { want.Constraints = []string{"No queue", "No cache"} }},
		{"9", "ac-2 It is tiny\n- It is new", "section 9 Acceptance criteria replaced", func() {
			want.AC = want.AC[1:]
			want.AC[0].Description = "It is tiny"
			want.AC = append(want.AC, struct{ ID, Description string }{"ac-3", "It is new"})
		}},
		{"6", "Two binaries.", "section 6 Architecture replaced; the sections after it have new numbers", func() { want.Architecture = "Two binaries." }},
		{"end", "## Risks\n\nFew.", "section 5 Risks added; the sections after it have new numbers", func() { want.Description = strings.TrimSpace(want.Description) + "\n\n## Risks\n\nFew." }},
		{"Storage", "Files.", "section 2 Storage replaced; the sections after it have new numbers", func() {
			want.Description = strings.Replace(want.Description, "Tables.\n\n### Index\n\nOne.", "Files.", 1)
		}},
	} {
		mustContain(t, c.call(t, "hadron_spec", map[string]any{"spec": id, "section": step.section, "text": step.text}), step.answer)
		step.change()
		if got := f.spec(t, id); fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
			t.Fatalf("after section %s:\n%+v\nwant\n%+v", step.section, got, want)
		}
	}
	mustContain(t, c.call(t, "hadron_spec", map[string]any{"spec": id, "text": "All new."}), "text replaced; unchanged: Goals, Architecture, Constraints, Acceptance criteria")
}

func TestMCPSpecRefusals(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	id := f.fullSpec(t)
	lane := f.lane(t, "Phase two").DisplayID
	deleted := f.fullSpec(t)
	f.do(http.MethodDelete, "/specs/"+deleted, nil)
	before, specs := f.spec(t, id), f.specs(t)

	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{}, "title is required"},
		{map[string]any{"text": "x"}, "title is required"},
		{map[string]any{"title": " ", "text": "x"}, "title is required"},
		{map[string]any{"title": "x"}, "text is required"},
		{map[string]any{"title": "x", "text": " \n"}, "text is required"},
		{map[string]any{"title": "x", "text": "x", "section": "1"}, "leave it out to create"},
		{map[string]any{"title": "x", "text": "x", "status": "approved", "approved_by": "sam"}, "from draft a spec can move to review"},
		{map[string]any{"title": "x", "text": "x", "approved_by": "sam"}, "approved_by: goes with status approved"},
		{map[string]any{"title": strings.Repeat("x", 501), "text": "x"}, "title: must be 500 characters or fewer, got 501"},
		{map[string]any{"title": "x", "text": "x", "author": "me"}, "unknown field"},

		{map[string]any{"spec": id}, "nothing to change"},
		{map[string]any{"spec": id, "title": " "}, "title: cannot be empty"},
		{map[string]any{"spec": id, "text": ""}, "text: cannot be empty"},
		{map[string]any{"spec": id, "section": "1"}, "section: goes with the text"},
		{map[string]any{"spec": id, "section": "1", "text": " "}, "text: cannot be empty"},
		{map[string]any{"spec": id, "section": "12", "text": "x"}, "there are 1 Opening; 2 Storage; 3 Index; 4 Transport; 5 Goals"},
		{map[string]any{"spec": id, "section": " ", "text": "x"}, "section: no section"},
		{map[string]any{"spec": id, "section": "end", "text": "x"}, "starts with its heading"},
		{map[string]any{"spec": id, "section": "Goals", "text": "Fast"}, "this section is a list"},
		{map[string]any{"spec": id, "status": "done"}, "draft, review, approved, in_progress, complete"},
		{map[string]any{"spec": id, "status": "complete"}, "from draft a spec can move to review"},
		{map[string]any{"spec": id, "approved_by": "sam"}, "approved_by: goes with status approved"},
		// A move that is refused undoes the revision sent with it.
		{map[string]any{"spec": id, "title": "Changed", "section": "4", "text": "x", "status": "approved", "approved_by": "sam"}, "invalid transition from draft to approved"},
		{map[string]any{"spec": "Nowhere", "text": "x"}, "spec: no record"},
		{map[string]any{"spec": lane, "text": "x"}, "is not a spec"},
		{map[string]any{"spec": deleted, "text": "x"}, "was deleted"},
	} {
		c.refuse(t, "hadron_spec", tc.args, tc.want)
	}
	if got := f.spec(t, id); fmt.Sprint(got) != fmt.Sprint(before) || f.specs(t) != specs {
		t.Errorf("a refused call changed something: %+v, %d specs", got, f.specs(t))
	}
	f.ts.mcp(f.project.APIKey).refuse(t, "hadron_spec", map[string]any{"title": "x", "text": "x"}, "in the planner tool set and this key has core")
}

// ac-2 of HDN-126.
func TestMCPSpecApprovalNamesThePerson(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	id := f.fullSpec(t)
	c.call(t, "hadron_spec", map[string]any{"spec": id, "status": "review"})
	for _, by := range []any{nil, "", "  "} {
		c.refuse(t, "hadron_spec", map[string]any{"spec": id, "text": "Changed", "status": "approved", "approved_by": by}, "approved_by is required")
	}
	if got := f.spec(t, id); got.Status != "review" || got.Description != planText {
		t.Fatalf("stored %+v", got)
	}
}

// Agents that revise different sections of one spec at once lose nothing.
func TestMCPSpecRevisedAtOnce(t *testing.T) {
	f := newLaneFixture(t)
	c := f.planner(t, "plan-1")
	const sections = 12
	var text strings.Builder
	for i := range sections {
		fmt.Fprintf(&text, "## Part %d\n\nold\n\n", i+1)
	}
	id := strings.Fields(c.call(t, "hadron_spec", map[string]any{"title": "Shared", "text": text.String()}))[0]
	var wg sync.WaitGroup
	for i := range sections {
		wg.Add(1)
		go func() {
			defer wg.Done()
			args := map[string]any{"spec": id, "section": fmt.Sprintf("Part %d", i+1), "text": "new"}
			if answer, refused := c.try(t, "hadron_spec", args); refused {
				t.Errorf("part %d: %s", i+1, answer)
			}
		}()
	}
	wg.Wait()
	if got, want := f.spec(t, id).Description, strings.ReplaceAll(text.String(), "old", "new"); got != want {
		t.Errorf("stored:\n%s", got)
	}
}

// A key is told about the tools it has, and about no others.
func TestMCPInstructionsFollowTheSet(t *testing.T) {
	f := newLaneFixture(t)
	for _, tc := range []struct {
		c              *mcpCaller
		plans, runsOne bool
	}{{f.ts.mcp(f.project.APIKey), false, false}, {f.planner(t, "p"), true, false}, {f.coordinator(t), true, true}} {
		var out struct{ Instructions string }
		tc.c.request(t, "server/discover", nil, nil).result(t, &out)
		if strings.Contains(out.Instructions, "hadron_spec") != tc.plans || strings.Contains(out.Instructions, "hadron_lane") != tc.runsOne {
			t.Errorf("plans %v, runs lanes %v: %s", tc.plans, tc.runsOne, out.Instructions)
		}
	}
}
