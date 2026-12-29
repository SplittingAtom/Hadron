package service

import (
	"context"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// AuditService writes what people do to the audit log, together with doing it.
type AuditService struct {
	tx   *repository.Transactor
	repo *repository.AuditRepo
}

func NewAuditService(tx *repository.Transactor, repo *repository.AuditRepo) *AuditService {
	return &AuditService{tx: tx, repo: repo}
}

// Do runs do, and records it as by's act in the same transaction, so there is
// never one without the other. With nobody signed in (by is nil) it only runs
// it: the audit log is about people.
func (s *AuditService) Do(ctx context.Context, by *models.User, project *models.Project, action models.AuditAction, detail map[string]any, do func(context.Context) error) error {
	if by == nil {
		return do(ctx)
	}
	return s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := do(ctx); err != nil {
			return err
		}
		return s.repo.Add(ctx, &models.AuditEntry{Action: action, UserID: &by.ID, Actor: by.Name(),
			ProjectID: &project.ID, ProjectSlug: project.Slug, Detail: detail})
	})
}
