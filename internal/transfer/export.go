package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/version"
)

// Export reads everything the project owns into a Document. It only reads:
// the work happens in one read-only transaction, so the document is a
// consistent snapshot even while the source instance is in use, and the
// command is safe to run against a database it must not change.
func Export(ctx context.Context, pool *pgxpool.Pool, slug string) (*Document, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("begin read-only transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Timestamps are rendered in the session's time zone; pin it so the same
	// data always produces the same file.
	if _, err := tx.Exec(ctx, `SET LOCAL TIME ZONE 'UTC'`); err != nil {
		return nil, fmt.Errorf("set time zone: %w", err)
	}

	doc := &Document{
		Format:        Format,
		FormatVersion: FormatVersion,
		ExportedAt:    time.Now().UTC().Truncate(time.Second),
		ExportedBy:    Build(version.Get()),
		Counts:        map[string]int{},
	}

	if err := tx.QueryRow(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&doc.SchemaVersion); err != nil {
		return nil, fmt.Errorf("read schema version: %w", err)
	}

	err = tx.QueryRow(ctx, `SELECT id::text, slug, code FROM projects WHERE slug = $1`, slug).
		Scan(&doc.Project.ID, &doc.Project.Slug, &doc.Project.Code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("no project with slug %q", slug)
	}
	if err != nil {
		return nil, fmt.Errorf("find project: %w", err)
	}

	for _, t := range tables {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, t.Name).Scan(&exists); err != nil {
			return nil, fmt.Errorf("check table %s: %w", t.Name, err)
		}
		if !exists {
			continue // a table added by a migration the source has not run
		}

		ident := pgx.Identifier{t.Name}.Sanitize()
		rows, _ := tx.Query(ctx,
			`SELECT to_jsonb(t) - $2::text[] FROM `+ident+` t WHERE `+t.Where+` ORDER BY `+t.OrderBy, doc.Project.ID, append([]string{}, t.Leave...))
		raw, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", t.Name, err)
		}
		data := TableData{Name: t.Name, Rows: make([]Row, len(raw))}
		for i, b := range raw {
			if err := json.Unmarshal(b, &data.Rows[i]); err != nil {
				return nil, fmt.Errorf("decode %s row: %w", t.Name, err)
			}
		}
		doc.Tables = append(doc.Tables, data)
		doc.Counts[t.Name] = len(data.Rows)

		if t.CrossProject != "" {
			var n int
			if err := tx.QueryRow(ctx,
				`SELECT count(*) FROM `+ident+` t WHERE `+t.CrossProject, doc.Project.ID).Scan(&n); err != nil {
				return nil, fmt.Errorf("check %s: %w", t.Name, err)
			}
			if n > 0 {
				doc.Warnings = append(doc.Warnings, fmt.Sprintf(
					"%d row(s) in %s join this project to a ticket in another project and are not exported", n, t.Name))
			}
		}
	}
	return doc, warnAboutMembers(ctx, tx, doc)
}

// warnAboutMembers says how many members stay behind. Their ids belong to the
// Catalyst this instance signs in with, so they would match nobody, or somebody
// else, where another is used.
func warnAboutMembers(ctx context.Context, tx pgx.Tx, doc *Document) error {
	var there bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('project_members') IS NOT NULL`).Scan(&there); err != nil || !there {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM project_members WHERE project_id = $1`, doc.Project.ID).Scan(&n); err != nil {
		return fmt.Errorf("count the members: %w", err)
	}
	if n > 0 {
		doc.Warnings = append(doc.Warnings, fmt.Sprintf("%d member(s) are not exported: give people their roles again after the import", n))
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM project_api_keys t WHERE project_id = $1 AND to_jsonb(t)->>'owner_id' IS NOT NULL`, doc.Project.ID).Scan(&n); err != nil {
		return fmt.Errorf("count the personal keys: %w", err)
	}
	if n > 0 {
		doc.Warnings = append(doc.Warnings, fmt.Sprintf("%d personal API key(s) are not exported: people make new ones after the import", n))
	}
	return nil
}
