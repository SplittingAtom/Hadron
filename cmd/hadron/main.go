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
	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/cli"
	"github.com/splittingatom/hadron/internal/database"
	"github.com/splittingatom/hadron/internal/mcp"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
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

	// Initialize repositories
	projectRepo := repository.NewProjectRepo(pool)
	apiKeyRepo := repository.NewAPIKeyRepo(pool)
	subProjectRepo := repository.NewSubProjectRepo(pool)
	specRepo := repository.NewSpecRepo(pool)
	ticketRepo := repository.NewTicketRepo(pool)
	execLogRepo := repository.NewExecutionLogRepo(pool)
	analyticsRepo := repository.NewAnalyticsRepo(pool)
	memoryRepo := repository.NewMemoryRepo(pool)

	// Initialize services
	projectSvc := service.NewProjectService(projectRepo, subProjectRepo, apiKeyRepo)
	specSvc := service.NewSpecService(specRepo)
	ticketSvc := service.NewTicketService(ticketRepo, projectRepo, execLogRepo)
	analyticsSvc := service.NewAnalyticsService(analyticsRepo)
	igniteSvc := service.NewIgniteService(ticketRepo, analyticsRepo, memoryRepo)

	// Initialize handlers
	projectHandler := handlers.NewProjectHandler(projectSvc)
	subProjectHandler := handlers.NewSubProjectHandler(subProjectRepo)
	specHandler := handlers.NewSpecHandler(specSvc, ticketSvc)
	ticketHandler := handlers.NewTicketHandler(ticketSvc)
	analyticsHandler := handlers.NewAnalyticsHandler(analyticsSvc)
	igniteHandler := handlers.NewIgniteHandler(igniteSvc)
	memoryHandler := handlers.NewMemoryHandler(memoryRepo)
	onboardingHandler := handlers.NewOnboardingHandler()
	agentAPIHandler := handlers.NewAgentAPIHandler()
	suggestionRepo := repository.NewSuggestionRepo(pool)
	suggestionHandler := handlers.NewSuggestionHandler(suggestionRepo, projectRepo)
	activityRepo := repository.NewActivityRepo(pool)
	activityHandler := handlers.NewActivityHandler(activityRepo)

	// Create router
	router := api.NewRouter(api.RouterConfig{
		ProjectSvc:         projectSvc,
		SpecSvc:            specSvc,
		TicketSvc:          ticketSvc,
		ProjectHandler:     projectHandler,
		SubProjectHandler:  subProjectHandler,
		SpecHandler:        specHandler,
		TicketHandler:      ticketHandler,
		AnalyticsHandler:   analyticsHandler,
		IgniteHandler:      igniteHandler,
		MemoryHandler:      memoryHandler,
		OnboardingHandler:  onboardingHandler,
		AgentAPIHandler:    agentAPIHandler,
		SuggestionHandler:  suggestionHandler,
		ActivityHandler:    activityHandler,
		StaticFS:           web.DistFS(),
	})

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
		slog.Info("starting server", "port", port)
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
