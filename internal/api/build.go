package api

import (
	"io/fs"
	"log/slog"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/mcpserver"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/signin"
)

// keyOwners is what personal API keys go by: who somebody is, from Catalyst,
// and their role in a project, from its members.
type keyOwners struct {
	*signin.Service
	*service.MemberService
}

// BuildRouter wires the full dependency graph — repositories, services and
// handlers — onto pool and returns the configured router.
//
// `hadron serve` and the API integration tests both go through here, so the
// wiring exercised by tests is the wiring that ships. staticFS carries the
// embedded React build; it is nil when the binary is built without the
// embedspa tag, and nil in tests.
//
// signIn is how people sign in, and is left out when they do not.
func BuildRouter(pool *pgxpool.Pool, staticFS fs.FS, signIn ...*signin.Service) *chi.Mux {
	var signInSvc *signin.Service
	if len(signIn) > 0 {
		signInSvc = signIn[0]
	}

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
	laneRepo := repository.NewLaneRepo(pool)
	waveRepo := repository.NewWaveRepo(pool)
	laneLogRepo := repository.NewLaneLogRepo(pool)

	// Services
	keyLimits, err := service.KeyLimitsFromEnv(os.Getenv)
	if err != nil {
		slog.Error("the default limits of API keys apply", "error", err) // serve does not start with these
	}
	projectSvc := service.NewProjectService(projectRepo, subProjectRepo, apiKeyRepo).WithKeyLimits(keyLimits)
	specSvc := service.NewSpecService(specRepo)
	ticketSvc := service.NewTicketService(ticketRepo, projectRepo, execLogRepo)
	analyticsSvc := service.NewAnalyticsService(analyticsRepo)
	runSvc := service.NewAgentRunService(runRepo, repository.NewLaneRepo(pool), repository.NewWaveRepo(pool),
		repository.NewLaneLogRepo(pool), ticketRepo)
	decisionSvc := service.NewDecisionService(decisionRepo, ticketSvc, specRepo, execLogRepo)
	deployRepo := repository.NewDeployRepo(pool)
	gateRepo := repository.NewGateRepo(pool)
	laneSvc := service.NewLaneService(laneRepo, waveRepo, laneLogRepo, ticketRepo, decisionRepo).WithGates(gateRepo).WithDeploys(deployRepo)
	deploySvc := service.NewDeployService(deployRepo, waveRepo, laneSvc)
	gateSvc := service.NewGateService(laneSvc, gateRepo, waveRepo, runRepo, laneLogRepo)
	ticketSvc.PlaceInWaves(laneSvc)
	eventRepo := repository.NewTicketEventRepo(pool)
	laneSvc.WithEvents(eventRepo)
	ticketEventSvc := service.NewTicketEventService(ticketSvc, eventRepo,
		repository.NewAgentRunRepo(pool), laneRepo)
	igniteSvc := service.NewIgniteService(ticketRepo, analyticsRepo, memoryRepo).
		WithLanes(laneRepo, waveRepo, runRepo, eventRepo).
		WithDecisions(decisionRepo).
		WithDeploys(deployRepo).
		WithGates(gateRepo)
	telemetrySvc := service.NewTelemetryService(repository.NewTelemetryRepo(pool))
	shortRefs := service.NewShortReferenceService(repository.NewShortReferenceRepo(pool))
	tx := repository.NewTransactor(pool)
	memorySvc := service.NewMemoryService(tx, memoryRepo)
	benchmarkSvc := service.NewBenchmarkService(tx, repository.NewBenchmarkRepo(pool), shortRefs).WithDecisions(decisionSvc, ticketSvc)
	gateSvc.WithBenchmarks(tx, benchmarkSvc)
	igniteSvc.WithBenchmarks(benchmarkSvc)

	var directory signin.Directory
	mode := signin.ModeOff
	if signInSvc != nil {
		mode = signInSvc.Config().Mode
		directory = signInSvc.Directory()
		if mode == signin.ModeRequired {
			projectSvc.LeaveDecisionsToPeople()
		}
	}
	memberRepo := repository.NewMemberRepo(pool)
	memberSvc := service.NewMemberService(tx, memberRepo, repository.NewAuditRepo(pool), directory)
	if signInSvc != nil {
		projectSvc.WithPeople(keyOwners{signInSvc, memberSvc})
	}
	auditSvc := service.NewAuditService(tx, repository.NewAuditRepo(pool))
	provisioningSvc := service.NewProvisioningService(repository.NewProvisioningKeyRepo(pool), projectSvc, signInSvc != nil)
	unsignedSvc := service.NewUnsignedCallerService(repository.NewUnsignedCallerRepo(pool))

	// The MCP server's tools call the same services as the handlers.
	mcpHandler := mcpserver.NewHandler(mcpserver.Services{
		Briefing:  igniteSvc,
		Work:      service.NewAgentWorkService(tx, ticketSvc, decisionSvc, specRepo, waveRepo, ticketEventSvc),
		LaneWork:  service.NewLaneWorkService(tx, laneSvc, deploySvc, runSvc, gateSvc),
		Planning:  service.NewPlannerWorkService(tx, ticketSvc, specSvc),
		Lookup:    service.NewLookupService(ticketRepo, specRepo, runSvc, laneSvc, decisionSvc, shortRefs, memorySvc, benchmarkSvc),
		Short:     shortRefs,
		Tickets:   ticketSvc,
		Specs:     specSvc,
		Lanes:     laneSvc,
		Runs:      runSvc,
		Deploys:   deploySvc,
		Gates:     gateSvc,
		Decisions: decisionSvc,
		Telemetry: telemetrySvc,
		Memories:  memorySvc,

		Benchmarks: benchmarkSvc,
	})

	// Handlers
	return NewRouter(RouterConfig{
		ShortReferences:   shortRefs,
		ProjectSvc:        projectSvc,
		SpecSvc:           specSvc,
		TicketSvc:         ticketSvc,
		ProjectHandler:    handlers.NewProjectHandler(projectSvc).WithMembers(memberRepo).WithAudit(auditSvc),
		SubProjectHandler: handlers.NewSubProjectHandler(service.NewSubProjectService(subProjectRepo), subProjectRepo),
		SpecHandler:       handlers.NewSpecHandler(specSvc, ticketSvc),
		TicketHandler:     handlers.NewTicketHandler(ticketSvc).WithDecisions(decisionSvc).WithAudit(auditSvc),
		AnalyticsHandler:  handlers.NewAnalyticsHandler(analyticsSvc),
		TelemetryHandler:  handlers.NewTelemetryHandler(telemetrySvc, laneSvc),
		MetricsHandler:    handlers.NewMetricsHandler(service.NewMetricsService(repository.NewTelemetryRepo(pool))),
		IgniteHandler:     handlers.NewIgniteHandler(igniteSvc),
		MemoryHandler:     handlers.NewMemoryHandler(memorySvc, auditSvc),
		BenchmarkHandler:  handlers.NewBenchmarkHandler(benchmarkSvc),
		DecisionHandler:   handlers.NewDecisionHandler(decisionSvc),
		LaneHandler:       handlers.NewLaneHandler(laneSvc),
		WaveHandler:       handlers.NewWaveHandler(laneSvc),
		DeployHandler:     handlers.NewDeployHandler(deploySvc, laneSvc),
		GateHandler:       handlers.NewGateHandler(gateSvc, laneSvc).WithAudit(auditSvc),
		OnboardingHandler: handlers.NewOnboardingHandler(),
		AgentAPIHandler:   handlers.NewAgentAPIHandler(),
		SuggestionHandler: handlers.NewSuggestionHandler(suggestionRepo, projectRepo, memberRepo),
		ActivityHandler:   handlers.NewActivityHandler(activityRepo, service.NewActivityService(activityRepo, repository.NewTelemetryRepo(pool)), memberRepo),
		VersionHandler:    handlers.NewVersionHandler(),
		ReadyHandler:      handlers.NewReadyHandler(pool),
		EventHandler:      handlers.NewTicketEventHandler(ticketEventSvc, ticketSvc),
		RunHandler:        handlers.NewRunHandler(runSvc),
		SignIn:            signInSvc,
		Roles:             memberSvc,
		MemberHandler:     handlers.NewMemberHandler(memberSvc),

		Provisioning:        provisioningSvc,
		ProvisioningHandler: handlers.NewProvisioningHandler(provisioningSvc, auditSvc),

		Unsigned:        unsignedSvc,
		UnsignedHandler: handlers.NewUnsignedCallerHandler(unsignedSvc, mode),
		AuditHandler:    handlers.NewAuditHandler(auditSvc),

		MCP:      mcpHandler,
		StaticFS: staticFS,
	})
}
