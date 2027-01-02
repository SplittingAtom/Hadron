package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/service"
)

type decisionArgs struct {
	Key       string   `json:"key" openapi:"required" doc:"Short name you choose"`
	Question  string   `json:"question"`
	About     string   `json:"about" doc:"Task, spec, lane or benchmark"`
	Options   []string `json:"options"`
	Chosen    string   `json:"chosen" doc:"The answer"`
	DecidedBy string   `json:"decided_by"`
	Note      string   `json:"note"`
	Supersede bool     `json:"supersede" doc:"Replace the existing one"`
}

// decision asks a question or records an answer. A question with an answer
// is a decision that was already made.
func (t *tools) decision(ctx context.Context, c *caller, a decisionArgs) (string, error) {
	project := c.project.ID
	if strings.TrimSpace(a.Question) == "" {
		if strings.TrimSpace(a.Chosen) == "" {
			return "", errors.New("send question to ask, chosen to answer, or both to record a decision already made")
		}
		if a.About != "" || len(a.Options) > 0 {
			return "", errors.New("about and options go with a question; an answer keeps those of the question")
		}
		var approval error
		if c.key.Personal() {
			approval = policy.ErrNoKey
		}
		d, replaced, err := t.Decisions.Answer(ctx, project, a.Key, models.AnswerDecisionRequest{
			Chosen: a.Chosen, DecidedBy: a.DecidedBy, Note: a.Note, Supersede: a.Supersede}, c.agent, approval)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("key: no decision %s in this project; send question and about as well to record a new one", clip(a.Key, 80))
		}
		if err != nil {
			return "", err
		}
		text := d.Key + " answered."
		if replaced {
			text = d.Key + " answered anew; the earlier answer is kept as history."
		}
		if d.BenchmarkFlagID != nil || d.BenchmarkProposal != nil {
			text += " Hadron carried it out: " + d.Chosen + "."
		}
		if d.BenchmarkTicket != "" {
			text += " Its ticket is " + d.BenchmarkTicket + "."
		}
		return text, nil
	}

	req := models.CreateDecisionRequest{Key: a.Key, Question: a.Question, Options: a.Options, Chosen: a.Chosen, DecidedBy: a.DecidedBy, Note: a.Note}
	if strings.TrimSpace(a.About) == "" {
		return "", errors.New("about: is required with a question: the task, spec, lane or benchmark it is about")
	}
	target, err := t.Lookup.Find(ctx, c.project, a.About)
	if err != nil {
		return "", fmt.Errorf("about: %w", err)
	}
	switch {
	case target.TicketID != nil:
		req.TicketID = target.TicketID.String()
	case target.Spec != nil:
		req.SpecID = &target.Spec.ID
	case target.Lane != nil:
		req.LaneID = target.Lane.ID.String()
	case target.Benchmark != nil:
		req.BenchmarkID = target.Benchmark.ID.String()
	default:
		return "", errors.New("about: a decision is about a task, a spec, a lane or a benchmark")
	}
	if a.Supersede {
		req.Supersedes = a.Key
	}
	d, err := t.Decisions.Create(ctx, project, req, c.agent)
	var conflict *service.DecisionConflictError
	if errors.As(err, &conflict) && conflict.Conflict == service.DecisionKeyTaken {
		return "", fmt.Errorf("key: there is a decision %s already: read it with hadron_read, answer it with chosen, or replace it with supersede", a.Key)
	}
	if err != nil {
		return "", err
	}
	if d.Status == models.DecisionStatusOpen {
		return fmt.Sprintf("%s asked about %s. It is open until someone answers it: hadron_read %s.", d.Key, decisionAbout(d), d.Key), nil
	}
	return fmt.Sprintf("%s recorded about %s.", d.Key, decisionAbout(d)), nil
}
