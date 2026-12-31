package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

type SpecRepo struct {
	pool db
}

func NewSpecRepo(pool *pgxpool.Pool) *SpecRepo {
	return &SpecRepo{pool: db{pool}}
}

func scanSpec(row pgx.Row) (*models.Spec, error) {
	s := &models.Spec{}
	var goalsJSON, constraintsJSON, acJSON, reviewersJSON []byte

	err := row.Scan(
		&s.ID, &s.DisplayID, &s.ProjectID, &s.SubProjectID, &s.Title, &s.Description,
		&goalsJSON, &s.Architecture, &constraintsJSON, &acJSON,
		&s.Status, &s.Author, &reviewersJSON, &s.ApprovedBy, &s.ApprovedAt,
		&s.CreatedAt, &s.UpdatedAt, &s.DeletedAt, &s.DeletedBy,
	)
	if err != nil {
		return nil, err
	}

	_ = json.Unmarshal(goalsJSON, &s.Goals)
	_ = json.Unmarshal(constraintsJSON, &s.Constraints)
	_ = json.Unmarshal(acJSON, &s.AcceptanceCriteria)
	_ = json.Unmarshal(reviewersJSON, &s.Reviewers)

	return s, nil
}

// specColumns are the columns scanSpec reads. The display id is built from the
// project's code, which a project from before codes were required may lack.
const specColumns = `id, ` + specRef + `, project_id, sub_project_id, title, description, goals, architecture, constraints, acceptance_criteria, status, author, reviewers, approved_by, approved_at, created_at, updated_at, deleted_at, deleted_by`

func (r *SpecRepo) Create(ctx context.Context, projectID uuid.UUID, s *models.Spec) error {
	s.ProjectID = projectID
	goalsJSON, _ := json.Marshal(s.Goals)
	constraintsJSON, _ := json.Marshal(s.Constraints)
	acJSON, _ := json.Marshal(s.AcceptanceCriteria)
	reviewersJSON, _ := json.Marshal(s.Reviewers)

	return r.pool.QueryRow(ctx,
		`INSERT INTO specs (project_id, sub_project_id, title, description, goals, architecture, constraints, acceptance_criteria, status, author, reviewers, author_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'draft', $9, $10, $11)
		 RETURNING id, `+specRef+`, created_at, updated_at`,
		projectID, s.SubProjectID, s.Title, s.Description, goalsJSON, s.Architecture, constraintsJSON, acJSON, s.Author, reviewersJSON, models.PersonID(ctx),
	).Scan(&s.ID, &s.DisplayID, &s.CreatedAt, &s.UpdatedAt)
}

func (r *SpecRepo) GetByID(ctx context.Context, projectID, specID uuid.UUID) (*models.Spec, error) {
	row := r.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT %s FROM specs WHERE id = $1 AND project_id = $2`, specColumns),
		specID, projectID,
	)
	return scanSpec(row)
}

// Lock holds the spec's row until the caller's transaction ends, so that a
// text read from it can be written back without losing another change. Tickets
// can still be filed under the spec meanwhile. It gives pgx.ErrNoRows when
// the project has no such spec.
func (r *SpecRepo) Lock(ctx context.Context, projectID, specID uuid.UUID) error {
	var one int
	return r.pool.QueryRow(ctx,
		`SELECT 1 FROM specs WHERE id = $1 AND project_id = $2 FOR NO KEY UPDATE`, specID, projectID).Scan(&one)
}

func (r *SpecRepo) List(ctx context.Context, projectID uuid.UUID, filter models.SpecFilter, params models.PaginationParams) ([]models.Spec, int, error) {
	where := []string{"project_id = $1", "deleted_at IS NULL"}
	args := []any{projectID}
	argIdx := 2

	if filter.Status != nil {
		where = append(where, fmt.Sprintf("status = $%d", argIdx))
		args = append(args, string(*filter.Status))
		argIdx++
	}
	if len(filter.Statuses) > 0 {
		where = append(where, fmt.Sprintf("status::text = ANY($%d)", argIdx))
		args = append(args, toStrings(filter.Statuses))
		argIdx++
	}
	if filter.SubProjectID != nil {
		where = append(where, fmt.Sprintf("sub_project_id = $%d", argIdx))
		args = append(args, *filter.SubProjectID)
		argIdx++
	}

	if len(filter.Words) > 0 {
		where = append(where, hasWords(fmt.Sprintf("$%d", argIdx), specRef, "title", "description"))
		args = append(args, wordPatterns(filter.Words))
		argIdx++
	}

	whereClause := strings.Join(where, " AND ")

	var total int
	err := r.pool.QueryRow(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM specs WHERE %s`, whereClause), args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	args = append(args, params.PerPage, params.Offset())
	query := fmt.Sprintf(`SELECT %s FROM specs WHERE %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d`,
		specColumns, whereClause, argIdx, argIdx+1)

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var specs []models.Spec
	for rows.Next() {
		s := models.Spec{}
		var goalsJSON, constraintsJSON, acJSON, reviewersJSON []byte
		if err := rows.Scan(
			&s.ID, &s.DisplayID, &s.ProjectID, &s.SubProjectID, &s.Title, &s.Description,
			&goalsJSON, &s.Architecture, &constraintsJSON, &acJSON,
			&s.Status, &s.Author, &reviewersJSON, &s.ApprovedBy, &s.ApprovedAt,
			&s.CreatedAt, &s.UpdatedAt, &s.DeletedAt, &s.DeletedBy,
		); err != nil {
			return nil, 0, err
		}
		_ = json.Unmarshal(goalsJSON, &s.Goals)
		_ = json.Unmarshal(constraintsJSON, &s.Constraints)
		_ = json.Unmarshal(acJSON, &s.AcceptanceCriteria)
		_ = json.Unmarshal(reviewersJSON, &s.Reviewers)
		specs = append(specs, s)
	}

	return specs, total, nil
}

// Update changes the fields the request has. The row is locked while the spec
// is read and written back, so changes that arrive together are all kept.
func (r *SpecRepo) Update(ctx context.Context, projectID, specID uuid.UUID, req models.UpdateSpecRequest) (*models.Spec, error) {
	var s *models.Spec
	err := (&Transactor{db: r.pool}).InTx(ctx, func(ctx context.Context) error {
		if err := r.Lock(ctx, projectID, specID); err != nil {
			return err
		}
		var err error
		s, err = r.update(ctx, projectID, specID, req)
		return err
	})
	return s, err
}

func (r *SpecRepo) update(ctx context.Context, projectID, specID uuid.UUID, req models.UpdateSpecRequest) (*models.Spec, error) {
	s, err := r.GetByID(ctx, projectID, specID)
	if err != nil {
		return nil, err
	}

	if req.Title != nil {
		s.Title = *req.Title
	}
	if req.Description != nil {
		s.Description = *req.Description
	}
	if req.Goals != nil {
		s.Goals = req.Goals
	}
	if req.Architecture != nil {
		s.Architecture = req.Architecture
	}
	if req.Constraints != nil {
		s.Constraints = req.Constraints
	}
	if req.AcceptanceCriteria != nil {
		s.AcceptanceCriteria = req.AcceptanceCriteria
	}
	if req.Reviewers != nil {
		s.Reviewers = req.Reviewers
	}

	goalsJSON, _ := json.Marshal(s.Goals)
	constraintsJSON, _ := json.Marshal(s.Constraints)
	acJSON, _ := json.Marshal(s.AcceptanceCriteria)
	reviewersJSON, _ := json.Marshal(s.Reviewers)

	err = r.pool.QueryRow(ctx,
		`UPDATE specs SET title=$1, description=$2, goals=$3, architecture=$4, constraints=$5, acceptance_criteria=$6, reviewers=$7
		 WHERE id=$8 AND project_id=$9 RETURNING updated_at`,
		s.Title, s.Description, goalsJSON, s.Architecture, constraintsJSON, acJSON, reviewersJSON, specID, projectID,
	).Scan(&s.UpdatedAt)

	return s, err
}

func (r *SpecRepo) UpdateStatus(ctx context.Context, projectID, specID uuid.UUID, status models.SpecStatus, approvedBy string) error {
	if status == models.SpecStatusApproved && approvedBy != "" {
		_, err := r.pool.Exec(ctx,
			`UPDATE specs SET status=$1, approved_by=$2, approved_by_id=$5, approved_at=NOW() WHERE id=$3 AND project_id=$4`,
			string(status), approvedBy, specID, projectID, models.PersonID(ctx),
		)
		return err
	}

	_, err := r.pool.Exec(ctx,
		`UPDATE specs SET status=$1 WHERE id=$2 AND project_id=$3`,
		string(status), specID, projectID,
	)
	return err
}

// Delete marks a spec as deleted. The row stays and can still be read by id;
// its tickets are not touched. Deleting a spec that is already deleted changes
// nothing.
func (r *SpecRepo) Delete(ctx context.Context, projectID, specID uuid.UUID, deletedBy string) error {
	ct, err := r.pool.Exec(ctx,
		`UPDATE specs SET deleted_at = NOW(), deleted_by = NULLIF($3, ''), deleted_by_id = $4
		 WHERE id = $1 AND project_id = $2 AND deleted_at IS NULL`,
		specID, projectID, deletedBy, models.PersonID(ctx),
	)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 1 {
		return nil
	}
	var exists bool
	if err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM specs WHERE id = $1 AND project_id = $2)`, specID, projectID,
	).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return pgx.ErrNoRows
	}
	return nil
}
