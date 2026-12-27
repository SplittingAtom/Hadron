package models

import (
	"time"

	"github.com/google/uuid"
)

// MaxAPIKeysPerProject caps how many named keys a single project may hold.
const MaxAPIKeysPerProject = 10

// API key roles. An agent key does the day-to-day work. An owner key is the
// one the owner-only actions will ask for.
const (
	KeyRoleAgent = "agent"
	KeyRoleOwner = "owner"
)

// MaxKeyAgentIDLength is the longest agent label a key may carry.
const MaxKeyAgentIDLength = 100

// APIKey is one named credential for a project. The plaintext secret is never
// stored — only a bcrypt hash and the lookup prefix. KeyPrefix is safe to show
// so users can tell keys apart in the UI.
//
// AgentID is a label naming the agent the key was issued to; it does not
// restrict which agent may use the key. A key with ExpiresAt in the past is
// refused at authentication.
type APIKey struct {
	ID         uuid.UUID  `json:"id"`
	ProjectID  uuid.UUID  `json:"project_id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix"`
	KeyHash    string     `json:"-"`
	Role       string     `json:"role"`
	AgentID    *string    `json:"agent_id,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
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
// Role defaults to agent. AgentID and ExpiresAt are optional.
type CreateAPIKeyRequest struct {
	Name      string     `json:"name"`
	Role      string     `json:"role,omitempty"`
	AgentID   string     `json:"agent_id,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// Expired reports whether the key's expiry has passed at the given moment.
func (k *APIKey) Expired(now time.Time) bool {
	return k.ExpiresAt != nil && !k.ExpiresAt.After(now)
}
