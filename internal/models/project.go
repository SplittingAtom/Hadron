package models

import (
	"regexp"
	"time"

	"github.com/google/uuid"
)

type Project struct {
	ID            uuid.UUID        `json:"id"`
	Name          string           `json:"name"`
	Slug          string           `json:"slug"`
	Code          string           `json:"code,omitempty"`
	Description   string           `json:"description,omitempty"`
	Repository    string           `json:"repository,omitempty"`
	DefaultBranch string           `json:"default_branch"`
	TicketSeq     int              `json:"-"`
	Settings      *ProjectSettings `json:"settings,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
	// ArchivedAt is when the project was archived: it is read-only since, and
	// left out of lists.
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
	// YourRole is what somebody signed in to the web UI is in the project. An
	// API key is told nothing here.
	YourRole ProjectRole `json:"your_role,omitempty"`
	// NoAdmin tells a Hadron Admin that nobody was made an Admin of it.
	NoAdmin bool `json:"no_admin,omitempty"`
}

type SubProject struct {
	ID          uuid.UUID `json:"id"`
	ProjectID   uuid.UUID `json:"project_id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description,omitempty"`
	Path        string    `json:"path,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// projectCodePattern is the one definition of a valid project code. The web
// UI's create form repeats it in web/src/lib/project-code.ts.
var projectCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

// ProjectCodeRule says what a valid project code is, for error messages.
const ProjectCodeRule = "use 2 to 10 capital letters and digits, starting with a letter"

// ValidProjectCode reports whether code can be a project's code: the prefix of
// its tickets' display ids, such as HDN in HDN-12.
func ValidProjectCode(code string) bool {
	return projectCodePattern.MatchString(code)
}

// subProjectSlugPattern is the one definition of a valid sub-project slug.
// The web UI's form repeats it in web/src/lib/sub-project-slug.ts.
var subProjectSlugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// SubProjectSlugRule says what a valid sub-project slug is, for error
// messages.
const SubProjectSlugRule = "use lower-case letters and digits, in words joined by single hyphens, 100 characters at most"

// ValidSubProjectSlug reports whether slug can be a new sub-project's slug:
// its address in /sub-projects/{slug}. Its length is checked apart from this.
func ValidSubProjectSlug(slug string) bool {
	return subProjectSlugPattern.MatchString(slug)
}

// CreateProjectRequest is the input for creating a project.
type CreateProjectRequest struct {
	Name          string           `json:"name" openapi:"required"`
	Slug          string           `json:"slug" openapi:"required"`
	Code          string           `json:"code,omitempty" openapi:"required"`
	Description   string           `json:"description,omitempty"`
	Repository    string           `json:"repository,omitempty"`
	DefaultBranch string           `json:"default_branch,omitempty"`
	Settings      *ProjectSettings `json:"settings,omitempty"`
}

type UpdateProjectRequest struct {
	Name          *string          `json:"name,omitempty"`
	Code          *string          `json:"code,omitempty"`
	Description   *string          `json:"description,omitempty"`
	Repository    *string          `json:"repository,omitempty"`
	DefaultBranch *string          `json:"default_branch,omitempty"`
	Settings      *ProjectSettings `json:"settings,omitempty"`
}

type CreateSubProjectRequest struct {
	Name        string `json:"name" openapi:"required"`
	Slug        string `json:"slug" openapi:"required"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path,omitempty"`
}

// UpdateSubProjectRequest has no slug: a sub-project keeps the slug it was
// created with, as a project does.
type UpdateSubProjectRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Path        *string `json:"path,omitempty"`
}

// ProjectWithKey is returned only on creation to expose the plaintext API key.
type ProjectWithKey struct {
	Project
	APIKey string `json:"api_key"`
	// KeyID is the id of that key, which is what revokes it.
	KeyID uuid.UUID `json:"key_id"`
}
