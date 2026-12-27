package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// errUnknownTicketRef says which reference in a dependency request names no
// ticket in the project.
type errUnknownTicketRef struct{ ref string }

func (e *errUnknownTicketRef) Error() string {
	return fmt.Sprintf("ticket %s was not found in this project", e.ref)
}

// dependencyRequest reads the tickets a dependency request names. They come
// in the JSON body, and for a DELETE may also come as the query parameters
// blocked_by and blocks, comma-separated, because not every client sends a
// body with DELETE.
func dependencyRequest(r *http.Request) (models.DependencyRequest, error) {
	var req models.DependencyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		return req, err
	}
	if r.Method == http.MethodDelete {
		q := r.URL.Query()
		req.BlockedBy = append(req.BlockedBy, q["blocked_by"]...)
		req.Blocks = append(req.Blocks, q["blocks"]...)
	}
	return req, nil
}

// resolveTicketRefs turns UUIDs and display ids into ticket ids. A display id
// must name a ticket in the project. A UUID is taken as given: the service
// decides whether it may be used.
func (h *TicketHandler) resolveTicketRefs(r *http.Request, projectID uuid.UUID, refs []string) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for _, list := range refs {
		for _, ref := range strings.Split(list, ",") {
			ref = strings.TrimSpace(ref)
			if ref == "" {
				continue
			}
			id, err := h.resolveTicketRef(r, projectID, ref)
			if err != nil {
				return nil, &errUnknownTicketRef{ref: ref}
			}
			ids = append(ids, id)
		}
	}
	return ids, nil
}

type dependencyChange func(*service.TicketService, *http.Request, uuid.UUID, uuid.UUID, []uuid.UUID, []uuid.UUID) (*models.Ticket, error)

// changeDependencies is the shared body of AddDependencies and
// RemoveDependencies: resolve the tickets named, make the change, and answer
// with the ticket as it now is.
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
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body: send {\"blocked_by\": [\"HDN-12\"], \"blocks\": [\"HDN-14\"]}, either or both")
		return
	}

	blockedBy, err := h.resolveTicketRefs(r, project.ID, req.BlockedBy)
	if err == nil {
		var blocks []uuid.UUID
		if blocks, err = h.resolveTicketRefs(r, project.ID, req.Blocks); err == nil {
			var ticket *models.Ticket
			if ticket, err = change(h.svc, r, project.ID, ticketID, blockedBy, blocks); err == nil {
				writeJSON(w, r, http.StatusOK, ticket)
				return
			}
		}
	}

	var unknown *errUnknownTicketRef
	var refused *service.DependencyError
	switch {
	case writeDeleted(w, r, err):
	case errors.As(err, &unknown):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found in this project")
	case errors.As(err, &refused):
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	default:
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
	}
}

// AddDependencies makes the ticket wait on the tickets in blocked_by and
// makes the tickets in blocks wait on it.
func (h *TicketHandler) AddDependencies(w http.ResponseWriter, r *http.Request) {
	h.changeDependencies(w, r, func(svc *service.TicketService, r *http.Request, projectID, ticketID uuid.UUID, blockedBy, blocks []uuid.UUID) (*models.Ticket, error) {
		return svc.AddDependencies(r.Context(), projectID, ticketID, blockedBy, blocks)
	})
}

// RemoveDependencies removes the dependencies named in blocked_by and blocks.
func (h *TicketHandler) RemoveDependencies(w http.ResponseWriter, r *http.Request) {
	h.changeDependencies(w, r, func(svc *service.TicketService, r *http.Request, projectID, ticketID uuid.UUID, blockedBy, blocks []uuid.UUID) (*models.Ticket, error) {
		return svc.RemoveDependencies(r.Context(), projectID, ticketID, blockedBy, blocks)
	})
}
