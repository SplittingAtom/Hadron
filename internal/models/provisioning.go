package models

import (
	"time"

	"github.com/google/uuid"
)

// MaxProvisioningKeyLife is how long a provisioning key works at most.
const MaxProvisioningKeyLife = 365 * 24 * time.Hour

// What every key's secret starts with, by kind. Both are as long.
const (
	ProjectKeyPrefix      = "hdn_proj_"
	ProvisioningKeyPrefix = "hdn_prov_"
)

// ProvisioningKey is a credential that creates projects, each with its first
// key, and revokes the keys it made. It belongs to no project and does nothing
// else. Like an APIKey, its secret is kept only as a hash.
type ProvisioningKey struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	KeyPrefix string    `json:"key_prefix"`
	KeyHash   string    `json:"-"`
	// CreatedBy is nil when the person is no longer known.
	CreatedBy     *uuid.UUID `json:"created_by,omitempty" doc:"The Hadron Admin who made it."`
	CreatedByName string     `json:"created_by_name,omitempty"`
	ExpiresAt     time.Time  `json:"expires_at"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

// ProvisioningKeyWithSecret is returned only when the key is created.
type ProvisioningKeyWithSecret struct {
	ProvisioningKey
	Secret string `json:"provisioning_key" doc:"The secret. It is shown this once."`
}

// CreateProvisioningKeyRequest is the input for making a provisioning key.
type CreateProvisioningKeyRequest struct {
	Name      string     `json:"name" max:"100" openapi:"required"`
	ExpiresAt *time.Time `json:"expires_at" openapi:"required" doc:"When it stops working: in the future, and 365 days from now at most."`
}

// Expired reports whether the key's expiry has passed at the given moment.
func (k *ProvisioningKey) Expired(now time.Time) bool {
	return !k.ExpiresAt.After(now)
}
