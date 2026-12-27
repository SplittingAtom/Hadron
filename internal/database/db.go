package database

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pending returns the versions of the migrations that have not been applied,
// in order. A database that has never been migrated reports all of them.
func Pending(ctx context.Context, pool querier) ([]string, error) {
	// An empty directory name (none found) fails here with a clear error.
	entries, err := os.ReadDir(findMigrationDir())
	if err != nil {
		return nil, fmt.Errorf("read migrations directory: %w", err)
	}

	// to_regclass answers NULL when the table does not exist, which is the
	// state of a database no migration has touched.
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, fmt.Errorf("query database: %w", err)
	}
	applied := map[string]bool{}
	if exists {
		rows, _ := pool.Query(ctx, `SELECT version FROM schema_migrations`)
		versions, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, fmt.Errorf("query applied migrations: %w", err)
		}
		for _, v := range versions {
			applied[v] = true
		}
	}

	const suffix = ".up.sql"
	var pending []string
	for _, e := range entries { // ReadDir returns entries sorted by name
		if version, ok := strings.CutSuffix(e.Name(), suffix); ok && !applied[version] {
			pending = append(pending, version)
		}
	}
	return pending, nil
}

// Migrate applies every pending migration. The only direction is "up":
// reversing is Down, which never goes further than it is told to.
//
// It holds the migration lock (MigrateLockKey) while it works, so a second
// Migrate or Down waits for it and then sees what it did. With nothing
// pending it changes nothing and takes no lock.
func Migrate(ctx context.Context, pool *pgxpool.Pool, direction string) error {
	if direction != "up" {
		return fmt.Errorf("invalid migration direction: %s (Migrate only goes up; use Down to reverse)", direction)
	}
	return applyPending(ctx, pool, os.Stdout)
}

func applyPending(ctx context.Context, pool *pgxpool.Pool, out io.Writer) error {
	const suffix = ".up.sql"
	migrationDir := findMigrationDir()
	if migrationDir == "" {
		return fmt.Errorf("cannot find migrations directory")
	}
	if pending, err := Pending(ctx, pool); err != nil {
		return err
	} else if len(pending) == 0 {
		return nil
	}

	conn, release, err := lockForMigration(ctx, pool, out)
	if err != nil {
		return err
	}
	defer release()

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version VARCHAR(255) PRIMARY KEY,
		applied_at TIMESTAMPTZ DEFAULT NOW()
	)`); err != nil {
		return fmt.Errorf("create migrations table: %w", err)
	}

	// Read under the lock: another command may have applied some, or all, of
	// what was pending a moment ago.
	pending, err := Pending(ctx, conn)
	if err != nil {
		return err
	}
	for _, version := range pending {
		sql, err := os.ReadFile(filepath.Join(migrationDir, version+suffix))
		if err != nil {
			return fmt.Errorf("read %s: %w", version+suffix, err)
		}
		if strings.TrimSpace(string(sql)) == "" {
			continue
		}
		fmt.Fprintf(out, "Applying migration %s (up)...\n", version)
		if err := applyOne(ctx, conn, version, string(sql)); err != nil {
			return err
		}
	}
	return nil
}

// applyOne runs one up file and records it in one transaction, so a failure
// leaves nothing of the migration behind. The record's primary key is a
// second guard: a migration that is already recorded cannot be committed
// again.
func applyOne(ctx context.Context, db querier, version, sql string) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op once committed
	if _, err := tx.Exec(ctx, sql); err != nil {
		return fmt.Errorf("execute %s.up.sql: %w", version, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
		return fmt.Errorf("record migration %s: %w", version, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit %s: %w", version, err)
	}
	return nil
}

func findMigrationDir() string {
	for _, dir := range []string{"migrations", "/migrations", "/app/migrations"} {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}
