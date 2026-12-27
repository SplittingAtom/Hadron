package handlers

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
)

type ProjectHandler struct {
	svc *service.ProjectService
}

func NewProjectHandler(svc *service.ProjectService) *ProjectHandler {
	return &ProjectHandler{svc: svc}
}

func (h *ProjectHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req models.CreateProjectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	result, err := h.svc.Create(r.Context(), req)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	writeJSON(w, r, http.StatusCreated, result)
}

func (h *ProjectHandler) List(w http.ResponseWriter, r *http.Request) {
	params := parsePagination(r)
	projects, total, err := h.svc.List(r.Context(), params)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list projects")
		return
	}
	if projects == nil {
		projects = []models.Project{}
	}
	writePaginated(w, r, projects, total, params)
}

func (h *ProjectHandler) Get(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	project, err := h.svc.GetBySlug(r.Context(), slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "project not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to get project")
		return
	}
	writeJSON(w, r, http.StatusOK, project)
}

func (h *ProjectHandler) Update(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	var req models.UpdateProjectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	project, err := h.svc.Update(r.Context(), slug, req)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "project not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, project)
}

func (h *ProjectHandler) Delete(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	if err := h.svc.Delete(r.Context(), slug); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "project not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *ProjectHandler) ListKeys(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	keys, err := h.svc.ListKeys(r.Context(), slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "project not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list keys")
		return
	}
	if keys == nil {
		keys = []models.APIKey{}
	}
	writeJSON(w, r, http.StatusOK, keys)
}

func (h *ProjectHandler) CreateKey(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	var req models.CreateAPIKeyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	key, err := h.svc.CreateKey(r.Context(), slug, req, middleware.GetAPIKey(r.Context()))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrKeyLimitReached):
			writeError(w, r, http.StatusConflict, "KEY_LIMIT_REACHED", err.Error())
		case errors.Is(err, service.ErrOwnerKeyRequired):
			writeError(w, r, http.StatusForbidden, middleware.OwnerKeyRequiredCode, err.Error())
		case errors.Is(err, repository.ErrDuplicateKeyName):
			writeError(w, r, http.StatusConflict, "DUPLICATE_KEY_NAME", err.Error())
		default:
			writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		}
		return
	}
	writeJSON(w, r, http.StatusCreated, key)
}

func (h *ProjectHandler) RotateKey(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	keyID, err := uuid.Parse(chi.URLParam(r, "keyID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid key ID")
		return
	}

	key, err := h.svc.RotateKey(r.Context(), slug, keyID, middleware.GetAPIKey(r.Context()))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrOwnerKeyRequired):
			writeError(w, r, http.StatusForbidden, middleware.OwnerKeyRequiredCode, err.Error())
		case errors.Is(err, pgx.ErrNoRows):
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "key not found")
		default:
			writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to rotate key")
		}
		return
	}
	writeJSON(w, r, http.StatusOK, key)
}

func (h *ProjectHandler) DeleteKey(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	keyID, err := uuid.Parse(chi.URLParam(r, "keyID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid key ID")
		return
	}

	if err := h.svc.DeleteKey(r.Context(), slug, keyID, middleware.GetAPIKey(r.Context())); err != nil {
		switch {
		case errors.Is(err, service.ErrOwnerKeyRequired):
			writeError(w, r, http.StatusForbidden, middleware.OwnerKeyRequiredCode, err.Error())
		case errors.Is(err, service.ErrLastKey):
			writeError(w, r, http.StatusConflict, "LAST_KEY", err.Error())
		case errors.Is(err, pgx.ErrNoRows):
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "key not found")
		default:
			writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to delete key")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
