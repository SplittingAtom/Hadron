package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// ErrProjectArchived refuses a write to an archived project.
var ErrProjectArchived = errors.New("this project is archived and read-only; a Hadron Admin can restore it")

// ErrProjectNotArchived refuses to delete a project that is in use.
var ErrProjectNotArchived = errors.New("archive the project first; only an archived project can be deleted")

// SetArchived archives a project or restores it. Nothing in it changes, so
// restoring brings everything back.
func (s *ProjectService) SetArchived(ctx context.Context, id uuid.UUID, archived bool) (*models.Project, error) {
	return s.repo.SetArchived(ctx, id, archived)
}

// DeleteArchived deletes a project for good, with everything in it, and only
// while it is archived.
func (s *ProjectService) DeleteArchived(ctx context.Context, id uuid.UUID) error {
	gone, err := s.repo.DeleteArchived(ctx, id)
	if err == nil && !gone {
		return ErrProjectNotArchived
	}
	return err
}
