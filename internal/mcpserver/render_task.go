package mcpserver

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
)

// The budgets of a task's brief, in tokens. What is cut says how to read it
// whole.
const (
	briefDescription = 1000
	briefCriterion   = 60
	briefDecisions   = 6
)

// maxTitle is the longest title shown in a row, in characters.
const maxTitle = 110

// taskRef is how a task is named: its display id, or its UUID in a project
// from before codes were required.
func taskRef(t *models.Ticket) string {
	if t.DisplayID != "" {
		return t.DisplayID
	}
	return t.ID.String()
}

// taskRow is one task in a list. blockers are the unfinished tasks it waits
// for: without them a ready task would read as one to take.
func taskRow(t *models.Ticket, blockers []string) string {
	where := string(t.Status)
	if t.Stage != "" && string(t.Stage) != where {
		where += "/" + string(t.Stage)
	}
	return fmt.Sprintf("%s [%s] %s", taskRef(t),
		joined(", ", where, labelled("blocked by", line(strings.Join(blockers, " "), 60)), string(t.Priority), string(t.TicketType), t.AssignedTo), line(t.Title, maxTitle))
}

// taskPlace says where a task is planned: its wave and its rank in it.
type taskPlace struct {
	wave     string // display id, empty outside a wave
	position int
}

// taskBrief is a task as the agent that works on it needs it.
func taskBrief(t *models.Ticket, spec *models.Spec, place taskPlace) string {
	var b strings.Builder
	ref := taskRef(t)
	fmt.Fprintf(&b, "%s %s\n", ref, line(t.Title, 300))

	state := string(t.Status)
	if t.DeletedAt != nil {
		state = "DELETED"
	}
	wave := ""
	if place.wave != "" {
		wave = fmt.Sprintf("wave %s #%d", place.wave, place.position)
	}
	attempt := ""
	if t.Attempts > 1 {
		attempt = fmt.Sprintf("attempt %d", t.Attempts)
	}
	b.WriteString(joined(", ", state, labelled("stage", string(t.Stage)), string(t.Priority), string(t.TicketType),
		labelled("effort", string(t.Effort)), wave, labelled("held by", t.AssignedTo), attempt,
		labelled("labels", strings.Join(t.Labels, " "))) + "\n")
	if spec != nil {
		fmt.Fprintf(&b, "spec %s %s\n", spec.DisplayID, line(spec.Title, maxTitle))
	}
	if code := joined(", ", labelled("repo", t.Repository), labelled("target", t.TargetBranch), labelled("branch", t.Branch),
		labelled("PR", t.PullRequestURL)); code != "" {
		b.WriteString(code + "\n")
	}
	for _, d := range t.Dependencies {
		word := "blocks"
		if d.Direction == models.DependencyBlockedBy {
			word = "blocked by"
			if !d.Blocking {
				continue // finished: nothing to wait for
			}
		}
		fmt.Fprintf(&b, "%s %s [%s] %s\n", word, dependencyRef(d), d.Status, line(d.Title, 80))
	}
	if links := linkList(t.Links); links != "" {
		b.WriteString("links: " + links + "\n")
	}

	if t.Description != "" {
		fmt.Fprintf(&b, "\n%s\n", excerpt(t.Description, briefDescription, `hadron_read `+ref+` part "description"`))
	}
	if len(t.AcceptanceCriteria) > 0 {
		b.WriteString("\nCriteria:\n" + criteria(t, briefCriterion))
	}
	if len(t.Decisions) > 0 {
		b.WriteString("\nDecisions:\n")
		for i := range t.Decisions {
			if i == briefDecisions {
				fmt.Fprintf(&b, "(%d more: hadron_find in decisions about %s)\n", len(t.Decisions)-i, ref)
				break
			}
			b.WriteString(decisionRow(&t.Decisions[i].Decision) + "\n")
		}
	}
	if t.AgentNotes != "" {
		fmt.Fprintf(&b, "\nNotes: %s\n", excerpt(t.AgentNotes, 150, `hadron_read `+ref+` part "notes"`))
	}
	if t.CompletionSummary != "" {
		fmt.Fprintf(&b, "\nCompleted: %s\n", excerpt(t.CompletionSummary, 200, `hadron_read `+ref+` part "evidence"`))
		if t.CommitSHA != "" {
			fmt.Fprintf(&b, "commit %s\n", t.CommitSHA)
		}
		if n := len(t.Evidence); n > 0 {
			fmt.Fprintf(&b, "%d evidence items: hadron_read %s part \"evidence\"\n", n, ref)
		}
	}
	// Many long criteria or blockers can still pass the cap.
	return excerpt(b.String(), maxTokens, `hadron_read `+ref+` part "criteria"`)
}

// criteria lists a task's acceptance criteria with the result of each.
func criteria(t *models.Ticket, budget int) string {
	results := map[string]models.CriterionResult{}
	for _, r := range t.CriteriaResults {
		results[r.CriterionID] = r
	}
	var b strings.Builder
	for _, c := range t.AcceptanceCriteria {
		mark := ""
		if r, reported := results[c.ID]; reported {
			mark = " [failed]"
			if r.Passed {
				mark = " [passed]"
			}
		}
		text := c.Description
		if n := fit(text, budget); n < len(text) {
			text = strings.TrimSpace(text[:n]) + "…"
		}
		fmt.Fprintf(&b, "%s%s %s\n", c.ID, mark, text)
	}
	return b.String()
}

// criteriaInFull lists the criteria uncut, each with what was reported on it.
func criteriaInFull(t *models.Ticket) string {
	notes := map[string]string{}
	for _, r := range t.CriteriaResults {
		notes[r.CriterionID] = r.Notes
	}
	var b strings.Builder
	for _, c := range t.AcceptanceCriteria {
		one := *t
		one.AcceptanceCriteria = []models.AcceptanceCriterion{c}
		b.WriteString(criteria(&one, math.MaxInt))
		if notes[c.ID] != "" {
			b.WriteString("  " + notes[c.ID] + "\n")
		}
	}
	return b.String()
}

func dependencyRef(d models.TicketDependency) string {
	if d.DisplayID != "" {
		return d.DisplayID
	}
	return d.TicketID.String()
}

// decisionRow is one decision in a line: its key, what was asked, and the
// answer when there is one.
func decisionRow(d *models.Decision) string {
	about := decisionAbout(d)
	row := fmt.Sprintf("%s [%s] %s", d.Key, joined(", ", string(d.Status), about), line(d.Question, 200))
	switch {
	case d.Chosen != "":
		row += " -> " + line(d.Chosen, 200) + labelled(" by", d.DecidedBy)
	case len(d.Options) > 0:
		row += " Options: " + line(strings.Join(d.Options, " | "), 200)
	}
	return row
}

// linkList names the tasks a task is linked to: a cancelled duplicate says of
// which, and the one that was kept says that it has duplicates.
func linkList(links []models.TicketLink) string {
	const most = 6
	words := map[models.TicketLinkType]string{models.LinkTypeDuplicates: "has the duplicate", models.LinkTypeSupersedes: "superseded by"}
	var out []string
	for i, l := range links {
		if i == most {
			out = append(out, fmt.Sprintf("and %d more", len(links)-most))
			break
		}
		word := string(l.Type)
		if in, has := words[l.Type]; has && l.Direction == "in" {
			word = in
		}
		ref := l.DisplayID
		if ref == "" {
			ref = strconv.Quote(line(l.Title, 60)) // the project numbers no tickets
		}
		out = append(out, word+" "+ref)
	}
	return strings.Join(out, ", ")
}
