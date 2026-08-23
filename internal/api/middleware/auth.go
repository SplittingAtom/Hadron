package middleware

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

type contextKey string

const (
	ProjectContextKey    contextKey = "project"
	authMethodContextKey contextKey = "auth_method"
)

// AuthMethod records how a request established its project context.
type AuthMethod string

const (
	// AuthMethodAPIKey means the caller presented a valid X-API-Key.
	AuthMethodAPIKey AuthMethod = "api_key"
	// AuthMethodKeyless means the project came from the URL slug alone —
	// the path the web UI uses on a trusted network.
	AuthMethodKeyless AuthMethod = "keyless"
)

func GetProject(ctx context.Context) *models.Project {
	p, _ := ctx.Value(ProjectContextKey).(*models.Project)
	return p
}

// GetAuthMethod reports how the request authenticated. Routes that need to
// treat keyed and keyless callers differently branch on this.
func GetAuthMethod(ctx context.Context) AuthMethod {
	m, _ := ctx.Value(authMethodContextKey).(AuthMethod)
	return m
}

// RequireAPIKeyEnabled reports whether the keyless slug fallback is disabled.
// It defaults to false: on a trusted LAN the web UI calls the API without a
// key. Set REQUIRE_API_KEY=true to demand a key on every project-scoped route,
// which is what a deployment reachable beyond a trusted network should do.
func RequireAPIKeyEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("REQUIRE_API_KEY"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// APIKeyAuth validates the X-API-Key header and injects the project into the
// request context.
//
// An API key belongs to exactly one project, so a keyed request addressed to a
// different project's URL is refused rather than silently served from the key's
// own project. Without a key the project is resolved from the URL slug, unless
// REQUIRE_API_KEY is set.
func APIKeyAuth(projectSvc *service.ProjectService) func(http.Handler) http.Handler {
	requireKey := RequireAPIKeyEnabled()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			apiKey := r.Header.Get("X-API-Key")

			if apiKey != "" {
				// API key auth path (agents, CLI)
				if !strings.HasPrefix(apiKey, "hdn_proj_") {
					writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid API key format")
					return
				}

				project, err := projectSvc.AuthenticateKey(r.Context(), apiKey)
				if err != nil {
					writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid API key")
					return
				}

				// Refuse to act on another project's URL with this key.
				if slug := chi.URLParam(r, "slug"); slug != "" && !strings.EqualFold(slug, project.Slug) {
					writeError(w, http.StatusForbidden, "FORBIDDEN",
						"API key does not belong to project "+slug)
					return
				}

				ctx := context.WithValue(r.Context(), ProjectContextKey, project)
				ctx = context.WithValue(ctx, authMethodContextKey, AuthMethodAPIKey)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			if requireKey {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "X-API-Key header is required")
				return
			}

			// No API key — fall back to slug-based lookup (web UI)
			slug := chi.URLParam(r, "slug")
			if slug == "" {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "X-API-Key header or project slug is required")
				return
			}

			project, err := projectSvc.GetBySlug(r.Context(), slug)
			if err != nil {
				writeError(w, http.StatusNotFound, "NOT_FOUND", "project not found")
				return
			}

			ctx := context.WithValue(r.Context(), ProjectContextKey, project)
			ctx = context.WithValue(ctx, authMethodContextKey, AuthMethodKeyless)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireKeyOrBrowser restricts a route to callers that either presented an API
// key for this project or are the web UI in a browser.
//
// Browsers attach an Origin header to the state-changing methods this guards,
// same-origin included; command-line agents using curl send none. Requests are
// accepted when that Origin (or, failing that, the Referer) is the server's own
// host or one of the configured CORS origins — the Vite dev server on another
// port is cross-origin and already listed there.
//
// Origin is trivially spoofed, so this is a guardrail for a trusted network,
// not a security boundary: it stops an agent from minting credentials for
// itself, it does not stop someone who has decided to. Set REQUIRE_API_KEY to
// turn credential management into a key-only operation.
func RequireKeyOrBrowser(allowedOrigins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if host := originHost(strings.TrimSpace(o)); host != "" {
			allowed[host] = true
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if GetAuthMethod(r.Context()) == AuthMethodAPIKey {
				next.ServeHTTP(w, r)
				return
			}

			origin := r.Header.Get("Origin")
			if origin == "" {
				origin = r.Header.Get("Referer")
			}

			if host := originHost(origin); host != "" && (host == r.Host || allowed[host]) {
				next.ServeHTTP(w, r)
				return
			}

			writeError(w, http.StatusForbidden, "FORBIDDEN",
				"API key management requires an API key for this project, or a request from the web UI")
		})
	}
}

// originHost extracts host:port from an Origin or Referer value, returning ""
// when the value is absent or unparseable.
func originHost(value string) string {
	if value == "" {
		return ""
	}
	u, err := url.Parse(value)
	if err != nil {
		return ""
	}
	return u.Host
}
