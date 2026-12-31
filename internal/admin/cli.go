// Package admin is the server-side command `hadron admin`. Like `hadron keys`
// it works on the database directly and runs where the server runs.
package admin

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
)

const usage = `Usage:
  hadron admin recover <email>
      Make one person a Hadron Admin for one hour, in the database named by
      DATABASE_URL. Run it on the server, when nobody who can is in the
      administrators group. The person signs in with their Catalyst account as
      always, so it does not help while Catalyst is down. It is recorded in the
      audit log.

  hadron admin prune-audit [--dry-run]
      Remove the audit entries that are older than HADRON_AUDIT_RETENTION_DAYS
      (365 when it is not set, 30 at least), in the database named by
      DATABASE_URL. The chart runs it once a day. --dry-run says how many would
      go and removes nothing.
`

const recoverFor = time.Hour

// Main runs `hadron admin ...` and returns the process exit code. connect is
// called only once the arguments and settings are known to be valid.
func Main(ctx context.Context, args []string, out, errOut io.Writer, getenv func(string) string, connect func(context.Context) (*pgxpool.Pool, error)) int {
	var said string
	var err error
	switch {
	case len(args) == 2 && args[0] == "recover" && !strings.HasPrefix(args[1], "-"):
		var until time.Time
		until, err = recoverAdmin(ctx, args[1], connect)
		said = fmt.Sprintf("%s is a Hadron Admin until %s, once signed in with Catalyst", args[1], until.UTC().Format(time.RFC3339))
	case len(args) == 1 && args[0] == "prune-audit":
		said, err = pruneAudit(ctx, false, getenv, connect)
	case len(args) == 2 && args[0] == "prune-audit" && args[1] == "--dry-run":
		said, err = pruneAudit(ctx, true, getenv, connect)
	default:
		fmt.Fprint(errOut, usage)
		return 1
	}
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}
	fmt.Fprintln(out, said)
	return 0
}

func pruneAudit(ctx context.Context, dryRun bool, getenv func(string) string, connect func(context.Context) (*pgxpool.Pool, error)) (string, error) {
	days, err := service.AuditRetentionFromEnv(getenv)
	if err != nil {
		return "", err
	}
	pool, err := connect(ctx)
	if err != nil {
		return "", err
	}
	defer pool.Close()
	cutoff, entries, err := service.PruneAudit(ctx, repository.NewAuditRepo(pool), days, dryRun)
	if err != nil {
		return "", fmt.Errorf("%w (%d audit entries were removed before that)", err, entries)
	}
	what := "removed"
	if dryRun {
		what = "would be removed"
	}
	return fmt.Sprintf("audit log: %d entries from before %s %s; entries are kept for %d days", entries, cutoff.UTC().Format(time.RFC3339), what, days), nil
}

func recoverAdmin(ctx context.Context, email string, connect func(context.Context) (*pgxpool.Pool, error)) (time.Time, error) {
	name, host, ok := strings.Cut(email, "@")
	if !ok || name == "" || host == "" || strings.ContainsAny(email, " \t\r\n") {
		return time.Time{}, fmt.Errorf("%q is not an email address", email)
	}
	pool, err := connect(ctx)
	if err != nil {
		return time.Time{}, err
	}
	defer pool.Close()
	var until time.Time
	err = repository.NewTransactor(pool).InTx(ctx, func(ctx context.Context) error {
		if until, err = repository.NewSignInRepo(pool).RecoverAdmin(ctx, email, recoverFor); err != nil {
			return err
		}
		return repository.NewAuditRepo(pool).Add(ctx, &models.AuditEntry{Action: models.AuditAdminRecovered, Actor: "server operator",
			Detail: map[string]any{"email": email, "until": until.UTC().Format(time.RFC3339)}})
	})
	return until, err
}
