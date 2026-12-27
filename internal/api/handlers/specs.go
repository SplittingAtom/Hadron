package handlers

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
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
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	spec, err := h.svc.Create(r.Context(), project.ID, req)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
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

	specID, err := uuid.Parse(chi.URLParam(r, "specID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid spec ID")
		return
	}

	spec, err := h.svc.GetByID(r.Context(), project.ID, specID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "spec not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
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

	specID, err := uuid.Parse(chi.URLParam(r, "specID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid spec ID")
		return
	}

	var req models.UpdateSpecRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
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
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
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

	specID, err := uuid.Parse(chi.URLParam(r, "specID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid spec ID")
		return
	}

	var req models.TransitionSpecRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	if err := h.svc.Transition(r.Context(), project.ID, specID, req); err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	spec, _ := h.svc.GetByID(r.Context(), project.ID, specID)
	writeJSON(w, r, http.StatusOK, spec)
}

func (h *SpecHandler) ListTickets(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	specID, err := uuid.Parse(chi.URLParam(r, "specID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid spec ID")
		return
	}

	tickets, err := h.ticketSvc.ListBySpec(r.Context(), project.ID, specID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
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

	specID, err := uuid.Parse(chi.URLParam(r, "specID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid spec ID")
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
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
