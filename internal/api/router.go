package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/compress"
	"github.com/splittingatom/hadron/internal/reqbody"
	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/signin"
	"github.com/splittingatom/hadron/internal/spa"
	"github.com/splittingatom/hadron/internal/version"
)

type RouterConfig struct {
	// ShortReferences reads the references of specs and runs in requests.
	ShortReferences   *service.ShortReferenceService
	ProjectSvc        *service.ProjectService
	SpecSvc           *service.SpecService
	TicketSvc         *service.TicketService
	ProjectHandler    *handlers.ProjectHandler
	SubProjectHandler *handlers.SubProjectHandler
	SpecHandler       *handlers.SpecHandler
	TicketHandler     *handlers.TicketHandler
	AnalyticsHandler  *handlers.AnalyticsHandler
	TelemetryHandler  *handlers.TelemetryHandler
	MetricsHandler    *handlers.MetricsHandler
	IgniteHandler     *handlers.IgniteHandler
	MemoryHandler     *handlers.MemoryHandler
	DecisionHandler   *handlers.DecisionHandler
	BenchmarkHandler  *handlers.BenchmarkHandler
	LaneHandler       *handlers.LaneHandler
	WaveHandler       *handlers.WaveHandler
	DeployHandler     *handlers.DeployHandler
	GateHandler       *handlers.GateHandler
	OnboardingHandler *handlers.OnboardingHandler
	AgentAPIHandler   *handlers.AgentAPIHandler
	SuggestionHandler *handlers.SuggestionHandler
	ActivityHandler   *handlers.ActivityHandler
	VersionHandler    *handlers.VersionHandler
	ReadyHandler      *handlers.ReadyHandler
	EventHandler      *handlers.TicketEventHandler
	RunHandler        *handlers.RunHandler
	// SignIn is nil when people do not sign in.
	SignIn *signin.Service
	// Roles finds what a signed-in person may do in a project.
	Roles         middleware.Roles
	MemberHandler *handlers.MemberHandler
	// Provisioning tells a provisioning key by its secret.
	Provisioning        *service.ProvisioningService
	ProvisioningHandler *handlers.ProvisioningHandler
	// Unsigned counts requests with neither a session nor a key.
	Unsigned        *service.UnsignedCallerService
	UnsignedHandler *handlers.UnsignedCallerHandler
	AuditHandler    *handlers.AuditHandler
	// MCP serves the MCP endpoint, behind middleware.MCPAuth.
	MCP      http.Handler
	StaticFS fs.FS // Embedded React SPA (nil in dev mode)
}

func NewRouter(cfg RouterConfig) *chi.Mux {
	r := chi.NewRouter()

	// Global middleware
	r.Use(chimw.Recoverer)
	r.Use(middleware.RequestID)
	r.Use(middleware.Logging)

	// CORS
	origins := os.Getenv("CORS_ORIGINS")
	if origins == "" {
		origins = "http://localhost:18882"
	}
	allowedOrigins := strings.Split(origins, ",")
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: allowedOrigins,
		AllowedMethods: []string{"GET", "POST", "PATCH", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-API-Key", "X-Request-ID",
			"MCP-Protocol-Version", "Mcp-Method", "Mcp-Name"},
		ExposedHeaders:   []string{"X-Request-ID"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Before every route, this router's and those below it: a provisioning key
	// is refused wherever provisioningRoutes does not name.
	r.Use(middleware.ProvisioningKeys(cfg.Provisioning, provisioningMayUse(r)))

	// The same for a server that requires sign-in: a route outside /api/v1 is
	// refused unless openRoutes names it. RequireCaller guards the others.
	mode := signin.ModeOff
	if cfg.SignIn != nil {
		mode = cfg.SignIn.Config().Mode
	}
	r.Use(middleware.RequireDeclared(mode == signin.ModeRequired, declaredOpen(r)))

	// Liveness check: answers whenever the process is serving, without
	// touching the database. It also reports which build is running.
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		build := version.Get()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"status":  "ok",
			"version": build.Version,
			"commit":  build.Commit,
		})
	})

	// Readiness check: 200 only when the database answers and the schema is
	// current. Kubernetes stops routing to a pod that fails it.
	r.Get("/ready", cfg.ReadyHandler.Get)

	// The MCP server: the tools agents work Hadron with, over HTTP. Every
	// request needs a project key.
	r.With(middleware.MCPAuth(cfg.ProjectSvc, allowedOrigins)).Handle(mcpPath, cfg.MCP)

	// Signing in and out, for browsers. Without sign-in the paths do not exist.
	signIn := handlers.NewSignInHandler(cfg.SignIn)
	if cfg.SignIn != nil {
		r.Get("/auth/sign-in", signIn.Start)
		r.Get(signin.CallbackPath, signIn.Callback)
		r.Post("/auth/sign-out", signIn.SignOut)
	}

	// The OpenAPI document describes this router, so it is built from it, on
	// the first request for it.
	openAPI := handlers.NewOpenAPIHandler(func() ([]byte, error) { return documentJSON(r) })

	root := r
	r.Route("/api/v1", func(r chi.Router) {
		// Large request bodies are worked on a few at a time.
		r.Use(reqbody.Turns)

		// Large answers of the routes in compressedRoutes.
		r.Use(compress.Answers(mayCompress))

		// A credential sent in a header the server does not read is an error,
		// not a keyless request.
		// The one exception is the metrics endpoint when it has a token,
		// which a scraper sends as a bearer token.
		metricsToken := strings.TrimSpace(os.Getenv(middleware.MetricsTokenEnv))
		bearerPath := ""
		if metricsToken != "" {
			bearerPath = handlers.MetricsPath
		}
		r.Use(middleware.RejectUnrecognisedAuthExcept(bearerPath))

		// A query parameter the route does not take is an error, not noise;
		// see handlers.QueryParams.
		r.Use(handlers.StrictQuery(root))

		// Who is signed in, when people sign in.
		r.Use(middleware.Session(cfg.SignIn, "/api/v1/me"))

		// Where sign-in is required, nothing passes without a session or a key
		// but what is declared public. Where it is optional, what would be
		// refused is counted.
		r.Use(middleware.RequireCaller(mode, cfg.ProjectSvc, cfg.Unsigned, callerNeed(root, metricsToken)))

		// What a signed-in person may do: see routeActions.
		r.Use(middleware.AuthorizeSite(actionOf(root)))

		// Who still calls without signing in, for Hadron Admins.
		r.With(middleware.RequirePerson).Get("/unsigned-callers", cfg.UnsignedHandler.List)

		// The whole audit log, for Hadron Admins; a project's own is below.
		r.With(middleware.RequirePerson).Get("/audit", cfg.AuditHandler.List)
		r.With(middleware.RequirePerson).Get("/audit/export", cfg.AuditHandler.Export)

		// Global reads (no key required, unless sign-in is)
		r.Get("/me", signIn.Me)
		r.Get("/version", cfg.VersionHandler.Get)
		r.Get("/projects", cfg.ProjectHandler.List)
		r.Get("/onboarding", cfg.OnboardingHandler.Get)
		r.Get("/agent-api", cfg.AgentAPIHandler.Get)
		r.Get("/openapi.json", openAPI.Get)
		r.Get("/activity", cfg.ActivityHandler.Get)
		r.Get("/suggestions", cfg.SuggestionHandler.List)

		// Prometheus metrics, in the text exposition format rather than the
		// JSON envelope. Open unless HADRON_METRICS_TOKEN is set or sign-in is
		// required.
		r.With(middleware.MetricsToken(metricsToken, mode == signin.ModeRequired)).Get("/metrics", cfg.MetricsHandler.Get)

		// Global writes: a valid key for any project, or the web UI.
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireAnyKeyOrBrowser(cfg.ProjectSvc, actionOf(root), allowedOrigins))
			r.Post("/projects", cfg.ProjectHandler.Create)
			r.Post("/suggestions", cfg.SuggestionHandler.Create)
			r.Patch("/suggestions", cfg.SuggestionHandler.UpdateStatus)

			// Provisioning keys, for Hadron Admins, and the one thing such a key
			// does beside creating projects.
			r.Route("/provisioning-keys", func(r chi.Router) {
				r.Use(middleware.RequirePerson)
				r.Get("/", cfg.ProvisioningHandler.List)
				r.Post("/", cfg.ProvisioningHandler.Create)
				r.Delete("/{keyID}", cfg.ProvisioningHandler.Revoke)
			})
			r.With(middleware.RequireProvisioningKey).Delete("/provisioned-keys/{keyID}", cfg.ProvisioningHandler.RevokeMade)
		})

		// Project-scoped routes. Reads are keyless unless REQUIRE_API_KEY is
		// set or sign-in is required; every write needs a key for this project or the web UI.
		r.Route("/projects/{slug}", func(r chi.Router) {
			r.Use(middleware.APIKeyAuth(cfg.ProjectSvc))
			r.Use(middleware.RequireKeyOrBrowser(allowedOrigins))
			r.Use(middleware.AuthorizeProject(actionOf(root), cfg.Roles))
			r.Use(middleware.RefuseArchived(actionOf(root), cfg.SignIn != nil))
			r.Use(handlers.ShortReferences(cfg.ShortReferences))

			// Project management
			r.Get("/", cfg.ProjectHandler.Get)
			r.Patch("/", cfg.ProjectHandler.Update)
			r.Delete("/", cfg.ProjectHandler.Delete)
			// Where people sign in, archiving is for them alone, as deleting an
			// archived project is.
			r.Group(func(r chi.Router) {
				if cfg.SignIn != nil {
					r.Use(middleware.RequirePerson)
				}
				r.Post("/archive", cfg.ProjectHandler.Archive)
				r.Post("/restore", cfg.ProjectHandler.Restore)
			})

			// API keys: the project's, and people's own. Whose the caller may
			// see and change is in service.KeyCaller. Listing returns key
			// prefixes, never secrets.
			r.Route("/keys", func(r chi.Router) {
				r.Get("/", cfg.ProjectHandler.ListKeys)
				r.Post("/", cfg.ProjectHandler.CreateKey)
				r.Patch("/{keyID}", cfg.ProjectHandler.UpdateKey)
				r.Post("/{keyID}/rotate", cfg.ProjectHandler.RotateKey)
				r.Delete("/{keyID}", cfg.ProjectHandler.DeleteKey)
			})

			// Who has which role in the project. For people alone: whoever could
			// add a member without signing in could make themselves an Admin.
			r.Route("/members", func(r chi.Router) {
				r.Use(middleware.RequirePerson)
				r.Get("/", cfg.MemberHandler.List)
				r.Post("/", cfg.MemberHandler.Add)
				r.Get("/search", cfg.MemberHandler.Search)
				r.Patch("/{memberID}", cfg.MemberHandler.Update)
				r.Delete("/{memberID}", cfg.MemberHandler.Remove)
			})

			// What the audit log has about this project, for its Admins, and
			// for people alone.
			r.With(middleware.RequirePerson).Get("/audit", cfg.AuditHandler.ListForProject)
			r.With(middleware.RequirePerson).Get("/audit/export", cfg.AuditHandler.ExportForProject)

			// Sub-projects
			r.Route("/sub-projects", func(r chi.Router) {
				r.Post("/", cfg.SubProjectHandler.Create)
				r.Get("/", cfg.SubProjectHandler.List)
				r.Get("/{subSlug}", cfg.SubProjectHandler.Get)
				r.Patch("/{subSlug}", cfg.SubProjectHandler.Update)
				r.Delete("/{subSlug}", cfg.SubProjectHandler.Delete)
			})

			// Specs
			r.Route("/specs", func(r chi.Router) {
				r.Post("/", cfg.SpecHandler.Create)
				r.Get("/", cfg.SpecHandler.List)
				r.Get("/{specID}", cfg.SpecHandler.Get)
				r.Patch("/{specID}", cfg.SpecHandler.Update)
				r.Post("/{specID}/transition", cfg.SpecHandler.Transition)
				r.Get("/{specID}/tickets", cfg.SpecHandler.ListTickets)
				r.Delete("/{specID}", cfg.SpecHandler.Delete)
			})

			// Agent session briefing
			r.Get("/ignite", cfg.IgniteHandler.Get)

			// Project memories, which are notes where settings.coordinator_notes is
			// on. Erasing one takes a Project Admin, or an owner key.
			r.Route("/memories", func(r chi.Router) {
				r.Post("/", cfg.MemoryHandler.Create)
				r.Get("/", cfg.MemoryHandler.List)
				r.Get("/counts", cfg.MemoryHandler.Counts)
				r.Get("/{memoryID}", cfg.MemoryHandler.Get)
				r.Patch("/{memoryID}", cfg.MemoryHandler.Update)
				r.Delete("/{memoryID}", cfg.MemoryHandler.Delete)
				r.Get("/{memoryID}/history", cfg.MemoryHandler.History)
				r.Post("/{memoryID}/accept", cfg.MemoryHandler.Accept)
				r.Post("/{memoryID}/pin", cfg.MemoryHandler.Pin)
				r.Post("/{memoryID}/unpin", cfg.MemoryHandler.Unpin)
				r.Post("/{memoryID}/restore", cfg.MemoryHandler.Restore)
				r.With(middleware.RequireOwnerKey).Post("/{memoryID}/erase", cfg.MemoryHandler.Erase)
			})

			// Benchmarks: the numbers the project watches, and the runs that
			// measured them. A benchmark is named by its reference (HDN-B3), its
			// key or its UUID, and a run by its UUID.
			r.Route("/benchmarks", func(r chi.Router) {
				r.Post("/", cfg.BenchmarkHandler.Create)
				r.Get("/", cfg.BenchmarkHandler.List)
				r.Get("/{benchmarkRef}", cfg.BenchmarkHandler.Get)
				r.Patch("/{benchmarkRef}", cfg.BenchmarkHandler.Update)
				r.Get("/{benchmarkRef}/history", cfg.BenchmarkHandler.History)
				r.Post("/{benchmarkRef}/baseline", cfg.BenchmarkHandler.SetBaseline)
			})
			r.Get("/benchmark-summary", cfg.BenchmarkHandler.Summary)
			r.Route("/benchmark-runs", func(r chi.Router) {
				r.Post("/", cfg.BenchmarkHandler.SendRun)
				r.Get("/", cfg.BenchmarkHandler.ListRuns)
				r.Get("/{benchmarkRunID}", cfg.BenchmarkHandler.GetRun)
				r.Post("/{benchmarkRunID}/void", cfg.BenchmarkHandler.VoidRun)
			})

			// Decision records: questions for the owner and their answers.
			// Any key, and the web UI, may ask and answer. A decision is
			// named by its UUID or its key.
			r.Route("/decisions", func(r chi.Router) {
				r.Post("/", cfg.DecisionHandler.Create)
				r.Get("/", cfg.DecisionHandler.List)
				r.Get("/{decisionID}", cfg.DecisionHandler.Get)
				r.Post("/{decisionID}/answer", cfg.DecisionHandler.Answer)
			})

			// Lanes and their waves. A lane or a wave is named by its UUID or
			// its display id (HDN-L3, HDN-L3-W2). Every write sets the
			// lane's heartbeat.
			r.Route("/lanes", func(r chi.Router) {
				r.Post("/", cfg.LaneHandler.Create)
				r.Get("/", cfg.LaneHandler.List)
				r.Get("/{laneID}", cfg.LaneHandler.Get)
				r.Patch("/{laneID}", cfg.LaneHandler.Update)
				r.Post("/{laneID}/transition", cfg.LaneHandler.Transition)
				r.Post("/{laneID}/next", cfg.LaneHandler.SetNext)
				r.Post("/{laneID}/heartbeat", cfg.LaneHandler.Heartbeat)
				r.Get("/{laneID}/log", cfg.LaneHandler.GetLog)
				r.Get("/{laneID}/telemetry", cfg.TelemetryHandler.Lane)
				r.Post("/{laneID}/log", cfg.LaneHandler.AppendLog)
				r.Post("/{laneID}/waves", cfg.WaveHandler.Create)
				r.Get("/{laneID}/deploys", cfg.DeployHandler.ListByLane)
				r.Post("/{laneID}/gates", cfg.GateHandler.Create)
				r.Get("/{laneID}/gates", cfg.GateHandler.ListForLane)
			})
			r.Route("/waves", func(r chi.Router) {
				r.Patch("/{waveID}", cfg.WaveHandler.Update)
				r.Post("/{waveID}/transition", cfg.WaveHandler.Transition)
				r.Put("/{waveID}/tickets", cfg.WaveHandler.SetTickets)
				r.Post("/{waveID}/deploys", cfg.DeployHandler.Start)
				r.Get("/{waveID}/deploys", cfg.DeployHandler.ListByWave)
			})
			// Deploy records. A deploy is named by its UUID; a finish may name
			// the wave whose deploy is running.
			r.Route("/deploys", func(r chi.Router) {
				r.Get("/{deployID}", cfg.DeployHandler.Get)
				r.Post("/{deployID}/finish", cfg.DeployHandler.Finish)
			})

			// Lane gates and their checklists. A gate is named by its UUID
			// or its display id (HDN-L3-G1), an item by its UUID. Agents
			// open, fill and submit a gate; deciding takes an owner key.
			r.Route("/gates", func(r chi.Router) {
				r.Get("/{gateID}", cfg.GateHandler.Get)
				r.Post("/{gateID}/items", cfg.GateHandler.AddItem)
				r.Post("/{gateID}/submit", cfg.GateHandler.Submit)
				r.Post("/{gateID}/withdraw", cfg.GateHandler.Withdraw)
				r.With(middleware.RequireOwnerKey).Post("/{gateID}/decide", cfg.GateHandler.Decide)
				r.Post("/{gateID}/acceptance", cfg.GateHandler.AddAcceptance)
			})
			r.Patch("/gate-items/{itemID}", cfg.GateHandler.UpdateItem)
			// The user acceptance list. Agents write it; only a person marks
			// it.
			r.Route("/gate-acceptance/{acceptanceID}", func(r chi.Router) {
				r.Patch("/", cfg.GateHandler.UpdateAcceptance)
				r.Delete("/", cfg.GateHandler.DeleteAcceptance)
				r.With(middleware.RequireTester).Put("/mark", cfg.GateHandler.MarkAcceptance)
				r.With(middleware.RequireTester).Delete("/mark", cfg.GateHandler.ClearAcceptance)
			})

			// Telemetry of the whole project; a lane's is under /lanes.
			r.Get("/telemetry", cfg.TelemetryHandler.Project)

			// Analytics
			r.Route("/analytics", func(r chi.Router) {
				r.Get("/", cfg.AnalyticsHandler.GetSummary)
				r.Get("/export", cfg.AnalyticsHandler.ExportCSV)
			})

			// Tickets
			r.Route("/tickets", func(r chi.Router) {
				r.Post("/", cfg.TicketHandler.Create)
				r.Get("/", cfg.TicketHandler.List)
				r.Get("/next", cfg.TicketHandler.GetNext)
				r.Get("/search", cfg.TicketHandler.Search)
				r.Get("/count", cfg.TicketHandler.Count)
				r.Get("/summary", cfg.TicketHandler.Summary)

				// Bulk operations: a list of tickets in, a result per ticket out.
				r.Post("/bulk/transition", cfg.TicketHandler.BulkTransition)
				r.Post("/bulk/label", cfg.TicketHandler.BulkLabel)
				r.Post("/bulk/link", cfg.TicketHandler.BulkLink)
				r.Post("/bulk/close", cfg.TicketHandler.BulkClose)

				r.Get("/{ticketID}", cfg.TicketHandler.Get)
				r.Patch("/{ticketID}", cfg.TicketHandler.Update)
				r.Post("/{ticketID}/transition", cfg.TicketHandler.Transition)
				r.Delete("/{ticketID}", cfg.TicketHandler.Delete)

				// Reopening a done or cancelled ticket takes an owner key.
				r.With(middleware.RequireOwnerKey).Post("/{ticketID}/reopen", cfg.TicketHandler.Reopen)

				// Typed links (duplicates, supersedes, related)
				r.Post("/{ticketID}/links", cfg.TicketHandler.AddLink)
				r.Delete("/{ticketID}/links/{linkType}/{targetID}", cfg.TicketHandler.RemoveLink)

				// Dependencies (blocks, blocked_by)
				r.Post("/{ticketID}/dependencies", cfg.TicketHandler.AddDependencies)
				r.Delete("/{ticketID}/dependencies", cfg.TicketHandler.RemoveDependencies)

				// Agent endpoints
				r.Post("/{ticketID}/claim", cfg.TicketHandler.Claim)
				r.Post("/{ticketID}/complete", cfg.TicketHandler.Complete)
				r.Post("/{ticketID}/cost", cfg.TicketHandler.ReportCost)
				r.Post("/{ticketID}/notes", cfg.TicketHandler.PostNotes)
				r.Post("/{ticketID}/criteria/{criterionID}", cfg.TicketHandler.ReportCriterion)

				// Execution log
				r.Get("/{ticketID}/log", cfg.TicketHandler.GetLog)
				r.Post("/{ticketID}/log", cfg.TicketHandler.AppendLog)

				// Milestone events: the pipeline stages a ticket passed through
				r.Get("/{ticketID}/events", cfg.EventHandler.List)
				r.Post("/{ticketID}/events", cfg.EventHandler.Create)
			})

			// Agent runs: one record per launch of a sub-agent. Ending a run
			// brings its ticket's cost up to date.
			r.Route("/runs", func(r chi.Router) {
				r.Post("/", cfg.RunHandler.Start)
				r.Get("/", cfg.RunHandler.List)
				r.Patch("/{runID}", cfg.RunHandler.Update)
				r.Post("/{runID}/end", cfg.RunHandler.End)
			})
		})
	})

	// Serve React SPA for non-API routes (production only)
	if cfg.StaticFS != nil {
		r.NotFound(spa.Handler(cfg.StaticFS))
	}

	return r
}
