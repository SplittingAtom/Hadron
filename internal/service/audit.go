package service

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// AuditService writes what people and provisioning keys do to the audit log,
// together with doing it, and reads the log.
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

// auditBatch is how many entries an export reads, and pruning removes, at once.
const auditBatch = 1000

// List returns a page of the entries a filter selects, the newest first, and
// how many there are.
func (s *AuditService) List(ctx context.Context, f models.AuditFilter, page models.PaginationParams) ([]models.AuditEntry, int, error) {
	return s.repo.List(ctx, f, page)
}

// Export hands over every entry a filter selects, the newest first and a batch
// at a time, so that a long log is never in memory whole. It calls write at
// least once, also when there is no entry, and holds no database connection
// while it does.
func (s *AuditService) Export(ctx context.Context, f models.AuditFilter, write func([]models.AuditEntry) error) error {
	for before := int64(0); ; {
		entries, err := s.repo.Older(ctx, f, before, auditBatch)
		if err != nil {
			return err
		}
		if err := write(entries); err != nil {
			return err
		}
		if len(entries) < auditBatch {
			return nil
		}
		before = entries[len(entries)-1].ID
	}
}

// How long audit entries are kept.
const (
	EnvAuditRetention     = "HADRON_AUDIT_RETENTION_DAYS"
	DefaultAuditRetention = 365
	minAuditRetention     = 30
	maxAuditRetention     = 36500
)

// AuditRetentionFromEnv reads how many days audit entries are kept; getenv is
// os.Getenv. A value that is no plain number of days in range is an error and
// not the default: what is pruned by mistake is gone.
func AuditRetentionFromEnv(getenv func(string) string) (int, error) {
	value := getenv(EnvAuditRetention)
	if value == "" {
		return DefaultAuditRetention, nil
	}
	days, err := strconv.Atoi(value)
	if err != nil || days < minAuditRetention || days > maxAuditRetention {
		return 0, fmt.Errorf("%s must be a whole number of days from %d to %d, got %q; nothing was removed",
			EnvAuditRetention, minAuditRetention, maxAuditRetention, value)
	}
	return days, nil
}

// PruneAudit removes the audit entries that are older than days, in batches
// that each stand by themselves: a run that is stopped keeps what it did, and
// the next goes on from there. It returns the moment before which entries go,
// and how many went or, in a dry run, would go.
func PruneAudit(ctx context.Context, repo *repository.AuditRepo, days int, dryRun bool) (cutoff time.Time, removed int64, err error) {
	cutoff, due, err := repo.OlderThan(ctx, days)
	if err != nil || dryRun {
		return cutoff, due, err
	}
	for {
		n, err := repo.DeleteBefore(ctx, cutoff, auditBatch)
		removed += n
		if err != nil || n < auditBatch {
			return cutoff, removed, err
		}
	}
}
