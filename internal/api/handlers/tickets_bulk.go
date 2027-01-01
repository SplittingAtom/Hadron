package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// Bulk ticket endpoints. Each takes a list of tickets and answers 200 with one
// result per ticket, whether or not every ticket could be changed: a refusal
// is reported on its own ticket and the others are still done. Only a request
// that is itself wrong (no tickets, too many, an unknown field or value) is a
// 400, and then nothing was changed.

// decodeBulk reads a bulk request body with the checks every body gets (see
// decodeBody): an unknown field is refused, not ignored, so a misspelt
// "remove" does not read as a request that worked. It returns the refusal
// rather than writing it, because a bulk handler has more to check before it
// answers.
func decodeBulk(w http.ResponseWriter, r *http.Request, v any) error {
	_, err := parseBody(w, r, v, nil)
	return err
}

// bulkError is the code and message the single-ticket endpoint answers with
// for the same refusal. What is no refusal is logged and answered in fixed words.
func bulkError(w http.ResponseWriter, r *http.Request, err error) *models.APIError {
	var deleted *service.DeletedError
	switch {
	case errors.As(err, &deleted):
		return &models.APIError{Code: "DELETED", Message: err.Error()}
	case errors.Is(err, service.ErrUnknownTicket):
		return &models.APIError{Code: "NOT_FOUND", Message: err.Error()}
	case errors.Is(err, pgx.ErrNoRows):
		return &models.APIError{Code: "NOT_FOUND", Message: "ticket not found"}
	}
	message, refused := RefusalText(err)
	if !refused {
		logInternal(w, r, err, notCarriedOut)
		return &models.APIError{Code: "INTERNAL_ERROR", Message: notCarriedOut}
	}
	logDatabaseRefusal(r, err)
	return &models.APIError{Code: "BAD_REQUEST", Message: message}
}

func writeBulk(w http.ResponseWriter, r *http.Request, outcomes []service.BulkOutcome) {
	resp := models.BulkResponse{Results: make([]models.BulkTicketResult, 0, len(outcomes))}
	for _, out := range outcomes {
		result := models.BulkTicketResult{Ref: out.Ref, OK: out.Err == nil}
		if out.Ticket != nil {
			result.TicketID = &out.Ticket.ID
			result.DisplayID = out.Ticket.DisplayID
		}
		if out.Err != nil {
			result.Error = bulkError(w, r, out.Err)
			resp.Failed++
		} else {
			result.Status = out.Status
			if out.Labels != nil {
				labels := out.Labels
				result.Labels = &labels
			}
			resp.Succeeded++
		}
		resp.Results = append(resp.Results, result)
	}
	writeJSON(w, r, http.StatusOK, resp)
}

// bulkActor names who is making a bulk request, and refuses a name too long
// to record before any ticket is touched.
func bulkActor(r *http.Request, agentID string) (string, error) {
	actor := requestActor(r, agentID)
	if len(actor) > 255 {
		return "", errors.New("agent_id must be 255 characters or fewer")
	}
	return actor, nil
}

// BulkTransition moves every listed ticket to one status.
func (h *TicketHandler) BulkTransition(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.BulkTransitionRequest
	err := decodeBulk(w, r, &req)
	if err == nil {
		err = service.CheckBulkSize(len(req.Tickets))
	}
	if err == nil && !knownStatus(req.Status) {
		err = fmt.Errorf("status: expected one of %s, got %q", joinStatuses(), req.Status)
	}
	var actor string
	if err == nil {
		actor, err = bulkActor(r, req.AgentID)
	}
	if err != nil {
		writeBadBody(w, r, err, err.Error())
		return
	}

	writeBulk(w, r, h.svc.BulkTransition(r.Context(), project.ID, req, actor))
}

func knownStatus(status models.TicketStatus) bool {
	for _, s := range models.TicketStatuses {
		if s == status {
			return true
		}
	}
	return false
}

func joinStatuses() string {
	names := make([]string, len(models.TicketStatuses))
	for i, s := range models.TicketStatuses {
		names[i] = string(s)
	}
	return strings.Join(names, ", ")
}

// BulkLabel adds labels to, and removes labels from, every listed ticket.
func (h *TicketHandler) BulkLabel(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.BulkLabelRequest
	err := decodeBulk(w, r, &req)
	if err == nil {
		err = service.CheckBulkSize(len(req.Tickets))
	}
	var add, remove []string
	if err == nil {
		add, remove, err = service.CheckBulkLabels(req.Add, req.Remove)
	}
	if err != nil {
		writeBadBody(w, r, err, err.Error())
		return
	}

	writeBulk(w, r, h.svc.BulkLabel(r.Context(), project.ID, req.Tickets, add, remove))
}

// BulkLink links every listed ticket to one target ticket.
func (h *TicketHandler) BulkLink(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.BulkLinkRequest
	err := decodeBulk(w, r, &req)
	if err == nil {
		err = service.CheckBulkSize(len(req.Tickets))
	}
	if err == nil && strings.TrimSpace(req.TicketID) == "" {
		err = errors.New("ticket_id: expected the display id or UUID of the ticket to link every listed ticket to")
	}
	if err == nil && !req.LinkType.Valid() {
		err = fmt.Errorf("link_type: expected duplicates, supersedes or related, got %q", req.LinkType)
	}
	if err != nil {
		writeBadBody(w, r, err, err.Error())
		return
	}

	// No ticket can be linked to a target that is unknown or deleted, so that
	// fails the request, as it fails a single link.
	target, err := h.svc.BulkLinkTarget(r.Context(), project.ID, req.TicketID)
	if err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, service.ErrUnknownTicket) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown target ticket ID")
			return
		}
		writeInternal(w, r, err, "failed to find the ticket to link to")
		return
	}

	writeBulk(w, r, h.svc.BulkLink(r.Context(), project.ID, req.Tickets, target.ID, req.LinkType))
}

// BulkClose closes every listed ticket with completion evidence.
func (h *TicketHandler) BulkClose(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.BulkCloseRequest
	err := decodeBulk(w, r, &req)
	if err == nil {
		err = service.CheckBulkSize(len(req.Tickets))
	}
	var actor string
	if err == nil {
		actor, err = bulkActor(r, req.AgentID)
	}
	if err != nil {
		writeBadBody(w, r, err, err.Error())
		return
	}

	writeBulk(w, r, h.svc.BulkClose(r.Context(), project.ID, req, actor))
}
