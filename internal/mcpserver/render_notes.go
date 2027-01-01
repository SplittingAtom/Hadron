package mcpserver

import (
	"fmt"
	"strings"
	"time"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// How coordinator's notes are written out. A memory of a project without them
// has no NoteFields and never gets here.

const (
	// noteRowTokens is the most of a note's text a row of a list holds.
	noteRowTokens = 400
	// minNoteChars is the least of a pinned note the brief shows.
	minNoteChars = 70
)

// noteState is what a reader has to know before relying on a note.
func noteState(m *models.ProjectMemory) string {
	pinned, late := "", ""
	if m.Pinned {
		pinned = "pinned"
	}
	if m.OutOfDate {
		late = "may be out of date"
	}
	return joined(", ", string(m.Status), pinned, late)
}

// noteRow is a note in a list.
func noteRow(m *models.ProjectMemory, now time.Time) string {
	body := strings.TrimSpace(m.Body)
	if !strings.HasPrefix(body, m.Title) {
		body = m.Title + ": " + body
	}
	return fmt.Sprintf("%s [%s] %s (%s)", m.DisplayID, noteState(m), excerpt(body, noteRowTokens, "hadron_read "+m.DisplayID),
		joined(", ", line(m.Author, 40), age(now, m.CreatedAt)))
}

// noteText is a note in full.
func noteText(m *models.ProjectMemory) string {
	changed := ""
	if m.Version > 1 {
		changed = joined(" ", "changed", m.UpdatedAt.UTC().Format(models.NoteDate), labelled("by", line(m.UpdatedBy, 40)))
	}
	about := joined(", ", string(m.Type), labelled("by", line(m.Author, 40)), "written "+m.CreatedAt.UTC().Format(models.NoteDate), changed,
		labelled("review on", m.ReviewOn), labelled("removed as", strings.ReplaceAll(string(m.RemovalReason), "_", " ")))
	return fmt.Sprintf("%s [%s] %s\n%s\n\n%s", m.DisplayID, noteState(m), m.Title, about, m.Body)
}

// keptNotes is the brief's section of notes. The pinned ones are all there, and
// share the room that the newest few take.
func keptNotes(p *service.ProjectBrief, rows int) string {
	if p.NotesTotal+p.Kept.Unreviewed+p.Kept.OutOfDate == 0 {
		return ""
	}
	var b strings.Builder
	width := 80 + 30*rows
	shown := min(len(p.Notes), briefNotes, rows)
	older := ""
	switch {
	case p.Kept.Pinned:
		shown = len(p.Notes)
		width = max(minNoteChars, min(width, briefNotes*width/shown))
		b.WriteString("\nNotes (pinned)\n")
	case shown > 0:
		if n := p.NotesTotal - shown; n > 0 {
			older = fmt.Sprintf(", %d older", n)
		}
		fmt.Fprintf(&b, "\nNotes (newest first, none pinned%s)\n", older)
	default:
		b.WriteString("\nNotes\n")
	}
	if shown > 0 {
		b.WriteString(service.NotesRule + "\n")
	}
	for i := range p.Notes[:shown] {
		m := &p.Notes[i]
		state := ""
		if !p.Kept.Pinned {
			state = "[" + noteState(m) + "] "
		}
		fmt.Fprintf(&b, "- %s %s%s\n", m.DisplayID, state, service.NoteStart(m, width))
	}
	b.WriteString(p.Kept.Waiting() + ": hadron_find in notes\n")
	return b.String()
}
