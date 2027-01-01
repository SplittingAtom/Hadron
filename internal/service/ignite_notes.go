package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/splittingatom/hadron/internal/models"
)

// BriefNotes is what a briefing shows of a project's memories.
type BriefNotes struct {
	// Notes are the newest memories or, in a project with coordinator's notes
	// that has pinned some, the pinned ones. A note that may be out of date is
	// not among them.
	Notes []models.ProjectMemory
	// NotesTotal is how many memories the newest are the first of.
	NotesTotal int
	// Kept is set in a project with coordinator's notes.
	Kept *KeptNotes
}

// KeptNotes is what a briefing says besides in a project with coordinator's
// notes.
type KeptNotes struct {
	// Pinned says that Notes are the pinned ones.
	Pinned     bool
	Unreviewed int
	OutOfDate  int
}

// Waiting says how many notes somebody has to look at.
func (k *KeptNotes) Waiting() string {
	return fmt.Sprintf("%d unreviewed, %d past review", k.Unreviewed, k.OutOfDate)
}

// NotesRule is what a briefing says of every note. The trial of coordinator's
// notes is measured by the logs it asks for.
const NotesRule = "The code, the spec and the ticket win over a note. In your ticket's work log, name each note you used and each that was wrong."

// briefNotes reads the memories a briefing shows, newest at most of them or all
// that are pinned. When every pinned note may be out of date it is as if none
// was pinned.
func (s *IgniteService) briefNotes(ctx context.Context, project *models.Project, newest int) (out BriefNotes, err error) {
	filter := models.NoteFilter{}
	if project.Settings.KeepsNotes() {
		counts, err := s.memoryRepo.Counts(ctx, project.ID)
		if err != nil {
			return out, fmt.Errorf("count notes: %w", err)
		}
		out.Kept = &KeptNotes{Unreviewed: counts.Unreviewed, OutOfDate: counts.OutOfDate}
		inDate := false
		filter.OutOfDate = &inDate
		pinned := filter
		pinned.Pinned = true
		if out.Notes, err = s.memoryRepo.List(ctx, project.ID, pinned, models.PaginationParams{Page: 1, PerPage: models.MaxPinnedNotes}); err != nil {
			return out, fmt.Errorf("list pinned notes: %w", err)
		}
		if len(out.Notes) > 0 {
			out.Kept.Pinned, out.NotesTotal = true, len(out.Notes)
			return out, nil
		}
	}
	if out.Notes, err = s.memoryRepo.List(ctx, project.ID, filter, models.PaginationParams{Page: 1, PerPage: newest}); err != nil {
		return out, fmt.Errorf("list memories: %w", err)
	}
	if out.NotesTotal, err = s.memoryRepo.Count(ctx, project.ID, filter); err != nil {
		return out, fmt.Errorf("count memories: %w", err)
	}
	return out, nil
}

// igniteNoteChars is how much of a pinned note the briefing shows: its title
// and the start of its text.
const igniteNoteChars = 240

// writeNotes opens the briefing with the project's memories.
func writeNotes(b *strings.Builder, n BriefNotes) {
	if n.Kept == nil {
		if len(n.Notes) > 0 {
			b.WriteString("\n## Project notes (remembered)\n")
			for _, m := range n.Notes {
				fmt.Fprintf(b, "- %s\n", strings.ReplaceAll(m.Body, "\n", " "))
			}
		}
		return
	}
	if len(n.Notes) == 0 && n.Kept.Unreviewed+n.Kept.OutOfDate == 0 {
		return
	}
	switch {
	case n.Kept.Pinned:
		fmt.Fprintf(b, "\n## Project notes (pinned)\n%s\n", NotesRule)
		for i := range n.Notes {
			m := &n.Notes[i]
			fmt.Fprintf(b, "- %s %s\n", m.DisplayID, NoteStart(m, igniteNoteChars))
		}
	case len(n.Notes) > 0:
		fmt.Fprintf(b, "\n## Project notes (newest; none is pinned)\n%s\n", NotesRule)
		for i := range n.Notes {
			m := &n.Notes[i]
			fmt.Fprintf(b, "- %s [%s] %s\n", m.DisplayID, m.Status, strings.ReplaceAll(m.Body, "\n", " "))
		}
	default:
		b.WriteString("\n## Project notes\n")
	}
	fmt.Fprintf(b, "%s. A note in full: GET /memories/{id} | hadron memory show <note>\n", n.Kept.Waiting())
}

// minNoteStart is the least NoteStart cuts a note to for being short.
const minNoteStart = 60

// NoteStart is a note's title and the start of its text, on one line of at most
// limit characters. A title that only repeats how the text starts is not given
// twice, and a long one leaves a third of the line to the text. The line is not
// longer than the text itself, so that the start of a note costs no more than
// all of it.
func NoteStart(m *models.ProjectMemory, limit int) string {
	body := strings.Join(strings.Fields(m.Body), " ")
	title := strings.Join(strings.Fields(m.Title), " ")
	if strings.HasPrefix(body, title) {
		return cut(body, limit)
	}
	limit = min(limit, max(minNoteStart, utf8.RuneCountInString(body)))
	title = cut(title, limit*2/3)
	return title + ": " + cut(body, limit-utf8.RuneCountInString(title)-2)
}

// cut ends a text after at most limit characters, and shows that it did.
func cut(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:limit-1])) + "…"
}
