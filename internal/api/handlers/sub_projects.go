package handlers

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

type SubProjectHandler struct {
	repo *repository.SubProjectRepo
}

func NewSubProjectHandler(repo *repository.SubProjectRepo) *SubProjectHandler {
	return &SubProjectHandler{repo: repo}
}

func (h *SubProjectHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateSubProjectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	sp := &models.SubProject{
		Name:        req.Name,
		Slug:        req.Slug,
		Description: req.Description,
		Path:        req.Path,
	}

	if err := h.repo.Create(r.Context(), project.ID, sp); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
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
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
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
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	sp, err := h.repo.Update(r.Context(), project.ID, subSlug, req)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "sub-project not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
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
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
