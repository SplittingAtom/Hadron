package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

type SubProjectRepo struct {
	pool *pgxpool.Pool
}

func NewSubProjectRepo(pool *pgxpool.Pool) *SubProjectRepo {
	return &SubProjectRepo{pool: pool}
}

func (r *SubProjectRepo) Create(ctx context.Context, projectID uuid.UUID, sp *models.SubProject) error {
	sp.ProjectID = projectID
	return r.pool.QueryRow(ctx,
		`INSERT INTO sub_projects (project_id, name, slug, description, path)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, created_at, updated_at`,
		projectID, sp.Name, sp.Slug, sp.Description, sp.Path,
	).Scan(&sp.ID, &sp.CreatedAt, &sp.UpdatedAt)
}

func (r *SubProjectRepo) GetBySlug(ctx context.Context, projectID uuid.UUID, slug string) (*models.SubProject, error) {
	sp := &models.SubProject{}
	err := r.pool.QueryRow(ctx,
		`SELECT id, project_id, name, slug, description, path, created_at, updated_at
		 FROM sub_projects WHERE project_id = $1 AND slug = $2`, projectID, slug,
	).Scan(&sp.ID, &sp.ProjectID, &sp.Name, &sp.Slug, &sp.Description, &sp.Path, &sp.CreatedAt, &sp.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return sp, nil
}

func (r *SubProjectRepo) List(ctx context.Context, projectID uuid.UUID, params models.PaginationParams) ([]models.SubProject, int, error) {
	var total int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM sub_projects WHERE project_id = $1`, projectID).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx,
		`SELECT id, project_id, name, slug, description, path, created_at, updated_at
		 FROM sub_projects WHERE project_id = $1 ORDER BY name ASC LIMIT $2 OFFSET $3`,
		projectID, params.PerPage, params.Offset(),
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var subs []models.SubProject
	for rows.Next() {
		var sp models.SubProject
		if err := rows.Scan(&sp.ID, &sp.ProjectID, &sp.Name, &sp.Slug, &sp.Description, &sp.Path, &sp.CreatedAt, &sp.UpdatedAt); err != nil {
			return nil, 0, err
		}
		subs = append(subs, sp)
	}

	return subs, total, nil
}

func (r *SubProjectRepo) Update(ctx context.Context, projectID uuid.UUID, slug string, req models.UpdateSubProjectRequest) (*models.SubProject, error) {
	sp, err := r.GetBySlug(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}

	if req.Name != nil {
		sp.Name = *req.Name
	}
	if req.Description != nil {
		sp.Description = *req.Description
	}
	if req.Path != nil {
		sp.Path = *req.Path
	}

	err = r.pool.QueryRow(ctx,
		`UPDATE sub_projects SET name=$1, description=$2, path=$3
		 WHERE project_id=$4 AND slug=$5 RETURNING updated_at`,
		sp.Name, sp.Description, sp.Path, projectID, slug,
	).Scan(&sp.UpdatedAt)

	return sp, err
}

func (r *SubProjectRepo) Delete(ctx context.Context, projectID uuid.UUID, slug string) error {
	ct, err := r.pool.Exec(ctx, `DELETE FROM sub_projects WHERE project_id = $1 AND slug = $2`, projectID, slug)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
