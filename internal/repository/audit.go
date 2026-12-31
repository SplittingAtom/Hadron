package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// AuditRepo writes, reads and prunes the audit log. It has no way to change an
// entry.
type AuditRepo struct {
	pool db
}

func NewAuditRepo(pool *pgxpool.Pool) *AuditRepo {
	return &AuditRepo{pool: db{pool}}
}

// Add writes an entry, without any API key that is in its texts.
func (r *AuditRepo) Add(ctx context.Context, e *models.AuditEntry) error {
	if e.Detail == nil {
		e.Detail = map[string]any{}
	}
	detail, err := json.Marshal(e.Detail)
	if err != nil {
		return err
	}
	return r.pool.QueryRow(ctx,
		`INSERT INTO audit_log (action, user_id, actor, project_id, project_slug, detail) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, at`,
		e.Action, e.UserID, models.WithoutKeys(e.Actor), e.ProjectID, e.ProjectSlug, models.WithoutKeys(string(detail)),
	).Scan(&e.ID, &e.At)
}

// auditWhere is the condition of a filter, and its arguments.
func auditWhere(f models.AuditFilter) (string, []any) {
	where, args := []string{"TRUE"}, []any{}
	add := func(condition string, value any) {
		args = append(args, value)
		where = append(where, strings.ReplaceAll(condition, "?", fmt.Sprintf("$%d", len(args))))
	}
	if f.ProjectID != nil {
		add("project_id = ?", *f.ProjectID)
	}
	if id, err := uuid.Parse(f.Project); err == nil {
		add("project_id = ?", id)
	} else if f.Project != "" {
		add("project_slug = LOWER(?)", f.Project)
	}
	if id, err := uuid.Parse(f.Person); err == nil {
		add("user_id = ?", id)
	} else if f.Person != "" {
		add("STRPOS(LOWER(actor), LOWER(?)) > 0", f.Person)
	}
	if f.Action != "" {
		add("action = ?", f.Action)
	}
	if f.After != nil {
		add("at >= ?", *f.After)
	}
	if f.Before != nil {
		add("at < ?", *f.Before)
	}
	return strings.Join(where, " AND "), args
}

// List returns a page of the entries a filter selects, the newest first, and
// how many there are in all.
func (r *AuditRepo) List(ctx context.Context, f models.AuditFilter, page models.PaginationParams) ([]models.AuditEntry, int, error) {
	where, args := auditWhere(f)
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	entries, err := r.read(ctx, where, args, page.PerPage, (page.Page-1)*page.PerPage)
	return entries, total, err
}

// Older returns the newest entries a filter selects that are older than the
// entry with the id before, or the newest of all when before is 0.
func (r *AuditRepo) Older(ctx context.Context, f models.AuditFilter, before int64, limit int) ([]models.AuditEntry, error) {
	where, args := auditWhere(f)
	if before != 0 {
		args = append(args, before)
		where += fmt.Sprintf(" AND id < $%d", len(args))
	}
	return r.read(ctx, where, args, limit, 0)
}

func (r *AuditRepo) read(ctx context.Context, where string, args []any, limit, offset int) ([]models.AuditEntry, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, at, action, user_id, actor, project_id, project_slug, detail FROM audit_log WHERE `+where+
			fmt.Sprintf(` ORDER BY id DESC LIMIT %d OFFSET %d`, limit, offset), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.AuditEntry, error) {
		var e models.AuditEntry
		err := row.Scan(&e.ID, &e.At, &e.Action, &e.UserID, &e.Actor, &e.ProjectID, &e.ProjectSlug, &e.Detail)
		return e, err
	})
}

// OlderThan returns the moment that many days ago, by the database's clock,
// which is the one entries are dated by, and how many entries are from before.
func (r *AuditRepo) OlderThan(ctx context.Context, days int) (cutoff time.Time, entries int64, err error) {
	err = r.pool.QueryRow(ctx,
		`SELECT c.cutoff, (SELECT COUNT(*) FROM audit_log WHERE at < c.cutoff) FROM (SELECT NOW() - make_interval(days => $1) AS cutoff) c`, days).
		Scan(&cutoff, &entries)
	return cutoff, entries, err
}

// DeleteBefore removes the oldest entries from before a moment, limit at most,
// and returns how many.
func (r *AuditRepo) DeleteBefore(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM audit_log WHERE id IN (SELECT id FROM audit_log WHERE at < $1 ORDER BY at LIMIT $2)`, cutoff, limit)
	return tag.RowsAffected(), err
}
