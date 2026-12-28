package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// AgentWorkService is the work loop of an agent as whole steps: take a task
// with everything needed to start on it, report on it, complete it. Each step is made of the same calls
// the REST API makes one by one, in one transaction, so the rules are theirs
// and a step happens whole or not at all.
type AgentWorkService struct {
	tx        *repository.Transactor
	tickets   *TicketService
	decisions *DecisionService
	specs     *repository.SpecRepo
	waves     *repository.WaveRepo
	events    *TicketEventService
}

func NewAgentWorkService(tx *repository.Transactor, tickets *TicketService, decisions *DecisionService,
	specs *repository.SpecRepo, waves *repository.WaveRepo, events *TicketEventService) *AgentWorkService {
	return &AgentWorkService{tx: tx, tickets: tickets, decisions: decisions, specs: specs, waves: waves, events: events}
}

// WorkingBrief is a ticket with what an agent needs beside it.
type WorkingBrief struct {
	// Ticket has its dependencies and the decisions that bear on it.
	Ticket *models.Ticket
	// Spec is the ticket's spec, nil without one.
	Spec *models.Spec
	// Wave is the open wave the ticket is in, nil when it is in none, and
	// Position its rank there, from 1.
	Wave     *models.Wave
	Position int
}

// Brief reads a ticket with what an agent needs beside it.
func (s *AgentWorkService) Brief(ctx context.Context, projectID, ticketID uuid.UUID) (*WorkingBrief, error) {
	t, err := s.tickets.GetByID(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}
	if err := s.decisions.AttachToTicket(ctx, projectID, t); err != nil {
		return nil, err
	}
	brief := &WorkingBrief{Ticket: t}
	if t.SpecID != nil {
		// A ticket keeps the id of a spec that was deleted.
		if brief.Spec, err = s.specs.GetByID(ctx, projectID, *t.SpecID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	if brief.Wave, brief.Position, err = s.waves.OpenPlaceOf(ctx, projectID, ticketID); err != nil {
		return nil, err
	}
	return brief, nil
}

// NothingReadyError says that no ticket could be taken, and why.
type NothingReadyError struct {
	// Blocked is how many ready tickets wait for unfinished blockers.
	Blocked int
}

func (e *NothingReadyError) Error() string {
	switch e.Blocked {
	case 0:
		return "nothing is ready to take"
	case 1:
		return "nothing is ready to take: 1 ready ticket waits for unfinished blockers"
	}
	return fmt.Sprintf("nothing is ready to take: %d ready tickets wait for unfinished blockers", e.Blocked)
}

// Take claims a ticket for an agent and returns its brief: the ticket named,
// or without one the first in the order GET /tickets/next offers them. The
// choice and the claim are one transaction, in which the ticket chosen is
// locked and a ticket that another call has locked is passed over, so calls
// that arrive together take different tickets.
func (s *AgentWorkService) Take(ctx context.Context, projectID uuid.UUID, ticketID *uuid.UUID, req models.ClaimTicketRequest) (*WorkingBrief, error) {
	var brief *WorkingBrief
	err := s.tx.InTx(ctx, func(ctx context.Context) error {
		id, err := s.toTake(ctx, projectID, ticketID)
		if err != nil {
			return err
		}
		if _, err := s.tickets.Claim(ctx, projectID, id, req); err != nil {
			return s.withBlockers(ctx, id, err)
		}
		brief, err = s.Brief(ctx, projectID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return brief, nil
}

func (s *AgentWorkService) toTake(ctx context.Context, projectID uuid.UUID, named *uuid.UUID) (uuid.UUID, error) {
	if named != nil {
		return *named, nil
	}
	id, err := s.tickets.repo.LockNextReady(ctx, projectID)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	_, blocked, err := s.tickets.repo.ListBlockedReady(ctx, projectID, 1)
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Nil, &NothingReadyError{Blocked: blocked}
}

// withBlockers adds a ticket's unfinished blockers to a refusal to claim it
// that was made for another reason, so that one answer says everything that
// keeps the ticket from being taken.
func (s *AgentWorkService) withBlockers(ctx context.Context, ticketID uuid.UUID, refusal error) error {
	var blocked *BlockedError
	var held *ClaimConflictError
	var deleted *DeletedError
	if errors.Is(refusal, pgx.ErrNoRows) || errors.As(refusal, &blocked) || errors.As(refusal, &held) || errors.As(refusal, &deleted) {
		return refusal
	}
	if also := s.tickets.startable(ctx, ticketID); errors.As(also, &blocked) {
		return fmt.Errorf("%w; %s", refusal, strings.Replace(also.Error(), "ticket is blocked", "it is also blocked", 1))
	}
	return refusal
}
