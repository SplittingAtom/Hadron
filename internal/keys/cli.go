// Package keys is the server-side command `hadron keys`. It works on the
// database directly, like `hadron migrate`, so it runs where the server runs:
// inside the API container, in practice through `kubectl exec`. It is how a
// project gets its first owner key, which the API never hands out to a caller
// that does not already hold one.
package keys

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
)

const usage = `Usage:
  hadron keys create --project <slug> --name <name> [--role agent|owner]
                     [--agent-id <label>] [--tools reader|core|planner|coordinator]
                     [--access contributor|viewer] [--expires-at <RFC 3339 time>]
      Create an API key for the project in the database named by DATABASE_URL and
      print its secret once. Run it on the server. --role defaults to agent;
      --role owner creates an owner key, which is how a project gets its first one.
      --tools is the set of MCP tools the key sees, core by default.
      --access viewer makes a key that can only read, with the reader tools.
  hadron keys ls | set
      List a project's keys, or change the tools one sees, over the API.
`

// IsClientCommand reports whether args are a `hadron keys` command that works
// over the API, like the other commands of the CLI, and not on the database.
func IsClientCommand(args []string) bool {
	return len(args) > 1 && args[0] == "keys" && (args[1] == "ls" || args[1] == "set")
}

// Main runs `hadron keys ...` and returns the process exit code. An error is
// written to errOut.
func Main(ctx context.Context, args []string, out, errOut io.Writer, connect func(context.Context) (*pgxpool.Pool, error)) int {
	if err := Run(ctx, args, out, errOut, connect); err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}
	return 0
}

// Run runs `hadron keys ...`. The secret, and nothing else, is written to out;
// what describes the key goes to errOut, so redirecting standard output
// captures the secret alone. The secret is never logged and is stored only as
// the hash every key is stored as. connect opens the database named by the
// environment; it is called only once the arguments are known to be valid.
func Run(ctx context.Context, args []string, out, errOut io.Writer, connect func(context.Context) (*pgxpool.Pool, error)) error {
	if len(args) < 1 || args[0] != "create" {
		return fmt.Errorf("%s", usage)
	}

	flags := flag.NewFlagSet("keys create", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	slug := flags.String("project", "", "")
	name := flags.String("name", "", "")
	role := flags.String("role", models.KeyRoleAgent, "")
	agentID := flags.String("agent-id", "", "")
	expiresAt := flags.String("expires-at", "", "")
	tools := flags.String("tools", "", "")
	access := flags.String("access", "", "")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() > 0 || *slug == "" || *name == "" {
		return fmt.Errorf("%s", usage)
	}

	req := models.CreateAPIKeyRequest{Name: *name, Role: *role, AgentID: *agentID, ToolSet: models.ToolSet(*tools), Access: models.KeyAccess(*access)}
	if *expiresAt != "" {
		t, err := time.Parse(time.RFC3339, *expiresAt)
		if err != nil {
			return fmt.Errorf("--expires-at must be an RFC 3339 time such as 2031-01-02T15:04:05Z")
		}
		req.ExpiresAt = &t
	}

	limits, err := service.KeyLimitsFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := connect(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	svc := service.NewProjectService(
		repository.NewProjectRepo(pool), repository.NewSubProjectRepo(pool), repository.NewAPIKeyRepo(pool)).WithKeyLimits(limits)
	key, err := svc.CreateKeyOnServer(ctx, *slug, req)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("project %q not found", *slug)
		}
		return err
	}

	expiry := "never"
	if key.ExpiresAt != nil {
		expiry = key.ExpiresAt.UTC().Format(time.RFC3339)
	}
	fmt.Fprintf(errOut, "created %s key %q for project %s (id %s, tools %s, expires %s)\n", key.Role, key.Name, *slug, key.ID, key.ToolSet, expiry)
	fmt.Fprintln(errOut, "The secret follows. It is shown once and cannot be recovered; store it now.")
	fmt.Fprintln(out, key.Secret)
	return nil
}
