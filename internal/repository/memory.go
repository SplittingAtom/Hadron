package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

// MemoryRepo stores project memories, which are notes in a project with
// coordinator's notes. It always returns them with their NoteFields: whether
// the caller is shown those is the service's to decide.
type MemoryRepo struct {
	pool db
}

func NewMemoryRepo(pool *pgxpool.Pool) *MemoryRepo {
	return &MemoryRepo{pool: db{pool}}
}

// noteOutOfDate is true from the day after a note's review date, in UTC.
const noteOutOfDate = `COALESCE(review_on < (NOW() AT TIME ZONE 'UTC')::date, FALSE)`

const memoryColumns = `id, project_id, body, COALESCE(author, ''), created_at, author_id,
	` + noteRef + `, title, type, status, pinned, COALESCE(to_char(review_on, 'YYYY-MM-DD'), ''), ` + noteOutOfDate + `,
	version, COALESCE(changed_by, author, ''), COALESCE(changed_at, created_at), COALESCE(removal_reason, '')`

func scanMemory(row pgx.CollectableRow) (models.ProjectMemory, error) {
	n := &models.NoteFields{}
	m := models.ProjectMemory{NoteFields: n}
	err := row.Scan(&m.ID, &m.ProjectID, &m.Body, &m.Author, &m.CreatedAt, &m.AuthorID,
		&n.DisplayID, &n.Title, &n.Type, &n.Status, &n.Pinned, &n.ReviewOn, &n.OutOfDate,
		&n.Version, &n.UpdatedBy, &n.UpdatedAt, &n.RemovalReason)
	return m, err
}

func (r *MemoryRepo) one(ctx context.Context, sql string, args ...any) (*models.ProjectMemory, error) {
	rows, _ := r.pool.Query(ctx, sql, args...)
	m, err := pgx.CollectExactlyOneRow(rows, scanMemory)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// Create stores a memory of the project in the context's person's name. Of its
// NoteFields, when it has any, it takes the title, the type and the review date.
func (r *MemoryRepo) Create(ctx context.Context, projectID uuid.UUID, m *models.ProjectMemory) (*models.ProjectMemory, error) {
	n := m.NoteFields
	if n == nil {
		n = &models.NoteFields{}
	}
	return r.one(ctx,
		`INSERT INTO project_memories (project_id, body, author, author_id, title, type, review_on)
		 VALUES ($1, $2, $3, $4, $5, COALESCE($6, 'fact'), $7::date)
		 RETURNING `+memoryColumns,
		projectID, m.Body, nullable(m.Author), models.PersonID(ctx), nullable(n.Title), nullable(n.Type), nullable(n.ReviewOn))
}

// memoryWhere is the condition of a filter, and its arguments.
func memoryWhere(projectID uuid.UUID, f models.NoteFilter) (string, []any) {
	where, args := []string{"project_id = $1"}, []any{projectID}
	if f.Status == "" {
		where = append(where, "status <> 'removed'")
	} else {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}
	if f.OutOfDate != nil {
		args = append(args, *f.OutOfDate)
		where = append(where, fmt.Sprintf("%s = $%d", noteOutOfDate, len(args)))
	}
	if f.Pinned {
		where = append(where, "pinned")
	}
	if len(f.Words) > 0 {
		args = append(args, wordPatterns(f.Words))
		columns := []string{"body"}
		if f.InTitle {
			columns = append(columns, "title")
		}
		where = append(where, hasWords(fmt.Sprintf("$%d", len(args)), columns...))
	}
	return strings.Join(where, " AND "), args
}

// List returns one page of the memories a filter selects, newest first.
func (r *MemoryRepo) List(ctx context.Context, projectID uuid.UUID, f models.NoteFilter, page models.PaginationParams) ([]models.ProjectMemory, error) {
	where, args := memoryWhere(projectID, f)
	rows, _ := r.pool.Query(ctx, `SELECT `+memoryColumns+` FROM project_memories WHERE `+where+
		fmt.Sprintf(` ORDER BY created_at DESC, id LIMIT %d OFFSET %d`, page.PerPage, page.Offset()), args...)
	return pgx.CollectRows(rows, scanMemory)
}

// Count returns how many memories a filter selects.
func (r *MemoryRepo) Count(ctx context.Context, projectID uuid.UUID, f models.NoteFilter) (int, error) {
	where, args := memoryWhere(projectID, f)
	var n int
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM project_memories WHERE `+where, args...).Scan(&n)
	return n, err
}

// Counts returns how many notes the project has of each kind.
func (r *MemoryRepo) Counts(ctx context.Context, projectID uuid.UUID) (*models.NoteCounts, error) {
	c := &models.NoteCounts{}
	err := r.pool.QueryRow(ctx,
		`SELECT count(*) FILTER (WHERE status = 'unreviewed'), count(*) FILTER (WHERE status = 'accepted'),
		        count(*) FILTER (WHERE status = 'removed'), count(*) FILTER (WHERE pinned),
		        count(*) FILTER (WHERE status <> 'removed' AND `+noteOutOfDate+`)
		 FROM project_memories WHERE project_id = $1`, projectID,
	).Scan(&c.Unreviewed, &c.Accepted, &c.Removed, &c.Pinned, &c.OutOfDate)
	return c, err
}

// Get returns a memory, a removed one too, or pgx.ErrNoRows.
func (r *MemoryRepo) Get(ctx context.Context, projectID, id uuid.UUID) (*models.ProjectMemory, error) {
	return r.one(ctx, `SELECT `+memoryColumns+` FROM project_memories WHERE project_id = $1 AND id = $2`, projectID, id)
}

// Lock is Get, and keeps the memory from changing until the transaction ends.
func (r *MemoryRepo) Lock(ctx context.Context, projectID, id uuid.UUID) (*models.ProjectMemory, error) {
	return r.one(ctx, `SELECT `+memoryColumns+` FROM project_memories WHERE project_id = $1 AND id = $2 FOR UPDATE`, projectID, id)
}

// LockPins makes one transaction at a time change which notes of the project
// are pinned. It is taken before Lock.
func (r *MemoryRepo) LockPins(ctx context.Context, projectID uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `SELECT 1 FROM projects WHERE id = $1 FOR NO KEY UPDATE`, projectID)
	return err
}

// Save writes m, which was read with Lock and then changed, as the note's next
// version, and keeps the version before it. An empty title is taken from the
// text. No text is written with an API key in it, one that was stored with the
// key before this project had notes included.
func (r *MemoryRepo) Save(ctx context.Context, m *models.ProjectMemory, change models.NoteChange, by string, asCoordinator bool) (*models.ProjectMemory, error) {
	var title, body string
	if err := r.pool.QueryRow(ctx, `SELECT title, body FROM project_memories WHERE id = $1`, m.ID).Scan(&title, &body); err != nil {
		return nil, err
	}
	if _, err := r.pool.Exec(ctx,
		`INSERT INTO project_memory_versions (memory_id, version, change, title, body, type, status, pinned, review_on,
		     removal_reason, changed_by, changed_by_id, changed_at, as_coordinator)
		 SELECT id, version, change, $2, $3, type, status, pinned, review_on, removal_reason,
		     COALESCE(changed_by, author), CASE WHEN version = 1 THEN author_id ELSE changed_by_id END,
		     COALESCE(changed_at, created_at), as_coordinator
		 FROM project_memories WHERE id = $1`,
		m.ID, models.WithoutKeys(title), models.WithoutKeys(body)); err != nil {
		return nil, err
	}
	return r.one(ctx,
		`UPDATE project_memories SET title = COALESCE($2, note_title($3)), body = $3, type = $4, status = $5, pinned = $6,
		     review_on = $7::date, removal_reason = $8, version = version + 1, change = $9,
		     changed_by = $10, changed_by_id = $11, changed_at = NOW(), as_coordinator = $12
		 WHERE id = $1 RETURNING `+memoryColumns,
		m.ID, nullable(models.WithoutKeys(m.Title)), models.WithoutKeys(m.Body), m.Type, m.Status, m.Pinned,
		nullable(m.ReviewOn), nullable(m.RemovalReason), change, by, models.PersonID(ctx), asCoordinator)
}

// History returns every version of a note, the one it has now first.
func (r *MemoryRepo) History(ctx context.Context, id uuid.UUID) ([]models.NoteVersion, error) {
	rows, _ := r.pool.Query(ctx,
		`SELECT version, change, COALESCE(changed_by, ''), changed_at, as_coordinator, title, body, type, status, pinned,
		        COALESCE(to_char(review_on, 'YYYY-MM-DD'), ''), COALESCE(removal_reason, '')
		 FROM (SELECT version, change, COALESCE(changed_by, author) AS changed_by,
		              COALESCE(changed_at, created_at) AS changed_at, as_coordinator, title, body, type, status, pinned, review_on, removal_reason
		       FROM project_memories WHERE id = $1
		       UNION ALL
		       SELECT version, change, changed_by, changed_at, as_coordinator, title, body, type, status, pinned, review_on, removal_reason
		       FROM project_memory_versions WHERE memory_id = $1) v
		 ORDER BY version DESC`, id)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.NoteVersion, error) {
		var v models.NoteVersion
		err := row.Scan(&v.Version, &v.Change, &v.ChangedBy, &v.ChangedAt, &v.AsCoordinator, &v.Title, &v.Body, &v.Type, &v.Status, &v.Pinned,
			&v.ReviewOn, &v.RemovalReason)
		return v, err
	})
}

// StatusBefore is the status a note had before its last change.
func (r *MemoryRepo) StatusBefore(ctx context.Context, id uuid.UUID) (status models.NoteStatus, err error) {
	err = r.pool.QueryRow(ctx,
		`SELECT status FROM project_memory_versions WHERE memory_id = $1 ORDER BY version DESC LIMIT 1`, id).Scan(&status)
	return status, err
}

// Erase deletes a memory and its history for good, and returns the reference it
// had. Nothing of its text stays.
func (r *MemoryRepo) Erase(ctx context.Context, projectID, id uuid.UUID) (ref string, err error) {
	err = r.pool.QueryRow(ctx, `DELETE FROM project_memories WHERE project_id = $1 AND id = $2 RETURNING `+noteRef, projectID, id).Scan(&ref)
	return ref, err
}
