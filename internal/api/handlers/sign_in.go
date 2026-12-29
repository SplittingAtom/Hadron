package handlers

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/signin"
)

// stateCookie holds the state of a sign-in under way.
const stateCookie = "hadron_sign_in"

const stateCookieSeconds = 600

// SignInHandler serves signing in and out, and who is signed in. Its service
// is nil when sign-in is off.
type SignInHandler struct {
	svc *signin.Service
}

func NewSignInHandler(svc *signin.Service) *SignInHandler { return &SignInHandler{svc: svc} }

// Start sends the browser to Catalyst: GET /auth/sign-in?return_to=/page.
func (h *SignInHandler) Start(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	address, state, err := h.svc.Start(r.Context(), r.URL.Query().Get("return_to"))
	if err != nil {
		h.failed(w, r, err)
		return
	}
	middleware.SetCookie(w, h.svc.Config(), stateCookie, state, stateCookieSeconds)
	http.Redirect(w, r, address, http.StatusSeeOther)
}

// Callback is where Catalyst sends the browser back to.
func (h *SignInHandler) Callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// The address holds a one-time code. Nothing the next page loads is told it.
	w.Header().Set("Referrer-Policy", "no-referrer")
	cfg := h.svc.Config()
	state := middleware.ReadCookie(r, cfg, stateCookie)
	middleware.SetCookie(w, cfg, stateCookie, "", 0)
	cookie, returnTo, err := h.svc.Finish(r.Context(), r.URL.Query(), state)
	if err != nil {
		h.failed(w, r, err)
		return
	}
	middleware.SetCookie(w, cfg, middleware.SessionCookie, cookie, int(cfg.SessionMax.Seconds()))
	http.Redirect(w, r, returnTo, http.StatusSeeOther)
}

// failed sends the browser to the sign-in page, which says what went wrong.
func (h *SignInHandler) failed(w http.ResponseWriter, r *http.Request, err error) {
	var problem signin.Problem
	if !errors.As(err, &problem) {
		slog.Error("sign-in failed", "error", err, "request_id", w.Header().Get("X-Request-ID"))
		problem = "failed"
	}
	http.Redirect(w, r, "/sign-in?problem="+url.QueryEscape(string(problem)), http.StatusSeeOther)
}

// SignOut ends the session: POST /auth/sign-out.
func (h *SignInHandler) SignOut(w http.ResponseWriter, r *http.Request) {
	cfg := h.svc.Config()
	if !middleware.FromOwnPage(r, cfg) {
		writeError(w, r, http.StatusForbidden, "CROSS_SITE_REQUEST", "signing out must come from Hadron's own pages")
		return
	}
	if err := h.svc.SignOut(r.Context(), middleware.ReadCookie(r, cfg, middleware.SessionCookie)); err != nil {
		writeInternal(w, r, err, "could not sign out")
		return
	}
	middleware.SetCookie(w, cfg, middleware.SessionCookie, "", 0)
	w.WriteHeader(http.StatusNoContent)
}

// Me is who the caller is to the web UI.
type Me struct {
	// SignIn is the server's sign-in mode.
	SignIn signin.Mode `json:"sign_in"`
	// User is who is signed in; absent when nobody is.
	User *MeUser `json:"user,omitempty"`
}

// MeUser is the signed-in person.
type MeUser struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	// SiteRole is admin for a Hadron Admin and user for a Hadron User.
	SiteRole models.SiteRole `json:"site_role"`
}

// Me answers GET /api/v1/me.
func (h *SignInHandler) Me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	me := Me{SignIn: signin.ModeOff}
	if h.svc != nil {
		me.SignIn = h.svc.Config().Mode
	}
	if s := middleware.GetSession(r.Context()); s != nil {
		me.User = &MeUser{ID: s.User.ID, Email: s.User.Email, DisplayName: s.User.DisplayName, SiteRole: s.SiteRole}
	}
	writeJSON(w, r, http.StatusOK, me)
}
