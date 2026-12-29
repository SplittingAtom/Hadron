package models

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

// MaxAPIKeysPerProject caps how many named keys a single project may hold.
const MaxAPIKeysPerProject = 10

// API key roles. An agent key does the day-to-day work. An owner key is the
// one the owner-only actions ask for; the first is created on the server
// with `hadron keys create`.
const (
	KeyRoleAgent = "agent"
	KeyRoleOwner = "owner"
)

// MaxKeyAgentIDLength is the longest agent label a key may carry.
const MaxKeyAgentIDLength = 100

// ToolSet is the set of MCP tools a key sees. Each one holds the tools of the
// one before it. It says nothing about the REST API.
type ToolSet string

const (
	ToolSetCore        ToolSet = "core"        // work a task
	ToolSetPlanner     ToolSet = "planner"     // and file and shape work
	ToolSetCoordinator ToolSet = "coordinator" // and run a lane
)

// ToolSets lists every tool set, the smallest first.
var ToolSets = []ToolSet{ToolSetCore, ToolSetPlanner, ToolSetCoordinator}

func (ToolSet) EnumName() string     { return "tool set" }
func (ToolSet) EnumValues() []string { return enumStrings(ToolSets) }

// Has reports whether a key with this set sees a tool that belongs to the set
// of.
func (s ToolSet) Has(of ToolSet) bool {
	return slices.Index(ToolSets, of) <= slices.Index(ToolSets, s)
}

// APIKey is one named credential for a project. The plaintext secret is never
// stored — only a bcrypt hash and the lookup prefix. KeyPrefix is safe to show
// so users can tell keys apart in the UI.
//
// AgentID is a label naming the agent the key was issued to; it does not
// restrict which agent may use the key. A key with ExpiresAt in the past is
// refused at authentication.
type APIKey struct {
	// PeopleDecide says that this server leaves the owner's actions to people
	// who are signed in, so that no key does them. An owner key then counts as
	// an agent key.
	PeopleDecide bool       `json:"-"`
	ID           uuid.UUID  `json:"id"`
	ProjectID    uuid.UUID  `json:"project_id"`
	Name         string     `json:"name"`
	KeyPrefix    string     `json:"key_prefix"`
	KeyHash      string     `json:"-"`
	Role         string     `json:"role"`
	AgentID      *string    `json:"agent_id,omitempty"`
	ToolSet      ToolSet    `json:"tool_set" doc:"The MCP tools the key sees: core (work a task), planner (and file and shape work) or coordinator (and run a lane)."`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// APIKeyWithSecret is returned only when a key is created or rotated, exposing
// the plaintext secret exactly once.
type APIKeyWithSecret struct {
	APIKey
	Secret string `json:"api_key"`
}

// CreateAPIKeyRequest is the input for minting a new named key.
// Role defaults to agent; owner is accepted only from an owner key.
// AgentID and ExpiresAt are optional.
type CreateAPIKeyRequest struct {
	Name      string     `json:"name" openapi:"required"`
	Role      string     `json:"role,omitempty"`
	AgentID   string     `json:"agent_id,omitempty"`
	ToolSet   ToolSet    `json:"tool_set,omitempty" doc:"The MCP tools the key sees. core when left out."`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// UpdateAPIKeyRequest changes a key. Its secret, role, label and expiry stay.
type UpdateAPIKeyRequest struct {
	ToolSet ToolSet `json:"tool_set" openapi:"required"`
}

// Expired reports whether the key's expiry has passed at the given moment.
func (k *APIKey) Expired(now time.Time) bool {
	return k.ExpiresAt != nil && !k.ExpiresAt.After(now)
}

// Actor names the key in records of who did something (closed_by, for one):
// its agent label when it has one, otherwise its name.
func (k *APIKey) Actor() string {
	if k.AgentID != nil && *k.AgentID != "" {
		return *k.AgentID
	}
	return k.Name
}
