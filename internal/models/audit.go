package models

import (
	"regexp"
	"time"

	"github.com/google/uuid"
)

// AuditActions lists every action, in the order a message shows them.
var AuditActions = []AuditAction{
	AuditSignIn, AuditSignInRefused, AuditSignOut, AuditSessionEnded, AuditAdminRecovered, AuditAdminVisit,
	AuditGateDecided, AuditTicketReopened, AuditNoteErased, AuditSettings,
	AuditProjectCreated, AuditProjectArchived, AuditProjectRestored, AuditProjectDeleted,
	AuditMemberAdded, AuditMemberChanged, AuditMemberRemoved,
	AuditKeyCreated, AuditKeyChanged, AuditKeyRotated, AuditKeyRevoked,
	AuditProvisioningKeyCreated, AuditProvisioningKeyRevoked,
}

func (AuditAction) EnumName() string     { return "audit action" }
func (AuditAction) EnumValues() []string { return enumStrings(AuditActions) }

// AuditFilter selects audit entries. What is left empty selects all.
type AuditFilter struct {
	// ProjectID is the one project whose entries may be read. A slug would not
	// do: a new project can have the slug of a deleted one.
	ProjectID *uuid.UUID
	// Project is a project's id, or the slug it had when the entry was written.
	Project string
	// Person is the user id of who did it, or a part of their name.
	Person string
	Action AuditAction
	// After is the first moment, and Before the first one no more.
	After, Before *time.Time
}

var keySecret = regexp.MustCompile(`(` + ProjectKeyPrefix + `|` + ProvisioningKeyPrefix + `)[A-Za-z0-9_-]+`)

// WithoutKeys takes any API key out of a text. The audit log holds names that
// people chose, and somebody may have pasted a key into one.
func WithoutKeys(text string) string { return keySecret.ReplaceAllString(text, "$1(removed)") }
