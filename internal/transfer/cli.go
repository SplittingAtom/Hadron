package transfer

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
)

const usage = `Usage:
  hadron project export <slug> [--out <file>]
      Write everything the project owns to one file (default <slug>.hadron-export.json;
      "-" writes it to standard output). Reads the database named by DATABASE_URL, in a
      read-only transaction.

  hadron project import <file> [--code <CODE>]
      Load an export into the database named by DATABASE_URL, in one transaction ("-"
      reads it from standard input). Refuses a project whose slug or code already
      exists. --code gives a project that has none a code and numbers its tickets in
      creation order.
`

// Streams are the process's standard streams.
type Streams struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// RunCLI runs `hadron project ...` with messages written to out.
func RunCLI(ctx context.Context, args []string, out io.Writer, connect func(context.Context) (*pgxpool.Pool, error)) error {
	return RunCLIStreams(ctx, args, Streams{In: os.Stdin, Out: out, Err: out}, connect)
}

// RunCLIStreams runs `hadron project ...`. connect opens the database named by
// the environment; it is called only once the arguments are known to be valid.
func RunCLIStreams(ctx context.Context, args []string, std Streams, connect func(context.Context) (*pgxpool.Pool, error)) error {
	out := std.Out
	if len(args) < 2 {
		return fmt.Errorf("%s", usage)
	}
	command, target, rest := args[0], args[1], args[2:]

	switch command {
	case "export":
		flags := flag.NewFlagSet("project export", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		path := flags.String("out", target+".hadron-export.json", "")
		if err := flags.Parse(rest); err != nil || flags.NArg() > 0 {
			return fmt.Errorf("%s", usage)
		}
		pool, err := connect(ctx)
		if err != nil {
			return err
		}
		defer pool.Close()

		doc, err := Export(ctx, pool, target)
		if err != nil {
			return err
		}
		if *path == "-" {
			// The export itself goes to standard output, so the summary must not.
			if err := Write(std.Out, doc); err != nil {
				return fmt.Errorf("write export: %w", err)
			}
			out = std.Err
		} else if err := writeFile(*path, doc); err != nil {
			return err
		}

		fmt.Fprintf(out, "exported project %s (schema %s) to %s\n", doc.Project.Slug, doc.SchemaVersion, *path)
		printCounts(out, doc.Counts)
		for _, w := range doc.Warnings {
			fmt.Fprintf(out, "warning: %s\n", w)
		}
		return nil

	case "import":
		flags := flag.NewFlagSet("project import", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		code := flags.String("code", "", "")
		if err := flags.Parse(rest); err != nil || flags.NArg() > 0 {
			return fmt.Errorf("%s", usage)
		}
		var doc *Document
		if target == "-" {
			var err error
			if doc, err = Read(std.In); err != nil {
				return err
			}
		} else {
			file, err := os.Open(target)
			if err != nil {
				return fmt.Errorf("open export: %w", err)
			}
			doc, err = Read(file)
			file.Close()
			if err != nil {
				return err
			}
		}
		exported := doc.Counts

		pool, err := connect(ctx)
		if err != nil {
			return err
		}
		defer pool.Close()

		result, err := Import(ctx, pool, doc, Options{Code: *code})
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "imported project %s (schema %s -> %s)\n", result.Project.Slug, result.FromSchema, result.ToSchema)
		printCounts(out, result.Counts)
		for _, w := range doc.Warnings {
			fmt.Fprintf(out, "note from the export: %s\n", w)
		}
		for _, column := range result.Dropped {
			fmt.Fprintf(out, "note: %s is not in this schema and was not imported\n", column)
		}
		for _, t := range tables {
			if result.Counts[t.Name] != exported[t.Name] {
				return fmt.Errorf("imported %d rows into %s, the export holds %d", result.Counts[t.Name], t.Name, exported[t.Name])
			}
		}
		fmt.Fprintln(out, "counts match the export")
		return nil
	}
	return fmt.Errorf("%s", usage)
}

// writeFile writes the export with owner-only access: it holds hashed API keys.
func writeFile(path string, doc *Document) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if err := Write(file, doc); err != nil {
		file.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// printCounts writes one line per table, in the order the tables are moved.
func printCounts(out io.Writer, counts map[string]int) {
	for _, t := range tables {
		if n, ok := counts[t.Name]; ok {
			fmt.Fprintf(out, "  %-20s %d\n", t.Name, n)
		}
	}
}
