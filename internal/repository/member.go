package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// MemberRepo reads and writes who has which role in a project.
type MemberRepo struct {
	pool db
}

func NewMemberRepo(pool *pgxpool.Pool) *MemberRepo {
	return &MemberRepo{pool: db{pool}}
}

// Role returns the highest role given in the project to a person or to one of
// their groups, or an empty one.
func (r *MemberRepo) Role(ctx context.Context, projectID, userID uuid.UUID, groupIDs []string) (models.ProjectRole, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT role FROM project_members
		  WHERE project_id = $1 AND ((kind = 'person' AND principal_id = $2) OR (kind = 'group' AND principal_id::text = ANY($3)))`,
		projectID, userID, groupIDs)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var highest models.ProjectRole
	for rows.Next() {
		var role models.ProjectRole
		if err := rows.Scan(&role); err != nil {
			return "", err
		}
		if role.Rank() > highest.Rank() {
			highest = role
		}
	}
	return highest, rows.Err()
}
