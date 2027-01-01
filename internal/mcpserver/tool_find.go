package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// findKind is what hadron_find looks through.
type findKind string

const (
	findTasks     findKind = "tasks"
	findDecisions findKind = "decisions"
	findLanes     findKind = "lanes"
	findSpecs     findKind = "specs"
	findNotes     findKind = "notes"
)

func (findKind) EnumName() string { return "kind" }
func (findKind) EnumValues() []string {
	return []string{string(findTasks), string(findDecisions), string(findLanes), string(findSpecs), string(findNotes)}
}

type findArgs struct {
	Text     string            `json:"text"`
	In       findKind          `json:"in" doc:"Default tasks"`
	Status   []string          `json:"status" doc:"open is all unfinished"`
	Under    string            `json:"under" doc:"Spec, lane or wave"`
	Labels   []string          `json:"labels"`
	Type     models.TicketType `json:"type"`
	Priority models.Priority   `json:"priority"`
	Assignee string            `json:"assignee"`
	Cursor   string            `json:"cursor"`
}

// openStatus stands for every status that is not an end.
const openStatus = "open"

// find lists the records of one kind that match, one line each.
func (t *tools) find(ctx context.Context, c *caller, a findArgs) (string, error) {
	text, err := t.found(ctx, c, a)
	if err == nil && len(strings.Fields(a.Text)) > 1 && strings.HasSuffix(text, ": none.") {
		// The words are matched as written: a synonym finds nothing.
		text += " Try fewer or other words."
	}
	return text, err
}

func (t *tools) found(ctx context.Context, c *caller, a findArgs) (string, error) {
	cursor, err := parseCursor(a.Cursor)
	if err != nil {
		return "", err
	}
	if a.In == "" {
		a.In = findTasks
	}
	if a.In != findTasks && (len(a.Labels) > 0 || a.Type != "" || a.Priority != "" || a.Assignee != "") {
		return "", fmt.Errorf("labels, type, priority and assignee are filters of tasks, not of %s", a.In)
	}
	var under *service.Found
	if a.Under != "" {
		if a.In != findTasks && a.In != findDecisions {
			return "", fmt.Errorf("under: is a filter of tasks and decisions, not of %s", a.In)
		}
		if under, err = t.Lookup.Find(ctx, c.project, a.Under); err != nil {
			return "", fmt.Errorf("under: %w", err)
		}
	}
	project, words := c.project.ID, strings.Fields(a.Text)

	switch a.In {
	case findDecisions:
		query := service.DecisionQuery{Words: words}
		status, err := statuses[models.DecisionStatus](a.Status, nil)
		if err != nil {
			return "", err
		}
		if len(status) > 1 {
			return "", errors.New("status: decisions take one status at a time")
		}
		if len(status) == 1 {
			query.Status = &status[0]
		}
		if under != nil {
			switch {
			case under.TicketID != nil:
				query.Ticket = under.TicketID.String()
			case under.Spec != nil:
				query.SpecID = &under.Spec.ID
			case under.Lane != nil:
				query.Lane = under.Lane.ID.String()
			default:
				return "", errors.New("under: a decision is about a task, a spec or a lane")
			}
		}
		return rows(cursor, "Decisions", func(p models.PaginationParams) ([]models.Decision, int, error) {
			return t.Decisions.List(ctx, project, query, p)
		}, decisionRow)
	case findLanes:
		status, err := statuses[models.LaneStatus](a.Status, func(s models.LaneStatus) bool {
			return s != models.LaneStatusClosed && s != models.LaneStatusAbandoned
		})
		if err != nil {
			return "", err
		}
		return rows(cursor, "Lanes", func(p models.PaginationParams) ([]models.Lane, int, error) {
			return t.Lanes.ListLanes(ctx, project, status, words, p)
		}, func(l *models.Lane) string {
			return fmt.Sprintf("%s [%s] %s", l.DisplayID, l.Status, line(joined(": ", l.Name, l.Goal), maxTitle))
		})
	case findSpecs:
		status, err := statuses[models.SpecStatus](a.Status, func(s models.SpecStatus) bool { return s != models.SpecStatusComplete })
		if err != nil {
			return "", err
		}
		return rows(cursor, "Specs", func(p models.PaginationParams) ([]models.Spec, int, error) {
			return t.Specs.List(ctx, project, models.SpecFilter{Words: words, Statuses: status}, p)
		}, func(s *models.Spec) string {
			row := fmt.Sprintf("%s [%s] %s", s.DisplayID, s.Status, line(s.Title, maxTitle))
			if len(words) > 0 {
				row += labelled(", in part", sectionsWith(s, words))
			}
			return row
		})
	case findNotes:
		filter := models.NoteFilter{Words: words}
		switch status, err := statuses[models.NoteStatus](a.Status, nil); {
		case len(a.Status) > 0 && !c.project.Settings.KeepsNotes():
			return "", errors.New("status: notes have none")
		case err != nil:
			return "", err
		case len(status) > 1:
			return "", errors.New("status: notes take one status at a time")
		case len(status) == 1:
			filter.Status = status[0]
		}
		now := time.Now()
		return rows(cursor, "Notes, newest first", func(p models.PaginationParams) ([]models.ProjectMemory, int, error) {
			return t.Memories.Page(ctx, c.project, filter, p)
		}, func(m *models.ProjectMemory) string {
			if m.NoteFields != nil {
				return noteRow(m, now)
			}
			return fmt.Sprintf("- %s (%s)", strings.TrimSpace(m.Body), joined(", ", m.Author, age(now, m.CreatedAt)))
		})
	}

	filter := models.TicketFilter{Query: strings.TrimSpace(a.Text), Sort: models.TicketSortMatch, Labels: a.Labels}
	if filter.Status, err = statuses[models.TicketStatus](a.Status, func(s models.TicketStatus) bool {
		return s != models.TicketStatusDone && s != models.TicketStatusCancelled
	}); err != nil {
		return "", err
	}
	if a.Type != "" {
		filter.TicketType = []models.TicketType{a.Type}
	}
	if a.Priority != "" {
		filter.Priority = []models.Priority{a.Priority}
	}
	if a.Assignee != "" {
		filter.AssignedTo = &a.Assignee
	}
	if under != nil {
		switch {
		case under.Spec != nil:
			filter.SpecID = &under.Spec.ID
		case under.Lane != nil:
			filter.Lane = &models.LaneRef{ID: &under.Lane.ID}
		case under.Wave != nil:
			filter.Wave = &models.WaveRef{ID: &under.Wave.ID}
		default:
			return "", errors.New("under: tasks are listed under a spec, a lane or a wave")
		}
	}
	var blockers map[uuid.UUID][]string
	return rows(cursor, "Tasks", func(p models.PaginationParams) ([]models.Ticket, int, error) {
		tasks, total, err := t.Tickets.List(ctx, project, filter, p)
		if err != nil {
			return nil, 0, err
		}
		waiting, err := t.Tickets.OpenBlockers(ctx, tasks)
		if blockers == nil {
			blockers = waiting
		}
		maps.Copy(blockers, waiting)
		return tasks, total, err
	}, func(task *models.Ticket) string { return taskRow(task, blockers[task.ID]) })
}

// statuses reads the names of statuses of one kind of record. isOpen says
// which ones "open" stands for; nil when the kind has a status of that name.
func statuses[S interface {
	~string
	models.Enum
}](names []string, isOpen func(S) bool) ([]S, error) {
	var out []S
	var zero S
	for _, name := range names {
		status := S(strings.ToLower(strings.TrimSpace(name)))
		switch {
		case isOpen != nil && string(status) == openStatus:
			for _, value := range zero.EnumValues() {
				if isOpen(S(value)) {
					out = append(out, S(value))
				}
			}
		case models.ValidEnum(zero, string(status)):
			out = append(out, status)
		default:
			also := ""
			if isOpen != nil {
				also = ", or open"
			}
			return nil, fmt.Errorf("status: %q is not one; valid values are %s%s", clip(name, 40), strings.Join(zero.EnumValues(), ", "), also)
		}
	}
	return out, nil
}
