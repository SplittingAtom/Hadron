package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// ErrProvisioningKey refuses a provisioning key that is not known, or was
// revoked. Which it is, is not told.
var ErrProvisioningKey = errors.New("invalid provisioning key")

// ErrProvisioningOff refuses every provisioning key where nobody signs in:
// there is then no Hadron Admin who could see or revoke one.
var ErrProvisioningOff = errors.New("provisioning keys work only on a server where people sign in")

// ProvisioningService looks after provisioning keys, and does what they are
// for.
type ProvisioningService struct {
	repo         *repository.ProvisioningKeyRepo
	projects     *ProjectService
	peopleSignIn bool
}

func NewProvisioningService(repo *repository.ProvisioningKeyRepo, projects *ProjectService, peopleSignIn bool) *ProvisioningService {
	return &ProvisioningService{repo: repo, projects: projects, peopleSignIn: peopleSignIn}
}

// List returns every provisioning key, without its secret.
func (s *ProvisioningService) List(ctx context.Context) ([]models.ProvisioningKey, error) {
	return s.repo.List(ctx)
}

// CreateKey makes a provisioning key. The secret is returned this once.
func (s *ProvisioningService) CreateKey(ctx context.Context, req models.CreateProvisioningKeyRequest, by uuid.UUID) (*models.ProvisioningKeyWithSecret, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, &InvalidFieldError{Field: "name", Message: "a name is required"}
	}
	if len(name) > 100 {
		return nil, &InvalidFieldError{Field: "name", Message: "must be 100 characters or fewer"}
	}
	now := time.Now()
	switch {
	case req.ExpiresAt == nil:
		return nil, &InvalidFieldError{Field: "expires_at", Message: "an expiry is required, 365 days from now at most"}
	case !req.ExpiresAt.After(now):
		return nil, &InvalidFieldError{Field: "expires_at", Message: "must be in the future"}
	case req.ExpiresAt.After(now.Add(models.MaxProvisioningKeyLife)):
		return nil, &InvalidFieldError{Field: "expires_at", Message: "a provisioning key works for 365 days at most"}
	}
	secret, prefix, hash, err := generateKey(models.ProvisioningKeyPrefix)
	if err != nil {
		return nil, fmt.Errorf("generate provisioning key: %w", err)
	}
	k, err := s.repo.Create(ctx, &models.ProvisioningKey{Name: name, KeyPrefix: prefix, KeyHash: hash, CreatedBy: &by, ExpiresAt: *req.ExpiresAt})
	if err != nil {
		return nil, err
	}
	return &models.ProvisioningKeyWithSecret{ProvisioningKey: *k, Secret: secret}, nil
}

// RevokeKey ends a provisioning key at once. What it made stays.
func (s *ProvisioningService) RevokeKey(ctx context.Context, id uuid.UUID) (*models.ProvisioningKey, error) {
	return s.repo.Delete(ctx, id)
}

// Authenticate finds the key with this secret. The error wraps ErrKeyExpired
// for a correct secret whose expiry has passed. One that is none of this file's
// and not ErrKeyExpired is a fault, and says nothing about the key.
func (s *ProvisioningService) Authenticate(ctx context.Context, secret string) (*models.ProvisioningKey, error) {
	if !s.peopleSignIn {
		return nil, ErrProvisioningOff
	}
	k, err := s.repo.GetByPrefix(ctx, extractPrefix(secret))
	if NamesNothing(err) {
		return nil, ErrProvisioningKey
	}
	if err != nil {
		return nil, fmt.Errorf("find a provisioning key: %w", err)
	}
	same, err := s.projects.checks.matches(ctx, k.KeyHash, secret)
	if err != nil {
		return nil, err
	}
	if !same {
		return nil, ErrProvisioningKey
	}
	if k.Expired(time.Now()) {
		return nil, fmt.Errorf("%w on %s", ErrKeyExpired, k.ExpiresAt.UTC().Format(time.RFC3339))
	}
	// Best-effort, as for a project's key.
	_ = s.repo.TouchLastUsed(ctx, k.ID)
	return k, nil
}

// RevokeMade revokes a project's key that this provisioning key made, and
// returns it with its project. It may be the project's last: whoever set the
// project up must be able to end a key that leaked, and a Project Admin can
// make another.
func (s *ProvisioningService) RevokeMade(ctx context.Context, by *models.ProvisioningKey, keyID uuid.UUID) (*models.APIKey, *models.Project, error) {
	k, err := s.repo.DeleteMade(ctx, by.ID, keyID)
	if err != nil {
		return nil, nil, err
	}
	p, err := s.projects.repo.GetByID(ctx, k.ProjectID)
	return k, p, err
}
