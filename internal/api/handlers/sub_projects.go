package handlers

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
)

type SubProjectHandler struct {
	svc  *service.SubProjectService
	repo *repository.SubProjectRepo
}

func NewSubProjectHandler(svc *service.SubProjectService, repo *repository.SubProjectRepo) *SubProjectHandler {
	return &SubProjectHandler{svc: svc, repo: repo}
}

// writeSubProjectError answers a failed sub-project create or update. A
// refused field is 400, an unknown sub-project 404 and a slug that is taken
// 409. Anything else is 500 with fallback as the message: the cause is logged
// and not sent, because it may be the database's own text.
func writeSubProjectError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var invalid *service.SubProjectValidationError
	var duplicate *repository.DuplicateSubProjectError
	switch {
	case errors.As(err, &invalid):
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "sub-project not found")
	case errors.As(err, &duplicate):
		writeError(w, r, http.StatusConflict, "DUPLICATE_SUB_PROJECT_SLUG", err.Error())
	default:
		writeInternal(w, r, err, fallback)
	}
}

func (h *SubProjectHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateSubProjectRequest
	if !decodeBody(w, r, &req) {
		return
	}

	sp, err := h.svc.Create(r.Context(), project.ID, req)
	if err != nil {
		writeSubProjectError(w, r, err, "failed to create sub-project")
		return
	}

	writeJSON(w, r, http.StatusCreated, sp)
}

func (h *SubProjectHandler) List(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	params := parsePagination(r)
	subs, total, err := h.repo.List(r.Context(), project.ID, params)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list sub-projects")
		return
	}
	if subs == nil {
		subs = []models.SubProject{}
	}
	writePaginated(w, r, subs, total, params)
}

func (h *SubProjectHandler) Get(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	subSlug := chi.URLParam(r, "subSlug")
	sp, err := h.repo.GetBySlug(r.Context(), project.ID, subSlug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "sub-project not found")
			return
		}
		writeInternal(w, r, err, "failed to get sub-project")
		return
	}
	writeJSON(w, r, http.StatusOK, sp)
}

func (h *SubProjectHandler) Update(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	subSlug := chi.URLParam(r, "subSlug")
	var req models.UpdateSubProjectRequest
	if !decodeBody(w, r, &req) {
		return
	}

	sp, err := h.svc.Update(r.Context(), project.ID, subSlug, req)
	if err != nil {
		writeSubProjectError(w, r, err, "failed to update sub-project")
		return
	}
	writeJSON(w, r, http.StatusOK, sp)
}

func (h *SubProjectHandler) Delete(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	subSlug := chi.URLParam(r, "subSlug")
	if err := h.repo.Delete(r.Context(), project.ID, subSlug); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "sub-project not found")
			return
		}
		writeInternal(w, r, err, "failed to delete sub-project")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
