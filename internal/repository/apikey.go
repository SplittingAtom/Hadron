package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// ErrDuplicateKeyName is returned when a project already has a key with the
// requested name.
var ErrDuplicateKeyName = errors.New("a key with that name already exists")

type APIKeyRepo struct {
	pool db
}

func NewAPIKeyRepo(pool *pgxpool.Pool) *APIKeyRepo {
	return &APIKeyRepo{pool: db{pool}}
}

const apiKeyColumns = `id, project_id, name, key_prefix, key_hash, role, agent_id, expires_at, last_used_at, created_at, tool_set, access, owner_id,
	COALESCE((SELECT COALESCE(NULLIF(u.display_name, ''), u.email) FROM users u WHERE u.id = owner_id), '')`

func scanAPIKey(row pgx.Row) (*models.APIKey, error) {
	k := &models.APIKey{}
	if err := row.Scan(&k.ID, &k.ProjectID, &k.Name, &k.KeyPrefix, &k.KeyHash, &k.Role, &k.AgentID, &k.ExpiresAt, &k.LastUsedAt, &k.CreatedAt, &k.ToolSet, &k.Access, &k.OwnerID, &k.OwnerName); err != nil {
		return nil, err
	}
	return k, nil
}

// isUniqueViolation reports whether err is a Postgres unique-constraint error
// for the given constraint name.
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505" && pgErr.ConstraintName == constraint
	}
	return false
}

// Create stores a new key. An empty role is stored as agent, and an empty
// tool set as core, and an
// empty access as contributor.
func (r *APIKeyRepo) Create(ctx context.Context, projectID uuid.UUID, k *models.APIKey) error {
	if k.Role == "" {
		k.Role = models.KeyRoleAgent
	}
	if k.ToolSet == "" {
		k.ToolSet = models.ToolSetCore
	}
	if k.Access == "" {
		k.Access = models.AccessContributor
	}
	stored, err := scanAPIKey(r.pool.QueryRow(ctx,
		`INSERT INTO project_api_keys (project_id, name, key_prefix, key_hash, role, agent_id, expires_at, tool_set, access, owner_id, provisioned_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		 RETURNING `+apiKeyColumns,
		projectID, k.Name, k.KeyPrefix, k.KeyHash, k.Role, k.AgentID, k.ExpiresAt, k.ToolSet, k.Access, k.OwnerID, k.ProvisionedBy))
	if isUniqueViolation(err, "project_api_keys_project_id_name_key") || isUniqueViolation(err, "project_api_keys_owner_name_key") {
		return ErrDuplicateKeyName
	}
	if err == nil {
		*k = *stored
	}
	return err
}

func (r *APIKeyRepo) List(ctx context.Context, projectID uuid.UUID) ([]models.APIKey, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+apiKeyColumns+` FROM project_api_keys WHERE project_id = $1 ORDER BY created_at ASC`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []models.APIKey
	for rows.Next() {
		k, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, *k)
	}
	return keys, rows.Err()
}

// Count returns how many keys a person has in a project, or with no owner how
// many the project has of its own.
func (r *APIKeyRepo) Count(ctx context.Context, projectID uuid.UUID, ownerID *uuid.UUID) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM project_api_keys WHERE project_id = $1 AND owner_id IS NOT DISTINCT FROM $2`, projectID, ownerID,
	).Scan(&n)
	return n, err
}

// GetByPrefix looks up a key by its lookup prefix (used during authentication).
func (r *APIKeyRepo) GetByPrefix(ctx context.Context, prefix string) (*models.APIKey, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+apiKeyColumns+` FROM project_api_keys WHERE key_prefix = $1`, prefix,
	)
	return scanAPIKey(row)
}

// GetByID returns one of a project's keys. A key of another project is not
// found.
func (r *APIKeyRepo) GetByID(ctx context.Context, projectID, keyID uuid.UUID) (*models.APIKey, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT `+apiKeyColumns+` FROM project_api_keys WHERE id = $1 AND project_id = $2`, keyID, projectID,
	)
	return scanAPIKey(row)
}

// UpdateSecret rotates a key's secret in place, keeping its id, name, role,
// agent label, tool set and expiry.
func (r *APIKeyRepo) UpdateSecret(ctx context.Context, projectID, keyID uuid.UUID, prefix, hash string) (*models.APIKey, error) {
	row := r.pool.QueryRow(ctx,
		`UPDATE project_api_keys SET key_prefix = $1, key_hash = $2, last_used_at = NULL
		 WHERE id = $3 AND project_id = $4
		 RETURNING `+apiKeyColumns,
		prefix, hash, keyID, projectID,
	)
	return scanAPIKey(row)
}

// UpdateToolSet changes the MCP tools a key sees.
func (r *APIKeyRepo) UpdateToolSet(ctx context.Context, projectID, keyID uuid.UUID, set models.ToolSet) (*models.APIKey, error) {
	return scanAPIKey(r.pool.QueryRow(ctx,
		`UPDATE project_api_keys SET tool_set = $1 WHERE id = $2 AND project_id = $3 RETURNING `+apiKeyColumns, set, keyID, projectID))
}

// TouchLastUsed records that a key was just used to authenticate, once a minute
// at most. Best-effort: callers may ignore the error.
func (r *APIKeyRepo) TouchLastUsed(ctx context.Context, keyID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE project_api_keys SET last_used_at = NOW()
		 WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '1 minute')`, keyID,
	)
	return err
}

func (r *APIKeyRepo) Delete(ctx context.Context, projectID, keyID uuid.UUID) error {
	ct, err := r.pool.Exec(ctx,
		`DELETE FROM project_api_keys WHERE id = $1 AND project_id = $2`, keyID, projectID,
	)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
