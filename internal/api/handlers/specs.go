package handlers

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/service"
)

type SpecHandler struct {
	svc       *service.SpecService
	ticketSvc *service.TicketService
}

func NewSpecHandler(svc *service.SpecService, ticketSvc *service.TicketService) *SpecHandler {
	return &SpecHandler{svc: svc, ticketSvc: ticketSvc}
}

func (h *SpecHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateSpecRequest
	if !decodeBody(w, r, &req) {
		return
	}

	req.Author = knownAuthor(r, req.Author)
	spec, err := h.svc.Create(r.Context(), project.ID, req)
	if err != nil {
		writeRefusal(w, r, err)
		return
	}

	writeJSON(w, r, http.StatusCreated, spec)
}

func (h *SpecHandler) List(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	filter := models.SpecFilter{}
	if s := r.URL.Query().Get("status"); s != "" {
		status := models.SpecStatus(s)
		filter.Status = &status
	}

	params := parsePagination(r)
	specs, total, err := h.svc.List(r.Context(), project.ID, filter, params)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list specs")
		return
	}
	if specs == nil {
		specs = []models.Spec{}
	}
	writePaginated(w, r, specs, total, params)
}

func (h *SpecHandler) Get(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	specID, ok := pathShortRef(w, r, "specID", models.ShortRefSpec, http.StatusBadRequest)
	if !ok {
		return
	}

	spec, err := h.svc.GetByID(r.Context(), project.ID, specID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "spec not found")
			return
		}
		writeInternal(w, r, err, "failed to get spec")
		return
	}
	writeJSON(w, r, http.StatusOK, spec)
}

func (h *SpecHandler) Update(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	specID, ok := pathShortRef(w, r, "specID", models.ShortRefSpec, http.StatusBadRequest)
	if !ok {
		return
	}

	var req models.UpdateSpecRequest
	if !decodeBody(w, r, &req) {
		return
	}

	spec, err := h.svc.Update(r.Context(), project.ID, specID, req)
	if err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "spec not found")
			return
		}
		writeInternal(w, r, err, "failed to update spec")
		return
	}
	writeJSON(w, r, http.StatusOK, spec)
}

func (h *SpecHandler) Transition(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	specID, ok := pathShortRef(w, r, "specID", models.ShortRefSpec, http.StatusBadRequest)
	if !ok {
		return
	}

	var req models.TransitionSpecRequest
	if !decodeBody(w, r, &req) {
		return
	}

	if req.Status == models.SpecStatusApproved {
		if err := middleware.Allowed(r.Context(), policy.ApproveSpec); err != nil {
			middleware.WriteRefused(w, err)
			return
		}
		if signedIn(r) != nil {
			req.ApprovedBy = requestActor(r, "")
		}
	}

	if err := h.svc.Transition(r.Context(), project.ID, specID, req); err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		writeRefusal(w, r, err)
		return
	}

	spec, err := h.svc.GetByID(r.Context(), project.ID, specID)
	if err != nil {
		writeInternal(w, r, err, "failed to get spec")
		return
	}
	writeJSON(w, r, http.StatusOK, spec)
}

func (h *SpecHandler) ListTickets(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	specID, ok := pathShortRef(w, r, "specID", models.ShortRefSpec, http.StatusBadRequest)
	if !ok {
		return
	}

	tickets, err := h.ticketSvc.ListBySpec(r.Context(), project.ID, specID)
	if err != nil {
		writeInternal(w, r, err, "failed to list the tickets of the spec")
		return
	}
	if tickets == nil {
		tickets = []models.Ticket{}
	}
	writeJSON(w, r, http.StatusOK, tickets)
}

func (h *SpecHandler) Delete(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	specID, ok := pathShortRef(w, r, "specID", models.ShortRefSpec, http.StatusBadRequest)
	if !ok {
		return
	}

	// Who deleted it is kept on the record; a caller may name itself.
	actor := requestActor(r, r.URL.Query().Get("agent_id"))
	if len(actor) > 255 {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "agent_id must be 255 characters or fewer")
		return
	}

	if err := h.svc.Delete(r.Context(), project.ID, specID, actor); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "spec not found")
			return
		}
		writeInternal(w, r, err, "failed to delete spec")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
