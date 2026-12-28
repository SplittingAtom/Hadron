package mcpserver

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/splittingatom/hadron/internal/models"
)

const revisable = "Why.\n\n## A\n\na\n\n### A one\n\n1\n\n### A two\n\n2\n\n## B\n\nb\n\n## Twice\n\nx\n\n## Twice\n\ny\n"

func TestReviseSection(t *testing.T) {
	replaced := func(old, new string) string { return strings.Replace(revisable, old, new, 1) }
	for name, tc := range map[string]struct {
		section, text string
		want, refused string
	}{
		"its heading is kept":             {section: "B", text: "\n\nnew\n\n", want: replaced("## B\n\nb", "## B\n\nnew")},
		"its heading is there":            {section: "5", text: "## B\nnew", want: replaced("## B\n\nb", "## B\nnew")},
		"another heading":                 {section: "5", text: "## C\nnew", want: replaced("## B\n\nb", "## C\nnew")},
		"with what is inside":             {section: "2 A", text: "## A\nnew", want: replaced("## A\n\na\n\n### A one\n\n1\n\n### A two\n\n2", "## A\nnew")},
		"starts with one inside":          {section: "A", text: "### A two\n\nnew", want: replaced("a\n\n### A one\n\n1\n\n### A two\n\n2", "### A two\n\nnew")},
		"one after it":                    {section: "B", text: "## B\nb\n## C\nc", want: replaced("## B\n\nb", "## B\nb\n## C\nc")},
		"the last":                        {section: "7", text: "z", want: replaced("\ny\n", "\nz\n")},
		"the opening":                     {section: "opening", text: "Because.", want: replaced("Why.", "Because.")},
		"a comment in a block":            {section: "B", text: "```sh\n# no heading\n```", want: replaced("## B\n\nb", "## B\n\n```sh\n# no heading\n```")},
		"added":                           {section: "End", text: "## C\n\nc", want: revisable + "\n## C\n\nc"},
		"two of that name":                {section: "twice", text: "z", refused: "section: 6, 7 are all called"},
		"the start of a name":             {section: "Twi", text: "z", refused: "no section \"Twi\"; there are 1 Opening; 2 A; 3 A one"},
		"number and name disagree":        {section: "4 B", text: "z", refused: "no section"},
		"zero":                            {section: "0", text: "z", refused: "no section"},
		"the text of another":             {section: "4", text: "## B\nnew", refused: "starts with the heading of section 5 B, but section 4 is A two"},
		"another level":                   {section: "A one", text: "## A one\nnew", refused: "its heading has ## and the section's has ###"},
		"a higher heading in it":          {section: "A one", text: "new\n\n## Z\nz", refused: "\"Z\" is above the section; use ### or deeper"},
		"a higher heading in the opening": {section: "1", text: "# Title\nnew", refused: "use ## or deeper"},
		"an open block":                   {section: "A", text: "```\nnew", refused: "a code block"},
		"added without a heading":         {section: "end", text: "c", refused: "starts with its heading"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := reviseSection(&models.Spec{Description: revisable}, tc.section, tc.text)
			if tc.refused != "" {
				if err == nil || !strings.Contains(err.Error(), tc.refused) {
					t.Fatalf("refusal %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if *got.fields.Description != tc.want || got.fields.Architecture != nil {
				t.Errorf("became\n%q\nwant\n%q", *got.fields.Description, tc.want)
			}
		})
	}

	// Every section written back as it was read leaves the spec as it was.
	spec := bigSpec()
	for _, sec := range sectionsOf(spec) {
		got, err := reviseSection(spec, fmt.Sprint(sec.number), sec.text)
		if err != nil {
			t.Fatalf("%d %s: %v", sec.number, sec.title, err)
		}
		f := got.fields
		if (f.Description != nil && *f.Description != spec.Description) || (f.Architecture != nil && *f.Architecture != *spec.Architecture) ||
			(f.Goals != nil && !slices.Equal(f.Goals, spec.Goals)) || (f.AcceptanceCriteria != nil && !slices.Equal(f.AcceptanceCriteria, spec.AcceptanceCriteria)) ||
			strings.Contains(got.did, "numbers") {
			t.Errorf("%d %s changed the spec: %s", sec.number, sec.title, got.did)
		}
	}

	if _, err := reviseSection(&models.Spec{Description: "```\nopen"}, "end", "## C"); err == nil {
		t.Error("a section was added inside a code block")
	}
	if got, err := reviseSection(&models.Spec{}, "end", "## C"); err != nil || *got.fields.Description != "## C" {
		t.Errorf("the first section: %v", err)
	}
	if _, err := reviseSection(&models.Spec{}, "1", "x"); err == nil || !strings.Contains(err.Error(), "has none") {
		t.Errorf("an empty spec: %v", err)
	}
	many := &models.Spec{Description: strings.Repeat("## Part with a rather long heading that goes on and on\n", 200)}
	if _, err := reviseSection(many, "x", "x"); countTokens(err.Error()) > maxTokens || !strings.Contains(err.Error(), "and more, to 200") {
		t.Errorf("%d tokens", countTokens(err.Error()))
	}
}

func TestListItems(t *testing.T) {
	got, err := listItems("- Fast\n  and more\n\n* Small\n- \n")
	if err != nil || !slices.Equal(got, []string{"Fast\n  and more", "Small"}) {
		t.Errorf("%q %v", got, err)
	}
	for _, text := range []string{"Fast", "- ", ""} {
		if _, err := listItems(text); err == nil {
			t.Errorf("%q was taken", text)
		}
	}
}

func TestCriteriaFrom(t *testing.T) {
	passed := true
	had := []models.AcceptanceCriterion{{ID: "ac-1", Description: "One", Passed: &passed}, {ID: "perf", Description: "Two"}, {ID: "ac-3", Description: "Three"}}
	got, err := criteriaFrom(had, "ac-1 Uno\n\n- New\nperf Two\nand more\n- ac-7: Seven\n* Newer")
	want := "[{ac-1 Uno} {ac-8 New} {perf Two\nand more} {ac-7 Seven} {ac-9 Newer}]"
	var short []struct{ ID, Description string }
	for _, c := range got {
		short = append(short, struct{ ID, Description string }{c.ID, c.Description})
	}
	if err != nil || fmt.Sprint(short) != want || got[0].Passed != &passed {
		t.Errorf("%v %v", short, err)
	}
	for text, refused := range map[string]string{"It works": "starts with its id", "ac-1 a\nac-1 b": "ac-1 is there twice", "- ": "at least one", "ac-1 a\nac-3": "ac-3 has no statement"} {
		if _, err := criteriaFrom(had, text); err == nil || !strings.Contains(err.Error(), refused) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
