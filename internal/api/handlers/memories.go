package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

const maxMemoryBody = 4000

// MemoryHandler manages durable project memory records.
type MemoryHandler struct {
	repo *repository.MemoryRepo
}

func NewMemoryHandler(repo *repository.MemoryRepo) *MemoryHandler {
	return &MemoryHandler{repo: repo}
}

func (h *MemoryHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateMemoryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}
	req.Body = strings.TrimSpace(req.Body)
	if req.Body == "" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "body is required")
		return
	}
	if len(req.Body) > maxMemoryBody {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "body must be 4000 characters or fewer — memories should be concise")
		return
	}

	m := &models.ProjectMemory{Body: req.Body, Author: req.Author}
	if err := h.repo.Create(r.Context(), project.ID, m); err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to store memory")
		return
	}
	writeJSON(w, r, http.StatusCreated, m)
}

func (h *MemoryHandler) List(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}

	memories, err := h.repo.List(r.Context(), project.ID, limit)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list memories")
		return
	}
	if memories == nil {
		memories = []models.ProjectMemory{}
	}
	writeJSON(w, r, http.StatusOK, memories)
}

func (h *MemoryHandler) Delete(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	memoryID, err := uuid.Parse(chi.URLParam(r, "memoryID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid memory ID")
		return
	}

	if err := h.repo.Delete(r.Context(), project.ID, memoryID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "memory not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to delete memory")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
