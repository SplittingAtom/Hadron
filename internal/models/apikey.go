package models

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

// KeyLimits caps how many keys there may be.
type KeyLimits struct {
	Personal int // of one person in one project
	Project  int // of one project, beside personal ones
}

// DefaultKeyLimits are the limits of a server that sets none.
var DefaultKeyLimits = KeyLimits{Personal: 10, Project: 50}

// How long a personal key works.
const (
	PersonalKeyLife    = 90 * 24 * time.Hour // when nobody says
	MaxPersonalKeyLife = 365 * 24 * time.Hour
)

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
	ToolSetReader      ToolSet = "reader"      // look, and change nothing
	ToolSetCore        ToolSet = "core"        // and work a task
	ToolSetPlanner     ToolSet = "planner"     // and file and shape work
	ToolSetCoordinator ToolSet = "coordinator" // and run a lane
)

// ToolSets lists every tool set, the smallest first.
var ToolSets = []ToolSet{ToolSetReader, ToolSetCore, ToolSetPlanner, ToolSetCoordinator}

func (ToolSet) EnumName() string     { return "tool set" }
func (ToolSet) EnumValues() []string { return enumStrings(ToolSets) }

// Has reports whether a key with this set sees a tool that belongs to the set
// of.
func (s ToolSet) Has(of ToolSet) bool {
	return slices.Index(ToolSets, of) <= slices.Index(ToolSets, s)
}

// KeyAccess is the most a key may do. There is none for a Project Admin's
// rights: agents hold keys, and those rights are for people.
type KeyAccess string

const (
	AccessViewer      KeyAccess = "viewer"
	AccessContributor KeyAccess = "contributor"
)

func (KeyAccess) EnumName() string { return "access" }
func (KeyAccess) EnumValues() []string {
	return []string{string(AccessViewer), string(AccessContributor)}
}

// Role is the role in a project that the access amounts to.
func (a KeyAccess) Role() ProjectRole { return ProjectRole(a) }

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
	PeopleDecide bool `json:"-"`
	// Rights is what the key may do now: Access, and for a personal key no more
	// than its owner. It is set when the key authenticates.
	Rights    ProjectRole `json:"-"`
	ID        uuid.UUID   `json:"id"`
	ProjectID uuid.UUID   `json:"project_id"`
	Name      string      `json:"name"`
	KeyPrefix string      `json:"key_prefix"`
	KeyHash   string      `json:"-"`
	Role      string      `json:"role"`
	// OwnerID is nil for a key of the project.
	OwnerID   *uuid.UUID `json:"owner_id,omitempty" doc:"Whose personal key it is. Absent for a key of the project."`
	OwnerName string     `json:"owner_name,omitempty"`
	// ProvisionedBy is the provisioning key that makes the key, for Create.
	ProvisionedBy *uuid.UUID `json:"-"`
	Access        KeyAccess  `json:"access" doc:"The most the key may do: viewer (read) or contributor. A personal key never does more than its owner may."`
	AgentID       *string    `json:"agent_id,omitempty"`
	ToolSet       ToolSet    `json:"tool_set" doc:"The MCP tools the key sees: reader (read only), core (work a task), planner (and file and shape work) or coordinator (and run a lane)."`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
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
	Name      string     `json:"name" max:"100" openapi:"required"`
	Role      string     `json:"role,omitempty"`
	Personal  bool       `json:"personal,omitempty" doc:"A key of your own. Only somebody signed in to the web UI can make one."`
	Access    KeyAccess  `json:"access,omitempty" doc:"viewer or contributor, which is the default; for a personal key of a Viewer the default is viewer."`
	AgentID   string     `json:"agent_id,omitempty" max:"100"`
	ToolSet   ToolSet    `json:"tool_set,omitempty" doc:"The MCP tools the key sees. core when left out, and reader for a viewer key, which takes no other."`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// UpdateAPIKeyRequest changes a key. Its secret, role, label and expiry stay.
type UpdateAPIKeyRequest struct {
	ToolSet ToolSet `json:"tool_set" openapi:"required"`
}

// Personal reports whether the key is a person's and not the project's.
func (k *APIKey) Personal() bool { return k.OwnerID != nil }

// Held reports whether the key is held to its Rights, as a person is to their
// role. A key of the project that may contribute is not until the server
// requires sign-in: it does then what keys did before people had roles.
func (k *APIKey) Held() bool { return k.PeopleDecide || k.Personal() || k.Access == AccessViewer }

// ReadsOnly reports whether the key may change nothing now: it is read-only, or
// its owner is a Viewer at the moment.
func (k *APIKey) ReadsOnly() bool {
	return k.Held() && k.Rights.Rank() < RoleContributor.Rank()
}

// Tools is the tool set the key sees now. One that may only read sees the
// tools that read, whatever set it was given.
func (k *APIKey) Tools() ToolSet {
	if k.ReadsOnly() {
		return ToolSetReader
	}
	return k.ToolSet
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
