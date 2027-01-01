package middleware

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/signin"
)

type contextKey string

const (
	ProjectContextKey    contextKey = "project"
	authMethodContextKey contextKey = "auth_method"
	apiKeyContextKey     contextKey = "api_key"
)

// AuthMethod records how a request established its project context.
type AuthMethod string

const (
	// AuthMethodAPIKey means the caller presented a valid X-API-Key.
	AuthMethodAPIKey AuthMethod = "api_key"
	// AuthMethodKeyless means the project came from the URL slug alone. Reads
	// are served that way; writes also need RequireKeyOrBrowser to pass.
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

// GetAPIKey returns the key the request authenticated with: its id, name,
// role and agent label. It is nil for a keyless request, so a handler that
// asks for a role never finds one on the web UI's slug fallback.
func GetAPIKey(ctx context.Context) *models.APIKey {
	k, _ := ctx.Value(apiKeyContextKey).(*models.APIKey)
	return k
}

// WithKey returns ctx for a request that authenticated with key, a key of
// project.
func WithKey(ctx context.Context, project *models.Project, key *models.APIKey) context.Context {
	ctx = context.WithValue(ctx, ProjectContextKey, project)
	ctx = context.WithValue(ctx, authMethodContextKey, AuthMethodAPIKey)
	return withKeyAlone(ctx, key)
}

func withKeyAlone(ctx context.Context, key *models.APIKey) context.Context {
	if key.Personal() {
		ctx = models.WithPerson(ctx, *key.OwnerID)
	}
	return context.WithValue(ctx, apiKeyContextKey, key)
}

// IsOwner reports whether the request authenticated with an owner key of the
// project it addresses, or is a signed-in Project Admin's, who needs no key. Handlers whose rule depends on more than the route
// (who may change which key, for one) ask this; a route that is owner-only
// outright uses RequireOwnerKey.
func IsOwner(ctx context.Context) bool {
	project := GetProject(ctx)
	if GetSession(ctx) != nil {
		return project != nil && Allowed(ctx, policy.Decide) == nil
	}
	return project != nil && service.IsOwnerKey(GetAPIKey(ctx), project.ID)
}

// OwnerKeyRequiredCode is the error code of every 403 that means "this takes
// an owner key".
const OwnerKeyRequiredCode = "OWNER_KEY_REQUIRED"

const ownerKeyRequiredMessage = "this action requires an owner API key for this project in the X-API-Key header; " +
	"an agent key and the web UI cannot perform it"

// RequireOwnerKey guards an owner-only route, after APIKeyAuth:
//
//	r.With(middleware.RequireOwnerKey).Post("/{ticketID}/reopen", h.Reopen)
//
// It passes only a request that authenticated with a valid, unexpired owner
// key of the project in the URL, or is a signed-in Project Admin's. An agent
// key gets 403, and so does a keyless request, the web UI in a browser with
// nobody signed in included: no key means no role. A wrong,
// expired or other project's key never reaches it, because APIKeyAuth has
// already refused the request.
func RequireOwnerKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !IsOwner(r.Context()) {
			WriteOwnerRefused(w, r.Context(), ownerKeyRequiredMessage)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireTester guards what only a person does: marking a gate's user
// acceptance list. It passes somebody signed in, whose role the route's action
// has already been checked against, and an owner key of the project. An agent
// key is refused, and so is a request with neither.
func RequireTester(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch key := GetAPIKey(r.Context()); {
		case GetSession(r.Context()) != nil || IsOwner(r.Context()):
		case key != nil && key.PeopleDecide:
			writeError(w, http.StatusForbidden, SignInRequiredCode, "a person marks what they tried: this takes somebody signed in to the web UI, and no API key can do it")
			return
		default:
			writeError(w, http.StatusForbidden, OwnerKeyRequiredCode, "a person marks what they tried: this takes somebody signed in to the web UI, or an owner API key for this project in the X-API-Key header; an agent key cannot do it")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// WriteOwnerRefused refuses what is the owner's. message is for a caller who
// needs an owner key; somebody signed in is told the role it takes, and on a
// server that leaves this to people a key is told so.
func WriteOwnerRefused(w http.ResponseWriter, ctx context.Context, message string) {
	if err := Allowed(ctx, policy.Decide); err != nil {
		WriteRefused(w, err)
		return
	}
	if key := GetAPIKey(ctx); key != nil && key.PeopleDecide {
		writeError(w, http.StatusForbidden, SignInRequiredCode, "this takes a Project Admin who is signed in to the web UI; no API key can do it")
		return
	}
	writeError(w, http.StatusForbidden, OwnerKeyRequiredCode, message)
}

// RequireAPIKeyEnabled reports whether the keyless slug fallback is disabled.
// It defaults to false: on a trusted network reads need no key, and the web UI
// writes without one (see RequireKeyOrBrowser). Set REQUIRE_API_KEY=true to
// demand a key on every project-scoped route, reads included; the bundled web
// UI sends no key, so its project pages stop working in that mode.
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
				if !strings.HasPrefix(apiKey, models.ProjectKeyPrefix) {
					writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid API key format")
					return
				}

				project, key, err := authenticateKey(r, projectSvc, apiKey)
				if err != nil {
					writeKeyError(w, r, err)
					return
				}

				// Refuse to act on another project's URL with this key.
				if slug := chi.URLParam(r, "slug"); slug != "" && !strings.EqualFold(slug, project.Slug) {
					writeError(w, http.StatusForbidden, "FORBIDDEN",
						"API key does not belong to project "+slug)
					return
				}

				next.ServeHTTP(w, r.WithContext(WithKey(r.Context(), project, key)))
				return
			}

			if requireKey && GetSession(r.Context()) == nil {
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
			if err != nil && !service.NamesNothing(err) {
				WriteFault(w, r, err)
				return
			}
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

// writeKeyError refuses a request whose API key did not authenticate. An
// expired key is told so, and when it expired, and a personal key what is the
// matter with its owner; any other refusal gets the same answer, so the response
// does not reveal which part was wrong. A fault is no refusal: see WriteFault.
func writeKeyError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, service.ErrKeyExpired) {
		writeError(w, http.StatusUnauthorized, "KEY_EXPIRED", err.Error())
		return
	}
	switch {
	case errors.Is(err, service.ErrKeySuspended):
		writeError(w, http.StatusForbidden, KeySuspendedCode, err.Error())
	case errors.Is(err, signin.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "SIGN_IN_UNAVAILABLE", keyOwnerUnknown)
	case errors.Is(err, service.ErrInvalidKey):
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
	default:
		WriteFault(w, r, err)
	}
}

// KeySuspendedCode is the error code for a personal key whose owner has no
// access to the project now.
const KeySuspendedCode = "KEY_SUSPENDED"

const keyOwnerUnknown = "Catalyst cannot be reached to check who this personal API key belongs to; try again shortly"

// unrecognisedAuthHeaders are headers a client might reasonably use to send a
// credential that this server does not read. Hadron reads X-API-Key only.
var unrecognisedAuthHeaders = []string{
	"Authorization",
	"Proxy-Authorization",
	"Api-Key",
	"X-Auth-Token",
	"X-Access-Token",
}

// RejectUnrecognisedAuthExcept refuses a request that carries a credential
// in a header the server does not read. Without this the header is ignored
// and the request is treated as keyless, so a client that sends its key the
// wrong way gets no error and its writes are not attributed to the key.
//
// The server reads the Authorization header on one path at most: the metrics
// endpoint when it has a token, which MetricsToken checks. bearerPath is that
// path, and empty when no path reads the header.
func RejectUnrecognisedAuthExcept(bearerPath string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, name := range unrecognisedAuthHeaders {
				if name == "Authorization" && bearerPath != "" && r.URL.Path == bearerPath {
					continue
				}
				if r.Header.Get(name) != "" {
					writeError(w, http.StatusUnauthorized, "UNAUTHORIZED",
						"the "+name+" header is not recognised; send the project API key in the X-API-Key header")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// MetricsTokenEnv names the variable that holds the metrics endpoint's
// bearer token. Unset or empty, the endpoint is open.
const MetricsTokenEnv = "HADRON_METRICS_TOKEN"

// MetricsToken guards the metrics endpoint. With an empty token it lets every
// request through: the endpoint is open, as the other instance-wide reads
// are, unless people must sign in (required): the figures carry the names of
// projects, so nothing is served until there is a token. With a token, a request must carry it as "Authorization: Bearer
// <token>", which is how a Prometheus scrape sends a credential; anything
// else is 401. A project API key is not a metrics token and does not pass.
func MetricsToken(token string, required bool) func(http.Handler) http.Handler {
	want := sha256.Sum256([]byte(token))
	return func(next http.Handler) http.Handler {
		if token == "" && !required {
			return next
		}
		if token == "" {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED",
					"this server requires sign-in, so the metrics take a token: an operator sets "+MetricsTokenEnv)
			})
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scheme, sent, _ := strings.Cut(r.Header.Get("Authorization"), " ")
			got := sha256.Sum256([]byte(strings.TrimSpace(sent)))
			// Hashing first makes the comparison take the same time whatever
			// the length of what was sent.
			if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="hadron metrics"`)
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED",
					"this endpoint requires the metrics token: send it as Authorization: Bearer <token>")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

const writeRefusedMessage = "writes require a project API key in the X-API-Key header, or a request from the web UI"

// isSafeMethod reports whether the method only reads.
func isSafeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

// originChecker decides whether a request comes from the web UI in a browser.
//
// Browsers attach an Origin header to every state-changing request, same-origin
// included; command-line agents using curl send none. A request is accepted
// when that Origin (or, failing that, the Referer) is the server's own host or
// one of the configured CORS origins: the Vite dev server on another port is
// cross-origin and already listed there.
//
// Origin is trivially spoofed, so this is a guardrail for a trusted network,
// not a security boundary: it stops an agent that forgot its key from writing
// unattributed, it does not stop someone who has decided to. Where sign-in is
// required it lets nothing through: RequireCaller has refused the request.
type originChecker map[string]bool

func newOriginChecker(allowedOrigins []string) originChecker {
	allowed := make(originChecker, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if host := originHost(strings.TrimSpace(o)); host != "" {
			allowed[host] = true
		}
	}
	return allowed
}

func (c originChecker) fromBrowser(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	host := originHost(origin)
	return host != "" && (host == r.Host || c[host])
}

// RequireKeyOrBrowser guards project-scoped routes, after APIKeyAuth. Reads
// pass. A write passes only when the caller presented an API key for this
// project or is the web UI in a browser; anything else gets 401.
func RequireKeyOrBrowser(allowedOrigins []string) func(http.Handler) http.Handler {
	origins := newOriginChecker(allowedOrigins)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A session's own rules, its origin among them, are in Session.
			if isSafeMethod(r.Method) || GetSession(r.Context()) != nil ||
				GetAuthMethod(r.Context()) == AuthMethodAPIKey ||
				origins.fromBrowser(r) {
				next.ServeHTTP(w, r)
				return
			}
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", writeRefusedMessage)
		})
	}
}

// RequireAnyKeyOrBrowser guards the routes that sit outside any project
// (creating a project, suggestions). Reads pass. A write passes with a valid
// API key for any project, or from the web UI in a browser.
func RequireAnyKeyOrBrowser(projectSvc *service.ProjectService, actionOf ActionOf, allowedOrigins []string) func(http.Handler) http.Handler {
	origins := newOriginChecker(allowedOrigins)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A provisioning key gets here on the routes it is for and no others.
			if isSafeMethod(r.Method) || GetSession(r.Context()) != nil || GetProvisioningKey(r.Context()) != nil {
				next.ServeHTTP(w, r)
				return
			}
			if apiKey := r.Header.Get("X-API-Key"); apiKey != "" {
				_, key, err := authenticateKey(r, projectSvc, apiKey)
				if err != nil {
					writeKeyError(w, r, err)
					return
				}
				if key.Held() {
					// What is done for a project here is work in it.
					action, _, _ := actionOf(r)
					if action != policy.Site {
						action = policy.Work
					}
					if err := policy.CheckKey(key.Rights, action); err != nil {
						WriteRefused(w, err)
						return
					}
				}
				next.ServeHTTP(w, r.WithContext(withKeyAlone(r.Context(), key)))
				return
			}
			if origins.fromBrowser(r) {
				next.ServeHTTP(w, r)
				return
			}
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", writeRefusedMessage)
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
