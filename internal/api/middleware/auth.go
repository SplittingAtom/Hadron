package middleware

import (
	"context"
	"net/http"
	"strings"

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
// Routes that don't need auth (like POST /projects, GET /projects) should be excluded.
func APIKeyAuth(projectSvc *service.ProjectService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			apiKey := r.Header.Get("X-API-Key")
			if apiKey == "" {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "X-API-Key header is required")
				return
			}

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
		})
	}
}
