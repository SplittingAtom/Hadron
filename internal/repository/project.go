package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// DuplicateProjectError is returned when another project already has the
// slug or the code a project was given. Field is "slug" or "code".
type DuplicateProjectError struct {
	Field string
	Value string
}

func (e *DuplicateProjectError) Error() string {
	return fmt.Sprintf("%s %q is already used by another project", e.Field, e.Value)
}

// duplicateProject turns a unique violation on a project's slug or code into
// a DuplicateProjectError, so the database's own text never reaches a caller.
// Any other error is returned as it is.
func duplicateProject(err error, slug, code string) error {
	switch {
	case isUniqueViolation(err, "projects_slug_key"):
		return &DuplicateProjectError{Field: "slug", Value: slug}
	case isUniqueViolation(err, "projects_code_key"):
		return &DuplicateProjectError{Field: "code", Value: code}
	}
	return err
}

type ProjectRepo struct {
	pool db
}

func NewProjectRepo(pool *pgxpool.Pool) *ProjectRepo {
	return &ProjectRepo{pool: db{pool}}
}

func (r *ProjectRepo) Create(ctx context.Context, p *models.Project) error {
	settingsJSON, err := json.Marshal(p.Settings)
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}

	var code *string
	if p.Code != "" {
		code = &p.Code
	}

	err = r.pool.QueryRow(ctx,
		`INSERT INTO projects (name, slug, code, description, repository, default_branch, settings)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING id, created_at, updated_at`,
		p.Name, p.Slug, code, p.Description, p.Repository, p.DefaultBranch, settingsJSON,
	).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)
	return duplicateProject(err, p.Slug, p.Code)
}

// HasTickets reports whether the project has any ticket, deleted ones
// included: a deleted ticket keeps its display id.
func (r *ProjectRepo) HasTickets(ctx context.Context, projectID uuid.UUID) (bool, error) {
	var has bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM tickets WHERE project_id = $1)`, projectID,
	).Scan(&has)
	return has, err
}

func scanProject(row pgx.Row) (*models.Project, error) {
	p := &models.Project{}
	var settingsJSON []byte
	var code *string

	err := row.Scan(&p.ID, &p.Name, &p.Slug, &code, &p.Description, &p.Repository, &p.DefaultBranch,
		&p.TicketSeq, &settingsJSON, &p.CreatedAt, &p.UpdatedAt, &p.ArchivedAt)
	if err != nil {
		return nil, err
	}

	if code != nil {
		p.Code = *code
	}
	if len(settingsJSON) > 0 {
		if p.Settings, err = models.ParseStoredProjectSettings(settingsJSON); err != nil {
			return nil, err
		}
	}

	return p, nil
}

const projectAllColumns = `id, name, slug, code, description, repository, default_branch, ticket_seq, settings, created_at, updated_at, archived_at`

func (r *ProjectRepo) GetBySlug(ctx context.Context, slug string) (*models.Project, error) {
	row := r.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT %s FROM projects WHERE slug = $1`, projectAllColumns), slug,
	)
	return scanProject(row)
}

func (r *ProjectRepo) GetByID(ctx context.Context, id uuid.UUID) (*models.Project, error) {
	row := r.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT %s FROM projects WHERE id = $1`, projectAllColumns), id,
	)
	return scanProject(row)
}

// List returns a page of the projects, newest first, and how many there are:
// those in use, or the archived ones when only says so.
func (r *ProjectRepo) List(ctx context.Context, params models.PaginationParams, only ProjectFilter) ([]models.Project, int, error) {
	var total int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM projects WHERE (NOT $1 OR slug = ANY($2)) AND (archived_at IS NOT NULL) = $3`, only.On, only.slugs(), only.Archived).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx,
		`SELECT id, name, slug, code, description, repository, default_branch, settings, created_at, updated_at, archived_at
		 FROM projects WHERE (NOT $3 OR slug = ANY($4)) AND (archived_at IS NOT NULL) = $5 ORDER BY created_at DESC LIMIT $1 OFFSET $2`,
		params.PerPage, params.Offset(), only.On, only.slugs(), only.Archived,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var projects []models.Project
	for rows.Next() {
		var p models.Project
		var settingsJSON []byte
		var code *string
		if err := rows.Scan(&p.ID, &p.Name, &p.Slug, &code, &p.Description, &p.Repository, &p.DefaultBranch, &settingsJSON, &p.CreatedAt, &p.UpdatedAt, &p.ArchivedAt); err != nil {
			return nil, 0, err
		}
		if code != nil {
			p.Code = *code
		}
		if len(settingsJSON) > 0 {
			// A project whose settings cannot be read is still listed.
			p.Settings, _ = models.ParseStoredProjectSettings(settingsJSON)
		}
		projects = append(projects, p)
	}

	return projects, total, rows.Err()
}

// Update changes the fields the request names. Settings are merged into the
// stored ones (models.MergeStoredProjectSettings): a setting the request
// leaves out is kept. The row is locked while it is read and written, so two
// updates at once do not undo each other.
func (r *ProjectRepo) Update(ctx context.Context, slug string, req models.UpdateProjectRequest) (*models.Project, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	p, err := scanProject(tx.QueryRow(ctx,
		fmt.Sprintf(`SELECT %s FROM projects WHERE slug = $1 FOR UPDATE`, projectAllColumns), slug))
	if err != nil {
		return nil, err
	}
	var stored []byte
	if err := tx.QueryRow(ctx, `SELECT settings FROM projects WHERE id = $1`, p.ID).Scan(&stored); err != nil {
		return nil, err
	}

	if req.Name != nil {
		p.Name = *req.Name
	}
	if req.Code != nil {
		p.Code = *req.Code
	}
	if req.Description != nil {
		p.Description = *req.Description
	}
	if req.Repository != nil {
		p.Repository = *req.Repository
	}
	if req.DefaultBranch != nil {
		p.DefaultBranch = *req.DefaultBranch
	}
	settingsJSON := stored
	if req.Settings != nil {
		if settingsJSON, err = models.MergeStoredProjectSettings(stored, req.Settings); err != nil {
			return nil, fmt.Errorf("merge settings: %w", err)
		}
		if p.Settings, err = models.ParseStoredProjectSettings(settingsJSON); err != nil {
			return nil, err
		}
	}

	var code *string
	if p.Code != "" {
		code = &p.Code
	}

	err = tx.QueryRow(ctx,
		`UPDATE projects SET name=$1, code=$2, description=$3, repository=$4, default_branch=$5, settings=$6
		 WHERE id=$7 RETURNING updated_at`,
		p.Name, code, p.Description, p.Repository, p.DefaultBranch, settingsJSON, p.ID,
	).Scan(&p.UpdatedAt)
	if err != nil {
		return nil, duplicateProject(err, slug, p.Code)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return p, nil
}

func (r *ProjectRepo) Delete(ctx context.Context, slug string) error {
	ct, err := r.pool.Exec(ctx, `DELETE FROM projects WHERE slug = $1`, slug)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// SetArchived archives a project or restores it.
func (r *ProjectRepo) SetArchived(ctx context.Context, id uuid.UUID, archived bool) (*models.Project, error) {
	return scanProject(r.pool.QueryRow(ctx,
		`UPDATE projects SET archived_at = CASE WHEN $2 THEN COALESCE(archived_at, NOW()) END WHERE id = $1 RETURNING `+projectAllColumns, id, archived))
}

// DeleteArchived deletes a project if it is archived, and says whether it did.
func (r *ProjectRepo) DeleteArchived(ctx context.Context, id uuid.UUID) (bool, error) {
	ct, err := r.pool.Exec(ctx, `DELETE FROM projects WHERE id = $1 AND archived_at IS NOT NULL`, id)
	return ct.RowsAffected() == 1, err
}
