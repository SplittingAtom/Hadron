package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// WorkReport is what an agent has to say about a ticket it works on. Every
// part is optional, and at least one is there.
type WorkReport struct {
	Message string
	// Kind is the log kind of the message; empty is info.
	Kind     string
	Criteria []models.CriterionResult
	Cost     *models.ReportCostRequest
	// Blocked moves the ticket to blocked, with what it waits for; Resumed
	// moves it back to in_progress.
	Blocked string
	Resumed bool
	// Event is one milestone. Its data has been checked against its type.
	Event *models.CreateTicketEventRequest
	// Run is the agent run the report comes from, nil for none.
	Run *models.AgentRunView
}

func (r *WorkReport) empty() bool {
	return strings.TrimSpace(r.Message) == "" && len(r.Criteria) == 0 && r.Cost == nil && strings.TrimSpace(r.Blocked) == "" && !r.Resumed && r.Event == nil
}

// WorkReported is what a report did.
type WorkReported struct {
	// Ticket is the ticket after the report, and Before as it was.
	Ticket, Before *models.Ticket
	// KnownEvent is true when the ticket already had the event, which was
	// then not stored again.
	KnownEvent bool
}

// errNothingToReport refuses a report that carries nothing.
var errNothingToReport = errors.New("nothing to report: send at least one of message, criteria, cost, blocked, resumed and event")

// Report records everything a report carries, or nothing of it.
func (s *AgentWorkService) Report(ctx context.Context, projectID, ticketID uuid.UUID, report WorkReport, actor string) (*WorkReported, error) {
	if report.empty() {
		return nil, errNothingToReport
	}
	if strings.TrimSpace(report.Blocked) != "" && report.Resumed {
		return nil, errors.New("blocked and resumed cannot go together: the task is one or the other")
	}
	out := &WorkReported{}
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.tickets.repo.Lock(ctx, projectID, ticketID); err != nil {
			return err
		}
		var err error
		if out.Before, err = s.tickets.live(ctx, projectID, ticketID); err != nil {
			return err
		}
		if err := s.reportProgress(ctx, out.Before, report.Criteria, report.Cost); err != nil {
			return err
		}
		if report.Resumed {
			if err := s.tickets.Transition(ctx, projectID, ticketID, models.TransitionTicketRequest{Status: models.TicketStatusInProgress}, actor); err != nil {
				return err
			}
		}
		if report.Event != nil {
			event := *report.Event
			if report.Run != nil {
				event.RunID = &report.Run.ID
			}
			_, created, err := s.events.RecordAs(ctx, projectID, ticketID, event, actor)
			if err != nil {
				return err
			}
			out.KnownEvent = !created
		}
		from := map[string]any{"agent": actor}
		if report.Run != nil {
			from["run"] = report.Run.DisplayID
		}
		if strings.TrimSpace(report.Message) != "" {
			if _, err := s.tickets.AppendLog(ctx, projectID, ticketID, models.AppendLogRequest{
				EventType: "progress", Kind: report.Kind, Message: strings.TrimSpace(report.Message), Metadata: from}); err != nil {
				return err
			}
		}
		if reason := strings.TrimSpace(report.Blocked); reason != "" {
			if err := s.tickets.Transition(ctx, projectID, ticketID, models.TransitionTicketRequest{Status: models.TicketStatusBlocked, Reason: reason}, actor); err != nil {
				return err
			}
			if _, err := s.tickets.AppendLog(ctx, projectID, ticketID, models.AppendLogRequest{
				EventType: "progress", Kind: string(models.LogKindWarning), Message: "Blocked: " + reason, Metadata: from}); err != nil {
				return err
			}
		}
		out.Ticket, err = s.tickets.GetByID(ctx, projectID, ticketID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Complete records what was done on a ticket, with the results of criteria
// and a last cost report, and moves it to in_review: all of it or nothing. A
// summary is always needed, also for a ticket that an event has moved to
// in_review already.
func (s *AgentWorkService) Complete(ctx context.Context, projectID, ticketID uuid.UUID, req models.CompleteTicketRequest,
	results []models.CriterionResult, cost *models.ReportCostRequest) (*models.Ticket, error) {
	if strings.TrimSpace(req.Summary) == "" {
		return nil, errors.New("summary: is required: say what was done and how it was verified")
	}
	var out *models.Ticket
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.tickets.repo.Lock(ctx, projectID, ticketID); err != nil {
			return err
		}
		t, err := s.tickets.live(ctx, projectID, ticketID)
		if err != nil {
			return err
		}
		if err := s.reportProgress(ctx, t, results, cost); err != nil {
			return err
		}
		out, err = s.tickets.Complete(ctx, projectID, ticketID, req)
		return named(err, "commit_sha", "commit")
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// reportProgress stores criteria results and a cost report. A criterion the
// ticket does not have is refused with the ones it has.
func (s *AgentWorkService) reportProgress(ctx context.Context, t *models.Ticket, results []models.CriterionResult, cost *models.ReportCostRequest) error {
	known := make([]string, len(t.AcceptanceCriteria))
	for i, c := range t.AcceptanceCriteria {
		known[i] = c.ID
	}
	for _, r := range results {
		if !contains(known, r.CriterionID) {
			if len(known) == 0 {
				return fmt.Errorf("criteria: %s has no acceptance criteria", ticketName(t))
			}
			return fmt.Errorf("criteria: %s has no criterion %q; it has %s", ticketName(t), r.CriterionID, strings.Join(known, ", "))
		}
		if err := s.tickets.ReportCriterion(ctx, t.ProjectID, t.ID, r.CriterionID, models.ReportCriterionRequest{Passed: r.Passed, Notes: r.Notes}); err != nil {
			return err
		}
	}
	if cost != nil {
		if _, err := s.tickets.ReportCost(ctx, t.ProjectID, t.ID, *cost); err != nil {
			return err
		}
	}
	return nil
}
