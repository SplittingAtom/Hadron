package handlers

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
)

// Reopen returns a done or cancelled ticket to ready. The route is mounted
// behind middleware.RequireOwnerKey: an agent key and the web UI get 403
// before this runs.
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
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body: send {\"reason\": \"why the ticket is open again\"}")
		return
	}

	ticket, err := h.svc.Reopen(r.Context(), project.ID, ticketID, req.Reason, requestActor(r, req.AgentID))
	if err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, ticket)
}
