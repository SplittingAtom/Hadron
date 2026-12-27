package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// SubProjectService holds the rules for a project's sub-projects.
type SubProjectService struct {
	repo *repository.SubProjectRepo
}

func NewSubProjectService(repo *repository.SubProjectRepo) *SubProjectService {
	return &SubProjectService{repo: repo}
}

// SubProjectValidationError says that a field of a sub-project create or
// update request was refused, and why. Handlers answer it with 400.
type SubProjectValidationError struct {
	Field   string
	Message string
}

func (e *SubProjectValidationError) Error() string { return e.Message }

func invalidSubProject(field, format string, args ...any) error {
	return &SubProjectValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// The longest value each sub-project column holds. A longer one is refused
// here, so it is a 400 that names the field and not a database error.
const (
	subProjectNameMax = 255
	subProjectSlugMax = 100
	subProjectPathMax = 500
)

func checkSubProjectLength(field, value string, max int) error {
	if n := utf8.RuneCountInString(value); n > max {
		return invalidSubProject(field, "%s is too long: %d characters, the limit is %d", field, n, max)
	}
	return nil
}

// Create stores a new sub-project. It needs a name and a slug: the slug is
// the sub-project's address under the project, so it has a fixed shape and is
// unique in the project. The name is stored without surrounding spaces.
func (s *SubProjectService) Create(ctx context.Context, projectID uuid.UUID, req models.CreateSubProjectRequest) (*models.SubProject, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, invalidSubProject("name", "name is required")
	}
	if req.Slug == "" {
		return nil, invalidSubProject("slug", "slug is required: the sub-project's address under the project, such as backend-api; %s", models.SubProjectSlugRule)
	}
	if err := checkSubProjectLength("slug", req.Slug, subProjectSlugMax); err != nil {
		return nil, err
	}
	if !models.ValidSubProjectSlug(req.Slug) {
		return nil, invalidSubProject("slug", "slug %q is not valid: %s", req.Slug, models.SubProjectSlugRule)
	}
	if err := checkSubProjectLength("name", name, subProjectNameMax); err != nil {
		return nil, err
	}
	if err := checkSubProjectLength("path", req.Path, subProjectPathMax); err != nil {
		return nil, err
	}

	sp := &models.SubProject{
		Name:        name,
		Slug:        req.Slug,
		Description: req.Description,
		Path:        req.Path,
	}
	if err := s.repo.Create(ctx, projectID, sp); err != nil {
		return nil, err
	}
	return sp, nil
}

// Update changes the fields the request names. A sub-project always has a
// name, so it cannot be emptied. Its slug does not change: the request has
// no slug field.
func (s *SubProjectService) Update(ctx context.Context, projectID uuid.UUID, slug string, req models.UpdateSubProjectRequest) (*models.SubProject, error) {
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, invalidSubProject("name", "name cannot be empty")
		}
		if err := checkSubProjectLength("name", name, subProjectNameMax); err != nil {
			return nil, err
		}
		req.Name = &name
	}
	if req.Path != nil {
		if err := checkSubProjectLength("path", *req.Path, subProjectPathMax); err != nil {
			return nil, err
		}
	}
	return s.repo.Update(ctx, projectID, slug, req)
}
