package repository

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// db is what every repository runs its statements on: the pool, or the
// transaction that a Transactor has open for this context. A repository does
// not know which. A transaction it begins itself is then a savepoint of the
// open one, so what it does as a unit stays a unit.
type db struct {
	pool *pgxpool.Pool
}

// conn is what a pool and a transaction have in common.
type conn interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Begin(ctx context.Context) (pgx.Tx, error)
}

type openTxKey struct{}

func (d db) conn(ctx context.Context) conn {
	if tx, open := ctx.Value(openTxKey{}).(pgx.Tx); open {
		return tx
	}
	return d.pool
}

func (d db) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return d.conn(ctx).Exec(ctx, sql, args...)
}

func (d db) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return d.conn(ctx).Query(ctx, sql, args...)
}

func (d db) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return d.conn(ctx).QueryRow(ctx, sql, args...)
}

func (d db) Begin(ctx context.Context) (pgx.Tx, error) {
	return d.conn(ctx).Begin(ctx)
}

// Transactor lets a service make several repository calls one transaction.
type Transactor struct {
	db db
}

func NewTransactor(pool *pgxpool.Pool) *Transactor {
	return &Transactor{db: db{pool}}
}

// InTx runs fn in one transaction: every repository call made with the
// context fn is given is part of it. It commits when fn returns nil and rolls
// everything back when fn returns an error. A statement that fails in it fails
// the whole transaction, also when fn does not return the error.
//
// The transaction is one connection, so fn must not use its context from
// several goroutines at once, nor call a repository while it reads the rows of
// another.
func (t *Transactor) InTx(ctx context.Context, fn func(context.Context) error) error {
	return pgx.BeginFunc(ctx, t.db, func(tx pgx.Tx) error {
		return fn(context.WithValue(ctx, openTxKey{}, tx))
	})
}
