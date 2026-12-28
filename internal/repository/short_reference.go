package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/splittingatom/hadron/internal/models"
)

// specRef and runRef build the display id of a spec or a run, HDN-S3 and
// HDN-R12, in a statement on specs or agent_runs. A project from before codes
// were required may have none; its references are S3 and R12.
const (
	specRef = `(SELECT COALESCE(NULLIF(pr.code, '') || '-', '') FROM projects pr WHERE pr.id = specs.project_id) || 'S' || number`
	runRef  = `(SELECT COALESCE(NULLIF(pr.code, '') || '-', '') FROM projects pr WHERE pr.id = agent_runs.project_id) || 'R' || number`
)

// ShortReferenceRepo finds the specs and runs that short references name.
type ShortReferenceRepo struct {
	pool *pgxpool.Pool
}

func NewShortReferenceRepo(pool *pgxpool.Pool) *ShortReferenceRepo {
	return &ShortReferenceRepo{pool: pool}
}

// Find returns the id of the project's spec or run with that number, or
// pgx.ErrNoRows. A deleted spec is found: it can still be read.
func (r *ShortReferenceRepo) Find(ctx context.Context, projectID uuid.UUID, kind models.ShortRefKind, number int) (uuid.UUID, error) {
	table := "specs"
	if kind == models.ShortRefRun {
		table = "agent_runs"
	}
	var id uuid.UUID
	err := r.pool.QueryRow(ctx, `SELECT id FROM `+table+` WHERE project_id = $1 AND number = $2`, projectID, number).Scan(&id)
	return id, err
}
