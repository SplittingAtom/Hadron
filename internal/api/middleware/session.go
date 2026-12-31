package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/signin"
)

const sessionContextKey contextKey = "session"

// SessionHeader must be on every request that changes something and is made
// with a session. A page of another site cannot send it without the server's
// leave, which it does not get.
const SessionHeader = "X-Hadron-Session"

// GetSession returns the session the request was made with, or nil.
func GetSession(ctx context.Context) *models.Session {
	s, _ := ctx.Value(sessionContextKey).(*models.Session)
	return s
}

// CookieName is the session cookie's name. Over https it has the prefix that
// makes a browser refuse one set by another host or over http.
func CookieName(cfg signin.Config, name string) string {
	if Secure(cfg) {
		return "__Host-" + name
	}
	return name
}

// Secure reports whether people reach Hadron over https.
func Secure(cfg signin.Config) bool { return strings.HasPrefix(cfg.PublicURL, "https://") }

// SessionCookie is the name of the session cookie before CookieName.
const SessionCookie = "hadron_session"

// SetCookie leaves a value with the browser, for Hadron's host alone and out
// of reach of scripts. An empty value removes it.
func SetCookie(w http.ResponseWriter, cfg signin.Config, name, value string, seconds int) {
	if value == "" {
		seconds = -1
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName(cfg, name), Value: value, Path: "/", MaxAge: seconds,
		HttpOnly: true, Secure: Secure(cfg), SameSite: http.SameSiteLaxMode})
}

// ReadCookie returns a value SetCookie left.
func ReadCookie(r *http.Request, cfg signin.Config, name string) string {
	c, err := r.Cookie(CookieName(cfg, name))
	if err != nil {
		return ""
	}
	return c.Value
}

// FromOwnPage reports whether a request was made by a page of Hadron's own: it
// has the origin of Hadron's address and the session header.
func FromOwnPage(r *http.Request, cfg signin.Config) bool {
	return strings.EqualFold(r.Header.Get("Origin"), cfg.PublicURL) && r.Header.Get(SessionHeader) != ""
}

// Session finds who is signed in, for the routes under /api/v1. svc is nil
// when sign-in is off, and then it does nothing.
//
// A request with an API key is the key's, whatever cookie comes with it. One
// with a session that has ended gets 401 SESSION_ENDED and is not treated as
// having none: the person believes they are signed in. anonymous are the paths
// that answer it as a request with no session.
func Session(svc *signin.Service, anonymous ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if svc == nil {
			return next
		}
		cfg := svc.Config()
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie := ReadCookie(r, cfg, SessionCookie)
			if cookie == "" || r.Header.Get("X-API-Key") != "" {
				next.ServeHTTP(w, r)
				return
			}
			if !isSafeMethod(r.Method) && !FromOwnPage(r, cfg) {
				writeError(w, http.StatusForbidden, "CROSS_SITE_REQUEST",
					"a change made while signed in must come from Hadron's own pages")
				return
			}
			session, err := svc.Current(r.Context(), cookie)
			switch {
			case err == nil:
				r = r.WithContext(context.WithValue(models.WithPerson(r.Context(), session.User.ID), sessionContextKey, session))
			case errors.Is(err, signin.ErrNoSession):
				SetCookie(w, cfg, SessionCookie, "", 0)
				for _, path := range anonymous {
					if r.URL.Path == path {
						next.ServeHTTP(w, r)
						return
					}
				}
				writeError(w, http.StatusUnauthorized, "SESSION_ENDED", "your session has ended; sign in again")
				return
			case errors.Is(err, signin.ErrUnavailable):
				writeError(w, http.StatusServiceUnavailable, "SIGN_IN_UNAVAILABLE",
					"Catalyst cannot be reached to check who you are; try again shortly")
				return
			default:
				slog.Error("could not read a session", "error", err, "request_id", w.Header().Get("X-Request-ID"))
				writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "the session could not be read")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
