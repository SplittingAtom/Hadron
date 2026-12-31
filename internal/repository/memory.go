package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

type MemoryRepo struct {
	pool db
}

func NewMemoryRepo(pool *pgxpool.Pool) *MemoryRepo {
	return &MemoryRepo{pool: db{pool}}
}

func (r *MemoryRepo) Create(ctx context.Context, projectID uuid.UUID, m *models.ProjectMemory) error {
	m.ProjectID = projectID

	var author *string
	if m.Author != "" {
		author = &m.Author
	}

	return r.pool.QueryRow(ctx,
		`INSERT INTO project_memories (project_id, body, author, author_id)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id, created_at`,
		projectID, m.Body, author, models.PersonID(ctx),
	).Scan(&m.ID, &m.CreatedAt)
}

func (r *MemoryRepo) List(ctx context.Context, projectID uuid.UUID, limit int) ([]models.ProjectMemory, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, project_id, body, COALESCE(author, ''), created_at
		 FROM project_memories
		 WHERE project_id = $1
		 ORDER BY created_at DESC
		 LIMIT $2`,
		projectID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var memories []models.ProjectMemory
	for rows.Next() {
		var m models.ProjectMemory
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.Body, &m.Author, &m.CreatedAt); err != nil {
			return nil, err
		}
		memories = append(memories, m)
	}
	return memories, rows.Err()
}

func (r *MemoryRepo) Delete(ctx context.Context, projectID, memoryID uuid.UUID) error {
	ct, err := r.pool.Exec(ctx,
		`DELETE FROM project_memories WHERE id = $1 AND project_id = $2`,
		memoryID, projectID,
	)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// Count returns how many memories the project has.
func (r *MemoryRepo) Count(ctx context.Context, projectID uuid.UUID) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM project_memories WHERE project_id = $1`, projectID).Scan(&n)
	return n, err
}

// Page returns one page of the memories that hold every one of words, newest
// first, and how many there are in all.
func (r *MemoryRepo) Page(ctx context.Context, projectID uuid.UUID, words []string, params models.PaginationParams) ([]models.ProjectMemory, int, error) {
	where := `WHERE project_id = $1 AND ` + hasWords("$2", "body")
	var total int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM project_memories `+where, projectID, wordPatterns(words)).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id, project_id, body, COALESCE(author, '') AS author, created_at FROM project_memories `+where+`
		 ORDER BY created_at DESC, id LIMIT $3 OFFSET $4`,
		projectID, wordPatterns(words), params.PerPage, params.Offset())
	if err != nil {
		return nil, 0, err
	}
	memories, err := pgx.CollectRows(rows, pgx.RowToStructByPos[models.ProjectMemory])
	return memories, total, err
}
