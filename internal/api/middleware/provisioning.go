package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

const provisioningKeyContextKey contextKey = "provisioning_key"

const (
	// ProvisioningRefusedCode is the error code for a provisioning key sent
	// where it has no business.
	ProvisioningRefusedCode = "PROVISIONING_KEY_REFUSED"
	// ProvisioningRequiredCode is the one for any other caller of what only a
	// provisioning key does.
	ProvisioningRequiredCode = "PROVISIONING_KEY_REQUIRED"

	provisioningRefused = "a provisioning key creates projects and revokes the keys it made, and does nothing else; " +
		"work in a project with the project's own API key"
)

// GetProvisioningKey returns the provisioning key the request was made with, or
// nil. There is one only on the routes such a key is for.
func GetProvisioningKey(ctx context.Context) *models.ProvisioningKey {
	k, _ := ctx.Value(provisioningKeyContextKey).(*models.ProvisioningKey)
	return k
}

// ProvisioningKeys stands before every route of the server and refuses a
// request with a provisioning key, reads and public pages included, unless
// mayUse says the route is one such a key is for. A route nobody thought of is
// so refused. The key counts in whichever header it is sent, but it
// authenticates only in X-API-Key.
func ProvisioningKeys(svc *service.ProvisioningService, mayUse func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !carriesProvisioningKey(r.Header) {
				next.ServeHTTP(w, r)
				return
			}
			if !mayUse(r) {
				slog.Warn("a provisioning key was refused", "method", r.Method, "path", r.URL.Path, "request_id", w.Header().Get("X-Request-ID"))
				if r.URL.Path == "/mcp" {
					writeMCPError(w, http.StatusForbidden, provisioningRefused)
					return
				}
				writeError(w, http.StatusForbidden, ProvisioningRefusedCode, provisioningRefused)
				return
			}
			secret := r.Header.Get("X-API-Key")
			if secret == "" {
				next.ServeHTTP(w, r) // to RejectUnrecognisedAuthExcept
				return
			}
			key, err := svc.Authenticate(r.Context(), secret)
			switch {
			case errors.Is(err, service.ErrKeyExpired):
				writeKeyError(w, r, err)
			case errors.Is(err, service.ErrProvisioningKey), errors.Is(err, service.ErrProvisioningOff):
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			case err != nil:
				WriteFault(w, r, err)
			default:
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), provisioningKeyContextKey, key)))
			}
		})
	}
}

// carriesProvisioningKey looks in every header a client may send a credential
// in, with or without a scheme before it.
func carriesProvisioningKey(h http.Header) bool {
	for _, name := range append([]string{"X-API-Key"}, unrecognisedAuthHeaders...) {
		for _, value := range h.Values(name) {
			for _, word := range strings.Fields(value) {
				if strings.HasPrefix(word, models.ProvisioningKeyPrefix) {
					return true
				}
			}
		}
	}
	return false
}

// RequireProvisioningKey guards what only a provisioning key does.
func RequireProvisioningKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if GetProvisioningKey(r.Context()) == nil {
			writeError(w, http.StatusForbidden, ProvisioningRequiredCode,
				"only the provisioning key that made a key revokes it here; a key is otherwise revoked in its project")
			return
		}
		next.ServeHTTP(w, r)
	})
}
