package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
)

// Reopen returns a done or cancelled ticket to ready. The route is mounted
// behind middleware.RequireOwnerKey: an agent key, and the web UI with nobody
// signed in, get 403 before this runs.
func (h *TicketHandler) Reopen(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	var req models.ReopenTicketRequest
	if !decodeBody(w, r, &req) {
		return
	}

	var ticket *models.Ticket
	what := map[string]any{"ticket": chi.URLParam(r, "ticketID")}
	err = h.audit.Do(r.Context(), signedIn(r), project, models.AuditTicketReopened, what, func(ctx context.Context) (err error) {
		if ticket, err = h.svc.Reopen(ctx, project.ID, ticketID, req.Reason, requestActor(r, req.AgentID)); err == nil && ticket.DisplayID != "" {
			what["ticket"] = ticket.DisplayID
		}
		return err
	})
	if err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeRefusal(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, ticket)
}
