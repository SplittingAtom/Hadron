package models

import (
	"math"
	"time"

	"github.com/google/uuid"
)

// User is a person who has signed in. ID is Catalyst's id for them.
type User struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	CreatedAt   time.Time `json:"created_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

// Name is what to call the person: their name, or their email without one.
func (u User) Name() string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Email
}

// Session is one signed-in browser. It has no JSON form: nothing of it is
// ever sent to a client.
type Session struct {
	ID   uuid.UUID
	User User
	// AccessToken and RefreshToken are Catalyst's, encrypted.
	AccessToken, RefreshToken []byte
	AccessExpiresAt           time.Time
	// GroupIDs are the Catalyst groups the person was in at CheckedAt.
	GroupIDs   []string
	CreatedAt  time.Time
	LastUsedAt time.Time
	// CheckedAt is when Catalyst last vouched for the person.
	CheckedAt time.Time
	// Recovered says the server's operator made the person a Hadron Admin
	// for the time being.
	Recovered bool
	// SiteRole is worked out from the two above on every request.
	SiteRole SiteRole
}

// Standing is what Catalyst's directory last said about a person.
type Standing struct {
	Active   bool
	GroupIDs []string
	// CheckedAt is when it was asked, nil when it never was.
	CheckedAt *time.Time
	Recovered bool // as in Session
}

// Age is how old the answer is.
func (s *Standing) Age(now time.Time) time.Duration {
	if s.CheckedAt == nil {
		return math.MaxInt64
	}
	return now.Sub(*s.CheckedAt)
}

// SiteRole is what a person is in Hadron as a whole.
type SiteRole string

const (
	SiteAdmin SiteRole = "admin"
	SiteUser  SiteRole = "user"
)

// EnumValues lists the roles for the OpenAPI document.
func (SiteRole) EnumValues() []string { return []string{string(SiteAdmin), string(SiteUser)} }

// SignInRequest is a sign-in that has been started.
type SignInRequest struct {
	Verifier  []byte // encrypted
	ReturnTo  string
	CreatedAt time.Time
}

// AuditAction names what an audit entry records.
type AuditAction string

const (
	AuditSignIn          AuditAction = "sign_in"
	AuditSignInRefused   AuditAction = "sign_in_refused"
	AuditSignOut         AuditAction = "sign_out"
	AuditSessionEnded    AuditAction = "session_ended"
	AuditAdminRecovered  AuditAction = "admin_recovered"
	AuditAdminVisit      AuditAction = "admin_visit"
	AuditGateDecided     AuditAction = "gate_decided"
	AuditTicketReopened  AuditAction = "ticket_reopened"
	AuditNoteErased      AuditAction = "note_erased"
	AuditSettings        AuditAction = "settings_changed"
	AuditProjectCreated  AuditAction = "project_created"
	AuditProjectArchived AuditAction = "project_archived"
	AuditProjectRestored AuditAction = "project_restored"
	AuditProjectDeleted  AuditAction = "project_deleted"
	AuditMemberAdded     AuditAction = "member_added"
	AuditMemberChanged   AuditAction = "member_changed"
	AuditMemberRemoved   AuditAction = "member_removed"
	AuditKeyCreated      AuditAction = "key_created"
	AuditKeyChanged      AuditAction = "key_changed"
	AuditKeyRotated      AuditAction = "key_rotated"
	AuditKeyRevoked      AuditAction = "key_revoked"

	AuditProvisioningKeyCreated AuditAction = "provisioning_key_created"
	AuditProvisioningKeyRevoked AuditAction = "provisioning_key_revoked"
)

// AuditEntry is one thing that was done, by whom. Detail holds ids, names and
// codes, and never a key, a token or a session's value.
type AuditEntry struct {
	ID          int64          `json:"id"`
	At          time.Time      `json:"at"`
	Action      AuditAction    `json:"action"`
	UserID      *uuid.UUID     `json:"user_id,omitempty"`
	Actor       string         `json:"actor" doc:"The name of who did it, as it was then: a person, a provisioning key or the server's operator. Empty for a sign-in that was refused before it was known whose it was."`
	ProjectID   *uuid.UUID     `json:"project_id,omitempty"`
	ProjectSlug string         `json:"project_slug,omitempty" doc:"The project's slug as it was then. The project may be deleted, and its slug another's; project_id is not."`
	Detail      map[string]any `json:"detail"`
}
