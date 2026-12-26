package transfer

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// connectTo returns a connect function for RunCLI that opens a new pool on the
// same database as pool (RunCLI closes the pool it is given).
func connectTo(pool *pgxpool.Pool) func(context.Context) (*pgxpool.Pool, error) {
	return func(ctx context.Context) (*pgxpool.Pool, error) {
		return pgxpool.New(ctx, pool.Config().ConnString())
	}
}

func TestCLIMovesAProject(t *testing.T) {
	ctx := context.Background()
	source := sharedSource(t, true)
	target := newDatabase(t, true)
	file := filepath.Join(t.TempDir(), "climove.json")

	var out bytes.Buffer
	if err := RunCLI(ctx, []string{"export", sharedSlug, "--out", file}, &out, connectTo(source)); err != nil {
		t.Fatalf("export: %v", err)
	}
	exported := out.String()
	for _, want := range []string{"exported project shared (schema ", "tickets              4", "project_api_keys     2", "execution_log"} {
		if !strings.Contains(exported, want) {
			t.Errorf("export output lacks %q:\n%s", want, exported)
		}
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("export file mode = %v, want 0600: it holds hashed keys", info.Mode().Perm())
	}

	out.Reset()
	if err := RunCLI(ctx, []string{"import", file}, &out, connectTo(target)); err != nil {
		t.Fatalf("import: %v", err)
	}
	imported := out.String()
	for _, want := range []string{"imported project shared", "tickets              4", "counts match the export"} {
		if !strings.Contains(imported, want) {
			t.Errorf("import output lacks %q:\n%s", want, imported)
		}
	}
	// The per-table lines of the two commands are the same, so they can be compared by eye or diff.
	if tableLines(exported) != tableLines(imported) {
		t.Errorf("count lines differ:\n%s\n---\n%s", exported, imported)
	}

	// A second import is refused and says why.
	err = RunCLI(ctx, []string{"import", file}, &out, connectTo(target))
	if err == nil || !strings.Contains(err.Error(), "already has a project") {
		t.Errorf("second import: err = %v", err)
	}
}

func tableLines(output string) string {
	var lines []string
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "  ") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func TestCLIImportWithCode(t *testing.T) {
	ctx := context.Background()
	source := sharedSource(t, false)
	target := newDatabase(t, true)

	// Without --out the file is <slug>.hadron-export.json in the working directory.
	const file = sharedSlug + ".hadron-export.json"
	t.Cleanup(func() { os.Remove(file) })

	var out bytes.Buffer
	if err := RunCLI(ctx, []string{"export", sharedSlug}, &out, connectTo(source)); err != nil {
		t.Fatalf("export: %v", err)
	}
	if err := RunCLI(ctx, []string{"import", file, "--code", "CCD"}, &out, connectTo(target)); err != nil {
		t.Fatalf("import: %v", err)
	}
	var n int
	target.QueryRow(ctx, `SELECT count(*) FROM tickets WHERE display_id LIKE 'CCD-%'`).Scan(&n)
	if n != 4 {
		t.Errorf("%d tickets numbered, want 4", n)
	}
}

// TestCLIStreams covers "-" for the file: export to standard output and import
// from standard input, which is how a project is loaded into a pod with
// `kubectl exec -i`, where no file can be copied in.
func TestCLIStreams(t *testing.T) {
	ctx := context.Background()
	source := sharedSource(t, true)
	target := newDatabase(t, true)

	var file, messages bytes.Buffer
	streams := Streams{Out: &file, Err: &messages}
	if err := RunCLIStreams(ctx, []string{"export", sharedSlug, "--out", "-"}, streams, connectTo(source)); err != nil {
		t.Fatalf("export: %v", err)
	}
	if !strings.HasPrefix(file.String(), "{") {
		t.Fatalf("standard output is not the export alone: %.80s", file.String())
	}
	if !strings.Contains(messages.String(), "exported project shared") {
		t.Errorf("the summary did not go to standard error: %q", messages.String())
	}

	var out bytes.Buffer
	streams = Streams{In: &file, Out: &out, Err: &messages}
	if err := RunCLIStreams(ctx, []string{"import", "-"}, streams, connectTo(target)); err != nil {
		t.Fatalf("import: %v", err)
	}
	if !strings.Contains(out.String(), "counts match the export") {
		t.Errorf("import output: %s", out.String())
	}
}

func TestCLIErrors(t *testing.T) {
	ctx := context.Background()
	neverConnect := func(context.Context) (*pgxpool.Pool, error) {
		return nil, errors.New("connect must not be called")
	}
	for _, args := range [][]string{
		nil,
		{"export"},
		{"frobnicate", "x"},
		{"export", "slug", "--nope"},
		{"export", "slug", "extra"},
		{"import", "file", "--nope"},
	} {
		err := RunCLI(ctx, args, &bytes.Buffer{}, neverConnect)
		if err == nil || !strings.Contains(err.Error(), "Usage:") {
			t.Errorf("args %v: err = %v, want usage", args, err)
		}
	}

	if err := RunCLI(ctx, []string{"import", "/no/such/file.json"}, &bytes.Buffer{}, neverConnect); err == nil ||
		!strings.Contains(err.Error(), "open export") {
		t.Errorf("missing file: err = %v", err)
	}

	notExport := filepath.Join(t.TempDir(), "x.json")
	os.WriteFile(notExport, []byte(`{"format":"other"}`), 0o600)
	if err := RunCLI(ctx, []string{"import", notExport}, &bytes.Buffer{}, neverConnect); err == nil ||
		!strings.Contains(err.Error(), "not a Hadron project export") {
		t.Errorf("wrong file: err = %v", err)
	}

	failing := func(context.Context) (*pgxpool.Pool, error) { return nil, errors.New("database is down") }
	if err := RunCLI(ctx, []string{"export", "slug"}, &bytes.Buffer{}, failing); err == nil ||
		!strings.Contains(err.Error(), "database is down") {
		t.Errorf("export without a database: err = %v", err)
	}

	if adminDSN != "" {
		pool := newDatabase(t, true)
		if err := RunCLI(ctx, []string{"export", "missing"}, &bytes.Buffer{}, connectTo(pool)); err == nil ||
			!strings.Contains(err.Error(), "no project with slug") {
			t.Errorf("unknown project: err = %v", err)
		}
		if err := RunCLI(ctx, []string{"export", "missing", "--out", "/no/such/dir/x.json"}, &bytes.Buffer{}, connectTo(pool)); err == nil {
			t.Errorf("unknown project to a bad path was accepted")
		}
	}
}
