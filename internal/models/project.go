package models

import (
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
	KeyPrefix     string           `json:"-"`
	KeyHash       string           `json:"-"`
	Settings      *ProjectSettings `json:"settings,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
}

type ProjectSettings struct {
	Labels        []string       `json:"labels,omitempty"`
	DefaultBranch string         `json:"default_branch,omitempty"`
	AgentDefaults *AgentDefaults `json:"agent_defaults,omitempty"`
}

type AgentDefaults struct {
	Provider       string `json:"provider,omitempty"`
	MaxAttempts    int    `json:"max_attempts,omitempty"`
	TimeoutMinutes int    `json:"timeout_minutes,omitempty"`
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

// CreateProjectRequest is the input for creating a project.
type CreateProjectRequest struct {
	Name          string           `json:"name"`
	Slug          string           `json:"slug"`
	Code          string           `json:"code,omitempty"`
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
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path,omitempty"`
}

type UpdateSubProjectRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Path        *string `json:"path,omitempty"`
}

// ProjectWithKey is returned only on creation to expose the plaintext API key.
type ProjectWithKey struct {
	Project
	APIKey string `json:"api_key"`
}
