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
)

const usage = `Usage:
  hadron admin recover <email>
      Make one person a Hadron Admin for one hour, in the database named by
      DATABASE_URL. Run it on the server, when nobody who can is in the
      administrators group. The person signs in with their Catalyst account as
      always, so it does not help while Catalyst is down. It is recorded in the
      audit log.
`

const recoverFor = time.Hour

// Main runs `hadron admin ...` and returns the process exit code. connect is
// called only once the arguments are known to be valid.
func Main(ctx context.Context, args []string, out, errOut io.Writer, connect func(context.Context) (*pgxpool.Pool, error)) int {
	if len(args) != 2 || args[0] != "recover" || strings.HasPrefix(args[1], "-") {
		fmt.Fprint(errOut, usage)
		return 1
	}
	until, err := recoverAdmin(ctx, args[1], connect)
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "%s is a Hadron Admin until %s, once signed in with Catalyst\n", args[1], until.UTC().Format(time.RFC3339))
	return 0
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
