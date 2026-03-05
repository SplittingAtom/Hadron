package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

type SpecService struct {
	repo *repository.SpecRepo
}

func NewSpecService(repo *repository.SpecRepo) *SpecService {
	return &SpecService{repo: repo}
}

func (s *SpecService) Create(ctx context.Context, projectID uuid.UUID, req models.CreateSpecRequest) (*models.Spec, error) {
	if req.Title == "" {
		return nil, fmt.Errorf("title is required")
	}
	if req.Description == "" {
		return nil, fmt.Errorf("description is required")
	}
	if req.Author == "" {
		return nil, fmt.Errorf("author is required")
	}

	spec := &models.Spec{
		SubProjectID:       req.SubProjectID,
		Title:              req.Title,
		Description:        req.Description,
		Goals:              req.Goals,
		Architecture:       &req.Architecture,
		Constraints:        req.Constraints,
		AcceptanceCriteria: req.AcceptanceCriteria,
		Status:             models.SpecStatusDraft,
		Author:             req.Author,
		Reviewers:          req.Reviewers,
	}

	if err := s.repo.Create(ctx, projectID, spec); err != nil {
		return nil, err
	}

	return spec, nil
}

func (s *SpecService) GetByID(ctx context.Context, projectID, specID uuid.UUID) (*models.Spec, error) {
	return s.repo.GetByID(ctx, projectID, specID)
}

func (s *SpecService) List(ctx context.Context, projectID uuid.UUID, filter models.SpecFilter, params models.PaginationParams) ([]models.Spec, int, error) {
	return s.repo.List(ctx, projectID, filter, params)
}

func (s *SpecService) Update(ctx context.Context, projectID, specID uuid.UUID, req models.UpdateSpecRequest) (*models.Spec, error) {
	return s.repo.Update(ctx, projectID, specID, req)
}

func (s *SpecService) Transition(ctx context.Context, projectID, specID uuid.UUID, req models.TransitionSpecRequest) error {
	spec, err := s.repo.GetByID(ctx, projectID, specID)
	if err != nil {
		return err
	}

	valid := models.ValidSpecTransitions[spec.Status]
	allowed := false
	for _, v := range valid {
		if v == req.Status {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("invalid transition from %s to %s", spec.Status, req.Status)
	}

	if req.Status == models.SpecStatusApproved && req.ApprovedBy == "" {
		return fmt.Errorf("approved_by is required for approval")
	}

	return s.repo.UpdateStatus(ctx, projectID, specID, req.Status, req.ApprovedBy)
}

func (s *SpecService) Delete(ctx context.Context, projectID, specID uuid.UUID) error {
	return s.repo.Delete(ctx, projectID, specID)
}
