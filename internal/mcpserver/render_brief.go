package mcpserver

import (
	"fmt"
	"strings"
	"time"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// The project brief is 600 to 800 tokens for a busy project. briefRows is how
// many rows of each list it starts with; it shows fewer until it fits.
const (
	briefTokens = 760
	briefRows   = 5
	briefNotes  = 3
)

// projectBrief is where a project stands, for the start of a session.
func projectBrief(project *models.Project, agent string, p *service.ProjectBrief, now time.Time) string {
	text := ""
	for rows := briefRows; rows > 0; rows-- {
		text = projectBriefRows(project, agent, p, now, rows)
		if countTokens(text) <= briefTokens {
			break
		}
	}
	return text
}

func projectBriefRows(project *models.Project, agent string, p *service.ProjectBrief, now time.Time, rows int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s). You are %s.\n", line(project.Name, 80), project.Code, agent)
	title := 60 + 10*rows

	// group writes a list under its name and its full count.
	group := func(name string, total, shown int, row func(i int) string) {
		if total == 0 {
			return
		}
		shown = min(shown, rows)
		fmt.Fprintf(&b, "\n%s (%d%s)\n", name, total, map[bool]string{true: fmt.Sprintf(", first %d", shown)}[shown < total])
		for i := range shown {
			b.WriteString(row(i) + "\n")
		}
	}

	if p.Kept != nil {
		b.WriteString(keptNotes(p, rows))
	} else if p.NotesTotal > 0 {
		shown := min(len(p.Notes), briefNotes, rows)
		older := ""
		if n := p.NotesTotal - shown; n > 0 {
			older = fmt.Sprintf(", %d older: hadron_find in notes", n)
		}
		fmt.Fprintf(&b, "\nNotes (newest first%s)\n", older)
		for _, n := range p.Notes[:shown] {
			b.WriteString("- " + line(n.Body, 80+30*rows) + "\n")
		}
	}
	if p.Benchmarks != "" {
		b.WriteString("\n" + p.Benchmarks + "\n")
	}
	group("Lanes", len(p.Lanes), len(p.Lanes), func(i int) string { return laneState(&p.Lanes[i], title) })
	group("Gates waiting for the owner", len(p.Gates), len(p.Gates), func(i int) string {
		g := p.Gates[i]
		waited := ""
		if g.SubmittedAt != nil {
			waited = " (" + age(now, *g.SubmittedAt) + ")"
		}
		return g.DisplayID + " " + line(g.Title, title) + waited
	})
	group("Open decisions", len(p.Decisions), len(p.Decisions), func(i int) string {
		d := p.Decisions[i]
		return fmt.Sprintf("%s [%s] %s", d.Key, decisionAbout(&d), line(d.Question, title))
	})
	group("Yours in progress", len(p.Mine), len(p.Mine), func(i int) string { return heldRow(&p.Mine[i], "", title, now) })
	others := p.InProgressTotal - len(p.Mine)
	if len(p.InProgress) == 0 {
		others = 0
	}
	group("Others in progress", others, len(p.InProgress), func(i int) string {
		return heldRow(&p.InProgress[i], p.InProgress[i].AssignedTo, title, now)
	})
	group("Ready, in the order hadron_take gives them", p.ReadyTotal, len(p.Ready), func(i int) string {
		t := p.Ready[i]
		return fmt.Sprintf("%s [%s, %s] %s", taskRef(&t), t.Priority, t.TicketType, line(t.Title, title))
	})
	if p.ReadyTotal == 0 {
		b.WriteString("\nNothing is ready to take.\n")
	}
	group("Blocked", p.BlockedTotal, len(p.Blocked), func(i int) string {
		t := p.Blocked[i]
		ref := t.DisplayID
		if ref == "" {
			ref = t.ID.String()
		}
		return fmt.Sprintf("%s by %s: %s", ref, line(strings.Join(t.BlockerRefs, ", "), 60), line(t.Title, title))
	})
	if p.InReview > 0 {
		fmt.Fprintf(&b, "\nIn review: %d\n", p.InReview)
	}
	return strings.TrimSpace(b.String())
}

// heldRow is a task someone is working on.
func heldRow(t *models.Ticket, who string, title int, now time.Time) string {
	since := ""
	if t.StartedAt != nil {
		since = age(now, *t.StartedAt)
	}
	stage := string(t.Stage)
	if stage == "" {
		stage = string(t.Status)
	}
	return fmt.Sprintf("%s [%s] %s", taskRef(t), joined(", ", stage, who, since), line(t.Title, title))
}

// laneState is an active lane in a row: where it is, how full, what is next.
func laneState(l *service.LaneState, title int) string {
	where := string(l.Status)
	if l.Stale {
		where += ", STALE"
	}
	if l.Wave != nil {
		where += fmt.Sprintf(", %s %s %d/%d done", l.Wave.DisplayID, l.Wave.Status, l.Finished, l.Total)
	}
	if l.Status == models.LaneStatusActive {
		where += fmt.Sprintf(", %d/%d agents", l.Running, l.AgentCap)
	}
	row := fmt.Sprintf("%s [%s] %s", l.DisplayID, where, line(l.Name, title))
	if l.Next != "" {
		row += ". Next: " + line(l.Next, title)
	}
	return row
}

// decisionAbout names what a decision is about.
func decisionAbout(d *models.Decision) string {
	return joined("", d.TicketDisplayID, d.SpecDisplayID, d.LaneDisplayID, d.BenchmarkDisplayID)
}
