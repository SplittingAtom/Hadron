package mcpserver

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
)

// newSection is the name under which a section is added after the last one of
// a spec's text.
const newSection = "end"

// revision is a change of a spec's text: the one field it is in, and what the
// answer says of it.
type revision struct {
	fields models.UpdateSpecRequest
	did    string
}

// reviseSection puts text in the place of the section called name: all that
// hadron_read shows of it, with the sections inside it. The rest of the spec
// stays as it is, to the byte.
func reviseSection(s *models.Spec, name, text string) (*revision, error) {
	sections := sectionsOf(s)
	text = trimBlankLines(text)
	if strings.EqualFold(strings.TrimSpace(name), newSection) {
		return addSection(s, sections, text)
	}
	sec, err := sectionToRevise(sections, name)
	if err != nil {
		return nil, err
	}
	out := &revision{did: fmt.Sprintf("section %d %s replaced", sec.number, line(sec.title, 60))}
	switch sec.field {
	case specGoals:
		out.fields.Goals, err = listItems(withoutTitle(sec, text))
		return out, err
	case specConstraints:
		out.fields.Constraints, err = listItems(withoutTitle(sec, text))
		return out, err
	case specCriteria:
		out.fields.AcceptanceCriteria, err = criteriaFrom(s.AcceptanceCriteria, withoutTitle(sec, text))
		return out, err
	}

	whole, field := s.Description, &out.fields.Description
	if sec.field == specArchitecture {
		whole, field = *s.Architecture, &out.fields.Architecture
	}
	if sec.field == specArchitecture && sec.level == 1 {
		text = withoutTitle(sec, text)
	} else if text, err = underHeading(sections, sec, text); err != nil {
		return nil, err
	}
	// The blank lines before the next section stay.
	text += sec.text[len(strings.TrimRight(sec.text, " \t\r\n")):]
	revised, err := splice(whole, sec.start, sec.end, text)
	if err != nil {
		return nil, err
	}
	*field = &revised
	return out.renumbered(s, sections, sec.number), nil
}

// addSection puts a section after the last one of the description.
func addSection(s *models.Spec, sections []section, text string) (*revision, error) {
	title, _, has := firstHeading(text)
	if !has {
		return nil, fmt.Errorf("text: a new section starts with its heading, such as ## Risks")
	}
	before := strings.TrimRight(s.Description, " \t\r\n")
	if before != "" {
		before += "\n\n"
	}
	revised, err := splice(before, len(before), len(before), text)
	if err != nil {
		return nil, err
	}
	number := 1
	for _, sec := range sections {
		if sec.field == specDescription {
			number++
		}
	}
	out := &revision{did: fmt.Sprintf("section %d %s added", number, line(title, 60))}
	out.fields.Description = &revised
	return out.renumbered(s, sections, number-1), nil
}

// renumbered says so when the sections after the one numbered last have other
// numbers now: whoever goes on by the numbers read before would miss.
func (r *revision) renumbered(s *models.Spec, before []section, last int) *revision {
	after := *s
	if r.fields.Description != nil {
		after.Description = *r.fields.Description
	}
	if r.fields.Architecture != nil {
		after.Architecture = r.fields.Architecture
	}
	if last < len(before) && len(sectionsOf(&after)) != len(before) {
		r.did += "; the sections after it have new numbers"
	}
	return r
}

// sectionToRevise finds a section by its number, its heading, or both as the
// outline shows them ("4 Storage"). Reading takes the start of a heading too,
// and the first of two alike; writing does not guess.
func sectionToRevise(sections []section, name string) (*section, error) {
	name = strings.TrimSpace(name)
	if n, err := strconv.Atoi(name); err == nil && n >= 1 && n <= len(sections) {
		return &sections[n-1], nil
	}
	want := strings.ToLower(strings.Trim(name, "# "))
	var found []*section
	var numbers []string
	for i := range sections {
		sec := &sections[i]
		title := strings.ToLower(sec.title)
		list := sec.level == 1 && sec.field != specDescription && string(sec.field) == want
		if want != "" && (title == want || list || fmt.Sprintf("%d %s", sec.number, title) == want) {
			found = append(found, sec)
			numbers = append(numbers, strconv.Itoa(sec.number))
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, fmt.Errorf("section: no section %q; %s. \"%s\" adds one", clip(name, 80), sectionNames(sections), newSection)
	}
	return nil, fmt.Errorf("section: %s are all called %q; name one by its number", strings.Join(numbers, ", "), clip(name, 80))
}

// sectionNames lists the sections of a spec for a refusal.
func sectionNames(sections []section) string {
	const most = 40
	var names []string
	for _, sec := range sections[:min(most, len(sections))] {
		names = append(names, fmt.Sprintf("%d %s", sec.number, line(sec.title, 60)))
	}
	if len(names) == 0 {
		return "the spec has none"
	}
	out := "there are " + strings.Join(names, "; ")
	if len(sections) > most {
		out += fmt.Sprintf(" and more, to %d", len(sections))
	}
	return out
}

// underHeading is the text a section is replaced with. A text without the
// section's heading gets it. A heading that would move the section, or the
// ones after it, to another place in the outline is refused.
func underHeading(sections []section, sec *section, text string) (string, error) {
	level := headingLevel(sec.text)
	title, first, has := firstHeading(text)
	if has && !strings.EqualFold(title, sec.title) {
		// Numbers move when a section is added: the text may be meant for
		// the section that had this number when it was read.
		for _, other := range sections {
			inside := other.field == sec.field && other.start >= sec.start && other.end <= sec.end
			if !inside && strings.EqualFold(other.title, title) {
				return "", fmt.Errorf("text: it starts with the heading of section %d %s, but section %d is %s; "+
					"name the section by its heading if the numbers have changed since you read them, and start the text with that heading",
					other.number, line(other.title, 60), sec.number, line(sec.title, 60))
			}
		}
	}
	highest := level
	if level == 0 {
		// The opening, which has no heading of its own.
		for _, other := range sections {
			if l := headingLevel(other.text); other.field == sec.field && l > 0 && (highest == 0 || l < highest) {
				highest = l
			}
		}
	} else if !has || (first > level && !strings.EqualFold(title, sec.title)) {
		// What it starts with, if anything, is a heading inside the section.
		heading, _, _ := strings.Cut(sec.text, "\n")
		text = strings.TrimRight(heading, " \t\r") + "\n\n" + text
	} else if first != level {
		return "", fmt.Errorf("text: its heading has %s and the section's has %s; keep the section's",
			strings.Repeat("#", first), strings.Repeat("#", level))
	}
	for _, inner := range markdownSections(text, sec.field, "", 0) {
		if headingLevel(inner.text) < highest {
			return "", fmt.Errorf("text: the heading %q is above the section; use %s or deeper", line(inner.title, 60), strings.Repeat("#", highest))
		}
	}
	return text, nil
}

// splice puts text in the place of whole[start:end]. It refuses a text that
// would hide the headings after it, or be hidden itself, in a code block that
// is not closed.
func splice(whole string, start, end int, text string) (string, error) {
	want := len(markdownSections(text, "", "", 0))
	for _, sec := range markdownSections(whole, "", "", 0) {
		if sec.start < start || sec.start >= end {
			want++
		}
	}
	out := whole[:start] + text + whole[end:]
	if len(markdownSections(out, "", "", 0)) != want {
		return "", fmt.Errorf("text: a code block in it, or before it, is not closed and would take in the headings that follow; close its fence")
	}
	return out, nil
}

// firstHeading is the heading a text starts with.
func firstHeading(text string) (title string, level int, has bool) {
	headings := markdownSections(text, "", "", 0)
	if len(headings) == 0 || strings.TrimSpace(text[:headings[0].start]) != "" {
		return "", 0, false
	}
	return headings[0].title, headingLevel(headings[0].text), true
}

// headingLevel counts the # of the heading a section's text starts with.
func headingLevel(text string) int {
	if _, is := strings.CutPrefix(strings.TrimLeft(strings.TrimLeft(text, " \t"), "#"), " "); !is {
		return 0
	}
	text = strings.TrimLeft(text, " \t")
	return len(text) - len(strings.TrimLeft(text, "#"))
}

var blankLines = regexp.MustCompile(`^(?:[ \t]*\r?\n)+`)

// trimBlankLines leaves out the blank lines around a text.
func trimBlankLines(text string) string {
	return strings.TrimRight(blankLines.ReplaceAllString(text, ""), " \t\r\n")
}

// withoutTitle leaves out the title that hadron_read puts above a field which
// does not hold one itself.
func withoutTitle(sec *section, text string) string {
	title, _, has := firstHeading(text)
	if own, _, _ := firstHeading(sec.text); !has || !strings.EqualFold(title, sec.title) || strings.EqualFold(own, title) {
		return text
	}
	_, rest, _ := strings.Cut(text, "\n")
	return trimBlankLines(rest)
}

// bullet returns what follows the mark of a list's item.
func bullet(row string) (string, bool) {
	if rest, is := strings.CutPrefix(row, "- "); is {
		return strings.TrimSpace(rest), true
	}
	rest, is := strings.CutPrefix(row, "* ")
	return strings.TrimSpace(rest), is
}

// listItems reads a list as bullets writes it. A line without a mark goes on
// with the item before it.
func listItems(text string) ([]string, error) {
	var items []string
	for _, row := range strings.Split(text, "\n") {
		item, is := bullet(row)
		switch {
		case is && item != "":
			items = append(items, item)
		case strings.TrimSpace(row) == "" || is:
		case len(items) == 0:
			return nil, fmt.Errorf("text: this section is a list; write each item on a line that starts with \"- \"")
		default:
			items[len(items)-1] += "\n" + strings.TrimRight(row, " \t\r")
		}
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("text: the list needs at least one item, on a line that starts with \"- \"")
	}
	return items, nil
}

var criterionID = regexp.MustCompile(`^(ac-\d+)(?:[ :]+(.*))?$`)

// criteriaFrom reads the criteria as hadron_read shows them, each on a line
// that starts with its id. A new one starts with "- " and gets the next id.
func criteriaFrom(had []models.AcceptanceCriterion, text string) ([]models.AcceptanceCriterion, error) {
	last := 0
	number := func(id string) {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "ac-")); err == nil {
			last = max(last, n)
		}
	}
	for _, c := range had {
		number(c.ID)
	}
	var out []models.AcceptanceCriterion
	for _, row := range strings.Split(text, "\n") {
		statement, isNew := bullet(row)
		if !isNew {
			statement = strings.TrimSpace(row)
		}
		if statement == "" {
			continue
		}
		c := models.AcceptanceCriterion{Description: statement}
		if i := slices.IndexFunc(had, func(h models.AcceptanceCriterion) bool { return h.ID != "" && strings.HasPrefix(statement, h.ID+" ") }); i >= 0 {
			c = had[i]
			c.Description = strings.TrimSpace(statement[len(c.ID):])
		} else if m := criterionID.FindStringSubmatch(statement); m != nil {
			c.ID, c.Description = m[1], m[2]
			number(c.ID)
		} else if !isNew {
			if len(out) == 0 {
				return nil, fmt.Errorf("text: write each criterion on a line that starts with its id, or with \"- \" for a new one")
			}
			out[len(out)-1].Description += "\n" + statement
			continue
		}
		if c.Description == "" {
			return nil, fmt.Errorf("text: %s has no statement", c.ID)
		}
		if c.ID != "" && slices.ContainsFunc(out, func(o models.AcceptanceCriterion) bool { return o.ID == c.ID }) {
			return nil, fmt.Errorf("text: %s is there twice", c.ID)
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("text: write at least one criterion, on a line that starts with \"- \"")
	}
	for i := range out {
		if out[i].ID == "" {
			last++
			out[i].ID = fmt.Sprintf("ac-%d", last)
		}
	}
	return out, nil
}
