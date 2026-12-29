package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

type SuggestionRepo struct {
	pool db
}

func NewSuggestionRepo(pool *pgxpool.Pool) *SuggestionRepo {
	return &SuggestionRepo{pool: db{pool}}
}

func (r *SuggestionRepo) Create(ctx context.Context, s *models.Suggestion) error {
	return r.pool.QueryRow(ctx,
		`INSERT INTO suggestions (project_id, body, author)
		 VALUES ($1, $2, $3)
		 RETURNING id, status, created_at, updated_at`,
		s.ProjectID, s.Body, s.Author,
	).Scan(&s.ID, &s.Status, &s.CreatedAt, &s.UpdatedAt)
}

// Project returns the slug of the project a suggestion is about.
func (r *SuggestionRepo) Project(ctx context.Context, id uuid.UUID) (string, error) {
	var slug string
	err := r.pool.QueryRow(ctx, `SELECT p.slug FROM suggestions s JOIN projects p ON p.id = s.project_id WHERE s.id = $1`, id).Scan(&slug)
	return slug, err
}

// List returns a page of the suggestions with a status, or with any when it is
// empty, newest first, and how many there are.
func (r *SuggestionRepo) List(ctx context.Context, params models.PaginationParams, status string, only ProjectFilter) ([]models.Suggestion, int, error) {
	const from = ` FROM suggestions s JOIN projects p ON p.id = s.project_id
		 WHERE ($1 = '' OR s.status = $1) AND (NOT $2 OR p.slug = ANY($3))`
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT COUNT(*)`+from, status, only.On, only.slugs()).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx, `SELECT s.id, s.project_id, s.body, s.author, s.status, s.created_at, s.updated_at`+from+`
		 ORDER BY s.created_at DESC LIMIT $4 OFFSET $5`, status, only.On, only.slugs(), params.PerPage, params.Offset())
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

	return suggestions, total, rows.Err()
}

func (r *SuggestionRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE suggestions SET status = $1, updated_at = now() WHERE id = $2`,
		status, id,
	)
	return err
}
