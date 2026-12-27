package models

import (
	"time"

	"github.com/google/uuid"
)

type Suggestion struct {
	ID        uuid.UUID `json:"id"`
	ProjectID uuid.UUID `json:"project_id"`
	Body      string    `json:"body"`
	Author    string    `json:"author,omitempty"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type CreateSuggestionRequest struct {
	ProjectSlug string `json:"project_slug" openapi:"required"`
	Body        string `json:"body" openapi:"required"`
	Author      string `json:"author,omitempty"`
}

// SuggestionWithProject is a suggestion as GET /suggestions lists it, with
// the name and slug of its project.
type SuggestionWithProject struct {
	Suggestion
	ProjectName string `json:"project_name"`
	ProjectSlug string `json:"project_slug"`
}

// UpdateSuggestionStatusRequest is the body of PATCH /suggestions. Status is
// open, accepted or dismissed.
type UpdateSuggestionStatusRequest struct {
	Status SuggestionStatus `json:"status" openapi:"required"`
}
