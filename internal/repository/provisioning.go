package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// ProvisioningKeyRepo stores provisioning keys, and finds the keys they made.
type ProvisioningKeyRepo struct {
	pool db
}

func NewProvisioningKeyRepo(pool *pgxpool.Pool) *ProvisioningKeyRepo {
	return &ProvisioningKeyRepo{pool: db{pool}}
}

const provisioningKeyColumns = `id, name, key_prefix, key_hash, created_by,
	COALESCE((SELECT COALESCE(NULLIF(u.display_name, ''), u.email) FROM users u WHERE u.id = created_by), ''),
	expires_at, last_used_at, created_at`

func scanProvisioningKey(row pgx.Row) (*models.ProvisioningKey, error) {
	k := &models.ProvisioningKey{}
	if err := row.Scan(&k.ID, &k.Name, &k.KeyPrefix, &k.KeyHash, &k.CreatedBy, &k.CreatedByName, &k.ExpiresAt, &k.LastUsedAt, &k.CreatedAt); err != nil {
		return nil, err
	}
	return k, nil
}

func (r *ProvisioningKeyRepo) Create(ctx context.Context, k *models.ProvisioningKey) (*models.ProvisioningKey, error) {
	stored, err := scanProvisioningKey(r.pool.QueryRow(ctx,
		`INSERT INTO provisioning_keys (name, key_prefix, key_hash, created_by, expires_at)
		 VALUES ($1, $2, $3, $4, $5) RETURNING `+provisioningKeyColumns,
		k.Name, k.KeyPrefix, k.KeyHash, k.CreatedBy, k.ExpiresAt))
	if isUniqueViolation(err, "provisioning_keys_name_key") {
		return nil, ErrDuplicateKeyName
	}
	return stored, err
}

func (r *ProvisioningKeyRepo) List(ctx context.Context) ([]models.ProvisioningKey, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+provisioningKeyColumns+` FROM provisioning_keys ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.ProvisioningKey, error) {
		k, err := scanProvisioningKey(row)
		if err != nil {
			return models.ProvisioningKey{}, err
		}
		return *k, nil
	})
}

// GetByPrefix looks up a key by its lookup prefix, to authenticate it.
func (r *ProvisioningKeyRepo) GetByPrefix(ctx context.Context, prefix string) (*models.ProvisioningKey, error) {
	return scanProvisioningKey(r.pool.QueryRow(ctx,
		`SELECT `+provisioningKeyColumns+` FROM provisioning_keys WHERE key_prefix = $1`, prefix))
}

// TouchLastUsed records that a key was just used, once a minute at most.
func (r *ProvisioningKeyRepo) TouchLastUsed(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE provisioning_keys SET last_used_at = NOW()
		 WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '1 minute')`, id)
	return err
}

// Delete revokes a key and returns what it was.
func (r *ProvisioningKeyRepo) Delete(ctx context.Context, id uuid.UUID) (*models.ProvisioningKey, error) {
	return scanProvisioningKey(r.pool.QueryRow(ctx,
		`DELETE FROM provisioning_keys WHERE id = $1 RETURNING `+provisioningKeyColumns, id))
}

// DeleteMade revokes a project's key if this provisioning key made it, and
// returns what it was. Any other key is not found.
func (r *ProvisioningKeyRepo) DeleteMade(ctx context.Context, madeBy, keyID uuid.UUID) (*models.APIKey, error) {
	return scanAPIKey(r.pool.QueryRow(ctx,
		`DELETE FROM project_api_keys WHERE id = $1 AND provisioned_by = $2 RETURNING `+apiKeyColumns, keyID, madeBy))
}
