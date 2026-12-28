package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// criterionArg is the result of one acceptance criterion.
type criterionArg struct {
	ID     string `json:"id" openapi:"required"`
	Passed *bool  `json:"passed" openapi:"required"`
	Notes  string `json:"notes"`
}

// costArg is what was spent since the last report.
type costArg struct {
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	Dollars   float64 `json:"dollars"`
	Model     string  `json:"model"`
	Measured  bool    `json:"measured"`
}

// messageKind is the kind of a reported message. The log's other kinds,
// queue_drop and flake, are written with the events that say the same.
type messageKind string

func (messageKind) EnumName() string { return "kind" }
func (messageKind) EnumValues() []string {
	return []string{string(models.LogKindInfo), string(models.LogKindWarning), string(models.LogKindDecision)}
}

type reportArgs struct {
	Task     string         `json:"task" openapi:"required"`
	Message  string         `json:"message"`
	Kind     messageKind    `json:"kind"`
	Criteria []criterionArg `json:"criteria" schema:"names"`
	Cost     *costArg       `json:"cost" schema:"names" doc:"since your last report; an estimate unless measured"`
	Blocked  string         `json:"blocked" doc:"By what"`
	Resumed  bool           `json:"resumed"`
	Event    map[string]any `json:"event" doc:"type and fields: pr_opened pr_number pr_url; ci result (pass, fail); review verdict (approved, changes_requested, rejected); fix_round round; merge_queued pr_number; merge_dropped reason; merged pr_number commit_sha; flaky_test test; deployed deploy_id"`
	Run      string         `json:"run" doc:"Your run"`
}

type completeArgs struct {
	Task     string         `json:"task" openapi:"required"`
	Summary  string         `json:"summary" openapi:"required"`
	Evidence []string       `json:"evidence" doc:"URLs or Markdown"`
	PR       string         `json:"pr_url"`
	Commit   string         `json:"commit"`
	Criteria []criterionArg `json:"criteria" schema:"names"`
	Cost     *costArg       `json:"cost" schema:"names"`
}

// report records anything there is to say about a task, whole or not at all.
func (t *tools) report(ctx context.Context, c *caller, a reportArgs) (string, error) {
	report := service.WorkReport{Message: a.Message, Kind: string(a.Kind), Cost: a.Cost.request(), Blocked: a.Blocked, Resumed: a.Resumed}
	var err error
	if report.Criteria, err = criteriaResults(a.Criteria); err != nil {
		return "", err
	}
	id, err := t.Lookup.Task(ctx, c.project, a.Task)
	if err != nil {
		return "", err
	}
	if a.Run != "" {
		if report.Run, err = t.run(ctx, c, a.Run); err != nil {
			return "", err
		}
	}
	if a.Event != nil {
		if report.Event, err = t.event(ctx, c, a.Event); err != nil {
			return "", err
		}
	}
	done, err := t.Work.Report(ctx, c.project.ID, id, report, c.agent)
	if err != nil {
		return "", err
	}
	return reportedLine(&report, done), nil
}

// reportedLine says what a report stored, and the task's stage when the
// report changed it.
func reportedLine(r *service.WorkReport, done *service.WorkReported) string {
	var stored []string
	if strings.TrimSpace(r.Message) != "" {
		stored = append(stored, "message")
	}
	if n := len(r.Criteria); n > 0 {
		stored = append(stored, fmt.Sprintf("%d criteria", n))
	}
	if r.Cost != nil {
		stored = append(stored, "cost")
	}
	if r.Event != nil {
		word := string(r.Event.Type) + " event"
		if done.KnownEvent {
			word += " (already known)"
		}
		stored = append(stored, word)
	}
	line := taskRef(done.Ticket)
	if len(stored) > 0 {
		line += " recorded: " + strings.Join(stored, ", ") + "."
	} else {
		line += "."
	}
	if done.Ticket.Status != done.Before.Status {
		line += " Now " + string(done.Ticket.Status) + "."
	}
	if done.Ticket.Stage != done.Before.Stage && done.Ticket.Stage != "" {
		line += " Stage " + string(done.Ticket.Stage) + "."
	}
	return line
}

// complete finishes a task and moves it to review.
func (t *tools) complete(ctx context.Context, c *caller, a completeArgs) (string, error) {
	results, err := criteriaResults(a.Criteria)
	if err != nil {
		return "", err
	}
	id, err := t.Lookup.Task(ctx, c.project, a.Task)
	if err != nil {
		return "", err
	}
	done, err := t.Work.Complete(ctx, c.project.ID, id, models.CompleteTicketRequest{
		Summary: a.Summary, Evidence: a.Evidence, PullRequestURL: a.PR, CommitSHA: a.Commit,
	}, results, a.Cost.request())
	if err != nil {
		return "", err
	}
	line := fmt.Sprintf("%s is %s.", taskRef(done), done.Status)
	var failed []string
	for _, r := range done.CriteriaResults {
		if !r.Passed {
			failed = append(failed, r.CriterionID)
		}
	}
	if n := len(done.CriteriaResults); n > 0 {
		line += fmt.Sprintf(" %d of %d criteria passed", n-len(failed), len(done.AcceptanceCriteria))
		if len(failed) > 0 {
			line += ", failed: " + strings.Join(failed, ", ")
		}
		line += "."
	}
	if open := unreported(done); len(open) > 0 {
		line += " No result yet for " + strings.Join(open, ", ") + ": send them with hadron_report."
	}
	return line, nil
}

// unreported names the criteria of a task that have no result.
func unreported(t *models.Ticket) []string {
	reported := map[string]bool{}
	for _, r := range t.CriteriaResults {
		reported[r.CriterionID] = true
	}
	var out []string
	for _, c := range t.AcceptanceCriteria {
		if !reported[c.ID] {
			out = append(out, c.ID)
		}
	}
	return out
}

func criteriaResults(args []criterionArg) ([]models.CriterionResult, error) {
	out := make([]models.CriterionResult, len(args))
	for i, a := range args {
		switch {
		case a.ID == "":
			return nil, fmt.Errorf("criteria[%d].id: is required", i)
		case a.Passed == nil:
			return nil, fmt.Errorf("criteria[%d].passed: is required: true or false", i)
		}
		out[i] = models.CriterionResult{CriterionID: a.ID, Passed: *a.Passed, Notes: a.Notes}
	}
	return out, nil
}

func (a *costArg) request() *models.ReportCostRequest {
	if a == nil {
		return nil
	}
	estimated := !a.Measured
	return &models.ReportCostRequest{TokensIn: a.TokensIn, TokensOut: a.TokensOut, Dollars: a.Dollars, Model: a.Model, Estimated: &estimated}
}

// run finds the agent run a reference names.
func (t *tools) run(ctx context.Context, c *caller, ref string) (*models.AgentRunView, error) {
	id, err := t.Short.Resolve(ctx, c.project, models.ShortRefRun, ref)
	if err != nil {
		return nil, fmt.Errorf("run: %w", err)
	}
	return t.Runs.Get(ctx, c.project.ID, id)
}

// event reads a milestone written as one object: its type beside the fields
// of that type. The fields get the check of POST /tickets/{id}/events.
func (t *tools) event(ctx context.Context, c *caller, fields map[string]any) (*models.CreateTicketEventRequest, error) {
	name, _ := fields["type"].(string)
	eventType := models.EventType(name)
	if _, known := models.EventDataTypes[eventType]; !known {
		return nil, fmt.Errorf("event.type: %q is not an event type; valid values are %s", clip(name, 40), strings.Join(eventType.EnumValues(), ", "))
	}
	data := map[string]any{}
	for key, value := range fields {
		if key != "type" {
			data[key] = value
		}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	checked, err := handlers.CheckEventData(eventType, raw, func(kind models.ShortRefKind, ref string) (uuid.UUID, error) {
		return t.Short.Resolve(ctx, c.project, kind, ref)
	})
	if err != nil {
		message := err.Error()
		if rest, ok := strings.CutPrefix(message, "data."); ok {
			return nil, errors.New("event." + rest)
		}
		return nil, err
	}
	return &models.CreateTicketEventRequest{Type: eventType, Data: checked}, nil
}
