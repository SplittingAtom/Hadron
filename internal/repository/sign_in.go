package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// SignInRepo stores people, their sessions and sign-ins under way. Values that
// open something reach it hashed or encrypted.
type SignInRepo struct {
	pool db
}

func NewSignInRepo(pool *pgxpool.Pool) *SignInRepo {
	return &SignInRepo{pool: db{pool}}
}

// StartSignIn stores a sign-in under way and forgets those older than maxAge.
func (r *SignInRepo) StartSignIn(ctx context.Context, stateHash []byte, req models.SignInRequest, maxAge time.Duration) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM sign_in_requests WHERE created_at < NOW() - $1::interval`, maxAge); err != nil {
		return err
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO sign_in_requests (state_hash, verifier, return_to) VALUES ($1, $2, $3)`,
		stateHash, req.Verifier, req.ReturnTo)
	return err
}

// TakeSignIn returns the sign-in with this state and removes it, so that it is
// found once. It is nil when there is none, or none younger than maxAge.
func (r *SignInRepo) TakeSignIn(ctx context.Context, stateHash []byte, maxAge time.Duration) (*models.SignInRequest, error) {
	req := &models.SignInRequest{}
	var live bool
	err := r.pool.QueryRow(ctx,
		`DELETE FROM sign_in_requests WHERE state_hash = $1
		 RETURNING verifier, return_to, created_at, created_at >= NOW() - $2::interval`, stateHash, maxAge,
	).Scan(&req.Verifier, &req.ReturnTo, &req.CreatedAt, &live)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !live) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return req, nil
}

// SaveUser stores a person, or brings their name and email up to date.
func (r *SignInRepo) SaveUser(ctx context.Context, u *models.User) error {
	return r.pool.QueryRow(ctx,
		`INSERT INTO users (id, email, display_name) VALUES ($1, $2, $3)
		 ON CONFLICT (id) DO UPDATE SET email = EXCLUDED.email, display_name = EXCLUDED.display_name, last_seen_at = NOW()
		 RETURNING created_at, last_seen_at`, u.ID, u.Email, u.DisplayName,
	).Scan(&u.CreatedAt, &u.LastSeenAt)
}

// CreateSession stores a session under the hash of its cookie's value, and
// removes those of anyone that are past maxAge.
func (r *SignInRepo) CreateSession(ctx context.Context, tokenHash []byte, s *models.Session, maxAge time.Duration) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE created_at < NOW() - $1::interval`, maxAge); err != nil {
		return err
	}
	return r.pool.QueryRow(ctx,
		`INSERT INTO sessions (id, token_hash, user_id, access_token, refresh_token, access_expires_at, group_ids)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING created_at, last_used_at, checked_at`,
		s.ID, tokenHash, s.User.ID, s.AccessToken, s.RefreshToken, s.AccessExpiresAt, s.GroupIDs,
	).Scan(&s.CreatedAt, &s.LastUsedAt, &s.CheckedAt)
}

// Session returns the session with this token hash, or nil. One that is past
// idle or max is not returned. Reading it counts as use, noted once a minute.
func (r *SignInRepo) Session(ctx context.Context, tokenHash []byte, idle, max time.Duration) (*models.Session, error) {
	s := &models.Session{}
	err := r.pool.QueryRow(ctx,
		`SELECT s.id, s.access_token, s.refresh_token, s.access_expires_at, s.group_ids, s.created_at, s.last_used_at, s.checked_at,
		        u.id, u.email, u.display_name, u.created_at, u.last_seen_at,
		        EXISTS (SELECT 1 FROM admin_recoveries a WHERE a.email = LOWER(u.email) AND a.expires_at > NOW())
		   FROM sessions s JOIN users u ON u.id = s.user_id
		  WHERE s.token_hash = $1 AND s.last_used_at >= NOW() - $2::interval AND s.created_at >= NOW() - $3::interval`,
		tokenHash, idle, max,
	).Scan(&s.ID, &s.AccessToken, &s.RefreshToken, &s.AccessExpiresAt, &s.GroupIDs, &s.CreatedAt, &s.LastUsedAt, &s.CheckedAt,
		&s.User.ID, &s.User.Email, &s.User.DisplayName, &s.User.CreatedAt, &s.User.LastSeenAt, &s.Recovered)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_, err = r.pool.Exec(ctx, `UPDATE sessions SET last_used_at = NOW() WHERE id = $1 AND last_used_at < NOW() - INTERVAL '1 minute'`, s.ID)
	return s, err
}

// BeginCheck reports whether the caller is the one to ask Catalyst about the
// session's person: it was last checked more than every ago, and nobody else
// has been asking for less than lease. A refresh token is good once, so two
// servers must not use it at the same time.
func (r *SignInRepo) BeginCheck(ctx context.Context, id uuid.UUID, every, lease time.Duration) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE sessions SET checking_until = NOW() + $3::interval
		  WHERE id = $1 AND checked_at < NOW() - $2::interval AND (checking_until IS NULL OR checking_until < NOW())`, id, every, lease)
	return tag.RowsAffected() == 1, err
}

// SaveTokens stores the tokens a refresh gave.
func (r *SignInRepo) SaveTokens(ctx context.Context, id uuid.UUID, access, refresh []byte, expires time.Time) error {
	_, err := r.pool.Exec(ctx, `UPDATE sessions SET access_token = $2, refresh_token = $3, access_expires_at = $4 WHERE id = $1`,
		id, access, refresh, expires)
	return err
}

// EndCheck stores that Catalyst vouched for the person, with their groups.
func (r *SignInRepo) EndCheck(ctx context.Context, id uuid.UUID, groupIDs []string) error {
	_, err := r.pool.Exec(ctx, `UPDATE sessions SET checked_at = NOW(), checking_until = NULL, group_ids = $2 WHERE id = $1`, id, groupIDs)
	return err
}

// DeleteSession ends a session, and reports whether it was there.
func (r *SignInRepo) DeleteSession(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id)
	return tag.RowsAffected() == 1, err
}

// RecoverAdmin makes whoever has this email a Hadron Admin for a time, and
// returns when it ends.
func (r *SignInRepo) RecoverAdmin(ctx context.Context, email string, d time.Duration) (time.Time, error) {
	var until time.Time
	err := r.pool.QueryRow(ctx,
		`INSERT INTO admin_recoveries (email, expires_at) VALUES (LOWER($1), NOW() + $2::interval)
		 ON CONFLICT (email) DO UPDATE SET expires_at = EXCLUDED.expires_at RETURNING expires_at`, email, d).Scan(&until)
	return until, err
}

// AdminRecovered reports whether whoever has this email is a Hadron Admin
// through RecoverAdmin now.
func (r *SignInRepo) AdminRecovered(ctx context.Context, email string) (bool, error) {
	var yes bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM admin_recoveries WHERE email = LOWER($1) AND expires_at > NOW())`, email).Scan(&yes)
	return yes, err
}

// Standing returns what the directory last said about a person.
func (r *SignInRepo) Standing(ctx context.Context, userID uuid.UUID) (*models.Standing, error) {
	s := &models.Standing{}
	err := r.pool.QueryRow(ctx,
		`SELECT u.active, u.group_ids, u.checked_at, EXISTS (SELECT 1 FROM admin_recoveries a WHERE a.email = LOWER(u.email) AND a.expires_at > NOW())
		   FROM users u WHERE u.id = $1`, userID).Scan(&s.Active, &s.GroupIDs, &s.CheckedAt, &s.Recovered)
	return s, err
}

// BeginStandingCheck reports whether the caller is the one to ask the directory
// again: nobody else has been asking for less than lease.
func (r *SignInRepo) BeginStandingCheck(ctx context.Context, userID uuid.UUID, lease time.Duration) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE users SET checking_until = NOW() + $2::interval WHERE id = $1 AND (checking_until IS NULL OR checking_until < NOW())`, userID, lease)
	return tag.RowsAffected() == 1, err
}

// SaveStanding stores what the directory said about a person.
func (r *SignInRepo) SaveStanding(ctx context.Context, userID uuid.UUID, active bool, groupIDs []string) error {
	_, err := r.pool.Exec(ctx, `UPDATE users SET active = $2, group_ids = $3, checked_at = NOW(), checking_until = NULL WHERE id = $1`, userID, active, groupIDs)
	return err
}

// AuditRepo writes and reads the audit log. It has no way to change an entry.
type AuditRepo struct {
	pool db
}

func NewAuditRepo(pool *pgxpool.Pool) *AuditRepo {
	return &AuditRepo{pool: db{pool}}
}

// Add writes an entry.
func (r *AuditRepo) Add(ctx context.Context, e *models.AuditEntry) error {
	if e.Detail == nil {
		e.Detail = map[string]any{}
	}
	return r.pool.QueryRow(ctx,
		`INSERT INTO audit_log (action, user_id, actor, project_id, project_slug, detail) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, at`,
		e.Action, e.UserID, e.Actor, e.ProjectID, e.ProjectSlug, e.Detail,
	).Scan(&e.ID, &e.At)
}

// ListForUser returns a person's newest entries first.
func (r *AuditRepo) ListForUser(ctx context.Context, userID uuid.UUID, limit int) ([]models.AuditEntry, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, at, action, user_id, actor, project_id, project_slug, detail FROM audit_log WHERE user_id = $1 ORDER BY id DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.AuditEntry, error) {
		var e models.AuditEntry
		err := row.Scan(&e.ID, &e.At, &e.Action, &e.UserID, &e.Actor, &e.ProjectID, &e.ProjectSlug, &e.Detail)
		return e, err
	})
}
