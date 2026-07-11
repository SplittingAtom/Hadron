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
	ProjectSlug string `json:"project_slug"`
	Body        string `json:"body"`
	Author      string `json:"author,omitempty"`
}
