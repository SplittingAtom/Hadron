package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// AuditService writes what people and provisioning keys do to the audit log,
// together with doing it.
type AuditService struct {
	tx   *repository.Transactor
	repo *repository.AuditRepo
}

func NewAuditService(tx *repository.Transactor, repo *repository.AuditRepo) *AuditService {
	return &AuditService{tx: tx, repo: repo}
}

// Do runs do, and records it as by's act in the same transaction, so there is
// never one without the other. With nobody signed in (by is nil) it only runs
// it: the audit log is about people. project is nil for what is outside any.
func (s *AuditService) Do(ctx context.Context, by *models.User, project *models.Project, action models.AuditAction, detail map[string]any, do func(context.Context) error) error {
	if by == nil {
		return do(ctx)
	}
	return s.record(ctx, &by.ID, by.Name(), project, action, detail, do)
}

// DoWithKey is Do for what a provisioning key does. The entry names the key,
// and no person: it is not known who holds it.
func (s *AuditService) DoWithKey(ctx context.Context, by *models.ProvisioningKey, project *models.Project, action models.AuditAction, detail map[string]any, do func(context.Context) error) error {
	detail["provisioning_key_id"] = by.ID
	return s.record(ctx, nil, "provisioning key "+by.Name, project, action, detail, do)
}

func (s *AuditService) record(ctx context.Context, userID *uuid.UUID, actor string, project *models.Project, action models.AuditAction, detail map[string]any, do func(context.Context) error) error {
	return s.tx.InTx(ctx, func(ctx context.Context) error {
		if err := do(ctx); err != nil {
			return err
		}
		entry := &models.AuditEntry{Action: action, UserID: userID, Actor: actor, Detail: detail}
		if project != nil {
			entry.ProjectID, entry.ProjectSlug = &project.ID, project.Slug
		}
		return s.repo.Add(ctx, entry)
	})
}
