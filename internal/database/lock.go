package database

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MigrateLockKey is the PostgreSQL advisory lock that `migrate up` and
// `migrate down` hold while they change the schema, so that two of them (two
// chart Jobs, or a Job and a person) never run at once. The number is the
// bytes of "hadronmg" and must never change: two versions of hadron that
// disagree about it would not exclude each other. In pg_locks it shows as
// locktype 'advisory', classid 1751213170, objid 1869507943, objsubid 1.
const MigrateLockKey int64 = 0x686164726f6e6d67 // 7521403295343996263

// DefaultMigrateLockWait is how long a migrate command waits for another one
// to finish when MIGRATE_LOCK_TIMEOUT is not set.
const DefaultMigrateLockWait = 5 * time.Minute

// migrateLockPoll is how often a waiting command asks for the lock again.
const migrateLockPoll = 250 * time.Millisecond

// migrateLockWait parses MIGRATE_LOCK_TIMEOUT.
func migrateLockWait(value string) (time.Duration, error) {
	if value == "" {
		return DefaultMigrateLockWait, nil
	}
	wait, err := time.ParseDuration(value)
	if err != nil || wait < 0 {
		return 0, fmt.Errorf("MIGRATE_LOCK_TIMEOUT %q is not a duration such as 30s or 5m", value)
	}
	return wait, nil
}

// querier is what the migration code needs of a connection. The commands that
// change the schema pass the one connection that holds the lock; the ones
// that only read pass the pool.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Begin(ctx context.Context) (pgx.Tx, error)
}

// lockForMigration takes MigrateLockKey and returns the connection that holds
// it and a function that gives both back.
//
// The lock is a session-level advisory lock, so it belongs to one connection:
// that connection is taken out of the pool for the whole command, every
// statement of the command runs on it, and the unlock is sent on it. If the
// process dies, PostgreSQL ends the session and frees the lock. A
// transaction-level lock would not do: each migration commits on its own, and
// the lock has to span all of them.
//
// When another session holds the lock, this waits for it for the time
// MIGRATE_LOCK_TIMEOUT gives (default 5m; 0 refuses at once), asking again
// every quarter second, and says on out that it is waiting. Waiting is the
// default because the usual second runner is a second chart Job, which then
// finds nothing left to do and succeeds.
func lockForMigration(ctx context.Context, pool *pgxpool.Pool, out io.Writer) (*pgxpool.Conn, func(), error) {
	wait, err := migrateLockWait(os.Getenv("MIGRATE_LOCK_TIMEOUT"))
	if err != nil {
		return nil, nil, err
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("take a connection for the migration lock: %w", err)
	}

	start := time.Now()
	for attempt := 1; ; attempt++ {
		var locked bool
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, MigrateLockKey).Scan(&locked); err != nil {
			discard(conn)
			return nil, nil, fmt.Errorf("take the migration lock: %w", err)
		}
		if locked {
			if attempt > 1 {
				fmt.Fprintf(out, "The other migration finished after %s; continuing.\n", time.Since(start).Round(time.Second))
			}
			return conn, func() { unlock(conn) }, nil
		}
		if waited := time.Since(start); waited+migrateLockPoll > wait {
			holder := lockHolder(ctx, conn)
			conn.Release()
			if wait == 0 {
				return nil, nil, fmt.Errorf("another hadron migrate command is running%s, and MIGRATE_LOCK_TIMEOUT is 0, "+
					"so this one did not wait. Nothing was changed", holder)
			}
			return nil, nil, fmt.Errorf("another hadron migrate command is still running%s after %s. Nothing was changed. "+
				"Run this again when it has finished; MIGRATE_LOCK_TIMEOUT sets how long to wait. If no migrate command "+
				"is running, the database session that took the lock is still open: migrate must reach PostgreSQL "+
				"directly or through a pooler in session mode, not transaction mode",
				holder, waited.Round(time.Second))
		}
		if attempt == 1 {
			fmt.Fprintf(out, "Another hadron migrate command is running%s. Waiting up to %s for it to finish...\n",
				lockHolder(ctx, conn), wait)
		}
		select {
		case <-ctx.Done():
			conn.Release()
			return nil, nil, fmt.Errorf("wait for the migration lock: %w", ctx.Err())
		case <-time.After(migrateLockPoll):
		}
	}
}

// lockHolder describes the session that holds the migration lock, for a
// message. It is empty when that cannot be read.
func lockHolder(ctx context.Context, conn *pgxpool.Conn) string {
	var pid int
	var since time.Time
	err := conn.QueryRow(ctx, `SELECT l.pid, a.backend_start
	     FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
	    WHERE l.locktype = 'advisory' AND l.granted AND l.objsubid = 1
	      AND l.classid = ($1::bigint >> 32)::oid AND l.objid = ($1::bigint & 4294967295)::oid
	      AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())`,
		MigrateLockKey).Scan(&pid, &since)
	if err != nil {
		return ""
	}
	return fmt.Sprintf(" (database session %d, connected since %s)", pid, since.UTC().Format(time.RFC3339))
}

// unlock frees the migration lock and returns its connection to the pool. It
// does not use the command's context, which may already be cancelled.
func unlock(conn *pgxpool.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var unlocked bool
	err := conn.QueryRow(ctx, `SELECT pg_advisory_unlock($1)`, MigrateLockKey).Scan(&unlocked)
	if err != nil || !unlocked {
		discard(conn)
		return
	}
	conn.Release()
}

// discard closes a connection instead of returning it to the pool: ending
// the session frees whatever lock it holds.
func discard(conn *pgxpool.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn.Hijack().Close(ctx) //nolint:errcheck // nothing to do about a failed close
}
