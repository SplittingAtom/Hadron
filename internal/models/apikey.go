package models

import (
	"time"

	"github.com/google/uuid"
)

// MaxAPIKeysPerProject caps how many named keys a single project may hold.
const MaxAPIKeysPerProject = 10

// APIKey is one named credential for a project. The plaintext secret is never
// stored — only a bcrypt hash and the lookup prefix. KeyPrefix is safe to show
// so users can tell keys apart in the UI.
type APIKey struct {
	ID         uuid.UUID  `json:"id"`
	ProjectID  uuid.UUID  `json:"project_id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix"`
	KeyHash    string     `json:"-"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// APIKeyWithSecret is returned only when a key is created or rotated, exposing
// the plaintext secret exactly once.
type APIKeyWithSecret struct {
	APIKey
	Secret string `json:"api_key"`
}

// CreateAPIKeyRequest is the input for minting a new named key.
type CreateAPIKeyRequest struct {
	Name string `json:"name"`
}
