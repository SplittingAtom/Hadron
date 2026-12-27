package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// writeBlocked answers 400 BLOCKED when err says the ticket has unfinished
// blockers, and reports whether it did. The message names the blockers.
func writeBlocked(w http.ResponseWriter, r *http.Request, err error) bool {
	var blocked *service.BlockedError
	if !errors.As(err, &blocked) {
		return false
	}
	writeError(w, r, http.StatusBadRequest, "BLOCKED", err.Error())
	return true
}

// dependencyRequest reads the tickets a dependency request names. They come
// in the JSON body, which gets the checks every body gets (see decodeBody).
// A DELETE may leave the body out and name them as the query parameters
// blocked_by and blocks, comma-separated, because not every client sends a
// body with DELETE.
func dependencyRequest(r *http.Request) (models.DependencyRequest, error) {
	var req models.DependencyRequest
	_, err := parseBody(r, &req, nil)
	if r.Method != http.MethodDelete {
		return req, err
	}
	var refusal *fieldError
	if errors.As(err, &refusal) && !refusal.EmptyBody {
		return req, err
	}
	q := r.URL.Query()
	for _, list := range q["blocked_by"] {
		req.BlockedBy = append(req.BlockedBy, strings.Split(list, ",")...)
	}
	for _, list := range q["blocks"] {
		req.Blocks = append(req.Blocks, strings.Split(list, ",")...)
	}
	return req, nil
}

type dependencyChange func(*service.TicketService, *http.Request, uuid.UUID, uuid.UUID, models.DependencyRequest) (*models.Ticket, error)

// changeDependencies is the shared body of AddDependencies and
// RemoveDependencies: read the tickets named, make the change, and answer
// with the ticket as it now is. The service resolves and checks the tickets.
func (h *TicketHandler) changeDependencies(w http.ResponseWriter, r *http.Request, change dependencyChange) {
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

	req, err := dependencyRequest(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error()+"; send {\"blocked_by\": [\"HDN-12\"], \"blocks\": [\"HDN-14\"]}, either or both")
		return
	}

	ticket, err := change(h.svc, r, project.ID, ticketID, req)
	if err == nil {
		writeJSON(w, r, http.StatusOK, ticket)
		return
	}
	var invalid *service.InvalidFieldError
	switch {
	case writeDeleted(w, r, err):
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
	case errors.As(err, &invalid):
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	default:
		writeInternal(w, r, err, "failed to change dependencies")
	}
}

// AddDependencies makes the ticket wait on the tickets in blocked_by and
// makes the tickets in blocks wait on it.
func (h *TicketHandler) AddDependencies(w http.ResponseWriter, r *http.Request) {
	h.changeDependencies(w, r, func(svc *service.TicketService, r *http.Request, projectID, ticketID uuid.UUID, req models.DependencyRequest) (*models.Ticket, error) {
		return svc.AddDependencies(r.Context(), projectID, ticketID, req)
	})
}

// RemoveDependencies removes the dependencies named in blocked_by and blocks.
func (h *TicketHandler) RemoveDependencies(w http.ResponseWriter, r *http.Request) {
	h.changeDependencies(w, r, func(svc *service.TicketService, r *http.Request, projectID, ticketID uuid.UUID, req models.DependencyRequest) (*models.Ticket, error) {
		return svc.RemoveDependencies(r.Context(), projectID, ticketID, req)
	})
}
