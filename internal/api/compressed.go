package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/splittingatom/hadron/internal/api/handlers"
)

// compressedRoutes are the routes whose large answers go out compressed.
//
// It is a list of what is compressed and not of what is not, so that a route
// somebody adds is left alone until they put it here: forgetting costs a
// larger answer and not a secret. The size of a compressed answer tells how
// much of it repeats. Where an answer holds text the caller chose beside text
// they may not read, whoever can make a browser ask, and can see how long the
// answers are, guesses the second a letter at a time (the BREACH attack).
//
// So a route belongs here when its answer is large, holds no key, token or
// session, and does not repeat what the request said. Left out for that:
//
//   - /tickets/search repeats the query, and /ignite the ?agent= it was asked as
//   - /benchmarks and /benchmarks/{ref} repeat the ?environment= they were asked for
//   - /keys and /provisioning-keys list keys; the audit log tells of them
//   - /me, /members, /members/search and /unsigned-callers say who people are
//
// and /metrics and the exports, which are neither JSON nor Markdown and are
// written as they are read.
var compressedRoutes = map[string]bool{
	"/api/v1/onboarding":   true,
	"/api/v1/agent-api":    true,
	"/api/v1/openapi.json": true,
	"/api/v1/projects":     true,
	"/api/v1/activity":     true,
	"/api/v1/suggestions":  true,

	projectPath:                             true,
	projectPath + "/sub-projects":           true,
	projectPath + "/sub-projects/{subSlug}": true,

	projectPath + "/specs":                  true,
	projectPath + "/specs/{specID}":         true,
	projectPath + "/specs/{specID}/tickets": true,

	projectPath + "/telemetry": true,
	projectPath + "/analytics": true,

	projectPath + "/memories":                    true,
	projectPath + "/memories/{memoryID}":         true,
	projectPath + "/memories/{memoryID}/history": true,

	projectPath + "/benchmarks/{benchmarkRef}/history": true,
	projectPath + "/benchmark-runs":                    true,
	projectPath + "/benchmark-runs/{benchmarkRunID}":   true,

	projectPath + "/decisions":              true,
	projectPath + "/decisions/{decisionID}": true,

	projectPath + "/lanes":                    true,
	projectPath + "/lanes/{laneID}":           true,
	projectPath + "/lanes/{laneID}/log":       true,
	projectPath + "/lanes/{laneID}/telemetry": true,
	projectPath + "/lanes/{laneID}/deploys":   true,
	projectPath + "/lanes/{laneID}/gates":     true,
	projectPath + "/waves/{waveID}/deploys":   true,
	projectPath + "/deploys/{deployID}":       true,
	projectPath + "/gates/{gateID}":           true,
	projectPath + "/runs":                     true,

	projectPath + "/tickets":                   true,
	projectPath + "/tickets/next":              true,
	projectPath + "/tickets/{ticketID}":        true,
	projectPath + "/tickets/{ticketID}/log":    true,
	projectPath + "/tickets/{ticketID}/events": true,
}

// mayCompress reports whether the route that is answering is one of
// compressedRoutes. It goes by the route the router took.
func mayCompress(r *http.Request) bool {
	return compressedRoutes[handlers.RouteKey(chi.RouteContext(r.Context()).RoutePattern())]
}
