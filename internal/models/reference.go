package models

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// TicketReference is a ticket that a piece of text names by its display id,
// such as HDN-12. It is worked out when the text is read and is not stored;
// it is not a typed link (TicketLink).
type TicketReference struct {
	// DisplayID is the reference exactly as it is written in the text.
	DisplayID string       `json:"display_id"`
	TicketID  uuid.UUID    `json:"ticket_id"`
	Title     string       `json:"title"`
	Status    TicketStatus `json:"status"`
	// Deleted is true when the ticket referred to has been deleted.
	Deleted bool `json:"deleted,omitempty"`
}

// MaxReferencesPerText is how many different references are looked up in one
// text. Any further ones are left as text.
const MaxReferencesPerText = 50

// referencePattern has the shape of a display id: a project code (see
// projectCodePattern), a hyphen and a number. The web UI repeats it in
// web/src/components/shared/ticket-references.tsx.
var referencePattern = regexp.MustCompile(`[A-Z][A-Z0-9]{1,9}-[0-9]{1,9}`)

// FindTicketReferences returns the display ids written in text, each once, in
// the order they first appear, and at most MaxReferencesPerText of them. A
// reference is a whole token in capitals: HDN-7 is not found inside HDN-72,
// XHDN-7 or hdn-7. One inside a URL (a word containing "://") is not a
// reference. Whether a ticket of that name exists is not checked here.
func FindTicketReferences(text string) []string {
	var found []string
	seen := map[string]bool{}
	for _, loc := range referencePattern.FindAllStringIndex(text, -1) {
		start, end := loc[0], loc[1]
		if before, _ := utf8.DecodeLastRuneInString(text[:start]); start > 0 && isWordRune(before) {
			continue
		}
		if after, _ := utf8.DecodeRuneInString(text[end:]); end < len(text) && isWordRune(after) {
			continue
		}
		if inURL(text, start, end) {
			continue
		}
		ref := text[start:end]
		if seen[ref] {
			continue
		}
		seen[ref] = true
		found = append(found, ref)
		if len(found) == MaxReferencesPerText {
			break
		}
	}
	return found
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// inURL reports whether text[start:end] is part of a word that holds "://".
func inURL(text string, start, end int) bool {
	from := strings.LastIndexFunc(text[:start], unicode.IsSpace) + 1
	to := len(text)
	if i := strings.IndexFunc(text[end:], unicode.IsSpace); i >= 0 {
		to = end + i
	}
	return strings.Contains(text[from:to], "://")
}
