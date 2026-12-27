package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"hash/crc32"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

type ProjectService struct {
	repo    *repository.ProjectRepo
	subRepo *repository.SubProjectRepo
	keyRepo *repository.APIKeyRepo
}

func NewProjectService(repo *repository.ProjectRepo, subRepo *repository.SubProjectRepo, keyRepo *repository.APIKeyRepo) *ProjectService {
	return &ProjectService{repo: repo, subRepo: subRepo, keyRepo: keyRepo}
}

func (s *ProjectService) Create(ctx context.Context, req models.CreateProjectRequest) (*models.ProjectWithKey, error) {
	if req.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if req.Slug == "" {
		return nil, fmt.Errorf("slug is required")
	}
	// Tickets take their display ids from the code, so a project needs one
	// from the start. A project that predates this rule gets its code from
	// `hadron project import --code`.
	if req.Code == "" {
		return nil, fmt.Errorf("code is required: the short prefix of the project's ticket ids, such as HDN for HDN-1; %s", models.ProjectCodeRule)
	}
	if !models.ValidProjectCode(req.Code) {
		return nil, fmt.Errorf("code %q is not valid: %s", req.Code, models.ProjectCodeRule)
	}
	if req.DefaultBranch == "" {
		req.DefaultBranch = "main"
	}

	apiKey, prefix, hash, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("generate API key: %w", err)
	}

	p := &models.Project{
		Name:          req.Name,
		Slug:          req.Slug,
		Code:          req.Code,
		Description:   req.Description,
		Repository:    req.Repository,
		DefaultBranch: req.DefaultBranch,
		Settings:      req.Settings,
	}

	if err := s.repo.Create(ctx, p); err != nil {
		return nil, err
	}

	// Every project starts with one key named "default".
	k := &models.APIKey{Name: "default", KeyPrefix: prefix, KeyHash: hash}
	if err := s.keyRepo.Create(ctx, p.ID, k); err != nil {
		return nil, fmt.Errorf("create default API key: %w", err)
	}

	return &models.ProjectWithKey{
		Project: *p,
		APIKey:  apiKey,
	}, nil
}

func (s *ProjectService) GetBySlug(ctx context.Context, slug string) (*models.Project, error) {
	return s.repo.GetBySlug(ctx, slug)
}

func (s *ProjectService) List(ctx context.Context, params models.PaginationParams) ([]models.Project, int, error) {
	return s.repo.List(ctx, params)
}

func (s *ProjectService) Update(ctx context.Context, slug string, req models.UpdateProjectRequest) (*models.Project, error) {
	return s.repo.Update(ctx, slug, req)
}

func (s *ProjectService) Delete(ctx context.Context, slug string) error {
	return s.repo.Delete(ctx, slug)
}

// ErrKeyLimitReached is returned when a project already holds the maximum
// number of API keys.
var ErrKeyLimitReached = fmt.Errorf("project has reached the maximum of %d API keys", models.MaxAPIKeysPerProject)

// ErrLastKey is returned when deleting a key would leave the project with none.
var ErrLastKey = fmt.Errorf("cannot delete the last remaining API key")

// ListKeys returns a project's API keys (metadata only — never the secret).
func (s *ProjectService) ListKeys(ctx context.Context, slug string) ([]models.APIKey, error) {
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	return s.keyRepo.List(ctx, p.ID)
}

// CreateKey mints a new named key for the project, enforcing the per-project
// cap. The plaintext secret is returned exactly once.
func (s *ProjectService) CreateKey(ctx context.Context, slug, name string) (*models.APIKeyWithSecret, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("key name is required")
	}
	if len(name) > 100 {
		return nil, fmt.Errorf("key name must be 100 characters or fewer")
	}

	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}

	count, err := s.keyRepo.Count(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if count >= models.MaxAPIKeysPerProject {
		return nil, ErrKeyLimitReached
	}

	apiKey, prefix, hash, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("generate API key: %w", err)
	}

	k := &models.APIKey{Name: name, KeyPrefix: prefix, KeyHash: hash}
	if err := s.keyRepo.Create(ctx, p.ID, k); err != nil {
		return nil, err
	}

	return &models.APIKeyWithSecret{APIKey: *k, Secret: apiKey}, nil
}

// RotateKey regenerates the secret for an existing key, keeping its id and name.
func (s *ProjectService) RotateKey(ctx context.Context, slug string, keyID uuid.UUID) (*models.APIKeyWithSecret, error) {
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}

	apiKey, prefix, hash, err := generateAPIKey()
	if err != nil {
		return nil, fmt.Errorf("generate API key: %w", err)
	}

	k, err := s.keyRepo.UpdateSecret(ctx, p.ID, keyID, prefix, hash)
	if err != nil {
		return nil, err
	}

	return &models.APIKeyWithSecret{APIKey: *k, Secret: apiKey}, nil
}

// DeleteKey revokes a key. A project must always retain at least one key.
func (s *ProjectService) DeleteKey(ctx context.Context, slug string, keyID uuid.UUID) error {
	p, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return err
	}

	count, err := s.keyRepo.Count(ctx, p.ID)
	if err != nil {
		return err
	}
	if count <= 1 {
		return ErrLastKey
	}

	return s.keyRepo.Delete(ctx, p.ID, keyID)
}

// AuthenticateKey validates an API key and returns the associated project.
func (s *ProjectService) AuthenticateKey(ctx context.Context, apiKey string) (*models.Project, error) {
	prefix := extractPrefix(apiKey)
	if prefix == "" {
		return nil, fmt.Errorf("invalid API key format")
	}

	k, err := s.keyRepo.GetByPrefix(ctx, prefix)
	if err != nil {
		return nil, fmt.Errorf("invalid API key")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(k.KeyHash), []byte(apiKey)); err != nil {
		return nil, fmt.Errorf("invalid API key")
	}

	// Best-effort usage timestamp; never fail auth on this.
	_ = s.keyRepo.TouchLastUsed(ctx, k.ID)

	return s.repo.GetByID(ctx, k.ProjectID)
}

// generateAPIKey creates a new API key with format: hdn_proj_{random}_{checksum}
func generateAPIKey() (plaintext, prefix, hash string, err error) {
	randomBytes := make([]byte, 24)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", "", "", err
	}
	randomPart := base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString(randomBytes)

	// CRC-8 checksum (simplified: take low byte of CRC32)
	crc := crc32.ChecksumIEEE([]byte(randomPart))
	checksum := fmt.Sprintf("%02x", byte(crc))

	plaintext = fmt.Sprintf("hdn_proj_%s_%s", randomPart, checksum)
	prefix = plaintext[:17] // "hdn_proj_" + first 8 chars

	hashBytes, err := bcrypt.GenerateFromPassword([]byte(plaintext), bcrypt.DefaultCost)
	if err != nil {
		return "", "", "", err
	}
	hash = string(hashBytes)

	return plaintext, prefix, hash, nil
}

// extractPrefix gets the lookup prefix from an API key.
func extractPrefix(apiKey string) string {
	if len(apiKey) < 17 {
		return ""
	}
	return apiKey[:17]
}
