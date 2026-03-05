package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"hash/crc32"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

type ProjectService struct {
	repo    *repository.ProjectRepo
	subRepo *repository.SubProjectRepo
}

func NewProjectService(repo *repository.ProjectRepo, subRepo *repository.SubProjectRepo) *ProjectService {
	return &ProjectService{repo: repo, subRepo: subRepo}
}

func (s *ProjectService) Create(ctx context.Context, req models.CreateProjectRequest) (*models.ProjectWithKey, error) {
	if req.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if req.Slug == "" {
		return nil, fmt.Errorf("slug is required")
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
		KeyPrefix:     prefix,
		KeyHash:       hash,
		Settings:      req.Settings,
	}

	if err := s.repo.Create(ctx, p); err != nil {
		return nil, err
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

func (s *ProjectService) RotateKey(ctx context.Context, slug string) (string, error) {
	apiKey, prefix, hash, err := generateAPIKey()
	if err != nil {
		return "", fmt.Errorf("generate API key: %w", err)
	}

	if err := s.repo.UpdateKey(ctx, slug, prefix, hash); err != nil {
		return "", err
	}

	return apiKey, nil
}

// AuthenticateKey validates an API key and returns the associated project.
func (s *ProjectService) AuthenticateKey(ctx context.Context, apiKey string) (*models.Project, error) {
	prefix := extractPrefix(apiKey)
	if prefix == "" {
		return nil, fmt.Errorf("invalid API key format")
	}

	p, err := s.repo.GetByKeyPrefix(ctx, prefix)
	if err != nil {
		return nil, fmt.Errorf("invalid API key")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(p.KeyHash), []byte(apiKey)); err != nil {
		return nil, fmt.Errorf("invalid API key")
	}

	return p, nil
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
