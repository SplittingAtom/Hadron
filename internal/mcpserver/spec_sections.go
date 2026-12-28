package mcpserver

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
)

// wholeSpec is the largest spec, in tokens, that is answered whole. Anything
// longer is answered with its outline.
const wholeSpec = 700

// specField is a field of a spec that holds text of its own.
type specField string

const (
	specDescription  specField = "description"
	specGoals        specField = "goals"
	specArchitecture specField = "architecture"
	specConstraints  specField = "constraints"
	specCriteria     specField = "criteria"
)

// section is one part of a spec: a Markdown heading of its description or its
// architecture with what is under it, or one of the lists. Sections are
// numbered through the whole spec, in reading order.
type section struct {
	number int
	title  string
	level  int // 1 is outermost
	field  specField
	// text is the section with its heading and every section inside it. In a
	// Markdown field it is field[start:end].
	text       string
	start, end int
}

// sectionsOf splits a spec into its sections.
func sectionsOf(s *models.Spec) []section {
	var out []section
	add := func(sec section) {
		sec.number = len(out) + 1
		out = append(out, sec)
	}
	for _, sec := range markdownSections(s.Description, specDescription, "Opening", 0) {
		add(sec)
	}
	if len(s.Goals) > 0 {
		add(section{title: "Goals", level: 1, field: specGoals, text: bullets(s.Goals)})
	}
	if s.Architecture != nil && strings.TrimSpace(*s.Architecture) != "" {
		add(section{title: "Architecture", level: 1, field: specArchitecture, text: *s.Architecture, end: len(*s.Architecture)})
		// Its own headings are inside it; text before the first of them is
		// read with the whole.
		for _, sec := range markdownSections(*s.Architecture, specArchitecture, "", 1) {
			add(sec)
		}
	}
	if len(s.Constraints) > 0 {
		add(section{title: "Constraints", level: 1, field: specConstraints, text: bullets(s.Constraints)})
	}
	if len(s.AcceptanceCriteria) > 0 {
		var rows []string
		for _, c := range s.AcceptanceCriteria {
			rows = append(rows, c.ID+" "+c.Description)
		}
		add(section{title: "Acceptance criteria", level: 1, field: specCriteria, text: strings.Join(rows, "\n")})
	}
	return out
}

func bullets(items []string) string {
	return "- " + strings.Join(items, "\n- ")
}

// markdownSections finds the headings of a Markdown text. Text before the
// first heading is a section called opening, or is left out when opening is
// empty. Levels are counted from the text's own outermost heading, under
// depth levels.
func markdownSections(text string, field specField, opening string, depth int) []section {
	type heading struct {
		at, level int
		title     string
	}
	var headings []heading
	fence := ""
	outermost := 7
	for at := 0; at < len(text); {
		end := at + strings.IndexByte(text[at:], '\n') + 1
		if end == at {
			end = len(text)
		}
		row := strings.TrimSpace(text[at:end])
		switch {
		case fence != "":
			if strings.HasPrefix(row, fence) {
				fence = ""
			}
		case strings.HasPrefix(row, "```"), strings.HasPrefix(row, "~~~"):
			fence = row[:3]
		case strings.HasPrefix(row, "#"):
			level := len(row) - len(strings.TrimLeft(row, "#"))
			if title := row[level:]; level <= 6 && strings.HasPrefix(title, " ") {
				headings = append(headings, heading{at, level, strings.Trim(title, "# ")})
				outermost = min(outermost, level)
			}
		}
		at = end
	}

	var out []section
	first := len(text)
	if len(headings) > 0 {
		first = headings[0].at
	}
	if opening != "" && strings.TrimSpace(text[:first]) != "" {
		out = append(out, section{title: opening, level: depth + 1, field: field, text: text[:first], end: first})
	}
	for i, h := range headings {
		end := len(text)
		for _, later := range headings[i+1:] {
			if later.level <= h.level {
				end = later.at
				break
			}
		}
		out = append(out, section{title: h.title, level: depth + h.level - outermost + 1, field: field,
			text: text[h.at:end], start: h.at, end: end})
	}
	return out
}

// findSection returns the section that part names, by its number in the
// outline or by its heading.
func findSection(sections []section, part string) (*section, error) {
	part = strings.TrimSpace(part)
	if n, err := strconv.Atoi(part); err == nil {
		if n < 1 || n > len(sections) {
			return nil, fmt.Errorf("part: the spec has sections 1 to %d, not %d", len(sections), n)
		}
		return &sections[n-1], nil
	}
	want := strings.ToLower(strings.Trim(part, "# "))
	var starts []*section
	for i := range sections {
		title := strings.ToLower(sections[i].title)
		if title == want || (want != "" && string(sections[i].field) == want && sections[i].level == 1 && sections[i].field != specDescription) {
			return &sections[i], nil
		}
		if want != "" && strings.HasPrefix(title, want) {
			starts = append(starts, &sections[i])
		}
	}
	if len(starts) == 1 {
		return starts[0], nil
	}
	return nil, fmt.Errorf("part: no section %q; name one by its number or heading, as the spec's outline lists them", clip(part, 80))
}

// specHead is what is said of a spec before its text.
func specHead(s *models.Spec) string {
	state := string(s.Status)
	if s.DeletedAt != nil {
		state = "DELETED"
	}
	approved := ""
	if s.ApprovedBy != nil && *s.ApprovedBy != "" {
		approved = "approved by " + *s.ApprovedBy
	}
	return fmt.Sprintf("%s %s\n%s", s.DisplayID, line(s.Title, 300), joined(", ", state, labelled("by", s.Author), approved))
}

// specOverview is a spec as it is answered first: whole when it is short,
// else its outline, with the size of each section.
func specOverview(s *models.Spec, cursor int) string {
	sections := sectionsOf(s)
	head := specHead(s)
	var whole strings.Builder
	total := 0
	for _, sec := range sections {
		if sec.level > 1 {
			continue // inside the section before it
		}
		if sec.field != specDescription {
			whole.WriteString("\n## " + sec.title + "\n")
		}
		whole.WriteString(strings.TrimSpace(sec.text) + "\n")
		total += countTokens(sec.text)
	}
	if total <= wholeSpec {
		return head + "\n\n" + strings.TrimSpace(whole.String())
	}
	rows := make([]string, 0, len(sections))
	for _, sec := range sections[min(cursor, len(sections)):] {
		rows = append(rows, fmt.Sprintf("%s%d %s (%d)", strings.Repeat("  ", sec.level-1), sec.number, line(sec.title, 90), countTokens(sec.text)))
	}
	head += fmt.Sprintf("\nOutline of about %d tokens; read a section with part \"<number>\". Tokens in brackets.", total)
	return list(head, rows, cursor, len(sections))
}

// sectionsWith names the sections of a spec that hold every one of words: the
// innermost ones, at most five.
func sectionsWith(s *models.Spec, words []string) string {
	sections := sectionsOf(s)
	holds := make([]bool, len(sections))
	for i, sec := range sections {
		text := strings.ToLower(sec.text)
		holds[i] = !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, strings.ToLower(w)) })
	}
	var out []string
	for i, sec := range sections {
		inner := false
		for j := i + 1; j < len(sections) && sections[j].level > sec.level; j++ {
			inner = inner || holds[j]
		}
		if holds[i] && !inner && len(out) < 5 {
			out = append(out, fmt.Sprintf("%d %s", sec.number, line(sec.title, 60)))
		}
	}
	return strings.Join(out, "; ")
}
