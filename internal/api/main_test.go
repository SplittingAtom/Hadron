package api_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/database"
)

// testPool backs every API integration test in this package. It stays nil when
// HADRON_TEST_DATABASE_URL is unset, in which case newTestServer skips each
// test — the tests report SKIP rather than silently passing.
//
// Point HADRON_TEST_DATABASE_URL at a throwaway database: the suite migrates it
// on startup and leaves its data behind. `make test-integration` provisions one.
var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	dsn := os.Getenv("HADRON_TEST_DATABASE_URL")
	if dsn == "" {
		os.Exit(m.Run())
	}

	// database.Migrate locates migrations relative to the working directory,
	// which `go test` sets to this package's directory.
	if err := os.Chdir("../.."); err != nil {
		fmt.Fprintf(os.Stderr, "chdir to repo root: %v\n", err)
		os.Exit(1)
	}

	// The request-logging middleware would otherwise interleave a line per
	// request with the test output.
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))

	os.Setenv("DATABASE_URL", dsn)
	ctx := context.Background()

	pool, err := database.Connect(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect to test database: %v\n", err)
		os.Exit(1)
	}

	if err := database.Migrate(ctx, pool, "up"); err != nil {
		fmt.Fprintf(os.Stderr, "migrate test database: %v\n", err)
		pool.Close()
		os.Exit(1)
	}

	testPool = pool
	code := m.Run()
	pool.Close()
	os.Exit(code)
}
