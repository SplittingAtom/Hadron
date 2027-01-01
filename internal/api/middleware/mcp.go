package middleware

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/signin"
)

// MCPAuth guards the MCP endpoint. Every request needs a project API key,
// reads included, sent as "Authorization: Bearer <key>" or as X-API-Key; the
// key fixes the project, so nothing else in the request names one.
//
// This is the only route that reads a project key from the Authorization
// header. The REST routes go on refusing it (RejectUnrecognisedAuthExcept).
//
// A request that carries an Origin comes from a browser, and passes only from
// one of allowedOrigins. The server's own host is not enough here: behind a
// rebound DNS name, an attacker's page has the same host in both headers, and
// Hadron's web UI does not call this endpoint.
//
// Refusals are JSON-RPC errors without an id, as the transport allows.
func MCPAuth(projectSvc *service.ProjectService, allowedOrigins []string) func(http.Handler) http.Handler {
	origins := newOriginChecker(allowedOrigins)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if origin := r.Header.Get("Origin"); origin != "" && !origins[originHost(origin)] {
				WriteMCPError(w, http.StatusForbidden, "this Origin is not allowed; an operator adds it to CORS_ORIGINS")
				return
			}
			// The endpoint takes POST only, whoever asks: it holds no session
			// to open a stream on (GET) or to end (DELETE).
			if r.Method != http.MethodPost {
				w.Header().Set("Allow", http.MethodPost)
				WriteMCPError(w, http.StatusMethodNotAllowed, "the MCP endpoint takes POST only")
				return
			}

			secret, problem := mcpKey(r.Header)
			if problem != "" {
				writeMCPUnauthorized(w, problem)
				return
			}
			project, key, err := projectSvc.AuthenticateKey(r.Context(), secret)
			if err != nil {
				switch {
				case errors.Is(err, service.ErrKeySuspended):
					WriteMCPError(w, http.StatusForbidden, err.Error())
				case errors.Is(err, signin.ErrUnavailable):
					WriteMCPError(w, http.StatusServiceUnavailable, keyOwnerUnknown)
				case service.KeyRefused(err):
					writeMCPUnauthorized(w, err.Error())
				default:
					logFault(w, r, err)
					WriteMCPError(w, http.StatusServiceUnavailable, unavailable)
				}
				return
			}

			next.ServeHTTP(w, r.WithContext(WithKey(r.Context(), project, key)))
		})
	}
}

// mcpKey reads the key a request carries, or says why there is none to read.
func mcpKey(h http.Header) (secret, problem string) {
	secret = strings.TrimSpace(h.Get("X-API-Key"))
	if authorization := h.Get("Authorization"); authorization != "" {
		scheme, bearer, _ := strings.Cut(authorization, " ")
		bearer = strings.TrimSpace(bearer)
		if !strings.EqualFold(scheme, "Bearer") || bearer == "" {
			return "", "the Authorization header must be: Bearer <project API key>"
		}
		if secret != "" && secret != bearer {
			return "", "the Authorization and X-API-Key headers carry different keys; send one"
		}
		secret = bearer
	}
	if secret == "" {
		return "", "a project API key is required: send it as Authorization: Bearer <key>, or in X-API-Key"
	}
	return secret, ""
}

func writeMCPUnauthorized(w http.ResponseWriter, message string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="hadron"`)
	WriteMCPError(w, http.StatusUnauthorized, message)
}

// WriteMCPError refuses a request to /mcp that reaches no tool.
func WriteMCPError(w http.ResponseWriter, status int, message string) {
	const invalidRequest = -32600
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"error":   map[string]any{"code": invalidRequest, "message": message},
	})
}
