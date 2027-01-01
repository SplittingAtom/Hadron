package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/splittingatom/hadron/internal/admin"
	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/cli"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/githubsync"
	"github.com/splittingatom/hadron/internal/keys"
	"github.com/splittingatom/hadron/internal/server"
	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/signin"
	"github.com/splittingatom/hadron/internal/transfer"
	"github.com/splittingatom/hadron/internal/version"
	"github.com/splittingatom/hadron/web"
)

func main() {
	if len(os.Args) < 2 {
		cli.Run(nil) // prints usage
		os.Exit(1)
	}

	command := os.Args[1]
	if keys.IsClientCommand(os.Args[1:]) {
		command = "" // over the API, below
	}
	switch command {
	case "serve":
		runServer()
	case "migrate":
		// Arguments and rules (down reverses one migration unless told otherwise) are in internal/database.
		if err := database.RunMigrate(context.Background(), os.Args[2:], os.Stdout, database.Connect); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	case "project":
		// Moving a project between instances works on the database directly.
		if err := transfer.RunCLIStreams(context.Background(), os.Args[2:],
			transfer.Streams{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}, database.Connect); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	case "keys":
		// Creating a key on the server, the first owner key included, works on the database directly.
		os.Exit(keys.Main(context.Background(), os.Args[2:], os.Stdout, os.Stderr, database.Connect))
	case "admin":
		// Giving one person the Admin role for an hour, and pruning the audit log, work on the database directly.
		os.Exit(admin.Main(context.Background(), os.Args[2:], os.Stdout, os.Stderr, os.Getenv, database.Connect))
	case "github-sync":
		// One pass of the GitHub sync, for a CronJob. It works on the database directly.
		os.Exit(githubsync.Main(context.Background(), os.Args[2:], os.Stdout, os.Stderr, os.Getenv, database.Connect))
	case "version", "--version":
		build := version.Get()
		fmt.Printf("hadron %s (commit %s)\n", build.Version, build.Commit)
	default:
		// All other commands are CLI client commands
		if err := cli.Run(os.Args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	}
}

func runServer() {
	ctx := context.Background()

	// Configure logging
	logLevel := slog.LevelInfo
	if os.Getenv("LOG_LEVEL") == "debug" {
		logLevel = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel})))

	// A sign-in setting that cannot be used stops the server; it never falls back to open access.
	signIn, err := signin.ConfigFromEnv(os.Getenv)
	if err != nil {
		slog.Error("invalid sign-in configuration", "error", err)
		os.Exit(1)
	}
	slog.Info("sign-in", "mode", signIn.Mode)
	if _, err := service.KeyLimitsFromEnv(os.Getenv); err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	// Connect to database
	pool, err := database.Connect(ctx)
	if err != nil {
		slog.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	slog.Info("connected to database")

	// Bring the schema up to date before serving. Migrations are idempotent —
	// already-applied versions are skipped — so this is a no-op on a current
	// database and makes a fresh `docker compose up` work without extra steps.
	if autoMigrateEnabled() {
		if err := database.Migrate(ctx, pool, "up"); err != nil {
			slog.Error("failed to apply migrations", "error", err)
			os.Exit(1)
		}
		slog.Info("schema up to date")
	} else {
		slog.Info("startup migrations skipped", "reason", "AUTO_MIGRATE is disabled")
	}

	// Wire repositories, services and handlers. Shared with the API
	// integration tests so the tested wiring is the shipped wiring.
	signInSvc, err := signin.Open(signIn, pool)
	if err != nil {
		slog.Error("failed to set up sign-in", "error", err)
		os.Exit(1)
	}
	router := api.BuildRouter(pool, web.DistFS(), signInSvc)

	// Serve until SIGTERM or an interrupt, then drain and shut down; the
	// sequence is in internal/server. Once the first signal has arrived the
	// default handling is restored, so a second one ends the process at once.
	cfg, err := server.ConfigFromEnv(os.Getenv)
	if err == nil {
		err = server.LimitMemory(os.Getenv)
	}
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	cfg.Handler = router

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(sigCtx, stop)

	build := version.Get()
	slog.Info("starting server", "addr", cfg.Addr, "version", build.Version, "commit", build.Commit)
	if err := server.New(cfg).ListenAndServe(sigCtx); err != nil {
		slog.Error("server error", "error", err)
		pool.Close()
		os.Exit(1)
	}
}

// autoMigrateEnabled reports whether `serve` applies pending migrations at
// startup. Defaults to enabled so a fresh deployment is usable immediately; set
// AUTO_MIGRATE=false to manage schema changes out of band.
func autoMigrateEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("AUTO_MIGRATE"))) {
	case "", "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		slog.Warn("unrecognized AUTO_MIGRATE value, treating as enabled", "value", os.Getenv("AUTO_MIGRATE"))
		return true
	}
}
