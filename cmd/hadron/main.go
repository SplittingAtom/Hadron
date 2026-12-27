package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/splittingatom/hadron/internal/api"
	"github.com/splittingatom/hadron/internal/cli"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/keys"
	"github.com/splittingatom/hadron/internal/mcp"
	"github.com/splittingatom/hadron/internal/transfer"
	"github.com/splittingatom/hadron/internal/version"
	"github.com/splittingatom/hadron/web"
)

func main() {
	if len(os.Args) < 2 {
		cli.Run(nil) // prints usage
		os.Exit(1)
	}

	switch os.Args[1] {
	case "serve":
		runServer()
	case "migrate":
		if len(os.Args) < 3 {
			fmt.Println("Usage: hadron migrate <up|down>")
			os.Exit(1)
		}
		runMigration(os.Args[2])
	case "mcp-server":
		runMCPServer()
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
	router := api.BuildRouter(pool, web.DistFS())

	// Start server
	port := os.Getenv("PORT")
	if port == "" {
		port = "18881"
	}

	srv := &http.Server{
		Addr:         ":" + port,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Graceful shutdown
	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)

	go func() {
		build := version.Get()
		slog.Info("starting server", "port", port, "version", build.Version, "commit", build.Commit)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	<-done
	slog.Info("shutting down server")

	shutdownCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("shutdown error", "error", err)
	}
	slog.Info("server stopped")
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

func runMigration(direction string) {
	ctx := context.Background()

	pool, err := database.Connect(ctx)
	if err != nil {
		fmt.Printf("Failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := database.Migrate(ctx, pool, direction); err != nil {
		fmt.Printf("Migration %s failed: %v\n", direction, err)
		os.Exit(1)
	}

	fmt.Printf("Migration %s completed successfully\n", direction)
}

func runMCPServer() {
	server, err := mcp.NewServer()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start MCP server: %v\n", err)
		os.Exit(1)
	}

	if err := server.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "MCP server error: %v\n", err)
		os.Exit(1)
	}
}
