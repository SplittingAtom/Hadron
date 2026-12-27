package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/database"
)

// testPool backs the tests that run a CLI command against the real router. It
// stays nil when HADRON_TEST_DATABASE_URL is unset, and those tests then skip.
//
// The tests get a database of their own on that server, created here and
// dropped at the end: `go test ./...` runs packages side by side, and two
// packages migrating one database at the same time would collide.
var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dsn := os.Getenv("HADRON_TEST_DATABASE_URL")
	if dsn == "" {
		return m.Run()
	}
	ctx := context.Background()

	// database.Migrate finds migrations relative to the working directory.
	if err := os.Chdir("../.."); err != nil {
		fmt.Fprintf(os.Stderr, "chdir to repo root: %v\n", err)
		return 1
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))

	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect to test database: %v\n", err)
		return 1
	}
	defer admin.Close()

	name := fmt.Sprintf("hadron_cli_%d", os.Getpid())
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		fmt.Fprintf(os.Stderr, "create %s: %v\n", name, err)
		return 1
	}
	defer admin.Exec(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)

	u, err := url.Parse(dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse test database url: %v\n", err)
		return 1
	}
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect to %s: %v\n", name, err)
		return 1
	}
	defer pool.Close()

	// Migrate prints a line per migration; keep it out of the test output.
	stdout := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull)
	err = database.Migrate(ctx, pool, "up")
	os.Stdout = stdout
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate %s: %v\n", name, err)
		return 1
	}

	testPool = pool
	return m.Run()
}
