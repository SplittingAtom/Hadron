package api

import (
	"io/fs"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
)

// BuildRouter wires the full dependency graph — repositories, services and
// handlers — onto pool and returns the configured router.
//
// `hadron serve` and the API integration tests both go through here, so the
// wiring exercised by tests is the wiring that ships. staticFS carries the
// embedded React build; it is nil when the binary is built without the
// embedspa tag, and nil in tests.
func BuildRouter(pool *pgxpool.Pool, staticFS fs.FS) *chi.Mux {
	// Repositories
	projectRepo := repository.NewProjectRepo(pool)
	apiKeyRepo := repository.NewAPIKeyRepo(pool)
	subProjectRepo := repository.NewSubProjectRepo(pool)
	specRepo := repository.NewSpecRepo(pool)
	ticketRepo := repository.NewTicketRepo(pool)
	execLogRepo := repository.NewExecutionLogRepo(pool)
	analyticsRepo := repository.NewAnalyticsRepo(pool)
	memoryRepo := repository.NewMemoryRepo(pool)
	suggestionRepo := repository.NewSuggestionRepo(pool)
	activityRepo := repository.NewActivityRepo(pool)
	runRepo := repository.NewAgentRunRepo(pool)
	decisionRepo := repository.NewDecisionRepo(pool)

	// Services
	projectSvc := service.NewProjectService(projectRepo, subProjectRepo, apiKeyRepo)
	specSvc := service.NewSpecService(specRepo)
	ticketSvc := service.NewTicketService(ticketRepo, projectRepo, execLogRepo)
	analyticsSvc := service.NewAnalyticsService(analyticsRepo)
	igniteSvc := service.NewIgniteService(ticketRepo, analyticsRepo, memoryRepo)
	runSvc := service.NewAgentRunService(runRepo, repository.NewLaneRepo(pool), repository.NewWaveRepo(pool),
		repository.NewLaneLogRepo(pool), ticketRepo)
	decisionSvc := service.NewDecisionService(decisionRepo, ticketSvc, specRepo, execLogRepo)
	ticketEventSvc := service.NewTicketEventService(ticketSvc, repository.NewTicketEventRepo(pool),
		repository.NewAgentRunRepo(pool), repository.NewLaneRepo(pool))

	// Handlers
	return NewRouter(RouterConfig{
		ProjectSvc:        projectSvc,
		SpecSvc:           specSvc,
		TicketSvc:         ticketSvc,
		ProjectHandler:    handlers.NewProjectHandler(projectSvc),
		SubProjectHandler: handlers.NewSubProjectHandler(subProjectRepo),
		SpecHandler:       handlers.NewSpecHandler(specSvc, ticketSvc),
		TicketHandler:     handlers.NewTicketHandler(ticketSvc),
		AnalyticsHandler:  handlers.NewAnalyticsHandler(analyticsSvc),
		IgniteHandler:     handlers.NewIgniteHandler(igniteSvc),
		MemoryHandler:     handlers.NewMemoryHandler(memoryRepo),
		DecisionHandler:   handlers.NewDecisionHandler(decisionSvc),
		OnboardingHandler: handlers.NewOnboardingHandler(),
		AgentAPIHandler:   handlers.NewAgentAPIHandler(),
		SuggestionHandler: handlers.NewSuggestionHandler(suggestionRepo, projectRepo),
		ActivityHandler:   handlers.NewActivityHandler(activityRepo),
		VersionHandler:    handlers.NewVersionHandler(),
		ReadyHandler:      handlers.NewReadyHandler(pool),
		EventHandler:      handlers.NewTicketEventHandler(ticketEventSvc, ticketSvc),
		RunHandler:        handlers.NewRunHandler(runSvc),
		StaticFS:          staticFS,
	})
}
