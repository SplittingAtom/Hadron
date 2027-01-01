package service

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/splittingatom/hadron/internal/models"
)

func TestNoteStart(t *testing.T) {
	long := strings.Repeat("é", 500)
	for _, c := range []struct{ name, title, body, want string }{
		{"the title starts the text", "Run it", "Run it\ntwice", "Run it twice"},
		{"a title of its own", "How to run", "Run it twice, and look at the log after each of the two runs.", "How to run: Run it twice, and look at the log after each of…"},
		{"a long text", "T", long, "T: " + strings.Repeat("é", 96) + "…"},
		{"a long title", long, "The text. " + long, strings.Repeat("é", 65) + "…: The text. " + strings.Repeat("é", 21) + "…"},
		{"a short text", "A title longer than its text", "Yes.", "A title longer than its text: Yes."},
	} {
		got := NoteStart(&models.ProjectMemory{Body: c.body, NoteFields: &models.NoteFields{Title: c.title}}, 100)
		if got != c.want || utf8.RuneCountInString(got) > 100 {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
