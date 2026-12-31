package middleware

import (
	"context"
	"errors"
	"net/http"

	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/signin"
)

const callerRequired = "this server requires sign-in: sign in to the web UI, or send an API key in the X-API-Key header"

// CallerNeed is what a server that requires sign-in asks of a request, by the
// route it is headed for. The zero value is a request no route answers.
type CallerNeed struct {
	// Route is the route's pattern.
	Route string
	// Public says that the route is declared to take neither a session nor a key.
	Public bool
	// NoToken says that the route takes a token of its own, and none is set: it
	// is served now and would not be.
	NoToken bool
	// KeyUnchecked says that a key sent to the route is otherwise not looked at.
	KeyUnchecked bool
}

// RequireDeclared stands before every route of a server that requires sign-in
// and refuses a route nobody declared, whoever asks. declared passes the routes
// under /api/v1, which RequireCaller guards.
func RequireDeclared(required bool, declared func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if !required {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !declared(r) {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", callerRequired)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireCaller stands before every route under /api/v1, after Session.
//
// Where sign-in is required it refuses a request with neither a session nor a
// valid key, unless the route is declared public. No Origin makes up for them.
// Where it is optional it lets every request through as it came, and counts the
// ones that were served and would then be refused.
func RequireCaller(mode signin.Mode, projects *service.ProjectService, unsigned *service.UnsignedCallerService, needOf func(*http.Request) CallerNeed) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		known := func(r *http.Request) bool {
			return GetSession(r.Context()) != nil || GetProvisioningKey(r.Context()) != nil
		}
		switch mode {
		case signin.ModeRequired:
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if needOf(r).Public || known(r) {
					next.ServeHTTP(w, r)
					return
				}
				secret := r.Header.Get("X-API-Key")
				if secret == "" {
					writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", callerRequired)
					return
				}
				project, key, err := projects.AuthenticateKey(r.Context(), secret)
				if err != nil {
					writeKeyError(w, err)
					return
				}
				next.ServeHTTP(w, r.WithContext(WithKey(r.Context(), project, key)))
			})
		case signin.ModeOptional:
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				need := needOf(r)
				if need.Route == "" || need.Public && !need.NoToken || known(r) && !need.NoToken {
					next.ServeHTTP(w, r)
					return
				}
				answer := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
				next.ServeHTTP(answer, r)
				if s := answer.Status(); s == http.StatusUnauthorized || s == http.StatusForbidden {
					return // refused as it is
				}
				if secret := r.Header.Get("X-API-Key"); secret != "" && !need.NoToken {
					if !need.KeyUnchecked || !keyRefused(r, projects, secret) {
						return
					}
				}
				unsigned.Count(r.Context(), models.UnsignedCall{Method: r.Method, Route: need.Route, Client: models.ClientName(r.UserAgent())})
			})
		}
		return next
	}
}

// keyRefused says whether a key would be refused, and not only because its
// owner cannot be asked about now.
func keyRefused(r *http.Request, projects *service.ProjectService, secret string) bool {
	_, _, err := projects.AuthenticateKey(context.WithoutCancel(r.Context()), secret)
	return err != nil && !errors.Is(err, signin.ErrUnavailable)
}

// authenticateKey finds the project and the key of a secret, unless
// RequireCaller has done so for this request.
func authenticateKey(r *http.Request, projects *service.ProjectService, secret string) (*models.Project, *models.APIKey, error) {
	if key, project := GetAPIKey(r.Context()), GetProject(r.Context()); key != nil && project != nil {
		return project, key, nil
	}
	return projects.AuthenticateKey(r.Context(), secret)
}
