package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

type TicketService struct {
	repo        *repository.TicketRepo
	projectRepo *repository.ProjectRepo
	logRepo     *repository.ExecutionLogRepo
}

func NewTicketService(repo *repository.TicketRepo, projectRepo *repository.ProjectRepo, logRepo *repository.ExecutionLogRepo) *TicketService {
	return &TicketService{repo: repo, projectRepo: projectRepo, logRepo: logRepo}
}

func (s *TicketService) Create(ctx context.Context, projectID uuid.UUID, req models.CreateTicketRequest) (*models.Ticket, error) {
	if req.Title == "" {
		return nil, fmt.Errorf("title is required")
	}
	if req.Description == "" {
		return nil, fmt.Errorf("description is required")
	}

	if req.TicketType == "" {
		req.TicketType = models.TicketTypeFeature
	}
	if req.Priority == "" {
		req.Priority = models.PriorityMedium
	}

	// Generate display_id (e.g. "CAT-1") if project has a code
	var displayID string
	seq, code, err := s.projectRepo.NextTicketSeq(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("allocate ticket number: %w", err)
	}
	if code != "" {
		displayID = fmt.Sprintf("%s-%d", code, seq)
	}

	t := &models.Ticket{
		DisplayID:          displayID,
		SubProjectID:       req.SubProjectID,
		SpecID:             req.SpecID,
		ParentID:           req.ParentID,
		Title:              req.Title,
		Description:        req.Description,
		AcceptanceCriteria: req.AcceptanceCriteria,
		TicketType:         req.TicketType,
		Priority:           req.Priority,
		Effort:             req.Effort,
		Labels:             req.Labels,
		TargetBranch:       req.TargetBranch,
		Repository:         req.Repository,
	}

	if err := s.repo.Create(ctx, projectID, t); err != nil {
		return nil, err
	}

	// Create dependencies
	for _, blockedID := range req.Blocks {
		_ = s.repo.AddDependency(ctx, t.ID, blockedID)
	}
	for _, blockerID := range req.BlockedBy {
		_ = s.repo.AddDependency(ctx, blockerID, t.ID)
	}

	return s.repo.GetByID(ctx, projectID, t.ID)
}

func (s *TicketService) GetByID(ctx context.Context, projectID, ticketID uuid.UUID) (*models.Ticket, error) {
	return s.repo.GetByID(ctx, projectID, ticketID)
}

func (s *TicketService) ResolveDisplayID(ctx context.Context, projectID uuid.UUID, displayID string) (uuid.UUID, error) {
	return s.repo.GetIDByDisplayID(ctx, projectID, displayID)
}

func (s *TicketService) List(ctx context.Context, projectID uuid.UUID, filter models.TicketFilter, params models.PaginationParams) ([]models.Ticket, int, error) {
	return s.repo.List(ctx, projectID, filter, params)
}

func (s *TicketService) Update(ctx context.Context, projectID, ticketID uuid.UUID, req models.UpdateTicketRequest) (*models.Ticket, error) {
	return s.repo.Update(ctx, projectID, ticketID, req)
}

func (s *TicketService) Transition(ctx context.Context, projectID, ticketID uuid.UUID, req models.TransitionTicketRequest) error {
	t, err := s.repo.GetByID(ctx, projectID, ticketID)
	if err != nil {
		return err
	}

	valid := models.ValidTicketTransitions[t.Status]
	allowed := false
	for _, v := range valid {
		if v == req.Status {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("invalid transition from %s to %s", t.Status, req.Status)
	}

	return s.repo.UpdateStatus(ctx, projectID, ticketID, req.Status)
}

func (s *TicketService) Claim(ctx context.Context, projectID, ticketID uuid.UUID, req models.ClaimTicketRequest) (*models.Ticket, error) {
	t, err := s.repo.GetByID(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}

	if t.Status != models.TicketStatusReady && t.Status != models.TicketStatusAssigned && t.Status != models.TicketStatusChangesRequested {
		return nil, fmt.Errorf("ticket must be in ready, assigned, or changes_requested status to claim (current: %s)", t.Status)
	}

	if err := s.repo.Claim(ctx, projectID, ticketID, req.AgentID, req.AgentProvider); err != nil {
		return nil, err
	}

	// Log the claim
	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID:  ticketID,
		Attempt:   t.Attempts + 1,
		EventType: "started",
		Message:   fmt.Sprintf("Agent %s (%s) claimed ticket", req.AgentID, req.AgentProvider),
	})

	return s.repo.GetByID(ctx, projectID, ticketID)
}

func (s *TicketService) Complete(ctx context.Context, projectID, ticketID uuid.UUID, req models.CompleteTicketRequest) (*models.Ticket, error) {
	t, err := s.repo.GetByID(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}

	if t.Status != models.TicketStatusInProgress {
		return nil, fmt.Errorf("ticket must be in_progress to complete (current: %s)", t.Status)
	}

	if err := s.repo.Complete(ctx, projectID, ticketID, req); err != nil {
		return nil, err
	}

	_ = s.logRepo.Append(ctx, &models.ExecutionLogEntry{
		TicketID:  ticketID,
		Attempt:   t.Attempts,
		EventType: "completed",
		Message:   fmt.Sprintf("Agent completed ticket. Branch: %s", req.Branch),
	})

	return s.repo.GetByID(ctx, projectID, ticketID)
}

func (s *TicketService) ReportCost(ctx context.Context, projectID, ticketID uuid.UUID, req models.ReportCostRequest) error {
	cost := models.AgentCost{
		TokensIn:  req.TokensIn,
		TokensOut: req.TokensOut,
		Dollars:   req.Dollars,
		Model:     req.Model,
	}
	return s.repo.UpdateCost(ctx, projectID, ticketID, cost)
}

func (s *TicketService) ReportCriterion(ctx context.Context, projectID, ticketID uuid.UUID, criterionID string, req models.ReportCriterionRequest) error {
	result := models.CriterionResult{
		CriterionID: criterionID,
		Passed:      req.Passed,
		Notes:       req.Notes,
	}
	return s.repo.UpdateCriterion(ctx, projectID, ticketID, result)
}

func (s *TicketService) PostNotes(ctx context.Context, projectID, ticketID uuid.UUID, notes string) error {
	return s.repo.UpdateNotes(ctx, projectID, ticketID, notes)
}

func (s *TicketService) GetNext(ctx context.Context, projectID uuid.UUID, ticketType *models.TicketType, priority *models.Priority) (*models.Ticket, error) {
	return s.repo.GetNextReady(ctx, projectID, ticketType, priority)
}

func (s *TicketService) ListBySpec(ctx context.Context, projectID, specID uuid.UUID) ([]models.Ticket, error) {
	return s.repo.ListBySpec(ctx, projectID, specID)
}

func (s *TicketService) Delete(ctx context.Context, projectID, ticketID uuid.UUID) error {
	return s.repo.Delete(ctx, projectID, ticketID)
}

func (s *TicketService) AppendLog(ctx context.Context, projectID, ticketID uuid.UUID, req models.AppendLogRequest) (*models.ExecutionLogEntry, error) {
	t, err := s.repo.GetByID(ctx, projectID, ticketID)
	if err != nil {
		return nil, err
	}

	entry := &models.ExecutionLogEntry{
		TicketID:  ticketID,
		Attempt:   t.Attempts,
		EventType: req.EventType,
		Message:   req.Message,
		Metadata:  req.Metadata,
	}

	if err := s.logRepo.Append(ctx, entry); err != nil {
		return nil, err
	}

	return entry, nil
}

func (s *TicketService) GetLog(ctx context.Context, ticketID uuid.UUID, params models.PaginationParams) ([]models.ExecutionLogEntry, int, error) {
	return s.logRepo.ListByTicket(ctx, ticketID, params)
}
