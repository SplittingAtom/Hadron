// Package githubsync is the command `hadron github-sync`: one pass over the
// pull requests of every project that has the github_sync setting on, which
// records pr_opened, ci, merge_queued, merge_dropped and merged events on the
// tickets the pull requests name, with source github_sync.
//
// It is meant to be run by a Kubernetes CronJob (the chart's githubSync
// values); the API process has no part in it. Like `hadron migrate` it works
// on the database directly, with the service layer the API uses, so the
// events it records are deduplicated against a coordinator's and close
// tickets under the same merged_means_done rule. It needs no Hadron API key
// and does not depend on the API being up.
//
// It only reads from GitHub. The token is read from the environment
// (HADRON_GITHUB_TOKEN), sent only in the Authorization header, and never
// printed.
package githubsync

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The environment the command reads.
const (
	TokenEnv       = "HADRON_GITHUB_TOKEN"
	APIURLEnv      = "HADRON_GITHUB_API_URL"
	LookBackEnv    = "HADRON_GITHUB_SYNC_LOOKBACK"
	MaxRequestsEnv = "HADRON_GITHUB_SYNC_MAX_REQUESTS"
	ReserveEnv     = "HADRON_GITHUB_SYNC_RATE_RESERVE"
	TimeoutEnv     = "HADRON_GITHUB_SYNC_TIMEOUT"
	MergeQueueEnv  = "HADRON_GITHUB_SYNC_MERGE_QUEUE"
)

// The defaults.
const (
	// DefaultLookBack is how far back closed pull requests are read.
	DefaultLookBack = 24 * time.Hour
	// DefaultMaxRequests is how many requests one run may make. At a run
	// every five minutes that is at most 3,600 an hour of the 5,000 a token
	// has; a usual run makes a few dozen.
	DefaultMaxRequests = 300
	// DefaultReserve is how many of the hour's requests are left unused.
	DefaultReserve = 200
	// DefaultTimeout bounds a whole run.
	DefaultTimeout = 4 * time.Minute
	// requestTimeout bounds one request.
	requestTimeout = 20 * time.Second
	// maxPages bounds each list of pull requests: 1,000.
	maxPages = 10
)

// TokenPermissions names the repository permissions of the fine-grained
// token, for the message of a refusal.
const TokenPermissions = "Pull requests, Actions and Commit statuses (and Metadata, which GitHub adds)"

const usage = `Usage:
  hadron github-sync [--project <slug>] [--dry-run]
      Read the pull requests of every project that has the github_sync setting on,
      and record pr_opened, ci, merge_queued, merge_dropped and merged events on the
      tickets they name. One pass, then exit: run it from a CronJob. It works on the
      database named by DATABASE_URL and reads GitHub with the token in
      HADRON_GITHUB_TOKEN, which it never prints.
      --project  only this project
      --dry-run  read and decide, record nothing, and print what would be recorded
  Environment:
      HADRON_GITHUB_TOKEN              required: a read-only token
      HADRON_GITHUB_API_URL            default https://api.github.com
      HADRON_GITHUB_SYNC_LOOKBACK      how far back closed pull requests are read (24h)
      HADRON_GITHUB_SYNC_MAX_REQUESTS  requests one run may make (300)
      HADRON_GITHUB_SYNC_RATE_RESERVE  requests of GitHub's hourly limit left unused (200)
      HADRON_GITHUB_SYNC_TIMEOUT       how long a run may take (4m)
      HADRON_GITHUB_SYNC_MERGE_QUEUE   read merge queue history: true or false (true)
`

// config is the command's settings, read from the environment.
type config struct {
	token       string
	apiURL      string
	lookBack    time.Duration
	maxRequests int
	reserve     int
	timeout     time.Duration
	mergeQueue  bool
}

// readConfig reads the environment. A value that cannot be read is an error
// that names the variable; the token's value is never part of a message.
func readConfig(getenv func(string) string) (config, error) {
	cfg := config{
		token:       strings.TrimSpace(getenv(TokenEnv)),
		apiURL:      strings.TrimSpace(getenv(APIURLEnv)),
		lookBack:    DefaultLookBack,
		maxRequests: DefaultMaxRequests,
		reserve:     DefaultReserve,
		timeout:     DefaultTimeout,
		mergeQueue:  true,
	}
	if cfg.token == "" {
		return cfg, fmt.Errorf("%s is not set: the sync reads GitHub with a read-only token, which the chart takes from the Secret named by githubSync.token.existingSecret", TokenEnv)
	}
	duration := func(name string, into *time.Duration) error {
		value := strings.TrimSpace(getenv(name))
		if value == "" {
			return nil
		}
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 {
			return fmt.Errorf("%s %q is not a duration such as 24h or 90m", name, value)
		}
		*into = d
		return nil
	}
	number := func(name string, least int, into *int) error {
		value := strings.TrimSpace(getenv(name))
		if value == "" {
			return nil
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < least {
			return fmt.Errorf("%s %q is not a whole number of %d or more", name, value, least)
		}
		*into = n
		return nil
	}
	if err := duration(LookBackEnv, &cfg.lookBack); err != nil {
		return cfg, err
	}
	if err := duration(TimeoutEnv, &cfg.timeout); err != nil {
		return cfg, err
	}
	if err := number(MaxRequestsEnv, 1, &cfg.maxRequests); err != nil {
		return cfg, err
	}
	if err := number(ReserveEnv, 0, &cfg.reserve); err != nil {
		return cfg, err
	}
	switch value := strings.ToLower(strings.TrimSpace(getenv(MergeQueueEnv))); value {
	case "", "1", "true", "yes", "on":
	case "0", "false", "no", "off":
		cfg.mergeQueue = false
	default:
		return cfg, fmt.Errorf("%s %q is not true or false", MergeQueueEnv, value)
	}
	return cfg, nil
}

// redactingWriter keeps a secret out of everything written through it. The
// command writes its output and its errors through one, so that no path, the
// ones not yet written included, can print the token.
type redactingWriter struct {
	to     io.Writer
	secret string
}

func (w redactingWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(w.to, Redact(string(p), w.secret)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Main runs `hadron github-sync ...` and returns the process exit code: 0
// when the run did its work or stopped for a rate limit, which the next run
// makes good, and 1 when something is wrong that a person must look at (the
// configuration, the database, the token, a repository GitHub does not
// know).
func Main(ctx context.Context, args []string, out, errOut io.Writer, getenv func(string) string, connect func(context.Context) (*pgxpool.Pool, error)) int {
	secret := strings.TrimSpace(getenv(TokenEnv))
	out, errOut = redactingWriter{out, secret}, redactingWriter{errOut, secret}
	if err := run(ctx, args, out, getenv, func(ctx context.Context) (Store, func(), error) {
		pool, err := connect(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("connect to the database: %w", err)
		}
		return NewStore(pool), pool.Close, nil
	}); err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}
	return 0
}

// run is Main with the store opened by open, which is called only once the
// arguments and the environment are known to be valid.
func run(ctx context.Context, args []string, out io.Writer, getenv func(string) string, open func(context.Context) (Store, func(), error)) error {
	flags := flag.NewFlagSet("github-sync", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	project := flags.String("project", "", "")
	dryRun := flags.Bool("dry-run", false, "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return errors.New(strings.TrimRight(usage, "\n"))
	}
	cfg, err := readConfig(getenv)
	if err != nil {
		return err
	}
	client, err := NewClient(cfg.apiURL, cfg.token, requestTimeout)
	if err != nil {
		return err
	}
	client.MaxRequests, client.Reserve = cfg.maxRequests, cfg.reserve

	ctx, cancel := context.WithTimeout(ctx, cfg.timeout)
	defer cancel()
	// A run that ran out of time says so, with the setting that bounds it.
	timedOut := func(err error) error {
		if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("the run took longer than %s (%s): %w", cfg.timeout, TimeoutEnv, err)
		}
		return err
	}
	store, closeStore, err := open(ctx)
	if err != nil {
		return timedOut(err)
	}
	defer closeStore()

	syncer := &Syncer{GitHub: client, Store: store, Out: out, Opts: Options{
		LookBack: cfg.lookBack, MaxPages: maxPages, MergeQueue: cfg.mergeQueue, DryRun: *dryRun, Project: *project,
	}}
	summary, runErr := syncer.Run(ctx)

	line := fmt.Sprintf("github-sync: %d projects, %d pull requests read, %d naming a ticket, %d events recorded, %d already known, %d tickets moved, %d log notes, %d unknown ticket keys, %d requests",
		summary.Projects, summary.PullRequests, summary.Named, summary.Recorded, summary.Known, summary.Moved, summary.Notes, summary.UnknownTickets, client.Requests())
	if remaining, known := client.Remaining(); known {
		line += fmt.Sprintf(", %d left of GitHub's hourly limit", remaining)
	}
	if *dryRun {
		line += " (dry run: nothing was recorded)"
	}
	fmt.Fprintln(out, line)
	if summary.Stopped != nil {
		fmt.Fprintf(out, "github-sync: stopped early, the next run carries on: %v\n", summary.Stopped)
	}
	return timedOut(runErr)
}
