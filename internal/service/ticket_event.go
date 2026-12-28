package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// EventClockSkew is how far ahead of the server's clock an event's
// occurred_at may be and still count as now. An event is never in the future;
// the allowance is for a reporter whose clock runs a little fast.
const EventClockSkew = time.Minute

// TicketEventService records and reads milestone events: the pipeline stages
// a ticket passes through. Recording an event changes the ticket's status
// only in a project that has merged_means_done on; see eventMover.decide.
type TicketEventService struct {
	tickets *TicketService
	events  *repository.TicketEventRepo
	runs    *repository.AgentRunRepo
	lanes   *repository.LaneRepo
	now     func() time.Time
}

func NewTicketEventService(tickets *TicketService, events *repository.TicketEventRepo, runs *repository.AgentRunRepo, lanes *repository.LaneRepo) *TicketEventService {
	return &TicketEventService{tickets: tickets, events: events, runs: runs, lanes: lanes, now: time.Now}
}

// Record stores an event on a ticket. req.Data has already been checked
// against its type's fields. The returned bool is false when the ticket
// already had the same event (models.TicketEvent.DedupeKey): the event
// returned is then the one stored first, and nothing was written.
//
// The event takes its lane and wave from the wave the ticket is in now. A
// ticket in no open wave gives it the wave the ticket was put in last, so
// that an event reported after its wave closed (a late fix_round, a
// deployed) still reaches that lane's telemetry. The event is mirrored into
// the ticket's execution log, and counts as a heartbeat for the lane.
func (s *TicketEventService) Record(ctx context.Context, projectID, ticketID uuid.UUID, req models.CreateTicketEventRequest) (*models.TicketEvent, bool, error) {
	return s.RecordAs(ctx, projectID, ticketID, req, "")
}

// RecordAs is Record with the name of who reports the event. In a project
// that has merged_means_done on, a pr_opened or merged event also moves the
// ticket, in the transaction that stores it; the event returned then carries
// the move, and actor is recorded as closed_by when the move closes the
// ticket. A duplicate event moves nothing.
func (s *TicketEventService) RecordAs(ctx context.Context, projectID, ticketID uuid.UUID, req models.CreateTicketEventRequest, actor string) (*models.TicketEvent, bool, error) {
	event := &models.TicketEvent{TicketID: ticketID, Type: req.Type, Source: req.Source, RunID: req.RunID, Data: req.Data}
	if req.OccurredAt != nil {
		if ahead := req.OccurredAt.Sub(s.now()); ahead > EventClockSkew {
			return nil, false, &InvalidFieldError{Field: "occurred_at", Message: fmt.Sprintf(
				"%s is in the future: an event is reported when it has happened, so leave it out for now or send an earlier time",
				req.OccurredAt.UTC().Format(time.RFC3339))}
		}
		event.OccurredAt = *req.OccurredAt
	}

	ticket, err := s.tickets.live(ctx, projectID, ticketID)
	if err != nil {
		return nil, false, err
	}
	if err := s.projectRun(ctx, projectID, "run_id", req.RunID); err != nil {
		return nil, false, err
	}
	if err := s.checkData(ctx, projectID, event); err != nil {
		return nil, false, err
	}
	if err := s.fillPullRequest(ctx, event); err != nil {
		return nil, false, err
	}

	if event.LaneID, event.WaveID, err = s.events.WaveOf(ctx, ticketID); err != nil {
		return nil, false, err
	}
	mirror := func(stored *models.TicketEvent) *models.ExecutionLogEntry {
		return &models.ExecutionLogEntry{
			Attempt:   ticket.Attempts,
			EventType: models.MilestoneLogEventType,
			Kind:      models.EventLogKind(stored.Type),
			Message:   milestoneMessage(stored),
			Metadata:  map[string]any{"event": stored},
		}
	}
	var mover *eventMover
	if on, err := s.closesOnMerge(ctx, projectID); err != nil {
		return nil, false, err
	} else if on {
		if mover, err = s.mover(ctx, ticket, event, actor); err != nil {
			return nil, false, err
		}
	}
	var created bool
	if mover == nil {
		created, err = s.events.Record(ctx, event, mirror)
	} else {
		var move *repository.TicketMove
		created, move, err = s.events.RecordAndMove(ctx, projectID, event, mirror, mover.decide)
		if move != nil {
			event.Transition = &models.EventTransition{From: move.From, To: move.To}
		}
	}
	if err != nil {
		return nil, false, err
	}
	// A report is a sign of life from the lane's coordinator, also when the
	// event was already known.
	if event.LaneID != nil {
		if err := s.lanes.Touch(ctx, projectID, *event.LaneID); err != nil {
			return nil, false, err
		}
	}
	return event, created, nil
}

// checkData checks the parts of an event's data that name other records: a
// review's reviewer run and a flaky test's follow-up ticket belong to the
// same project.
func (s *TicketEventService) checkData(ctx context.Context, projectID uuid.UUID, event *models.TicketEvent) error {
	switch event.Type {
	case models.EventTypeReview:
		raw, _ := event.Data["run_id"].(string)
		if raw == "" {
			return nil
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			return &InvalidFieldError{Field: "data.run_id", Message: fmt.Sprintf("expected a UUID, got %q", raw)}
		}
		return s.projectRun(ctx, projectID, "data.run_id", &id)
	case models.EventTypeFlakyTest:
		raw, _ := event.Data["ticket"].(string)
		if raw == "" {
			return nil
		}
		_, err := s.tickets.ticketRef(ctx, projectID, "data.ticket", raw)
		return err
	}
	return nil
}

// fillPullRequest gives a ci or fix_round event that names no pull request
// the one the ticket had opened last when the event occurred: the pr_number
// of its newest pr_opened event at or before it. A client that does not send
// pr_number so has each pull request's attempts told apart all the same, and
// its repeat of a report is filled the same way and stored once. A ticket
// with no pull request opened by then leaves the event as it was sent.
//
// It is the latest pull request, not necessarily the one the run was on: a
// client that has two pull requests of one ticket open at once sends
// pr_number itself.
func (s *TicketEventService) fillPullRequest(ctx context.Context, event *models.TicketEvent) error {
	if event.Type != models.EventTypeCI && event.Type != models.EventTypeFixRound {
		return nil
	}
	if sent := event.Data["pr_number"]; sent != nil {
		return nil
	}
	number, err := s.events.PullRequestAt(ctx, event.TicketID, event.OccurredAt)
	if err != nil || number == 0 {
		return err
	}
	// The request's data is not written to: the event gets a map of its own.
	data := models.EventData{"pr_number": number}
	for key, value := range event.Data {
		data[key] = value
	}
	event.Data = data
	return nil
}

// projectRun refuses a run that is not one of the project's.
func (s *TicketEventService) projectRun(ctx context.Context, projectID uuid.UUID, field string, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	_, err := s.runs.GetByID(ctx, projectID, *id)
	if errors.Is(err, pgx.ErrNoRows) {
		return &InvalidFieldError{Field: field, Message: fmt.Sprintf("no agent run %s in this project", id)}
	}
	return err
}

// List returns one page of a ticket's events, oldest first, and the total.
// The ticket may be deleted: its events stay readable, as its log does.
func (s *TicketEventService) List(ctx context.Context, projectID, ticketID uuid.UUID, types []models.EventType, params models.PaginationParams) ([]models.TicketEvent, int, error) {
	if _, err := s.tickets.GetByID(ctx, projectID, ticketID); err != nil {
		return nil, 0, err
	}
	return s.events.ListPage(ctx, ticketID, types, params)
}

// milestoneMessage is the log line that mirrors an event: its type and its
// data, in the order the type's fields are declared, as in
// "pr_opened: pr_number=41, pr_url=https://example.com/pr/41, branch=hdn-14".
func milestoneMessage(e *models.TicketEvent) string {
	var parts []string
	if shape, known := models.EventDataTypes[e.Type]; known {
		t := reflect.TypeOf(shape)
		for i := range t.NumField() {
			name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			if value, sent := e.Data[name]; sent && value != nil {
				parts = append(parts, fmt.Sprintf("%s=%v", name, value))
			}
		}
	}
	message := string(e.Type)
	if len(parts) > 0 {
		message += ": " + strings.Join(parts, ", ")
	}
	if e.Source != models.EventSourceCoordinator {
		message += " (reported by " + string(e.Source) + ")"
	}
	return message
}
