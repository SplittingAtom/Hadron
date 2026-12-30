package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/service"
)

// fileLinks are the other tasks a new one hangs together with.
type fileLinks struct {
	BlockedBy []string `json:"blocked_by"`
	Blocks    []string `json:"blocks"`
	Related   []string `json:"related"`
}

type fileArgs struct {
	Title       string            `json:"title" openapi:"required"`
	Description string            `json:"description" openapi:"required"`
	Type        models.TicketType `json:"type"`
	Priority    models.Priority   `json:"priority" schema:"plain"`
	Criteria    []string          `json:"criteria"`
	Labels      []string          `json:"labels"`
	Spec        string            `json:"spec"`
	Wave        string            `json:"wave"`
	Links       fileLinks         `json:"links" schema:"names" doc:"lists"`
	Ready       bool              `json:"ready"`
	Anyway      bool              `json:"anyway"`
}

// file creates a task, or answers with those that have nearly its title.
func (t *tools) file(ctx context.Context, c *caller, a fileArgs) (string, error) {
	req := models.CreateTicketRequest{Title: a.Title, Description: a.Description, TicketType: a.Type, Priority: a.Priority,
		Labels: a.Labels, Wave: a.Wave, BlockedBy: a.Links.BlockedBy, Blocks: a.Links.Blocks}
	if a.Ready {
		req.Status = models.TicketStatusReady
	}
	for _, ref := range a.Links.Related {
		req.Links = append(req.Links, models.LinkTicketRequest{TicketID: ref, LinkType: models.LinkTypeRelated})
	}
	if strings.TrimSpace(a.Spec) != "" {
		var err error
		if req.SpecID, err = t.findSpec(ctx, c, a.Spec); err != nil {
			return "", err
		}
	}
	filed, err := t.Planning.File(ctx, c.project.ID, req, a.Criteria, a.Anyway, c.agent)
	if err != nil {
		return "", err
	}
	if filed.Ticket == nil {
		return matchesText(filed.Matches), nil
	}
	if filed.Again {
		return fmt.Sprintf("%s [%s] was filed by this same call before; nothing new was created. For another task, change the title or the description.",
			taskRef(filed.Ticket), filed.Ticket.Status), nil
	}
	return filedText(filed, a), nil
}

// filedText is the new task, what it was tied to, and the tasks its title is
// a little like.
func filedText(filed *service.Filed, a fileArgs) string {
	with := []string{labelled("spec", a.Spec), labelled("wave", a.Wave), labelled("blocked by", strings.Join(a.Links.BlockedBy, ", ")),
		labelled("blocks", strings.Join(a.Links.Blocks, ", ")), labelled("related to", strings.Join(a.Links.Related, ", "))}
	if n := len(filed.Ticket.AcceptanceCriteria); n > 0 {
		with = append(with, fmt.Sprintf("criteria %d", n))
	}
	text := fmt.Sprintf("%s [%s] filed%s.", taskRef(filed.Ticket), filed.Ticket.Status, labelled(":", joined("; ", with...)))
	if len(filed.Matches) == 0 {
		return text
	}
	return text + "\nIs it one of these? If so, cancel it with hadron_update, duplicates:\n" + matchRows(filed.Matches)
}

// matchesText is the answer to a filing that made nothing.
func matchesText(matches []models.Ticket) string {
	return "Nothing was created. Tasks with nearly this title:\n" + matchRows(matches) +
		"\nIf yours is another, send the same call with anyway true. To change one of these, use hadron_update."
}

// matchRows is one line for each task, with those that are closed marked.
func matchRows(matches []models.Ticket) string {
	var rows []string
	for i := range matches {
		row := taskRow(&matches[i], nil)
		if matches[i].Status.IsClosed() {
			row += " (closed)"
		}
		rows = append(rows, row)
	}
	return strings.Join(rows, "\n")
}

// taskMove is a status a task can be moved to.
type taskMove string

func (taskMove) EnumName() string { return "task status" }
func (taskMove) EnumValues() []string {
	return []string{"ready", "assigned", "in_progress", "blocked", "in_review", "changes_requested", "done", "cancelled"}
}

// setArg are the fields of a task that a change sets.
type setArg struct {
	Title        *string            `json:"title"`
	Description  *string            `json:"description"`
	Type         *models.TicketType `json:"type"`
	Priority     *models.Priority   `json:"priority"`
	Spec         *string            `json:"spec"`
	AddCriteria  []string           `json:"add_criteria"`
	AddLabels    []string           `json:"add_labels"`
	RemoveLabels []string           `json:"remove_labels"`
}

// updateLinks are the other tasks that each of the changed ones is tied to,
// or with unblock no longer waits for.
type updateLinks struct {
	BlockedBy  []string `json:"blocked_by"`
	Unblock    []string `json:"unblock"`
	Duplicates []string `json:"duplicates"`
	Supersedes []string `json:"supersedes"`
	Related    []string `json:"related"`
}

type updateArgs struct {
	Tasks    []string    `json:"tasks" openapi:"required"`
	Status   taskMove    `json:"status"`
	Reason   string      `json:"reason"`
	Summary  string      `json:"summary"`
	Evidence []string    `json:"evidence"`
	PR       string      `json:"pr_url"`
	Commit   string      `json:"commit"`
	Set      setArg      `json:"set" schema:"names"`
	Links    updateLinks `json:"links" schema:"names" doc:"lists"`
}

// update makes the same change on each of the tasks.
func (t *tools) update(ctx context.Context, c *caller, a updateArgs) (string, error) {
	set := a.Set
	change := service.TicketChange{
		Fields:   models.UpdateTicketRequest{Title: set.Title, Description: set.Description, TicketType: set.Type, Priority: set.Priority},
		Criteria: set.AddCriteria, AddLabels: set.AddLabels, RemoveLabels: set.RemoveLabels,
		BlockedBy: a.Links.BlockedBy, Unblock: a.Links.Unblock,
		Links: map[models.TicketLinkType][]string{models.LinkTypeDuplicates: a.Links.Duplicates,
			models.LinkTypeSupersedes: a.Links.Supersedes, models.LinkTypeRelated: a.Links.Related},
		Status: models.TicketStatus(a.Status), Reason: a.Reason,
		Evidence: models.CompleteTicketRequest{Summary: a.Summary, Evidence: a.Evidence, PullRequestURL: a.PR, CommitSHA: a.Commit},
	}
	if set.Spec != nil {
		if strings.TrimSpace(*set.Spec) == "" {
			change.Fields.DetachSpec = true
		} else {
			var err error
			if change.Fields.SpecID, err = t.findSpec(ctx, c, *set.Spec); err != nil {
				return "", err
			}
		}
	}
	changed, err := t.Planning.Change(ctx, c.project.ID, a.Tasks, change, c.agent)
	if err != nil {
		return "", err
	}
	text, any := changedText(changed, len(set.AddLabels)+len(set.RemoveLabels) > 0)
	if any {
		text += alsoSet(a)
	}
	if !any {
		return "", errors.New(text)
	}
	return text, nil
}

// alsoSet repeats what a change gave every task that the lines of the tasks do
// not show, so that nobody has to read them again to be sure.
func alsoSet(a updateArgs) string {
	var priority, spec string
	if a.Set.Priority != nil {
		priority = string(*a.Set.Priority)
	}
	if a.Set.Spec != nil {
		if spec = strings.TrimSpace(*a.Set.Spec); spec == "" {
			spec = "none"
		}
	}
	list := func(refs []string) string { return strings.Join(refs, ", ") }
	return labelled("\nSet:", joined("; ", labelled("priority", priority), labelled("spec", spec),
		labelled("blocked by", list(a.Links.BlockedBy)), labelled("no longer blocked by", list(a.Links.Unblock)),
		labelled("duplicates", list(a.Links.Duplicates)), labelled("supersedes", list(a.Links.Supersedes)), labelled("related to", list(a.Links.Related))))
}

// changedText is one line for each task, the refused ones first, and whether
// any was changed.
func changedText(changed []service.ChangedTicket, labels bool) (text string, any bool) {
	var refused, done []string
	for _, one := range changed {
		if one.Err != nil {
			why := told("hadron_update", one.Err)
			if errors.Is(one.Err, service.ErrUnknownTicket) {
				why = "no such task in this project"
			}
			why = strings.ReplaceAll(strings.TrimPrefix(why, one.Ref+" was not closed: "), "commit_sha", "commit")
			refused = append(refused, clip(one.Ref, 80)+" not changed: "+why)
			continue
		}
		row := fmt.Sprintf("%s [%s] %s", taskRef(one.Ticket), one.Ticket.Status, line(one.Ticket.Title, 60))
		if labels {
			row += labelled("; labels", strings.Join(one.Ticket.Labels, ", "))
		}
		row += labelled("; added", strings.Join(one.CriteriaIDs, ", "))
		done = append(done, row)
	}
	rows := append(refused, done...)
	if len(changed) > 1 {
		rows = append([]string{fmt.Sprintf("%d of %d changed.", len(done), len(changed))}, rows...)
	}
	return excerpt(strings.Join(rows, "\n"), maxTokens, "hadron_find lists the tasks"), len(done) > 0
}

type specArgs struct {
	Spec       string            `json:"spec" doc:"None creates one"`
	Title      *string           `json:"title"`
	Text       *string           `json:"text" doc:"Markdown"`
	Section    string            `json:"section" doc:"Number or heading that text replaces; end adds one"`
	Status     models.SpecStatus `json:"status"`
	ApprovedBy string            `json:"approved_by" doc:"The person"`
}

// spec creates a spec, or revises one and moves it.
func (t *tools) spec(ctx context.Context, c *caller, a specArgs) (string, error) {
	if a.Section != "" && a.Text == nil {
		return "", errors.New("section: goes with the text that replaces it")
	}
	if a.Status == models.SpecStatusApproved {
		if err := middleware.Allowed(ctx, policy.ApproveSpec); err != nil {
			return "", fmt.Errorf("status: %w", err)
		}
	}
	move := models.TransitionSpecRequest{Status: a.Status, ApprovedBy: a.ApprovedBy}
	if strings.TrimSpace(a.Spec) == "" {
		if a.Section != "" {
			return "", errors.New("section: goes with the spec it is in; leave it out to create a spec")
		}
		req := models.CreateSpecRequest{Author: c.agent}
		if a.Title != nil {
			req.Title = *a.Title
		}
		if a.Text != nil {
			req.Description = *a.Text
		}
		spec, err := t.Planning.CreateSpec(ctx, c.project.ID, req, move)
		if err != nil {
			return "", specWords(err)
		}
		return specLine(spec, "created"), nil
	}
	id, err := t.findSpec(ctx, c, a.Spec)
	if err != nil {
		return "", err
	}
	var before models.SpecStatus
	did := ""
	spec, err := t.Planning.ReviseSpec(ctx, c.project.ID, *id, service.SpecChange{Title: a.Title, Text: a.Text, Move: move,
		Revise: func(s *models.Spec) (models.UpdateSpecRequest, error) {
			before = s.Status
			if a.Text == nil {
				return models.UpdateSpecRequest{}, nil
			}
			if a.Section == "" {
				did = "text replaced" + labelled("; unchanged:", otherFields(s))
				return models.UpdateSpecRequest{Description: a.Text}, nil
			}
			r, err := reviseSection(s, a.Section, *a.Text)
			if err != nil {
				return models.UpdateSpecRequest{}, err
			}
			did = r.did
			return r.fields, nil
		}})
	if err != nil {
		return "", specWords(err)
	}
	titled, moved := "", ""
	if a.Title != nil {
		titled = "title changed"
	}
	if a.Status != "" {
		moved = "moved from " + string(before)
	}
	return specLine(spec, titled, did, moved), nil
}

// specWords is a refusal of the REST body's description under the name it has
// here.
func specWords(err error) error {
	if err.Error() == "description is required" {
		return errors.New("text is required")
	}
	return err
}

// specLine is the answer about a spec that was written.
func specLine(s *models.Spec, did ...string) string {
	return joined("; ", append([]string{fmt.Sprintf("%s [%s] %s", s.DisplayID, s.Status, line(s.Title, 60))}, did...)...)
}

// otherFields names the parts of a spec that are not in its Markdown text.
func otherFields(s *models.Spec) string {
	var names []string
	for _, sec := range sectionsOf(s) {
		if sec.level == 1 && sec.field != specDescription {
			names = append(names, sec.title)
		}
	}
	return strings.Join(names, ", ")
}
