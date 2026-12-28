package mcpserver

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

var uuidText = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// compact fails when a result is over the cap or shows a UUID.
func compact(t *testing.T, text string) string {
	t.Helper()
	if n := countTokens(text); n > maxTokens {
		t.Errorf("%d tokens, the cap is %d", n, maxTokens)
	}
	if id := uuidText.FindString(text); id != "" {
		t.Errorf("shows the UUID %s", id)
	}
	return text
}

func contains(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("missing %q in:\n%s", w, text)
		}
	}
}

func words(n int) string { return strings.TrimSpace(strings.Repeat("lorem ipsum dolor ", n/3+1)) }

func TestCountTokensAndFit(t *testing.T) {
	for text, want := range map[string]int{"": 0, "word": 1, "internationalization": 4, "HDN-110": 3, "a, b": 3, "2026": 2, "né": 2, "a\nb": 3} {
		if got := countTokens(text); got != want {
			t.Errorf("countTokens(%q) = %d, want %d", text, got, want)
		}
	}
	if got := fit("short", 10); got != 5 {
		t.Errorf("fit kept %d bytes of a text that fits", got)
	}
	text := "one two three\nfour five six\nseven eight nine"
	if got := text[:fit(text, 9)]; got != "one two three\nfour five six\n" {
		t.Errorf("fit did not end at a line: %q", got)
	}
	if got := "one two three four"[:fit("one two three four", 3)]; got != "one two " && got != "one two three " {
		t.Errorf("fit did not end at a word: %q", got)
	}
	accents := strings.Repeat("é", 50)
	if n := fit(accents, 7); n != 14 {
		t.Errorf("fit cut inside a character, at byte %d", n)
	}
}

func TestLineAndExcerpt(t *testing.T) {
	if got := line(" two\n lines ", 20); got != "two lines" {
		t.Errorf("line = %q", got)
	}
	if got := line("éééééé", 4); got != "ééé…" {
		t.Errorf("line = %q", got)
	}
	contains(t, excerpt(words(3000), 100, "read on"), "more characters: read on]")
	if got := excerpt("  whole ", 100, "read on"); got != "whole" {
		t.Errorf("excerpt = %q", got)
	}
}

func TestCursor(t *testing.T) {
	for text, want := range map[string]int{"": 0, "0": 0, "40": 40} {
		if got, err := parseCursor(text); err != nil || got != want {
			t.Errorf("parseCursor(%q) = %d, %v", text, got, err)
		}
	}
	for _, text := range []string{"-1", "next", "1.5"} {
		if _, err := parseCursor(text); err == nil {
			t.Errorf("parseCursor(%q) was accepted", text)
		}
	}
}

// 200 long rows are read whole by following the cursors, each page under the
// cap and no row twice or missing.
func TestListPages(t *testing.T) {
	rows := make([]string, 200)
	for i := range rows {
		task := &models.Ticket{ID: uuid.New(), DisplayID: fmt.Sprintf("HDN-%d", i+1), Title: words(60),
			Status: models.TicketStatusInProgress, Stage: models.StageInCI, Priority: models.PriorityHigh, TicketType: models.TicketTypeFeature, AssignedTo: "implementer-with-a-long-name"}
		rows[i] = taskRow(task, nil)
	}
	seen, cursor, calls := []string{}, 0, 0
	next := regexp.MustCompile(`cursor "(\d+)"`)
	for {
		calls++
		page := compact(t, list("200 tasks", rows[cursor:], cursor, len(rows)))
		seen = append(seen, regexp.MustCompile(`(?m)^HDN-\d+`).FindAllString(page, -1)...)
		m := next.FindStringSubmatch(page)
		if m == nil {
			break
		}
		cursor, _ = parseCursor(m[1])
	}
	if len(seen) != 200 || seen[0] != "HDN-1" || seen[199] != "HDN-200" {
		t.Fatalf("%d rows in %d calls", len(seen), calls)
	}
	if got := list("", []string{"a", "b"}, 0, 2); got != "a\nb" {
		t.Errorf("list = %q", got)
	}
	// One row over the cap is still shown: a page never stands still.
	if got := list("", []string{words(9000), "b"}, 0, 2); !strings.Contains(got, `cursor "1"`) {
		t.Error("a page with one huge row does not go on")
	}
}

func TestPages(t *testing.T) {
	text := strings.Repeat("A line of the text, number one.\n", 900)
	got, cursor := "", 0
	next := regexp.MustCompile(`\n\(\d+ more characters: same call with cursor "(\d+)"\)$`)
	for {
		page, err := pages("HDN-1 description", text, cursor)
		if err != nil {
			t.Fatal(err)
		}
		compact(t, page)
		body := strings.TrimPrefix(next.ReplaceAllString(page, ""), "HDN-1 description\n")
		got += body + "\n"
		m := next.FindStringSubmatch(page)
		if m == nil {
			break
		}
		cursor, _ = parseCursor(m[1])
	}
	if got != text {
		t.Fatalf("the pages do not add up to the text: %d characters of %d", len(got), len(text))
	}
	if _, err := pages("", "short", 99); err == nil {
		t.Error("a cursor past the end was accepted")
	}
	if _, err := pages("", "é", 1); err == nil {
		t.Error("a cursor inside a character was accepted")
	}
}

func TestAge(t *testing.T) {
	now := time.Now()
	for d, want := range map[time.Duration]string{time.Second: "now", 5 * time.Minute: "5m", 47 * time.Hour: "47h", 72 * time.Hour: "3d"} {
		if got := age(now, now.Add(-d)); got != want {
			t.Errorf("age(%s) = %s, want %s", d, got, want)
		}
	}
}

func bigTask() (*models.Ticket, *models.Spec) {
	id := uuid.New()
	task := &models.Ticket{
		ID: id, DisplayID: "HDN-7", SpecID: &id, Title: "Rate-limit the login endpoint", Status: models.TicketStatusInProgress,
		Stage: models.StageBuilding, Priority: models.PriorityHigh, TicketType: models.TicketTypeFeature, Effort: models.EffortSmall,
		AssignedTo: "impl-1", Attempts: 2, Labels: []string{"api", "p1"}, Branch: "hdn-7-limit", Repository: "org/repo",
		Description: words(30000), AgentNotes: words(900),
		AcceptanceCriteria: []models.AcceptanceCriterion{{ID: "ac-1", Description: "The sixth try is refused"}, {ID: "ac-2", Description: "Documented"}, {ID: "ac-3", Description: "Measured"}},
		CriteriaResults:    []models.CriterionResult{{CriterionID: "ac-1", Passed: true}, {CriterionID: "ac-2"}},
		Dependencies: []models.TicketDependency{
			{Direction: models.DependencyBlockedBy, TicketID: uuid.New(), DisplayID: "HDN-5", Title: "Store", Status: models.TicketStatusReady, Blocking: true},
			{Direction: models.DependencyBlockedBy, TicketID: uuid.New(), DisplayID: "HDN-4", Title: "Finished", Status: models.TicketStatusDone},
			{Direction: models.DependencyBlocks, TicketID: uuid.New(), DisplayID: "HDN-9", Title: "Docs", Status: models.TicketStatusBacklog, Blocking: true},
		},
	}
	for i := range 9 {
		task.Decisions = append(task.Decisions, models.TicketDecision{Decision: models.Decision{ID: uuid.New(), TicketID: &id,
			Key: fmt.Sprintf("Q-%d", i), Question: "Which store?", Options: []string{"memory", "redis"}, Status: models.DecisionStatusOpen, TicketDisplayID: "HDN-7"}})
	}
	return task, &models.Spec{ID: id, DisplayID: "HDN-S2", Title: "Login hardening"}
}

func TestTaskBrief(t *testing.T) {
	task, spec := bigTask()
	text := compact(t, taskBrief(task, spec, taskPlace{wave: "HDN-L1-W1", position: 2}))
	contains(t, text, "HDN-7 Rate-limit the login endpoint\n",
		"in_progress, stage building, high, feature, effort small, wave HDN-L1-W1 #2, held by impl-1, attempt 2, labels api p1\n",
		"spec HDN-S2 Login hardening\n", "repo org/repo, branch hdn-7-limit\n",
		"blocked by HDN-5 [ready] Store\n", "blocks HDN-9 [backlog] Docs\n",
		`hadron_read HDN-7 part "description"]`, "ac-1 [passed] The sixth", "ac-2 [failed] Documented", "ac-3 Measured",
		"Q-0 [open, HDN-7] Which store? Options: memory | redis", "(3 more: hadron_find", "Notes: lorem")
	if strings.Contains(text, "HDN-4") {
		t.Error("a finished blocker is shown")
	}

	small := &models.Ticket{DisplayID: "HDN-8", Title: "Small", Status: models.TicketStatusReady, Priority: models.PriorityLow, TicketType: models.TicketTypeBug}
	if got := taskBrief(small, nil, taskPlace{}); got != "HDN-8 Small\nready, low, bug" {
		t.Errorf("a bare task: %q", got)
	}

	now := time.Now()
	task.DeletedAt, task.Description, task.AgentNotes = &now, "", ""
	task.CompletionSummary, task.CommitSHA = "Limited to five tries", "abc123"
	contains(t, taskBrief(task, nil, taskPlace{}), "\nDELETED, ", "Completed: Limited to five tries\ncommit abc123")
	// 200 criteria.
	for i := range 200 {
		task.AcceptanceCriteria = append(task.AcceptanceCriteria, models.AcceptanceCriterion{ID: fmt.Sprintf("ac-%d", i+4), Description: words(400)})
	}
	contains(t, taskBrief(task, nil, taskPlace{})[:9000], `ac-4 lorem`)
	contains(t, taskBrief(task, nil, taskPlace{}), `more characters: hadron_read HDN-7 part "criteria"]`)

	bare := &models.Ticket{ID: uuid.New(), Title: "From before codes", Dependencies: []models.TicketDependency{{Direction: models.DependencyBlocks, TicketID: uuid.New()}}}
	contains(t, taskBrief(bare, nil, taskPlace{}), bare.ID.String()+" From before codes", "blocks "+bare.Dependencies[0].TicketID.String())
}

func TestRows(t *testing.T) {
	task, _ := bigTask()
	if got := taskRow(task, []string{"HDN-5", "HDN-6"}); !strings.HasPrefix(got, "HDN-7 [in_progress/building, blocked by HDN-5 HDN-6, high,") {
		t.Errorf("blocked task row: %s", got)
	}
	if got := taskRow(task, nil); got != "HDN-7 [in_progress/building, high, feature, impl-1] Rate-limit the login endpoint" {
		t.Errorf("task row: %s", got)
	}
	d := &models.Decision{Key: "CR-1", Status: models.DecisionStatusDecided, SpecDisplayID: "HDN-S1", Question: "Where\nto store?", Chosen: "memory", DecidedBy: "sam"}
	if got := decisionRow(d); got != "CR-1 [decided, HDN-S1] Where to store? -> memory by sam" {
		t.Errorf("decision row: %s", got)
	}
}

// bigSpec is about 12,000 tokens.
func bigSpec() *models.Spec {
	var b strings.Builder
	b.WriteString("What this is for.\n\n")
	for i := range 12 {
		fmt.Fprintf(&b, "## Part %d\n\n%s\n\n### Detail %d\n\n```sh\n# not a heading\n```\n%s\n\n", i+1, words(400), i+1, words(400))
	}
	architecture := "Start here.\n# Storage\nTables.\n# Transport\nHTTP."
	approver := "sam"
	return &models.Spec{ID: uuid.New(), DisplayID: "HDN-S3", Title: "A large spec", Status: models.SpecStatusApproved, Author: "planner", ApprovedBy: &approver,
		Description: b.String(), Architecture: &architecture, Goals: []string{"Fast", "Small"}, Constraints: []string{"No workers"},
		AcceptanceCriteria: []models.AcceptanceCriterion{{ID: "ac-1", Description: "It is fast"}}}
}

func TestSpecOutlineAndSections(t *testing.T) {
	spec := bigSpec()
	if n := countTokens(spec.Description); n < 9000 {
		t.Fatalf("the spec has only %d tokens", n)
	}
	outline := compact(t, specOverview(spec, 0))
	contains(t, outline, "HDN-S3 A large spec\napproved, by planner, approved by sam\nOutline of about ", "\n1 Opening (", "\n2 Part 1 (",
		"\n  3 Detail 1 (", "\n26 Goals (", "\n27 Architecture (", "\n  28 Storage (", "\n30 Constraints (", "\n31 Acceptance criteria (")
	if strings.Contains(outline, "not a heading") {
		t.Error("a comment in a code block is taken for a heading")
	}

	sections := sectionsOf(spec)
	for part, want := range map[string]string{
		"2": "## Part 1", "3": "### Detail 1", "Part 12": "## Part 12", "## detail 4": "### Detail 4", "storage": "# Storage\nTables.",
		"goals": "- Fast\n- Small", "ARCHITECTURE": "Start here.", "criteria": "ac-1 It is fast", "constr": "- No workers",
	} {
		sec, err := findSection(sections, part)
		if err != nil {
			t.Errorf("%s: %v", part, err)
			continue
		}
		if !strings.HasPrefix(sec.text, want) {
			t.Errorf("part %s starts %q", part, clip(sec.text, 40))
		}
	}
	if sec, _ := findSection(sections, "2"); !strings.Contains(sec.text, "### Detail 1") || strings.Contains(sec.text, "Part 2") ||
		spec.Description[sec.start:sec.end] != sec.text {
		t.Error("a section does not hold exactly what is under its heading")
	}
	for _, part := range []string{"0", "99", "nothing", "det", ""} {
		if _, err := findSection(sections, part); err == nil {
			t.Errorf("part %q was found", part)
		}
	}
	contains(t, specOverview(spec, 30), "\n31 Acceptance")
	specOverview(spec, 1000) // past the end: no panic

	now := time.Now()
	small := &models.Spec{DisplayID: "HDN-S4", Title: "Small", Status: models.SpecStatusDraft, Author: "a", Description: "Do it.\n## How\nWell.", Goals: []string{"One"}, DeletedAt: &now}
	if got := specOverview(small, 0); got != "HDN-S4 Small\nDELETED, by a\n\nDo it.\n## How\nWell.\n\n## Goals\n- One" {
		t.Errorf("a small spec: %q", got)
	}
}
