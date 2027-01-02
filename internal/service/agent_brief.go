package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// ProjectBrief is where a project stands, for an agent at the start of a
// session: the facts of the briefing Ignite writes out, for a caller that
// words them itself. Each list holds the first few, with a count of them all.
type ProjectBrief struct {
	BriefNotes
	// Lanes are the active lanes and those whose gate is with the owner.
	Lanes []LaneState
	// Gates are the submitted gates, which wait for the owner, and Decisions
	// the open questions.
	Gates     []models.Gate
	Decisions []models.Decision
	// Benchmarks is the line about benchmarks, empty for nothing to say.
	Benchmarks string
	// Mine is what the agent itself has in progress.
	Mine            []models.Ticket
	InProgress      []models.Ticket
	InProgressTotal int
	Ready           []models.Ticket // in the order they are offered
	ReadyTotal      int
	Blocked         []repository.BlockedTicket
	BlockedTotal    int
	InReview        int
}

// LaneState is a lane in a line: the wave it is at and how full it is.
type LaneState struct {
	models.Lane
	// Wave is the first of the waves being worked on, nil without one, with
	// how many of its tickets are finished.
	Wave            *models.Wave
	Finished, Total int
	Running         int
}

// Brief reads where the project stands. limit is how many of each list it
// returns; agent is whose own work is told apart.
func (s *IgniteService) Brief(ctx context.Context, project *models.Project, agent string, limit int) (*ProjectBrief, error) {
	out := &ProjectBrief{}
	var err error
	if out.BriefNotes, err = s.briefNotes(ctx, project, limit); err != nil {
		return nil, err
	}
	if out.Benchmarks, err = s.benchmarkLine(ctx, project); err != nil {
		return nil, err
	}
	if out.Decisions, err = s.decisionRepo.ListOpen(ctx, project.ID); err != nil {
		return nil, fmt.Errorf("list open decisions: %w", err)
	}

	lanes, err := s.loadLanes(ctx, project, agent, time.Now())
	if err != nil {
		return nil, err
	}
	if err := s.loadGates(ctx, project, lanes); err != nil {
		return nil, err
	}
	out.Gates = lanes.awaiting
	for _, lane := range append(append([]models.Lane{}, lanes.lanes...), lanes.atGate...) {
		state := LaneState{Lane: lane, Running: len(lanes.runs[lane.ID])}
		if current := currentWaves(lanes.waves[lane.ID], lanes.tickets); lane.Status == models.LaneStatusActive && len(current) > 0 {
			state.Wave = &current[0]
			refs := lanes.tickets[current[0].ID]
			state.Total, state.Finished = len(refs), len(refs)-unfinishedIn(refs)
		}
		out.Lanes = append(out.Lanes, state)
	}

	if out.Mine, out.InProgress, out.InProgressTotal, err = s.inProgress(ctx, project.ID, agent, limit); err != nil {
		return nil, err
	}
	if out.Ready, out.ReadyTotal, err = s.ticketRepo.ListReadyUnblocked(ctx, project.ID, limit); err != nil {
		return nil, fmt.Errorf("list ready: %w", err)
	}
	if out.Blocked, out.BlockedTotal, err = s.ticketRepo.ListBlockedReady(ctx, project.ID, limit); err != nil {
		return nil, fmt.Errorf("list blocked: %w", err)
	}
	if out.InReview, err = s.ticketRepo.Count(ctx, project.ID, models.TicketFilter{Status: []models.TicketStatus{models.TicketStatusInReview}}); err != nil {
		return nil, fmt.Errorf("count in-review: %w", err)
	}
	return out, nil
}

// inProgress lists the work in progress: the agent's own, which it may hold
// for a person, and the others', each the newest up to limit, with a count of
// them all. Without an agent every ticket is another's.
func (s *IgniteService) inProgress(ctx context.Context, projectID uuid.UUID, agent string, limit int) (mine, others []models.Ticket, total int, err error) {
	held := models.TicketFilter{Status: []models.TicketStatus{models.TicketStatusAssigned, models.TicketStatusInProgress}}
	if agent != "" {
		own := held
		own.AssignedTo = &agent
		if mine, _, err = s.ticketRepo.List(ctx, projectID, own, models.PaginationParams{Page: 1, PerPage: limit}); err != nil {
			return nil, nil, 0, fmt.Errorf("list own work: %w", err)
		}
	}
	ids := map[uuid.UUID]bool{}
	for _, t := range mine {
		ids[t.ID] = true
	}
	all, total, err := s.ticketRepo.List(ctx, projectID, held, models.PaginationParams{Page: 1, PerPage: limit + len(mine)})
	if err != nil {
		return nil, nil, 0, fmt.Errorf("list in-progress: %w", err)
	}
	for _, t := range all {
		if !ids[t.ID] && len(others) < limit {
			others = append(others, t)
		}
	}
	return mine, others, total, nil
}
