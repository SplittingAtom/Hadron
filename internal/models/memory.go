package models

import (
	"time"

	"github.com/google/uuid"
)

// ProjectMemory is a durable insight, decision, or convention recorded for a
// project so agents can carry it between sessions.
type ProjectMemory struct {
	ID        uuid.UUID `json:"id"`
	ProjectID uuid.UUID `json:"project_id"`
	Body      string    `json:"body"`
	Author    string    `json:"author,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type CreateMemoryRequest struct {
	Body   string `json:"body" openapi:"required"`
	Author string `json:"author,omitempty"`
}
