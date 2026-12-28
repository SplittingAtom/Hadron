package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// MaxMemoryBody is the longest project memory, in bytes.
const MaxMemoryBody = 4000

// MemoryService holds the rules for project memories: the notes that a later
// session's briefing starts with.
type MemoryService struct {
	repo *repository.MemoryRepo
}

func NewMemoryService(repo *repository.MemoryRepo) *MemoryService {
	return &MemoryService{repo: repo}
}

// Create stores a memory. The errors it words itself are InvalidMemoryError.
func (s *MemoryService) Create(ctx context.Context, projectID uuid.UUID, req models.CreateMemoryRequest) (*models.ProjectMemory, error) {
	body := strings.TrimSpace(req.Body)
	if body == "" {
		return nil, &InvalidMemoryError{Message: "body is required"}
	}
	if len(body) > MaxMemoryBody {
		return nil, &InvalidMemoryError{Message: fmt.Sprintf("body must be %d characters or fewer — memories should be concise", MaxMemoryBody)}
	}
	m := &models.ProjectMemory{Body: body, Author: req.Author}
	if err := s.repo.Create(ctx, projectID, m); err != nil {
		return nil, err
	}
	return m, nil
}

// List returns the newest memories, at most limit of them.
func (s *MemoryService) List(ctx context.Context, projectID uuid.UUID, limit int) ([]models.ProjectMemory, error) {
	return s.repo.List(ctx, projectID, limit)
}

// Page returns one page of the memories that hold every one of words, newest
// first, and how many there are in all.
func (s *MemoryService) Page(ctx context.Context, projectID uuid.UUID, words []string, params models.PaginationParams) ([]models.ProjectMemory, int, error) {
	return s.repo.Page(ctx, projectID, words, params)
}

// Delete removes a memory. It returns pgx.ErrNoRows when the project has none
// with that id.
func (s *MemoryService) Delete(ctx context.Context, projectID, memoryID uuid.UUID) error {
	return s.repo.Delete(ctx, projectID, memoryID)
}

// InvalidMemoryError says why a memory was refused. Handlers answer it with
// 400.
type InvalidMemoryError struct{ Message string }

func (e *InvalidMemoryError) Error() string { return e.Message }
