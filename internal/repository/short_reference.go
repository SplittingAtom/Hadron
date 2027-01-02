package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/splittingatom/hadron/internal/models"
)

// specRef, runRef, noteRef and benchmarkRef build the display id of a spec, a
// run, a note or a benchmark, HDN-S3, HDN-R12, HDN-N12 and HDN-B3, in a
// statement on its table. A project from before codes were required may have
// none; its references are S3 and R12.
const (
	specRef = `(SELECT COALESCE(NULLIF(pr.code, '') || '-', '') FROM projects pr WHERE pr.id = specs.project_id) || 'S' || number`
	noteRef = `(SELECT COALESCE(NULLIF(pr.code, '') || '-', '') FROM projects pr WHERE pr.id = project_memories.project_id) || 'N' || number`
	runRef  = `(SELECT COALESCE(NULLIF(pr.code, '') || '-', '') FROM projects pr WHERE pr.id = agent_runs.project_id) || 'R' || number`

	benchmarkRef = `(SELECT COALESCE(NULLIF(pr.code, '') || '-', '') FROM projects pr WHERE pr.id = benchmarks.project_id) || 'B' || benchmarks.number`
)

// ShortReferenceRepo finds the specs and runs that short references name.
type ShortReferenceRepo struct {
	pool db
}

func NewShortReferenceRepo(pool *pgxpool.Pool) *ShortReferenceRepo {
	return &ShortReferenceRepo{pool: db{pool}}
}

// Find returns the id of the project's spec, run, note or benchmark with that
// number, or pgx.ErrNoRows. A deleted spec and a removed note are found: they can still be
// read.
func (r *ShortReferenceRepo) Find(ctx context.Context, projectID uuid.UUID, kind models.ShortRefKind, number int) (uuid.UUID, error) {
	table := "specs"
	switch kind {
	case models.ShortRefRun:
		table = "agent_runs"
	case models.ShortRefNote:
		table = "project_memories"
	case models.ShortRefBenchmark:
		table = "benchmarks"
	}
	var id uuid.UUID
	err := r.pool.QueryRow(ctx, `SELECT id FROM `+table+` WHERE project_id = $1 AND number = $2`, projectID, number).Scan(&id)
	return id, err
}
