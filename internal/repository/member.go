package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

// Roles returns the projects a person has a role in, themselves or through
// their groups, by slug.
func (r *MemberRepo) Roles(ctx context.Context, userID uuid.UUID, groupIDs []string) (map[string]models.ProjectRole, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT p.slug, m.role FROM project_members m JOIN projects p ON p.id = m.project_id
		  WHERE (m.kind = 'person' AND m.principal_id = $1) OR (m.kind = 'group' AND m.principal_id::text = ANY($2))`,
		userID, groupIDs)
	if err != nil {
		return nil, err
	}
	roles := map[string]models.ProjectRole{}
	var slug string
	var role models.ProjectRole
	_, err = pgx.ForEachRow(rows, []any{&slug, &role}, func() error {
		if role.Rank() > roles[slug].Rank() {
			roles[slug] = role
		}
		return nil
	})
	return roles, err
}

// ErrDuplicateMember means the person or group is a member already.
var ErrDuplicateMember = errors.New("they are a member of the project already; change their role instead")

const memberColumns = `id, kind, principal_id, role, name, email, created_at, updated_at`

func scanMember(row pgx.Row) (*models.Member, error) {
	m := &models.Member{}
	err := row.Scan(&m.ID, &m.Kind, &m.PrincipalID, &m.Role, &m.Name, &m.Email, &m.CreatedAt, &m.UpdatedAt)
	return m, err
}

// List returns a project's members by name, people before groups.
func (r *MemberRepo) List(ctx context.Context, projectID uuid.UUID) ([]models.Member, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+memberColumns+` FROM project_members WHERE project_id = $1 ORDER BY kind DESC, LOWER(name), id`, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.Member, error) {
		m, err := scanMember(row)
		return *m, err
	})
}

// Add stores a member. The error is ErrDuplicateMember for one there is.
func (r *MemberRepo) Add(ctx context.Context, projectID uuid.UUID, m *models.Member) error {
	stored, err := scanMember(r.pool.QueryRow(ctx,
		`INSERT INTO project_members (project_id, kind, principal_id, role, name, email) VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (project_id, kind, principal_id) DO NOTHING RETURNING `+memberColumns,
		projectID, m.Kind, m.PrincipalID, m.Role, m.Name, m.Email))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrDuplicateMember
	}
	if err == nil {
		*m = *stored
	}
	return err
}

// Lock returns a member and keeps others from changing them until the
// transaction ends.
func (r *MemberRepo) Lock(ctx context.Context, projectID, id uuid.UUID) (*models.Member, error) {
	return scanMember(r.pool.QueryRow(ctx, `SELECT `+memberColumns+` FROM project_members WHERE project_id = $1 AND id = $2 FOR UPDATE`, projectID, id))
}

// SetRole changes a member's role.
func (r *MemberRepo) SetRole(ctx context.Context, id uuid.UUID, role models.ProjectRole) (*models.Member, error) {
	return scanMember(r.pool.QueryRow(ctx,
		`UPDATE project_members SET role = $2, updated_at = NOW() WHERE id = $1 RETURNING `+memberColumns, id, role))
}

// Remove deletes a member and returns who it was.
func (r *MemberRepo) Remove(ctx context.Context, projectID, id uuid.UUID) (*models.Member, error) {
	return scanMember(r.pool.QueryRow(ctx, `DELETE FROM project_members WHERE project_id = $1 AND id = $2 RETURNING `+memberColumns, projectID, id))
}

// WithoutAdmin returns those of the projects that nobody was made an Admin of.
func (r *MemberRepo) WithoutAdmin(ctx context.Context, projectIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT p.id FROM projects p WHERE p.id = ANY($1)
		    AND NOT EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.role = 'admin')`, projectIDs)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	without := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		without[id] = true
	}
	return without, err
}

// Visited reports whether NoteVisit has noted this visit.
func (r *MemberRepo) Visited(ctx context.Context, sessionID, projectID uuid.UUID) (bool, error) {
	var seen bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM admin_visits WHERE session_id = $1 AND project_id = $2)`, sessionID, projectID).Scan(&seen)
	return seen, err
}

// NoteVisit notes that a session opened a project, and reports whether it is
// the first time.
func (r *MemberRepo) NoteVisit(ctx context.Context, sessionID, projectID uuid.UUID) (bool, error) {
	tag, err := r.pool.Exec(ctx, `INSERT INTO admin_visits (session_id, project_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, sessionID, projectID)
	return tag.RowsAffected() == 1, err
}
