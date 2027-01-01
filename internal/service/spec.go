package service

import (
	"context"
	"fmt"
	"strings"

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
	if strings.TrimSpace(req.Title) == "" {
		return nil, fmt.Errorf("title is required")
	}
	if req.Description == "" {
		return nil, fmt.Errorf("description is required")
	}
	if req.Author == "" {
		return nil, fmt.Errorf("author is required")
	}
	if err := checkLengths(req); err != nil {
		return nil, err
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

// GetByID returns a spec whether or not it has been deleted; a deleted one has
// deleted_at set.
func (s *SpecService) GetByID(ctx context.Context, projectID, specID uuid.UUID) (*models.Spec, error) {
	return s.repo.GetByID(ctx, projectID, specID)
}

func (s *SpecService) List(ctx context.Context, projectID uuid.UUID, filter models.SpecFilter, params models.PaginationParams) ([]models.Spec, int, error) {
	return s.repo.List(ctx, projectID, filter, params)
}

// Update changes the fields the request names. A spec always has a title, so a
// blank one is refused.
func (s *SpecService) Update(ctx context.Context, projectID, specID uuid.UUID, req models.UpdateSpecRequest) (*models.Spec, error) {
	if _, err := s.live(ctx, projectID, specID); err != nil {
		return nil, err
	}
	if req.Title != nil && strings.TrimSpace(*req.Title) == "" {
		return nil, &InvalidFieldError{Field: "title", Message: "cannot be empty"}
	}
	if err := checkLengths(req); err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, projectID, specID, req)
}

func (s *SpecService) Transition(ctx context.Context, projectID, specID uuid.UUID, req models.TransitionSpecRequest) error {
	spec, err := s.live(ctx, projectID, specID)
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
		if len(valid) == 0 {
			return fmt.Errorf("invalid transition from %s to %s: a %s spec does not change status", spec.Status, req.Status, spec.Status)
		}
		return fmt.Errorf("invalid transition from %s to %s; from %s a spec can move to %s",
			spec.Status, req.Status, spec.Status, joinValues(valid))
	}

	if req.Status == models.SpecStatusApproved && req.ApprovedBy == "" {
		return fmt.Errorf("approved_by is required for approval")
	}
	if err := checkLengths(req); err != nil {
		return err
	}

	return s.repo.UpdateStatus(ctx, projectID, specID, req.Status, req.ApprovedBy)
}

// Delete soft-deletes a spec: it is hidden from the list and the counts and
// stays readable by id. Its tickets stay as they are, still pointing at it.
func (s *SpecService) Delete(ctx context.Context, projectID, specID uuid.UUID, actor string) error {
	if err := CheckActor(actor); err != nil {
		return err
	}
	return s.repo.Delete(ctx, projectID, specID, actor)
}

// live returns a spec that is to be changed, and refuses with a DeletedError
// when it has been deleted.
func (s *SpecService) live(ctx context.Context, projectID, specID uuid.UUID) (*models.Spec, error) {
	spec, err := s.repo.GetByID(ctx, projectID, specID)
	if err != nil {
		return nil, err
	}
	if spec.DeletedAt != nil {
		return nil, deletedSpec(spec)
	}
	return spec, nil
}
