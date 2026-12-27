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
	pool *pgxpool.Pool
}

func NewProjectRepo(pool *pgxpool.Pool) *ProjectRepo {
	return &ProjectRepo{pool: pool}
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
		&p.TicketSeq, &settingsJSON, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}

	if code != nil {
		p.Code = *code
	}
	if len(settingsJSON) > 0 {
		p.Settings = &models.ProjectSettings{}
		if err := json.Unmarshal(settingsJSON, p.Settings); err != nil {
			return nil, fmt.Errorf("unmarshal settings: %w", err)
		}
	}

	return p, nil
}

const projectAllColumns = `id, name, slug, code, description, repository, default_branch, ticket_seq, settings, created_at, updated_at`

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

func (r *ProjectRepo) List(ctx context.Context, params models.PaginationParams) ([]models.Project, int, error) {
	var total int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM projects`).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx,
		`SELECT id, name, slug, code, description, repository, default_branch, settings, created_at, updated_at
		 FROM projects ORDER BY created_at DESC LIMIT $1 OFFSET $2`,
		params.PerPage, params.Offset(),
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
		if err := rows.Scan(&p.ID, &p.Name, &p.Slug, &code, &p.Description, &p.Repository, &p.DefaultBranch, &settingsJSON, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, 0, err
		}
		if code != nil {
			p.Code = *code
		}
		if len(settingsJSON) > 0 {
			p.Settings = &models.ProjectSettings{}
			_ = json.Unmarshal(settingsJSON, p.Settings)
		}
		projects = append(projects, p)
	}

	return projects, total, nil
}

func (r *ProjectRepo) Update(ctx context.Context, slug string, req models.UpdateProjectRequest) (*models.Project, error) {
	p, err := r.GetBySlug(ctx, slug)
	if err != nil {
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
	if req.Settings != nil {
		p.Settings = req.Settings
	}

	settingsJSON, _ := json.Marshal(p.Settings)

	var code *string
	if p.Code != "" {
		code = &p.Code
	}

	err = r.pool.QueryRow(ctx,
		`UPDATE projects SET name=$1, code=$2, description=$3, repository=$4, default_branch=$5, settings=$6
		 WHERE slug=$7 RETURNING updated_at`,
		p.Name, code, p.Description, p.Repository, p.DefaultBranch, settingsJSON, slug,
	).Scan(&p.UpdatedAt)
	if err != nil {
		return nil, duplicateProject(err, slug, p.Code)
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

// NextTicketSeq atomically increments and returns the next ticket sequence number for a project.
func (r *ProjectRepo) NextTicketSeq(ctx context.Context, projectID uuid.UUID) (int, string, error) {
	var seq int
	var code *string
	err := r.pool.QueryRow(ctx,
		`UPDATE projects SET ticket_seq = ticket_seq + 1 WHERE id = $1 RETURNING ticket_seq, code`,
		projectID,
	).Scan(&seq, &code)
	if err != nil {
		return 0, "", err
	}
	c := ""
	if code != nil {
		c = *code
	}
	return seq, c, nil
}
