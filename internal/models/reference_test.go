package models

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestFindTicketReferences(t *testing.T) {
	cases := []struct {
		name, text string
		want       []string
	}{
		{"none", "nothing to see", nil},
		{"empty", "", nil},
		{"one", "see HDN-12 for the cause", []string{"HDN-12"}},
		{"whole text", "HDN-12", []string{"HDN-12"}},
		{"punctuation around it", "(HDN-12), HDN-13. HDN-14/HDN-15: `HDN-16`", []string{"HDN-12", "HDN-13", "HDN-14", "HDN-15", "HDN-16"}},
		{"each once, in order of first appearance", "HDN-2 then HDN-1 then HDN-2", []string{"HDN-2", "HDN-1"}},
		{"a longer number is its own reference", "HDN-72", []string{"HDN-72"}},
		{"a longer code is its own reference", "XHDN-7", []string{"XHDN-7"}},
		{"not inside a word", "xHDN-7 HDN-7x HDN-7_a _HDN-7 éHDN-7 HDN-7é", nil},
		{"not in lower case", "hdn-7 Hdn-7", nil},
		{"code too long", "ABCDEFGHIJKL-7", nil},
		{"number too long", "HDN-1234567890", nil},
		{"code with digits", "K8S-3", []string{"K8S-3"}},
		{"not inside a URL", "at https://example.com/tickets/HDN-7 and HDN-8", []string{"HDN-8"}},
		{"a hyphen may follow or precede", "HDN-7-fix pre-HDN-8", []string{"HDN-7", "HDN-8"}},
		{"across lines", "HDN-1\nHDN-2", []string{"HDN-1", "HDN-2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FindTicketReferences(c.text); !reflect.DeepEqual(got, c.want) {
				t.Errorf("FindTicketReferences(%q) = %v, want %v", c.text, got, c.want)
			}
		})
	}

	t.Run("stops at the cap", func(t *testing.T) {
		var b strings.Builder
		for i := 1; i <= MaxReferencesPerText+10; i++ {
			fmt.Fprintf(&b, "HDN-%d ", i)
		}
		got := FindTicketReferences(b.String())
		if len(got) != MaxReferencesPerText || got[len(got)-1] != fmt.Sprintf("HDN-%d", MaxReferencesPerText) {
			t.Errorf("found %d references ending %s, want the first %d", len(got), got[len(got)-1], MaxReferencesPerText)
		}
	})
}
