package transfer

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/database"
)

// Options changes how a document is imported.
type Options struct {
	// Code gives a project that has no code one, and numbers its tickets in
	// creation order. It is refused for a project that already has a code.
	Code string
}

// Result reports what an import did.
type Result struct {
	Project ProjectRef
	// FromSchema and ToSchema are the export's schema version and the
	// target database's.
	FromSchema string
	ToSchema   string
	// Counts is the number of rows inserted per table.
	Counts map[string]int
	// Dropped lists exported columns (as table.column) that the target schema
	// no longer has. Their values were not imported.
	Dropped []string
}

// Import loads the document into the database in one transaction: either the
// whole project arrives or nothing changes. It refuses a project whose id,
// slug or code is already present. The document is modified in place when it
// has to be upgraded to the target's schema.
func Import(ctx context.Context, pool *pgxpool.Pool, doc *Document, opts Options) (*Result, error) {
	if err := doc.Validate(); err != nil {
		return nil, err
	}

	pending, err := database.Pending(ctx, pool)
	if err != nil {
		return nil, fmt.Errorf("check the target schema: %w", err)
	}
	if len(pending) > 0 {
		return nil, fmt.Errorf("the target database has pending migrations (%s); run `hadron migrate up` first", strings.Join(pending, ", "))
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Two tables may point at each other: a lane names the gate it requires,
	// and that gate names its own lane. The foreign key of the first is
	// deferrable, and deferring it here lets lanes be inserted before gates.
	// It is checked at commit, like every other, so a reference to a row the
	// export does not hold still fails the whole import.
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL DEFERRED`); err != nil {
		return nil, fmt.Errorf("defer constraints: %w", err)
	}

	rows, _ := tx.Query(ctx, `SELECT version FROM schema_migrations`)
	applied, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read the target schema version: %w", err)
	}

	result := &Result{FromSchema: doc.SchemaVersion, Counts: map[string]int{}}
	if err := applyUpgrades(doc, applied, dataUpgrades); err != nil {
		return nil, err
	}
	result.ToSchema = doc.SchemaVersion

	if opts.Code != "" {
		if err := assignCode(doc, opts.Code); err != nil {
			return nil, err
		}
	}

	project, err := projectRef(doc)
	if err != nil {
		return nil, err
	}
	result.Project = project
	if err := refuseExisting(ctx, tx, project); err != nil {
		return nil, err
	}

	known := map[string]bool{}
	for _, t := range tables {
		known[t.Name] = true
	}
	for _, data := range doc.Tables {
		if !known[data.Name] {
			return nil, fmt.Errorf("export holds table %q, which this version of Hadron does not know; import with a newer version", data.Name)
		}
	}

	// tables is in dependency order: a table comes after those it references.
	for _, t := range tables {
		data := doc.Table(t.Name)
		if data == nil || len(data.Rows) == 0 {
			result.Counts[t.Name] = 0
			continue
		}
		dropped, err := insertRows(ctx, tx, data)
		if err != nil {
			return nil, err
		}
		result.Counts[t.Name] = len(data.Rows)
		result.Dropped = append(result.Dropped, dropped...)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit: %w; nothing was imported", err)
	}
	return result, nil
}

// projectRef reads the project's identity from its row.
func projectRef(doc *Document) (ProjectRef, error) {
	row := doc.Table("projects").Rows[0]
	var ref ProjectRef
	for column, target := range map[string]any{"id": &ref.ID, "slug": &ref.Slug, "code": &ref.Code} {
		if err := json.Unmarshal(row[column], target); err != nil {
			return ref, fmt.Errorf("export is damaged: project %s: %w", column, err)
		}
	}
	return ref, nil
}

// refuseExisting fails when the target already has a project with this id,
// slug or code. Moving a project never merges into or overwrites another.
func refuseExisting(ctx context.Context, tx pgx.Tx, p ProjectRef) error {
	var slug string
	var code *string
	err := tx.QueryRow(ctx,
		`SELECT slug, code FROM projects WHERE id = $1 OR slug = $2 OR ($3::text IS NOT NULL AND code = $3) LIMIT 1`,
		p.ID, p.Slug, p.Code).Scan(&slug, &code)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check for an existing project: %w", err)
	}
	switch {
	case slug == p.Slug:
		return fmt.Errorf("the target already has a project with slug %q; nothing was imported", p.Slug)
	case code != nil && p.Code != nil && *code == *p.Code:
		return fmt.Errorf("the target already has a project with code %q (project %q); nothing was imported", *p.Code, slug)
	default:
		return fmt.Errorf("the target already has this project's id, as project %q; nothing was imported", slug)
	}
}

// insertRows inserts one table's rows in a single statement and returns the
// exported columns the target table does not have.
//
// The statement names only the columns present in both the export and the
// target. A column the target added since the export gets its default, and a
// column the target dropped is left out. Postgres converts each value from its
// JSON form with jsonb_populate_recordset, the inverse of the to_jsonb that
// wrote it.
func insertRows(ctx context.Context, tx pgx.Tx, data *TableData) ([]string, error) {
	rows, _ := tx.Query(ctx,
		`SELECT column_name FROM information_schema.columns
		 WHERE table_schema = current_schema() AND table_name = $1 AND is_generated = 'NEVER'`, data.Name)
	targetColumns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read columns of %s: %w", data.Name, err)
	}
	inTarget := map[string]bool{}
	for _, c := range targetColumns {
		inTarget[c] = true
	}

	var columns, dropped []string
	for column := range data.Rows[0] {
		if inTarget[column] {
			columns = append(columns, pgx.Identifier{column}.Sanitize())
		} else {
			dropped = append(dropped, data.Name+"."+column)
		}
	}
	sort.Strings(columns)
	sort.Strings(dropped)
	// Every row must carry the same columns, or a column missing from a later
	// row would be written as NULL in place of its default.
	for i, row := range data.Rows {
		if len(row) != len(data.Rows[0]) {
			return nil, fmt.Errorf("export is damaged: %s row %d has %d columns, the first row has %d", data.Name, i, len(row), len(data.Rows[0]))
		}
		for column := range data.Rows[0] {
			if _, ok := row[column]; !ok {
				return nil, fmt.Errorf("export is damaged: %s row %d has no %q column", data.Name, i, column)
			}
		}
	}

	payload, err := json.Marshal(data.Rows)
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", data.Name, err)
	}
	ident := pgx.Identifier{data.Name}.Sanitize()
	list := strings.Join(columns, ", ")
	tag, err := tx.Exec(ctx,
		`INSERT INTO `+ident+` (`+list+`) SELECT `+list+` FROM jsonb_populate_recordset(NULL::`+ident+`, $1::jsonb)`,
		string(payload))
	if err != nil {
		return nil, fmt.Errorf("insert into %s: %w; nothing was imported", data.Name, err)
	}
	if int(tag.RowsAffected()) != len(data.Rows) {
		return nil, fmt.Errorf("inserted %d rows into %s, the export holds %d; nothing was imported", tag.RowsAffected(), data.Name, len(data.Rows))
	}
	return dropped, nil
}
