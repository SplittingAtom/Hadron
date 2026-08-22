package handlers

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

type SuggestionHandler struct {
	repo        *repository.SuggestionRepo
	projectRepo *repository.ProjectRepo
}

func NewSuggestionHandler(repo *repository.SuggestionRepo, projectRepo *repository.ProjectRepo) *SuggestionHandler {
	return &SuggestionHandler{repo: repo, projectRepo: projectRepo}
}

func (h *SuggestionHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req models.CreateSuggestionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	if req.Body == "" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "body is required")
		return
	}
	if req.ProjectSlug == "" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "project_slug is required")
		return
	}

	project, err := h.projectRepo.GetBySlug(r.Context(), req.ProjectSlug)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "project not found")
		return
	}

	s := &models.Suggestion{
		ProjectID: project.ID,
		Body:      req.Body,
		Author:    req.Author,
	}

	if err := h.repo.Create(r.Context(), s); err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to create suggestion")
		return
	}

	writeJSON(w, r, http.StatusCreated, s)
}

func (h *SuggestionHandler) List(w http.ResponseWriter, r *http.Request) {
	params := parsePagination(r)
	status := r.URL.Query().Get("status")
	suggestions, total, err := h.repo.List(r.Context(), params, status)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list suggestions")
		return
	}
	if suggestions == nil {
		suggestions = []models.Suggestion{}
	}

	// Enrich with project names
	type suggestionWithProject struct {
		models.Suggestion
		ProjectName string `json:"project_name"`
		ProjectSlug string `json:"project_slug"`
	}

	enriched := make([]suggestionWithProject, len(suggestions))
	for i, s := range suggestions {
		enriched[i] = suggestionWithProject{Suggestion: s}
		p, err := h.projectRepo.GetByID(r.Context(), s.ProjectID)
		if err == nil {
			enriched[i].ProjectName = p.Name
			enriched[i].ProjectSlug = p.Slug
		}
	}

	writePaginated(w, r, enriched, total, params)
}

func (h *SuggestionHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	idStr := r.URL.Query().Get("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid suggestion id")
		return
	}

	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	if req.Status != "open" && req.Status != "accepted" && req.Status != "dismissed" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "status must be open, accepted, or dismissed")
		return
	}

	if err := h.repo.UpdateStatus(r.Context(), id, req.Status); err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to update suggestion")
		return
	}

	writeJSON(w, r, http.StatusOK, map[string]string{"status": req.Status})
}
