package repository_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

// testPool is a scratch database with every migration applied, created on the
// server HADRON_TEST_DATABASE_URL names and dropped when the tests end. The
// other packages' tests run at the same time against that server, so this
// package does not share their database. It stays nil when the variable is
// unset, and every test that needs it skips.
var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	dsn := os.Getenv("HADRON_TEST_DATABASE_URL")
	if dsn == "" {
		os.Exit(m.Run())
	}
	code, err := runWithDatabase(m, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repository tests: %v\n", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func runWithDatabase(m *testing.M, dsn string) (int, error) {
	// database.Migrate finds migrations relative to the working directory.
	if err := os.Chdir("../.."); err != nil {
		return 0, fmt.Errorf("chdir to repo root: %w", err)
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return 0, fmt.Errorf("connect: %w", err)
	}
	defer admin.Close()

	name := fmt.Sprintf("hadron_repo_%d", os.Getpid())
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		return 0, fmt.Errorf("create database: %w", err)
	}
	defer admin.Exec(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)

	u, err := url.Parse(dsn)
	if err != nil {
		return 0, fmt.Errorf("parse dsn: %w", err)
	}
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		return 0, fmt.Errorf("connect to %s: %w", name, err)
	}
	defer pool.Close()

	// Migrate prints a line per migration; keep it out of the test output.
	stdout := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull)
	err = database.Migrate(ctx, pool, "up")
	os.Stdout = stdout
	if err != nil {
		return 0, fmt.Errorf("migrate: %w", err)
	}

	testPool = pool
	return m.Run(), nil
}

func pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testPool == nil {
		t.Skip("HADRON_TEST_DATABASE_URL not set; skipping repository test")
	}
	return testPool
}

// closedPool is a pool that refuses every query, for the paths that hand a
// database failure back to the caller.
func closedPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.NewWithConfig(context.Background(), pool(t).Config())
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
	return p
}

var projectSeq atomic.Int64

// newProject creates a project with a code of its own, or with none when
// coded is false.
func newProject(t *testing.T, coded bool) *models.Project {
	t.Helper()
	n := projectSeq.Add(1)
	p := &models.Project{Name: fmt.Sprintf("Project %d", n), Slug: fmt.Sprintf("project-%d", n)}
	if coded {
		p.Code = fmt.Sprintf("P%d", n)
	}
	if err := repository.NewProjectRepo(pool(t)).Create(context.Background(), p); err != nil {
		t.Fatalf("create project: %v", err)
	}
	return p
}

func newTicket(t *testing.T, projectID uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool(t).QueryRow(context.Background(),
		`INSERT INTO tickets (project_id, title, description) VALUES ($1, 'A ticket', 'd') RETURNING id`,
		projectID).Scan(&id); err != nil {
		t.Fatalf("create ticket: %v", err)
	}
	return id
}

func newLane(t *testing.T, projectID uuid.UUID) *models.Lane {
	t.Helper()
	l := &models.Lane{Name: "A lane"}
	if err := repository.NewLaneRepo(pool(t)).Create(context.Background(), projectID, l); err != nil {
		t.Fatalf("create lane: %v", err)
	}
	return l
}

func newWave(t *testing.T, laneID uuid.UUID) *models.Wave {
	t.Helper()
	w := &models.Wave{}
	if err := repository.NewWaveRepo(pool(t)).Create(context.Background(), laneID, w); err != nil {
		t.Fatalf("create wave: %v", err)
	}
	return w
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := pool(t).Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func count(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	if err := pool(t).QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}
