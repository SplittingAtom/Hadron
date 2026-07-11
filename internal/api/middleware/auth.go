package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

type contextKey string

const ProjectContextKey contextKey = "project"

func GetProject(ctx context.Context) *models.Project {
	p, _ := ctx.Value(ProjectContextKey).(*models.Project)
	return p
}

// APIKeyAuth validates the X-API-Key header and injects the project into context.
// If no API key is provided, it falls back to looking up the project by slug
// from the URL (for web UI access). Agent clients should always provide a key.
func APIKeyAuth(projectSvc *service.ProjectService) func(http.Handler) http.Handler {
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

				ctx := context.WithValue(r.Context(), ProjectContextKey, project)
				next.ServeHTTP(w, r.WithContext(ctx))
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
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
