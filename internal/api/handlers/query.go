package handlers

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// A route accepts the query parameters QueryParams lists for it and no
// others. StrictQuery enforces that for every /api/v1 route before the handler
// runs, so a route that is not in the table accepts none: a new route is
// strict without anyone remembering to make it so, and a parameter a handler
// reads has to be declared here to get through.
//
// The table also holds the two checks that are the same wherever a parameter
// appears: an integer's range and an enum's values. Anything else about a
// value (the ticket filters, for one) is the handler's to check.

// QueryParam is one query parameter a route accepts.
type QueryParam struct {
	Name string
	// Min and Max bound an integer parameter. Max is 0 for any other kind.
	Min, Max int
	// Enum, when set, holds the only values the parameter takes.
	Enum models.Enum
}

func param(name string) QueryParam { return QueryParam{Name: name} }

func intParam(name string, min, max int) QueryParam {
	return QueryParam{Name: name, Min: min, Max: max}
}

func enumParam(name string, enum models.Enum) QueryParam {
	return QueryParam{Name: name, Enum: enum}
}

func params(names ...string) []QueryParam {
	out := make([]QueryParam, len(names))
	for i, name := range names {
		out[i] = param(name)
	}
	return out
}

func join(lists ...[]QueryParam) []QueryParam {
	var out []QueryParam
	for _, list := range lists {
		out = append(out, list...)
	}
	return out
}

// MaxPerPage is the largest page a list returns.
const MaxPerPage = 200

// maxPage keeps page times per_page inside a 32-bit offset.
const maxPage = 10_000_000

var (
	pageParams = []QueryParam{intParam("page", 1, maxPage), intParam("per_page", 1, MaxPerPage)}

	// The caller of a delete may name itself; see requestActor.
	actorParam = params("agent_id")

	// Which audit entries; see auditFilter.
	auditParams = []QueryParam{param("person"), enumParam("action", models.AuditAction("")), param("after"), param("before")}
)

const projectRoute = "/api/v1/projects/{slug}"

// QueryParams maps "METHOD pattern", as the router spells the pattern, to the
// query parameters that route accepts. A route that is absent accepts none.
var QueryParams = map[string][]QueryParam{
	"GET /api/v1/projects":           join([]QueryParam{enumParam("archived", archivedParam(""))}, pageParams),
	"DELETE /api/v1/projects/{slug}": params("confirm"),
	"GET /api/v1/audit":              join(params("project"), auditParams, pageParams),
	"GET /api/v1/audit/export":       join(params("project"), auditParams),
	"GET /api/v1/onboarding":         params("format"),
	"GET /api/v1/agent-api":          params("format"),
	"GET /api/v1/activity":           {intParam("limit", 1, 200), param("projects")},
	"GET /api/v1/suggestions":        join([]QueryParam{enumParam("status", models.SuggestionStatus(""))}, pageParams),
	// The suggestion to change is named in the query, not the path.
	"PATCH /api/v1/suggestions": params("id"),

	"GET " + projectRoute + "/audit":             join(auditParams, pageParams),
	"GET " + projectRoute + "/audit/export":      auditParams,
	"GET " + projectRoute + "/sub-projects":      pageParams,
	"GET " + projectRoute + "/specs":             join([]QueryParam{enumParam("status", models.SpecStatus(""))}, pageParams),
	"DELETE " + projectRoute + "/specs/{specID}": actorParam,
	"GET " + projectRoute + "/ignite":            params("agent", "format"),
	"GET " + projectRoute + "/memories": {intParam("limit", 1, 200), intParam("page", 1, maxPage),
		enumParam("status", models.NoteStatus("")), enumParam("out_of_date", outOfDateParam(""))},
	"DELETE " + projectRoute + "/memories/{memoryID}":    join([]QueryParam{enumParam("reason", models.NoteRemovalReason(""))}, actorParam),
	"GET " + projectRoute + "/analytics":                 {intParam("days", 1, 365)},
	"GET " + projectRoute + "/telemetry":                 {intParam("days", 1, service.MaxTelemetryDays)},
	"GET " + projectRoute + "/benchmarks":                join([]QueryParam{param("environment"), intParam("trend", 1, maxTrend)}, pageParams),
	"GET " + projectRoute + "/benchmarks/{benchmarkRef}": params("environment"),
	"GET " + projectRoute + "/benchmarks/{benchmarkRef}/history": {
		param("environment"), intParam("limit", 1, maxHistoryLimit)},
	"GET " + projectRoute + "/benchmark-runs": join(params("environment"), pageParams),
	"GET " + projectRoute + "/decisions": join([]QueryParam{
		param("q"), enumParam("status", models.DecisionStatus("")), param("key"),
		param("ticket_id"), param("spec_id"), param("lane_id"), param("benchmark_id"),
	}, pageParams),

	// Lanes and waves.
	"GET " + projectRoute + "/lanes":              join(params("status"), pageParams),
	"GET " + projectRoute + "/lanes/{laneID}/log": join(params("kind"), pageParams),
	// Deploy histories, of a lane and of a wave.
	"GET " + projectRoute + "/lanes/{laneID}/deploys": join(params("status"), pageParams),
	"GET " + projectRoute + "/waves/{waveID}/deploys": join(params("status"), pageParams),

	// Which submission's mark is taken back.
	"DELETE " + projectRoute + "/gate-acceptance/{acceptanceID}/mark": params("submission"),

	"GET " + projectRoute + "/tickets": join(ticketFilterParams, pageParams),
	// The count and the summary take the list's whole query string, sort
	// and paging included, so one query serves all three. Sort and paging do
	// not change a count.
	"GET " + projectRoute + "/tickets/count":   join(ticketFilterParams, pageParams),
	"GET " + projectRoute + "/tickets/summary": join(ticketFilterParams, pageParams),
	"GET " + projectRoute + "/tickets/next": {
		enumParam("type", models.TicketType("")), enumParam("priority", models.Priority("")),
	},
	"GET " + projectRoute + "/tickets/search":        {param("q"), intParam("limit", 1, maxSearchLimit)},
	"DELETE " + projectRoute + "/tickets/{ticketID}": actorParam,
	// A DELETE may name the dependencies to remove here, not in a body.
	"DELETE " + projectRoute + "/tickets/{ticketID}/dependencies": params("blocked_by", "blocks"),
	"GET " + projectRoute + "/tickets/{ticketID}/log":             join(params("kind"), pageParams),
	"GET " + projectRoute + "/tickets/{ticketID}/events":          join([]QueryParam{enumParam("type", models.EventType(""))}, pageParams),

	"GET " + projectRoute + "/members/search": {param("q")},
	"GET " + projectRoute + "/runs": join(
		[]QueryParam{enumParam("status", models.RunStatus("")), param("lane"), param("wave"), param("ticket")}, pageParams),
}

// maxSearchLimit is the most results GET /tickets/search returns.
const maxSearchLimit = 50

// StrictQuery refuses a request whose query string holds a parameter its
// route does not accept, or a value outside a declared range or enum. routes
// is the router the middleware is mounted on, used to find the route a
// request is headed for. A request that matches no route is passed on, to be
// answered 404.
func StrictQuery(routes chi.Routes) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery == "" {
				next.ServeHTTP(w, r)
				return
			}
			pattern := routes.Find(chi.NewRouteContext(), r.Method, r.URL.Path)
			if pattern == "" {
				next.ServeHTTP(w, r)
				return
			}
			if !strings.HasPrefix(pattern, "/api/v1/") {
				next.ServeHTTP(w, r)
				return
			}
			allowed := QueryParams[r.Method+" "+RouteKey(pattern)]
			if err := checkQuery(r, allowed); err != nil {
				writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RouteKey is a route pattern as QueryParams spells it: a sub-router's root
// is "/api/v1/projects/{slug}/tickets/" to the router and loses the slash.
func RouteKey(pattern string) string {
	if len(pattern) > 1 {
		return strings.TrimSuffix(pattern, "/")
	}
	return pattern
}

func checkQuery(r *http.Request, allowed []QueryParam) error {
	query := r.URL.Query()
	names := make([]string, 0, len(query))
	for name := range query {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		declared, known := QueryParam{}, false
		for _, p := range allowed {
			if p.Name == name {
				declared, known = p, true
				break
			}
		}
		if !known {
			return &fieldError{Field: name, Message: "unknown query parameter; " + acceptedParams(allowed)}
		}
		// An empty value is a parameter that was not set.
		value := query.Get(name)
		if value == "" {
			continue
		}
		switch {
		case declared.Max > 0:
			n, err := strconv.Atoi(value)
			if err != nil || n < declared.Min || n > declared.Max {
				return &fieldError{Field: name, Message: fmt.Sprintf(
					"expected an integer from %d to %d, got %q", declared.Min, declared.Max, value)}
			}
		case declared.Enum != nil:
			if !models.ValidEnum(declared.Enum, value) {
				return &fieldError{Field: name, Message: models.EnumMessage(declared.Enum, value)}
			}
		}
	}
	return nil
}

func acceptedParams(allowed []QueryParam) string {
	if len(allowed) == 0 {
		return "this endpoint takes no query parameters"
	}
	names := make([]string, len(allowed))
	for i, p := range allowed {
		names[i] = p.Name
	}
	return "accepted parameters are " + strings.Join(names, ", ")
}
