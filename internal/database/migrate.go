package database

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MigrateUsage is printed when `hadron migrate` is called wrongly.
const MigrateUsage = `Usage: hadron migrate up
       hadron migrate down [<count> | --to <version> | --all] [--dry-run]
       hadron migrate status

  up       apply every pending migration
  down     reverse the newest applied migration, and only that one
             <count>         reverse that many, newest first
             --to <version>  reverse everything newer than <version>, which stays applied
             --all           reverse every migration: drops every table and all data
             --dry-run       print what would be reversed and change nothing
  status   list the applied and the pending migrations`

// DownOptions says how far Down reverses. The zero value reverses one
// migration, the newest applied.
type DownOptions struct {
	// Count is how many migrations to reverse, newest first. Zero means it
	// was not given.
	Count int
	// To is a version to go down to. It stays applied; everything newer is
	// reversed.
	To string
	// All allows reversing every applied migration, which empties the
	// database. Without it Down refuses to.
	All bool
	// DryRun prints the plan and changes nothing.
	DryRun bool
}

type migrateCommand struct {
	action string // up, down or status
	down   DownOptions
}

// parseMigrateArgs reads the arguments after `hadron migrate`.
func parseMigrateArgs(args []string) (migrateCommand, error) {
	if len(args) == 0 {
		return migrateCommand{}, errors.New("migrate needs a direction")
	}
	cmd := migrateCommand{action: args[0]}
	rest := args[1:]
	switch cmd.action {
	case "up", "status":
		if len(rest) > 0 {
			return cmd, fmt.Errorf("migrate %s takes no arguments, got %q", cmd.action, rest[0])
		}
		return cmd, nil
	case "down":
	default:
		return cmd, fmt.Errorf("unknown migrate command %q", cmd.action)
	}

	opts := &cmd.down
	toGiven := false
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		value, hasValue := "", false
		if name, v, ok := strings.Cut(arg, "="); ok && strings.HasPrefix(arg, "--") {
			arg, value, hasValue = name, v, true
		}
		switch {
		case arg == "--all" && !hasValue:
			opts.All = true
		case arg == "--dry-run" && !hasValue:
			opts.DryRun = true
		case arg == "--to":
			if toGiven {
				return cmd, errors.New("--to given twice")
			}
			if !hasValue {
				if i+1 >= len(rest) {
					return cmd, errors.New("--to needs a version, as in --to 012_soft_delete")
				}
				i++
				value = rest[i]
			}
			if value == "" || strings.HasPrefix(value, "-") {
				return cmd, errors.New("--to needs a version, as in --to 012_soft_delete")
			}
			opts.To, toGiven = value, true
		case strings.HasPrefix(arg, "-"):
			return cmd, fmt.Errorf("unknown option %q", rest[i])
		default:
			n, err := strconv.Atoi(arg)
			if err != nil {
				return cmd, fmt.Errorf("%q is not a count; to name a version use --to %s", arg, arg)
			}
			if n < 1 {
				return cmd, errors.New("the count must be 1 or more")
			}
			if opts.Count != 0 {
				return cmd, errors.New("more than one count given")
			}
			opts.Count = n
		}
	}
	if toGiven && opts.Count != 0 {
		return cmd, errors.New("give a count or --to, not both")
	}
	if toGiven && opts.All {
		return cmd, errors.New("give --to or --all, not both")
	}
	return cmd, nil
}

// planDown returns the versions to reverse, newest first, or the reason
// nothing may be reversed. applied is in ascending order; known holds every
// version that has a down file.
func planDown(applied []string, known map[string]bool, opts DownOptions) ([]string, error) {
	n := 1
	switch {
	case opts.To != "":
		at := slices.Index(applied, opts.To)
		if at < 0 {
			if !known[opts.To] {
				return nil, fmt.Errorf("unknown migration %q: give the full version, as `hadron migrate status` lists it", opts.To)
			}
			return nil, fmt.Errorf("migration %s is not applied, so there is nothing to go down to", opts.To)
		}
		n = len(applied) - 1 - at
	case opts.All:
		if opts.Count != 0 && opts.Count != len(applied) {
			return nil, fmt.Errorf("--all reverses all %d applied migrations, but the count given is %d", len(applied), opts.Count)
		}
		n = len(applied)
	case opts.Count != 0:
		n = opts.Count
	}

	switch {
	case len(applied) == 0 && !opts.All:
		return nil, errors.New("no migrations are applied; there is nothing to reverse")
	case n > len(applied):
		return nil, fmt.Errorf("cannot reverse %d migrations: only %d applied", n, len(applied))
	case n == len(applied) && !opts.All:
		return nil, fmt.Errorf("reversing %s would reverse every applied migration and leave an empty database: "+
			"every table and all data in it would be dropped. If that is what you want, say so with --all",
			countMigrations(n))
	}

	plan := make([]string, 0, n)
	for i := len(applied) - 1; i >= len(applied)-n; i-- {
		if !known[applied[i]] {
			return nil, fmt.Errorf("migration %s is applied but this binary has no down file for it; "+
				"use the hadron version that applied it", applied[i])
		}
		plan = append(plan, applied[i])
	}
	return plan, nil
}

func countMigrations(n int) string {
	if n == 1 {
		return "1 migration"
	}
	return fmt.Sprintf("%d migrations", n)
}

// appliedVersions returns the applied migrations in ascending order. It
// creates nothing: a database no migration has touched has none.
func appliedVersions(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	// to_regclass answers NULL when the table does not exist.
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, fmt.Errorf("query database: %w", err)
	}
	if !exists {
		return nil, nil
	}
	rows, _ := pool.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	versions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("query applied migrations: %w", err)
	}
	return versions, nil
}

// Down reverses migrations, newest first: one unless opts says otherwise. It
// writes the versions it will reverse to out before it touches the database,
// and when opts cannot be met it returns an error and changes nothing.
// Emptying the database (reversing every applied migration) needs opts.All.
func Down(ctx context.Context, pool *pgxpool.Pool, opts DownOptions, out io.Writer) error {
	const suffix = ".down.sql"
	dir := findMigrationDir()
	entries, err := os.ReadDir(dir) // an empty name (none found) fails here
	if err != nil {
		return fmt.Errorf("read migrations directory: %w", err)
	}
	known := map[string]bool{}
	for _, e := range entries {
		if version, ok := strings.CutSuffix(e.Name(), suffix); ok {
			known[version] = true
		}
	}
	applied, err := appliedVersions(ctx, pool)
	if err != nil {
		return err
	}
	plan, err := planDown(applied, known, opts)
	if err != nil {
		return err
	}

	if len(plan) == 0 {
		fmt.Fprintln(out, "Nothing to reverse.")
		return nil
	}
	verb := "Reversing"
	if opts.DryRun {
		verb = "Would reverse"
	}
	fmt.Fprintf(out, "%s %s, newest first:\n", verb, countMigrations(len(plan)))
	for _, version := range plan {
		fmt.Fprintf(out, "  %s\n", version)
	}
	left := "none: the database will be empty"
	if len(plan) < len(applied) {
		left = applied[len(applied)-len(plan)-1]
	}
	fmt.Fprintf(out, "Newest migration left applied: %s\n", left)
	if len(plan) == len(applied) {
		if err := printLoss(ctx, pool, out); err != nil {
			return err
		}
	}
	if opts.DryRun {
		fmt.Fprintln(out, "Dry run: nothing was changed.")
		return nil
	}

	for _, version := range plan {
		sql, err := os.ReadFile(filepath.Join(dir, version+suffix))
		if err != nil {
			return fmt.Errorf("read %s: %w", version+suffix, err)
		}
		fmt.Fprintf(out, "Reversing migration %s...\n", version)
		if err := reverseOne(ctx, pool, version, string(sql)); err != nil {
			return err
		}
	}
	fmt.Fprintf(out, "Reversed %s.\n", countMigrations(len(plan)))
	return nil
}

// reverseOne runs one down file and removes its record in one transaction, so
// a failure leaves the migration applied.
func reverseOne(ctx context.Context, pool *pgxpool.Pool, version, sql string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op once committed
	if strings.TrimSpace(sql) != "" {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return fmt.Errorf("execute %s.down.sql: %w", version, err)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM schema_migrations WHERE version = $1`, version); err != nil {
		return fmt.Errorf("record migration %s: %w", version, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit %s: %w", version, err)
	}
	return nil
}

// printLoss lists the tables that reversing every migration drops, with the
// number of rows in each.
func printLoss(ctx context.Context, pool *pgxpool.Pool, out io.Writer) error {
	rows, _ := pool.Query(ctx, `SELECT tablename FROM pg_tables
	   WHERE schemaname = current_schema() AND tablename <> 'schema_migrations' ORDER BY tablename`)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("list tables: %w", err)
	}
	fmt.Fprintln(out, "This reverses every migration. Every table is dropped and all data in it is lost:")
	for _, table := range tables {
		var count int64
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+pgx.Identifier{table}.Sanitize()).Scan(&count); err != nil {
			return fmt.Errorf("count %s: %w", table, err)
		}
		fmt.Fprintf(out, "  %-28s %d rows\n", table, count)
	}
	return nil
}

// Status writes the applied and the pending migrations to out.
func Status(ctx context.Context, pool *pgxpool.Pool, out io.Writer) error {
	applied, err := appliedVersions(ctx, pool)
	if err != nil {
		return err
	}
	pending, err := Pending(ctx, pool)
	if err != nil {
		return err
	}
	for _, group := range []struct {
		name     string
		versions []string
	}{{"Applied", applied}, {"Pending", pending}} {
		fmt.Fprintf(out, "%s (%d):\n", group.name, len(group.versions))
		for _, version := range group.versions {
			fmt.Fprintf(out, "  %s\n", version)
		}
	}
	return nil
}

// RunMigrate is `hadron migrate`: args are the arguments after it. The
// arguments are checked before the database is opened.
func RunMigrate(ctx context.Context, args []string, out io.Writer,
	connect func(context.Context) (*pgxpool.Pool, error)) error {
	cmd, err := parseMigrateArgs(args)
	if err != nil {
		return fmt.Errorf("%w\n%s", err, MigrateUsage)
	}
	pool, err := connect(ctx)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()

	switch cmd.action {
	case "up":
		if err := Migrate(ctx, pool, "up"); err != nil {
			return fmt.Errorf("migration up failed: %w", err)
		}
		fmt.Fprintln(out, "Migration up completed successfully")
		return nil
	case "status":
		return Status(ctx, pool, out)
	default:
		if err := Down(ctx, pool, cmd.down, out); err != nil {
			return fmt.Errorf("migrate down: %w", err)
		}
		return nil
	}
}
