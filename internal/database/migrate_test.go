package database

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMain(m *testing.M) {
	// The migrations are found relative to the working directory.
	if err := os.Chdir("../.."); err != nil {
		fmt.Fprintf(os.Stderr, "chdir to repo root: %v\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestParseMigrateArgs(t *testing.T) {
	good := map[string]migrateCommand{
		"up":                             {action: "up"},
		"status":                         {action: "status"},
		"down":                           {action: "down"},
		"down 3":                         {action: "down", down: DownOptions{Count: 3}},
		"down --dry-run":                 {action: "down", down: DownOptions{DryRun: true}},
		"down --to 012_soft_delete":      {action: "down", down: DownOptions{To: "012_soft_delete"}},
		"down --to=012_soft_delete":      {action: "down", down: DownOptions{To: "012_soft_delete"}},
		"down --dry-run --to 001_x":      {action: "down", down: DownOptions{To: "001_x", DryRun: true}},
		"down --all":                     {action: "down", down: DownOptions{All: true}},
		"down 14 --all --dry-run":        {action: "down", down: DownOptions{Count: 14, All: true, DryRun: true}},
		"down --all 14":                  {action: "down", down: DownOptions{Count: 14, All: true}},
		"down --dry-run 2":               {action: "down", down: DownOptions{Count: 2, DryRun: true}},
		"down --to 012_soft_delete 	":    {action: "down", down: DownOptions{To: "012_soft_delete"}},
		"down    2":                      {action: "down", down: DownOptions{Count: 2}},
		"down --to 9 --dry-run":          {action: "down", down: DownOptions{To: "9", DryRun: true}},
		"down --dry-run --dry-run --all": {action: "down", down: DownOptions{All: true, DryRun: true}},
	}
	for line, want := range good {
		got, err := parseMigrateArgs(strings.Fields(line))
		if err != nil || got != want {
			t.Errorf("%q = %+v, %v; want %+v", line, got, err, want)
		}
	}

	bad := map[string]string{
		"":                          "needs a direction",
		"sideways":                  `unknown migrate command "sideways"`,
		"up 3":                      "takes no arguments",
		"status --all":              "takes no arguments",
		"down 0":                    "1 or more",
		"down 2 3":                  "more than one count",
		"down 012_soft_delete":      "--to 012_soft_delete",
		"down --to":                 "--to needs a version",
		"down --to --all":           "--to needs a version",
		"down --to=":                "--to needs a version",
		"down --to a --to b":        "--to given twice",
		"down 2 --to 012_x":         "a count or --to",
		"down --to 012_x --all":     "--to or --all",
		"down --force":              `unknown option "--force"`,
		"down -1":                   `unknown option "-1"`,
		"down --all=yes":            `unknown option "--all=yes"`,
		"down --dry-run=1":          `unknown option "--dry-run=1"`,
		"down 99999999999999999999": "not a count",
	}
	for line, want := range bad {
		if _, err := parseMigrateArgs(strings.Fields(line)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want it to mention %q", line, err, want)
		}
	}
}

func TestPlanDown(t *testing.T) {
	applied := []string{"001_a", "002_b", "003_c", "004_d"}
	known := map[string]bool{"001_a": true, "002_b": true, "003_c": true, "004_d": true, "005_e": true}

	plans := []struct {
		opts DownOptions
		want []string
	}{
		{DownOptions{}, []string{"004_d"}},
		{DownOptions{DryRun: true}, []string{"004_d"}},
		{DownOptions{Count: 3}, []string{"004_d", "003_c", "002_b"}},
		{DownOptions{To: "002_b"}, []string{"004_d", "003_c"}},
		{DownOptions{To: "001_a"}, []string{"004_d", "003_c", "002_b"}},
		{DownOptions{To: "004_d"}, []string{}},
		{DownOptions{All: true}, []string{"004_d", "003_c", "002_b", "001_a"}},
		{DownOptions{All: true, Count: 4}, []string{"004_d", "003_c", "002_b", "001_a"}},
	}
	for _, c := range plans {
		got, err := planDown(applied, known, c.opts)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%+v = %v, %v; want %v", c.opts, got, err, c.want)
		}
	}

	refused := []struct {
		applied []string
		opts    DownOptions
		want    string
	}{
		{applied, DownOptions{Count: 5}, "only 4 applied"},
		{applied, DownOptions{Count: 4}, "--all"},
		{applied[:1], DownOptions{}, "--all"},
		{applied, DownOptions{To: "012_nope"}, `unknown migration "012_nope"`},
		{applied, DownOptions{To: "002"}, `unknown migration "002"`},
		{applied, DownOptions{To: "005_e"}, "005_e is not applied"},
		{applied, DownOptions{All: true, Count: 2}, "all 4 applied"},
		{nil, DownOptions{}, "no migrations are applied"},
		{nil, DownOptions{Count: 2}, "no migrations are applied"},
		{nil, DownOptions{To: "001_a"}, "001_a is not applied"},
		{append(applied[:4:4], "006_f"), DownOptions{}, "no down file"},
		{append(applied[:4:4], "006_f"), DownOptions{Count: 2}, "no down file"},
	}
	for _, c := range refused {
		got, err := planDown(c.applied, known, c.opts)
		if err == nil || !strings.Contains(err.Error(), c.want) || got != nil {
			t.Errorf("%v %+v = %v, %v; want it refused mentioning %q", c.applied, c.opts, got, err, c.want)
		}
	}

	// With nothing applied, --all has nothing to do and says so without failing.
	if got, err := planDown(nil, known, DownOptions{All: true}); err != nil || len(got) != 0 {
		t.Errorf("--all on an empty database = %v, %v", got, err)
	}
}

func TestMigrateOnlyGoesUp(t *testing.T) {
	// The pool is never reached: the direction is refused first.
	if err := Migrate(context.Background(), nil, "down"); err == nil || !strings.Contains(err.Error(), "use Down") {
		t.Fatalf("err = %v", err)
	}
}

var scratchSeq atomic.Int64

// scratchDatabase creates a database on the test server, drops it when the
// test ends, and returns its connection string.
func scratchDatabase(t *testing.T) string {
	t.Helper()
	admin := os.Getenv("HADRON_TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("HADRON_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("hadron_migrate_%d_%d", os.Getpid(), scratchSeq.Add(1))
	if _, err := adminPool.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		adminPool.Exec(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
		adminPool.Close()
	})
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

// migrateUp applies every migration, keeping the line Migrate prints for each
// out of the test output.
func migrateUp(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	stdout := os.Stdout
	os.Stdout, _ = os.Open(os.DevNull)
	err := Migrate(context.Background(), pool, "up")
	os.Stdout = stdout
	if err != nil {
		t.Fatalf("migrate up: %v", err)
	}
}

// migratedDatabase returns a database with every migration applied and one
// project in it, and the versions applied, oldest first.
func migratedDatabase(t *testing.T) (*pgxpool.Pool, []string) {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	migrateUp(t, pool)
	// The project has a key because 009's down file refuses a project without one.
	if _, err := pool.Exec(ctx, `WITH p AS (
	       INSERT INTO projects (name, slug, code) VALUES ('Kept', 'kept', 'KEPT') RETURNING id)
	     INSERT INTO project_api_keys (project_id, name, key_prefix, key_hash)
	     SELECT id, 'default', 'hdn_kept', 'not-a-real-hash' FROM p`); err != nil {
		t.Fatal(err)
	}
	all := appliedNow(t, pool)
	if len(all) < 14 {
		t.Fatalf("only %d migrations applied", len(all))
	}
	return pool, all
}

func appliedNow(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	versions, err := appliedVersions(context.Background(), pool)
	if err != nil {
		t.Fatal(err)
	}
	return versions
}

func projectCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM projects`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The bug: `migrate down` with no argument reversed every migration.
func TestDownReversesOneMigration(t *testing.T) {
	ctx := context.Background()
	pool, all := migratedDatabase(t)
	newest := all[len(all)-1]

	var out bytes.Buffer
	if err := Down(ctx, pool, DownOptions{}, &out); err != nil {
		t.Fatal(err)
	}
	if got := appliedNow(t, pool); !slices.Equal(got, all[:len(all)-1]) {
		t.Fatalf("applied after one down = %v", got)
	}
	if projectCount(t, pool) != 1 {
		t.Error("the project did not survive a one-step down")
	}
	text := out.String()
	for _, want := range []string{
		"Reversing 1 migration, newest first:\n  " + newest + "\n",
		"Newest migration left applied: " + all[len(all)-2] + "\n",
		"Reversed 1 migration.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
	// The plan is printed before anything is reversed.
	if strings.Index(text, "Newest migration left applied") > strings.Index(text, "Reversing migration "+newest+"...") {
		t.Errorf("the plan came after the work:\n%s", text)
	}

	// Up brings it back.
	migrateUp(t, pool)
	if got := appliedNow(t, pool); !slices.Equal(got, all) {
		t.Fatalf("applied after up = %v", got)
	}
}

func TestDownByCountAndTarget(t *testing.T) {
	ctx := context.Background()
	pool, all := migratedDatabase(t)
	n := len(all)

	var out bytes.Buffer
	if err := Down(ctx, pool, DownOptions{Count: 2}, &out); err != nil {
		t.Fatal(err)
	}
	if got := appliedNow(t, pool); !slices.Equal(got, all[:n-2]) {
		t.Fatalf("applied after down 2 = %v", got)
	}
	if want := "Reversing 2 migrations, newest first:\n  " + all[n-1] + "\n  " + all[n-2] + "\n"; !strings.Contains(out.String(), want) {
		t.Errorf("output lacks %q:\n%s", want, out.String())
	}

	// --to leaves the target applied.
	target := all[n-5]
	out.Reset()
	if err := Down(ctx, pool, DownOptions{To: target}, &out); err != nil {
		t.Fatal(err)
	}
	if got := appliedNow(t, pool); !slices.Equal(got, all[:n-4]) {
		t.Fatalf("applied after --to %s = %v", target, got)
	}
	if !strings.Contains(out.String(), "Reversing 2 migrations") {
		t.Errorf("output:\n%s", out.String())
	}

	// Already there: nothing to do, and no error.
	out.Reset()
	if err := Down(ctx, pool, DownOptions{To: target}, &out); err != nil || !strings.Contains(out.String(), "Nothing to reverse.") {
		t.Fatalf("--to the newest applied: %v\n%s", err, out.String())
	}
	if projectCount(t, pool) != 1 {
		t.Error("the project did not survive")
	}
}

func TestDownRefusesAndChangesNothing(t *testing.T) {
	ctx := context.Background()
	pool, all := migratedDatabase(t)
	n := len(all)
	// One migration is reversed first, so that "known but not applied" exists.
	if err := Down(ctx, pool, DownOptions{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	before := appliedNow(t, pool)

	for _, c := range []struct {
		opts DownOptions
		want string
	}{
		{DownOptions{Count: n - 1}, "--all"}, // everything that is applied
		{DownOptions{Count: n}, fmt.Sprintf("only %d applied", n-1)},
		{DownOptions{To: "999_never"}, "unknown migration"},
		{DownOptions{To: all[n-1]}, "is not applied"},
		{DownOptions{All: true, Count: 3}, "--all reverses all"},
	} {
		var out bytes.Buffer
		err := Down(ctx, pool, c.opts, &out)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: err = %v, want it to mention %q", c.opts, err, c.want)
		}
		if out.Len() != 0 {
			t.Errorf("%+v: a refusal printed a plan:\n%s", c.opts, out.String())
		}
		if got := appliedNow(t, pool); !slices.Equal(got, before) {
			t.Fatalf("%+v: a refused down changed the applied migrations to %v", c.opts, got)
		}
	}
	if projectCount(t, pool) != 1 {
		t.Error("the project did not survive the refusals")
	}
}

func TestDownDryRun(t *testing.T) {
	ctx := context.Background()
	pool, all := migratedDatabase(t)
	n := len(all)

	var out bytes.Buffer
	if err := Down(ctx, pool, DownOptions{Count: 3, DryRun: true}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "Would reverse 3 migrations, newest first:\n  "+all[n-1]+"\n  "+all[n-2]+"\n  "+all[n-3]+"\n") ||
		!strings.Contains(text, "Dry run: nothing was changed.") || strings.Contains(text, "Reversing") {
		t.Errorf("output:\n%s", text)
	}

	// A dry run of --all says what would be lost, and still changes nothing.
	out.Reset()
	if err := Down(ctx, pool, DownOptions{All: true, DryRun: true}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "all data in it is lost") {
		t.Errorf("output:\n%s", out.String())
	}
	// Without --all a dry run of everything is refused like the real thing.
	if err := Down(ctx, pool, DownOptions{Count: n, DryRun: true}, &out); err == nil || !strings.Contains(err.Error(), "--all") {
		t.Errorf("err = %v", err)
	}
	if got := appliedNow(t, pool); !slices.Equal(got, all) {
		t.Fatalf("a dry run changed the applied migrations to %v", got)
	}
	if projectCount(t, pool) != 1 {
		t.Error("the project did not survive a dry run")
	}
}

func TestDownAll(t *testing.T) {
	ctx := context.Background()
	pool, all := migratedDatabase(t)

	var out bytes.Buffer
	if err := Down(ctx, pool, DownOptions{All: true}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		fmt.Sprintf("Reversing %d migrations, newest first:", len(all)),
		"Newest migration left applied: none: the database will be empty",
		"Every table is dropped and all data in it is lost:",
		"1 rows",
		"  tickets ",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
	if got := appliedNow(t, pool); len(got) != 0 {
		t.Fatalf("applied after --all = %v", got)
	}
	var tables int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_tables
	   WHERE schemaname = current_schema() AND tablename <> 'schema_migrations'`).Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("%d tables left, %v", tables, err)
	}

	// Empty: a plain down has nothing to reverse, and --all says so quietly.
	if err := Down(ctx, pool, DownOptions{}, &out); err == nil || !strings.Contains(err.Error(), "no migrations are applied") {
		t.Errorf("err = %v", err)
	}
	out.Reset()
	if err := Down(ctx, pool, DownOptions{All: true}, &out); err != nil || out.String() != "Nothing to reverse.\n" {
		t.Errorf("--all on an empty database: %v\n%s", err, out.String())
	}

	// The schema comes back whole.
	migrateUp(t, pool)
	if got := appliedNow(t, pool); !slices.Equal(got, all) {
		t.Fatalf("applied after up = %v", got)
	}
}

// A failing down file leaves its migration recorded as applied.
func TestReverseOneIsAtomic(t *testing.T) {
	ctx := context.Background()
	pool, all := migratedDatabase(t)
	newest := all[len(all)-1]

	err := reverseOne(ctx, pool, newest, `DROP TABLE projects CASCADE; SELECT no_such_function();`)
	if err == nil || !strings.Contains(err.Error(), newest+".down.sql") {
		t.Fatalf("err = %v", err)
	}
	if got := appliedNow(t, pool); !slices.Equal(got, all) {
		t.Fatalf("applied = %v", got)
	}
	if projectCount(t, pool) != 1 {
		t.Error("the failed down file was not rolled back")
	}
	// A down file with nothing in it still removes the record.
	if err := reverseOne(ctx, pool, newest, "  \n"); err != nil {
		t.Fatal(err)
	}
	if got := appliedNow(t, pool); !slices.Equal(got, all[:len(all)-1]) {
		t.Fatalf("applied = %v", got)
	}
}

func TestStatus(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	// A database no migration has touched: nothing applied, and status creates nothing.
	var out bytes.Buffer
	if err := Status(ctx, pool, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "Applied (0):\nPending (") || !strings.Contains(out.String(), "  001_initial_schema\n") {
		t.Errorf("output:\n%s", out.String())
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatalf("status created schema_migrations (%v, %v)", exists, err)
	}
	if err := Down(ctx, pool, DownOptions{}, &out); err == nil || !strings.Contains(err.Error(), "no migrations are applied") {
		t.Errorf("down on an untouched database: %v", err)
	}

	migrateUp(t, pool)
	if err := Down(ctx, pool, DownOptions{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	all := appliedNow(t, pool)
	out.Reset()
	if err := Status(ctx, pool, &out); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("Applied (%d):\n  %s\n", len(all), strings.Join(all, "\n  "))
	if !strings.HasPrefix(out.String(), want) || !strings.Contains(out.String(), "Pending (1):\n  ") {
		t.Errorf("output:\n%s\nwant it to start:\n%s", out.String(), want)
	}
}

func TestRunMigrate(t *testing.T) {
	ctx := context.Background()

	// Bad arguments are refused with the usage before the database is opened.
	connected := false
	noConnect := func(context.Context) (*pgxpool.Pool, error) {
		connected = true
		return nil, errors.New("unreachable")
	}
	for _, args := range [][]string{nil, {"sideways"}, {"down", "--force"}, {"down", "2", "--to", "x"}} {
		err := RunMigrate(ctx, args, &bytes.Buffer{}, noConnect)
		if err == nil || !strings.Contains(err.Error(), "Usage: hadron migrate up") {
			t.Errorf("%v: err = %v", args, err)
		}
	}
	if connected {
		t.Fatal("the database was opened for arguments that were refused")
	}
	if err := RunMigrate(ctx, []string{"down"}, &bytes.Buffer{}, noConnect); err == nil ||
		!strings.Contains(err.Error(), "connect to database: unreachable") {
		t.Fatalf("err = %v", err)
	}

	dsn := scratchDatabase(t)
	connect := func(ctx context.Context) (*pgxpool.Pool, error) { return pgxpool.New(ctx, dsn) }
	run := func(args ...string) (string, error) {
		t.Helper()
		var out bytes.Buffer
		stdout := os.Stdout
		os.Stdout, _ = os.Open(os.DevNull) // the line Migrate prints per migration
		err := RunMigrate(ctx, args, &out, connect)
		os.Stdout = stdout
		return out.String(), err
	}

	if out, err := run("up"); err != nil || out != "Migration up completed successfully\n" {
		t.Fatalf("up: %v\n%s", err, out)
	}
	out, err := run("status")
	if err != nil || !strings.Contains(out, "Pending (0):") {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if out, err = run("down", "--dry-run"); err != nil || !strings.Contains(out, "Would reverse 1 migration,") {
		t.Fatalf("down --dry-run: %v\n%s", err, out)
	}
	if out, err = run("down"); err != nil || !strings.Contains(out, "Reversed 1 migration.") {
		t.Fatalf("down: %v\n%s", err, out)
	}
	if out, err = run("status"); err != nil || !strings.Contains(out, "Pending (1):") {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if _, err = run("down", "99"); err == nil || !strings.HasPrefix(err.Error(), "migrate down: cannot reverse 99 migrations") {
		t.Fatalf("down 99: %v", err)
	}
	if out, err = run("down", "--all"); err != nil || !strings.Contains(out, "all data in it is lost") {
		t.Fatalf("down --all: %v\n%s", err, out)
	}
}
