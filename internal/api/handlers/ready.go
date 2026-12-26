package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/splittingatom/hadron/internal/database"
)

// ReadyHandler answers the readiness probe. Liveness stays on /health, which
// never touches the database: a pod whose database is briefly unreachable
// should stop receiving traffic, not be restarted.
type ReadyHandler struct {
	pool *pgxpool.Pool
}

func NewReadyHandler(pool *pgxpool.Pool) *ReadyHandler {
	return &ReadyHandler{pool: pool}
}

// readyTimeout bounds the check so a hung database fails the probe instead of
// hanging it.
const readyTimeout = 2 * time.Second

// Get returns 200 when the database answers and no migration is pending, and
// 503 with a reason otherwise.
func (h *ReadyHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()

	status, body := http.StatusOK, map[string]string{"status": "ready"}

	pending, err := database.Pending(ctx, h.pool)
	switch {
	case err != nil:
		// The error text can carry the database address; keep it in the
		// server log and out of the response.
		status = http.StatusServiceUnavailable
		body = map[string]string{"status": "not_ready", "reason": "database unreachable"}
	case len(pending) > 0:
		status = http.StatusServiceUnavailable
		body = map[string]string{
			"status": "not_ready",
			"reason": "migrations pending: " + strings.Join(pending, ", "),
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
