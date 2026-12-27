package database

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pending returns the versions of the migrations that have not been applied,
// in order. A database that has never been migrated reports all of them.
func Pending(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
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
func Migrate(ctx context.Context, pool *pgxpool.Pool, direction string) error {
	if direction != "up" {
		return fmt.Errorf("invalid migration direction: %s (Migrate only goes up; use Down to reverse)", direction)
	}

	// Ensure schema_migrations table exists
	_, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version VARCHAR(255) PRIMARY KEY,
		applied_at TIMESTAMPTZ DEFAULT NOW()
	)`)
	if err != nil {
		return fmt.Errorf("create migrations table: %w", err)
	}

	// Find migration files
	suffix := "." + direction + ".sql"
	migrationDir := findMigrationDir()
	if migrationDir == "" {
		return fmt.Errorf("cannot find migrations directory")
	}

	entries, err := os.ReadDir(migrationDir)
	if err != nil {
		return fmt.Errorf("read migrations directory: %w", err)
	}

	var files []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), suffix) {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	// Get already-applied migrations
	applied := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("query applied migrations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return fmt.Errorf("scan migration version: %w", err)
		}
		applied[v] = true
	}

	for _, f := range files {
		version := strings.TrimSuffix(f, suffix)

		if applied[version] {
			continue
		}

		sql, err := os.ReadFile(filepath.Join(migrationDir, f))
		if err != nil {
			return fmt.Errorf("read %s: %w", f, err)
		}

		if strings.TrimSpace(string(sql)) == "" {
			continue
		}

		fmt.Printf("Applying migration %s (%s)...\n", version, direction)
		_, err = pool.Exec(ctx, string(sql))
		if err != nil {
			return fmt.Errorf("execute %s: %w", f, err)
		}

		_, err = pool.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version)
		if err != nil {
			return fmt.Errorf("record migration %s: %w", version, err)
		}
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
