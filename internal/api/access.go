package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/splittingatom/hadron/internal/api/handlers"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/signin"
)

// routeActions says what every route does, for the roles of people who are
// signed in. A route that is not here is refused to them, and fails the tests.
//
// Some rules depend on more than the route and are asked for in the handler:
// approving a spec, changing an agent cap, and whose an API key is.
var routeActions = map[string]policy.Action{
	"GET /api/v1/me":           policy.Public,
	"GET /api/v1/version":      policy.Public,
	"GET /api/v1/onboarding":   policy.Public,
	"GET /api/v1/agent-api":    policy.Public,
	"GET /api/v1/openapi.json": policy.Public,
	"GET /api/v1/metrics":      policy.Public, // it has a token of its own

	"GET /api/v1/projects":  policy.Own,
	"POST /api/v1/projects": policy.Site,
	"GET /api/v1/activity":  policy.Own,

	"GET /api/v1/unsigned-callers": policy.Site,
	"GET /api/v1/audit":            policy.Site,
	"GET /api/v1/audit/export":     policy.Site,

	"GET /api/v1/provisioning-keys":            policy.Site,
	"POST /api/v1/provisioning-keys":           policy.Site,
	"DELETE /api/v1/provisioning-keys/{keyID}": policy.Site,
	"DELETE /api/v1/provisioned-keys/{keyID}":  policy.Site, // and for no person: see provisioningRoutes

	"GET /api/v1/suggestions":   policy.Own,
	"POST /api/v1/suggestions":  policy.Own,
	"PATCH /api/v1/suggestions": policy.Own,

	"GET " + projectPath:               policy.Read,
	"PATCH " + projectPath:             policy.Manage,
	"DELETE " + projectPath:            policy.Site,
	"POST " + projectPath + "/archive": policy.Site,
	"POST " + projectPath + "/restore": policy.Site,

	"GET " + projectPath + "/audit":                     policy.Manage,
	"GET " + projectPath + "/audit/export":              policy.Manage,
	"GET " + projectPath + "/members":                   policy.Manage,
	"POST " + projectPath + "/members":                  policy.Manage,
	"GET " + projectPath + "/members/search":            policy.Manage,
	"PATCH " + projectPath + "/members/{memberID}":      policy.Manage,
	"DELETE " + projectPath + "/members/{memberID}":     policy.Manage,
	"GET " + projectPath + "/keys":                      policy.OwnKeys,
	"POST " + projectPath + "/keys":                     policy.OwnKeys,
	"PATCH " + projectPath + "/keys/{keyID}":            policy.OwnKeys,
	"POST " + projectPath + "/keys/{keyID}/rotate":      policy.OwnKeys,
	"DELETE " + projectPath + "/keys/{keyID}":           policy.OwnKeys,
	"GET " + projectPath + "/sub-projects":              policy.Read,
	"POST " + projectPath + "/sub-projects":             policy.Work,
	"GET " + projectPath + "/sub-projects/{subSlug}":    policy.Read,
	"PATCH " + projectPath + "/sub-projects/{subSlug}":  policy.Work,
	"DELETE " + projectPath + "/sub-projects/{subSlug}": policy.Delete,

	"GET " + projectPath + "/specs":                      policy.Read,
	"POST " + projectPath + "/specs":                     policy.Work,
	"GET " + projectPath + "/specs/{specID}":             policy.Read,
	"PATCH " + projectPath + "/specs/{specID}":           policy.Work,
	"POST " + projectPath + "/specs/{specID}/transition": policy.Work,
	"GET " + projectPath + "/specs/{specID}/tickets":     policy.Read,
	"DELETE " + projectPath + "/specs/{specID}":          policy.Delete,

	"GET " + projectPath + "/ignite":                       policy.Read,
	"GET " + projectPath + "/telemetry":                    policy.Read,
	"GET " + projectPath + "/analytics":                    policy.Read,
	"GET " + projectPath + "/analytics/export":             policy.Read,
	"GET " + projectPath + "/memories":                     policy.Read,
	"POST " + projectPath + "/memories":                    policy.Work,
	"GET " + projectPath + "/memories/counts":              policy.Read,
	"GET " + projectPath + "/memories/{memoryID}":          policy.Read,
	"PATCH " + projectPath + "/memories/{memoryID}":        policy.Work, // and who is the coordinator: see service.NoteActor
	"DELETE " + projectPath + "/memories/{memoryID}":       policy.Work, // it can be restored
	"GET " + projectPath + "/memories/{memoryID}/history":  policy.Read,
	"POST " + projectPath + "/memories/{memoryID}/accept":  policy.Work,
	"POST " + projectPath + "/memories/{memoryID}/pin":     policy.Work,
	"POST " + projectPath + "/memories/{memoryID}/unpin":   policy.Work,
	"POST " + projectPath + "/memories/{memoryID}/restore": policy.Work,
	"POST " + projectPath + "/memories/{memoryID}/erase":   policy.Decide,

	"GET " + projectPath + "/benchmarks":                            policy.Read,
	"GET " + projectPath + "/benchmark-summary":                     policy.Read,
	"POST " + projectPath + "/benchmarks":                           policy.Work,
	"GET " + projectPath + "/benchmarks/{benchmarkRef}":             policy.Read,
	"PATCH " + projectPath + "/benchmarks/{benchmarkRef}":           policy.Work, // approving takes Decide
	"GET " + projectPath + "/benchmarks/{benchmarkRef}/history":     policy.Read,
	"POST " + projectPath + "/benchmarks/{benchmarkRef}/baseline":   policy.Work,
	"GET " + projectPath + "/benchmark-runs":                        policy.Read,
	"POST " + projectPath + "/benchmark-runs":                       policy.Work,
	"GET " + projectPath + "/benchmark-runs/{benchmarkRunID}":       policy.Read,
	"POST " + projectPath + "/benchmark-runs/{benchmarkRunID}/void": policy.Work, // the run stays to be seen

	"GET " + projectPath + "/decisions":                      policy.Read,
	"POST " + projectPath + "/decisions":                     policy.Work,
	"GET " + projectPath + "/decisions/{decisionID}":         policy.Read,
	"POST " + projectPath + "/decisions/{decisionID}/answer": policy.Work,

	"GET " + projectPath + "/lanes":                      policy.Read,
	"POST " + projectPath + "/lanes":                     policy.Work,
	"GET " + projectPath + "/lanes/{laneID}":             policy.Read,
	"PATCH " + projectPath + "/lanes/{laneID}":           policy.Work,
	"POST " + projectPath + "/lanes/{laneID}/transition": policy.Work,
	"POST " + projectPath + "/lanes/{laneID}/next":       policy.Work,
	"POST " + projectPath + "/lanes/{laneID}/heartbeat":  policy.Work,
	"GET " + projectPath + "/lanes/{laneID}/log":         policy.Read,
	"POST " + projectPath + "/lanes/{laneID}/log":        policy.Work,
	"GET " + projectPath + "/lanes/{laneID}/telemetry":   policy.Read,
	"POST " + projectPath + "/lanes/{laneID}/waves":      policy.Work,
	"GET " + projectPath + "/lanes/{laneID}/deploys":     policy.Read,
	"GET " + projectPath + "/lanes/{laneID}/gates":       policy.Read,
	"POST " + projectPath + "/lanes/{laneID}/gates":      policy.Work,
	"PATCH " + projectPath + "/waves/{waveID}":           policy.Work,
	"POST " + projectPath + "/waves/{waveID}/transition": policy.Work,
	"PUT " + projectPath + "/waves/{waveID}/tickets":     policy.Work,
	"GET " + projectPath + "/waves/{waveID}/deploys":     policy.Read,
	"POST " + projectPath + "/waves/{waveID}/deploys":    policy.Work,
	"GET " + projectPath + "/deploys/{deployID}":         policy.Read,
	"POST " + projectPath + "/deploys/{deployID}/finish": policy.Work,
	"GET " + projectPath + "/gates/{gateID}":             policy.Read,
	"POST " + projectPath + "/gates/{gateID}/items":      policy.Work,
	"POST " + projectPath + "/gates/{gateID}/submit":     policy.Work,
	"POST " + projectPath + "/gates/{gateID}/withdraw":   policy.Work,
	"POST " + projectPath + "/gates/{gateID}/decide":     policy.Decide,
	"PATCH " + projectPath + "/gate-items/{itemID}":      policy.Work,

	"POST " + projectPath + "/gates/{gateID}/acceptance":             policy.Work,
	"PATCH " + projectPath + "/gate-acceptance/{acceptanceID}":       policy.Work,
	"DELETE " + projectPath + "/gate-acceptance/{acceptanceID}":      policy.Work,
	"PUT " + projectPath + "/gate-acceptance/{acceptanceID}/mark":    policy.Work, // skipping takes Decide
	"DELETE " + projectPath + "/gate-acceptance/{acceptanceID}/mark": policy.Work,
	"GET " + projectPath + "/runs":                                   policy.Read,
	"POST " + projectPath + "/runs":                                  policy.Work,
	"PATCH " + projectPath + "/runs/{runID}":                         policy.Work,
	"POST " + projectPath + "/runs/{runID}/end":                      policy.Work,

	"GET " + projectPath + "/tickets":                                           policy.Read,
	"POST " + projectPath + "/tickets":                                          policy.Work,
	"GET " + projectPath + "/tickets/next":                                      policy.Read,
	"GET " + projectPath + "/tickets/search":                                    policy.Read,
	"GET " + projectPath + "/tickets/count":                                     policy.Read,
	"GET " + projectPath + "/tickets/summary":                                   policy.Read,
	"POST " + projectPath + "/tickets/bulk/transition":                          policy.Work,
	"POST " + projectPath + "/tickets/bulk/label":                               policy.Work,
	"POST " + projectPath + "/tickets/bulk/link":                                policy.Work,
	"POST " + projectPath + "/tickets/bulk/close":                               policy.Work,
	"GET " + projectPath + "/tickets/{ticketID}":                                policy.Read,
	"PATCH " + projectPath + "/tickets/{ticketID}":                              policy.Work,
	"DELETE " + projectPath + "/tickets/{ticketID}":                             policy.Delete,
	"POST " + projectPath + "/tickets/{ticketID}/transition":                    policy.Work,
	"POST " + projectPath + "/tickets/{ticketID}/reopen":                        policy.Decide,
	"POST " + projectPath + "/tickets/{ticketID}/links":                         policy.Work,
	"DELETE " + projectPath + "/tickets/{ticketID}/links/{linkType}/{targetID}": policy.Work,
	"POST " + projectPath + "/tickets/{ticketID}/dependencies":                  policy.Work,
	"DELETE " + projectPath + "/tickets/{ticketID}/dependencies":                policy.Work,
	"POST " + projectPath + "/tickets/{ticketID}/claim":                         policy.Work,
	"POST " + projectPath + "/tickets/{ticketID}/complete":                      policy.Work,
	"POST " + projectPath + "/tickets/{ticketID}/cost":                          policy.Work,
	"POST " + projectPath + "/tickets/{ticketID}/notes":                         policy.Work,
	"POST " + projectPath + "/tickets/{ticketID}/criteria/{criterionID}":        policy.Work,
	"GET " + projectPath + "/tickets/{ticketID}/log":                            policy.Read,
	"POST " + projectPath + "/tickets/{ticketID}/log":                           policy.Work,
	"GET " + projectPath + "/tickets/{ticketID}/events":                         policy.Read,
	"POST " + projectPath + "/tickets/{ticketID}/events":                        policy.Work,
}

// provisioningRoutes are the routes a provisioning key is for. It is refused on
// every other one.
var provisioningRoutes = map[string]bool{
	"POST /api/v1/projects":                   true,
	"DELETE /api/v1/provisioned-keys/{keyID}": true,
}

// provisioningMayUse says whether a request is headed for one of
// provisioningRoutes. It reads the path the router will go by.
func provisioningMayUse(routes chi.Routes) func(*http.Request) bool {
	return func(r *http.Request) bool {
		return provisioningRoutes[r.Method+" "+handlers.RouteKey(patternOf(routes, r))]
	}
}

// patternOf finds the route a request is headed for, by the path the router
// will go by, or nothing.
func patternOf(routes chi.Routes, r *http.Request) string {
	path := r.URL.RawPath
	if path == "" {
		path = r.URL.Path
	}
	return routes.Find(chi.NewRouteContext(), r.Method, path)
}

// openRoutes are the routes outside /api/v1 that a server which requires
// sign-in serves to anyone. It refuses any other there. Under /api/v1 they are
// the ones whose action is policy.Public. The web UI's own files are no route:
// they answer what no route does, and hold no data.
var openRoutes = map[string]bool{
	"GET /health":                true,
	"GET /ready":                 true,
	"GET /auth/sign-in":          true,
	"GET " + signin.CallbackPath: true,
	"POST /auth/sign-out":        true,
}

// mcpPath is open to requests of any method, because MCPAuth asks each for a key.
const mcpPath = "/mcp"

func declaredOpen(routes chi.Routes) func(*http.Request) bool {
	return func(r *http.Request) bool {
		pattern := patternOf(routes, r)
		return pattern == "" || pattern == mcpPath || strings.HasPrefix(pattern, apiPrefix+"/") || openRoutes[r.Method+" "+pattern]
	}
}

// callerNeed says what a request under /api/v1 needs where sign-in is required.
// A route with no action is not public.
func callerNeed(routes chi.Routes, metricsToken string) func(*http.Request) middleware.CallerNeed {
	return func(r *http.Request) middleware.CallerNeed {
		route := handlers.RouteKey(patternOf(routes, r))
		action := routeActions[r.Method+" "+route]
		return middleware.CallerNeed{
			Route:        route,
			Public:       action == policy.Public,
			NoToken:      route == handlers.MetricsPath && metricsToken == "",
			KeyUnchecked: action == policy.Own && r.Method == http.MethodGet,
		}
	}
}

// actionOf finds the action of the route a request is headed for. matched is
// false when no route answers it, and declared when the route has no action.
func actionOf(routes chi.Routes) func(*http.Request) (action policy.Action, matched, declared bool) {
	return func(r *http.Request) (policy.Action, bool, bool) {
		pattern := patternOf(routes, r)
		if pattern == "" {
			return "", false, false
		}
		action, declared := routeActions[r.Method+" "+handlers.RouteKey(pattern)]
		return action, true, declared
	}
}

// UndeclaredRoutes lists the routes under /api/v1 with no action, and the
// actions of routes the router does not serve.
func UndeclaredRoutes(router chi.Routes) []string {
	var problems []string
	served := map[string]bool{}
	for _, rt := range Routes(router) {
		served[rt.Key()] = true
		if _, declared := routeActions[rt.Key()]; !declared {
			problems = append(problems, rt.Key()+" is served and has no action in routeActions")
		}
	}
	for key := range routeActions {
		if !served[key] {
			problems = append(problems, key+" has an action and is not served")
		}
	}
	return problems
}
