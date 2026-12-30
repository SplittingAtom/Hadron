package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
)

const roleContextKey contextKey = "project_role"

// RoleRequiredCode is the error code of a 403 that a person with a higher role
// would not have got.
const RoleRequiredCode = "ROLE_REQUIRED"

// Roles finds the role given to a person in a project, themselves or through
// their groups, or an empty one.
type Roles interface {
	Role(ctx context.Context, projectID, userID uuid.UUID, groupIDs []string) (models.ProjectRole, error)
	// Visited notes that a Hadron Admin opened a project they have no role in.
	Visited(ctx context.Context, project *models.Project, session *models.Session) error
}

// ActionOf names the action of the route a request is headed for.
type ActionOf func(*http.Request) (action policy.Action, matched, declared bool)

// GetRole returns the role of whoever is signed in, in the request's project.
func GetRole(ctx context.Context) models.ProjectRole {
	role, _ := ctx.Value(roleContextKey).(models.ProjectRole)
	return role
}

// Allowed says whether whoever sent the request may do this, for a rule that
// depends on more than the route. A request without a session passes, unless
// its key is held to its rights: it has been held to the rules for keys.
func Allowed(ctx context.Context, action policy.Action) error {
	session := GetSession(ctx)
	if session == nil {
		if key := GetAPIKey(ctx); key != nil && key.Held() {
			return policy.CheckKey(key.Rights, action)
		}
		return nil
	}
	return policy.Check(session.SiteRole, GetRole(ctx), action)
}

// AuthorizeSite holds a signed-in person to their role on the routes that are
// outside a project. A route under a project is left to AuthorizeProject.
func AuthorizeSite(actionOf ActionOf) func(http.Handler) http.Handler {
	return authorize(actionOf, func(_ *http.Request, action policy.Action) (models.ProjectRole, bool, error) {
		return "", action == policy.Public || action == policy.Own || action == policy.Site, nil
	})
}

// AuthorizeProject holds a signed-in person to their role in the project of
// the request, and a key to its rights (models.APIKey.Held), after APIKeyAuth.
func AuthorizeProject(actionOf ActionOf, roles Roles) func(http.Handler) http.Handler {
	return authorize(actionOf, func(r *http.Request, _ policy.Action) (models.ProjectRole, bool, error) {
		session, project := GetSession(r.Context()), GetProject(r.Context())
		given, err := roles.Role(r.Context(), project.ID, session.User.ID, session.GroupIDs)
		if err == nil && given == "" && session.SiteRole == models.SiteAdmin {
			err = roles.Visited(r.Context(), project, session)
		}
		return policy.Role(session.SiteRole, given), true, err
	})
}

func authorize(actionOf ActionOf, roleFor func(*http.Request, policy.Action) (role models.ProjectRole, mine bool, err error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session, key := GetSession(r.Context()), GetAPIKey(r.Context())
			if session == nil && (key == nil || !key.Held()) {
				next.ServeHTTP(w, r)
				return
			}
			action, matched, declared := actionOf(r)
			if !matched {
				next.ServeHTTP(w, r) // to be answered 404 or 405
				return
			}
			if !declared {
				slog.Error("a route has no action, so no signed-in person may use it", "method", r.Method, "path", r.URL.Path)
			}
			if session == nil {
				if err := policy.CheckKey(key.Rights, action); err != nil {
					WriteRefused(w, err)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			role, mine, err := roleFor(r, action)
			if err != nil {
				slog.Error("could not read a role", "error", err, "request_id", w.Header().Get("X-Request-ID"))
				writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "your role could not be read")
				return
			}
			if !mine && declared {
				next.ServeHTTP(w, r)
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), roleContextKey, role))
			if err := policy.Check(session.SiteRole, role, action); err != nil {
				WriteRefused(w, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SignInRequiredCode is the error code of a 403 that somebody signed in to the
// web UI might not have got.
const SignInRequiredCode = "SIGN_IN_REQUIRED"

// RequirePerson guards a route for people alone: an API key does not do, nor
// does the web UI with nobody signed in.
func RequirePerson(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if GetSession(r.Context()) == nil {
			writeError(w, http.StatusForbidden, SignInRequiredCode, "only somebody signed in to the web UI can do this; an API key cannot")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// WriteRefused answers for an error of Allowed: 404 for a project the person
// cannot see, in the words used when there is none, and 403 otherwise.
func WriteRefused(w http.ResponseWriter, err error) {
	if errors.Is(err, policy.ErrNoKey) {
		writeError(w, http.StatusForbidden, SignInRequiredCode, err.Error())
		return
	}
	if errors.Is(err, policy.ErrHidden) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeError(w, http.StatusForbidden, RoleRequiredCode, err.Error())
}
