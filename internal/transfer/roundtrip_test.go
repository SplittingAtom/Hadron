package transfer

import (
	"bytes"
	"context"
	"testing"
)

// TestRoundTrip is the central guarantee of a project move: export a project,
// import it into another instance, export it again, and the two exports hold
// identical data. Every id, display id, counter, timestamp and hashed key
// survives.
func TestRoundTrip(t *testing.T) {
	ctx := context.Background()
	source := newDatabase(t, true)
	target := newDatabase(t, true)
	project := seed(t, newInstance(t, source), "moved", "MVD")

	first, err := Export(ctx, source, project.Slug)
	if err != nil {
		t.Fatalf("export from source: %v", err)
	}

	// Every table a project owns must be exercised by the seed, or the
	// comparison proves nothing for that table.
	for _, tbl := range tables {
		if first.Counts[tbl.Name] == 0 {
			t.Fatalf("the seeded project has no rows in %s; the round trip would not cover it", tbl.Name)
		}
	}

	// Go through the file, as a real move does.
	var file bytes.Buffer
	if err := Write(&file, first); err != nil {
		t.Fatalf("write export: %v", err)
	}
	loaded, err := Read(&file)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}

	result, err := Import(ctx, target, loaded, Options{})
	if err != nil {
		t.Fatalf("import into target: %v", err)
	}
	for name, want := range first.Counts {
		if got := result.Counts[name]; got != want {
			t.Errorf("imported %d rows into %s, the export holds %d", got, name, want)
		}
	}

	second, err := Export(ctx, target, project.Slug)
	if err != nil {
		t.Fatalf("export from target: %v", err)
	}
	if same, diff := Equal(first, second); !same {
		t.Fatalf("the export of the imported project differs from the original: %s", diff)
	}
}
