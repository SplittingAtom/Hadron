package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

type SuggestionRepo struct {
	pool *pgxpool.Pool
}

func NewSuggestionRepo(pool *pgxpool.Pool) *SuggestionRepo {
	return &SuggestionRepo{pool: pool}
}

func (r *SuggestionRepo) Create(ctx context.Context, s *models.Suggestion) error {
	return r.pool.QueryRow(ctx,
		`INSERT INTO suggestions (project_id, body, author)
		 VALUES ($1, $2, $3)
		 RETURNING id, status, created_at, updated_at`,
		s.ProjectID, s.Body, s.Author,
	).Scan(&s.ID, &s.Status, &s.CreatedAt, &s.UpdatedAt)
}

func (r *SuggestionRepo) List(ctx context.Context, params models.PaginationParams, status string) ([]models.Suggestion, int, error) {
	var total int
	if status != "" {
		if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM suggestions WHERE status = $1`, status).Scan(&total); err != nil {
			return nil, 0, err
		}
	} else {
		if err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM suggestions`).Scan(&total); err != nil {
			return nil, 0, err
		}
	}

	var query string
	var args []any
	if status != "" {
		query = `SELECT s.id, s.project_id, s.body, s.author, s.status, s.created_at, s.updated_at
		 FROM suggestions s
		 WHERE s.status = $1
		 ORDER BY s.created_at DESC
		 LIMIT $2 OFFSET $3`
		args = []any{status, params.PerPage, params.Offset()}
	} else {
		query = `SELECT s.id, s.project_id, s.body, s.author, s.status, s.created_at, s.updated_at
		 FROM suggestions s
		 ORDER BY s.created_at DESC
		 LIMIT $1 OFFSET $2`
		args = []any{params.PerPage, params.Offset()}
	}

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var suggestions []models.Suggestion
	for rows.Next() {
		var s models.Suggestion
		if err := rows.Scan(&s.ID, &s.ProjectID, &s.Body, &s.Author, &s.Status, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, 0, err
		}
		suggestions = append(suggestions, s)
	}

	return suggestions, total, nil
}

func (r *SuggestionRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE suggestions SET status = $1, updated_at = now() WHERE id = $2`,
		status, id,
	)
	return err
}
