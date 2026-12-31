package repository

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
)

const (
	// maxUnsignedClients is how many clients are told apart. Their names are
	// the callers' to choose, so any more are counted together as other. It is
	// not exact: replicas that each see a new name at once may all add theirs.
	maxUnsignedClients = 50
	// UnsignedDays is how long a kind of request is remembered after the last.
	UnsignedDays = 30
)

// UnsignedCallerRepo counts requests with neither a session nor a key.
type UnsignedCallerRepo struct {
	pool db
}

func NewUnsignedCallerRepo(pool *pgxpool.Pool) *UnsignedCallerRepo {
	return &UnsignedCallerRepo{pool: db{pool}}
}

// Add counts n more requests of a kind. Adding is one statement, so replicas
// that count the same kind at once lose nothing. A kind not seen before also
// clears out the ones not seen for UnsignedDays.
func (r *UnsignedCallerRepo) Add(ctx context.Context, call models.UnsignedCall, n int64) error {
	known, err := r.pool.Exec(ctx, `UPDATE unsigned_callers SET requests = requests + $4, last_seen = NOW()
		WHERE client = $1 AND route = $2 AND method = $3`, call.Client, call.Route, call.Method, n)
	if err != nil || known.RowsAffected() > 0 {
		return err
	}
	if _, err := r.pool.Exec(ctx, `DELETE FROM unsigned_callers WHERE last_seen < NOW() - make_interval(days => $1)`, UnsignedDays); err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO unsigned_callers (client, route, method, requests)
		SELECT CASE WHEN $1 IN ('`+models.ClientBrowser+`', '`+models.ClientUnnamed+`')
			OR EXISTS (SELECT 1 FROM unsigned_callers WHERE client = $1)
			OR (SELECT COUNT(DISTINCT client) FROM unsigned_callers) < $5
			THEN $1 ELSE '`+models.ClientOther+`' END, $2, $3, $4
		ON CONFLICT (client, route, method) DO UPDATE
		SET requests = unsigned_callers.requests + EXCLUDED.requests, last_seen = NOW()`,
		call.Client, call.Route, call.Method, n, maxUnsignedClients)
	return err
}

// List returns the kinds of request seen in the last UnsignedDays, the latest
// first, and how many there are.
func (r *UnsignedCallerRepo) List(ctx context.Context, limit int) (callers []models.UnsignedCaller, total int, err error) {
	rows, err := r.pool.Query(ctx, `SELECT method, route, client, requests, first_seen, last_seen, COUNT(*) OVER ()
		FROM unsigned_callers WHERE last_seen >= NOW() - make_interval(days => $1)
		ORDER BY last_seen DESC, client, route, method LIMIT $2`, UnsignedDays, limit)
	if err != nil {
		return nil, 0, err
	}
	callers, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (c models.UnsignedCaller, err error) {
		err = row.Scan(&c.Method, &c.Route, &c.Client, &c.Requests, &c.FirstSeen, &c.LastSeen, &total)
		return c, err
	})
	return callers, total, err
}
