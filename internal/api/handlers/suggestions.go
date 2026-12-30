package handlers

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/repository"
)

type SuggestionHandler struct {
	repo        *repository.SuggestionRepo
	projectRepo *repository.ProjectRepo
	roles       RolesOf
}

func NewSuggestionHandler(repo *repository.SuggestionRepo, projectRepo *repository.ProjectRepo, roles RolesOf) *SuggestionHandler {
	return &SuggestionHandler{repo: repo, projectRepo: projectRepo, roles: roles}
}

func (h *SuggestionHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req models.CreateSuggestionRequest
	if !decodeBody(w, r, &req) {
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

	own, err := ownProjectsOf(r, h.roles)
	if err != nil {
		writeInternal(w, r, err, "failed to create suggestion")
		return
	}
	refused := own.allowed(req.ProjectSlug, policy.Work)
	project, err := h.projectRepo.GetBySlug(r.Context(), req.ProjectSlug)
	if err != nil || keyIsOfAnother(r, project) || errors.Is(refused, policy.ErrHidden) {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "project not found")
		return
	}

	if refused != nil {
		middleware.WriteRefused(w, refused)
		return
	}
	if project.ArchivedAt != nil {
		middleware.WriteArchived(w)
		return
	}
	if signedIn(r) != nil {
		req.Author = requestActor(r, "")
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

// keyIsOfAnother says whether the request's key is held to its rights, and they
// are in another project.
func keyIsOfAnother(r *http.Request, project *models.Project) bool {
	key := middleware.GetAPIKey(r.Context())
	return key != nil && key.Held() && key.ProjectID != project.ID
}

func (h *SuggestionHandler) List(w http.ResponseWriter, r *http.Request) {
	params := parsePagination(r)
	status := r.URL.Query().Get("status")
	own, err := ownProjectsOf(r, h.roles)
	if err != nil {
		writeInternal(w, r, err, "failed to list suggestions")
		return
	}
	suggestions, total, err := h.repo.List(r.Context(), params, status, own.filter(repository.ProjectFilter{}))
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list suggestions")
		return
	}
	if suggestions == nil {
		suggestions = []models.Suggestion{}
	}

	// Enrich with project names
	enriched := make([]models.SuggestionWithProject, len(suggestions))
	for i, s := range suggestions {
		enriched[i] = models.SuggestionWithProject{Suggestion: s}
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

	var req models.UpdateSuggestionStatusRequest
	if !decodeBody(w, r, &req) {
		return
	}

	if !models.ValidEnum(req.Status, string(req.Status)) {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "status: "+models.EnumMessage(req.Status, string(req.Status)))
		return
	}

	own, err := ownProjectsOf(r, h.roles)
	var slug string
	var archived bool
	if err == nil {
		slug, archived, err = h.repo.Project(r.Context(), id)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeInternal(w, r, err, "failed to update suggestion")
		return
	}
	// Somebody signed in is held to their role in the suggestion's project.
	refused := own.allowed(slug, policy.Work)
	hidden := errors.Is(refused, policy.ErrHidden)
	if err == nil {
		project, err := h.projectRepo.GetBySlug(r.Context(), slug)
		hidden = hidden || err != nil || keyIsOfAnother(r, project)
	}
	if signedIn(r) != nil && err != nil || hidden {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "suggestion not found")
		return
	}
	if refused != nil {
		middleware.WriteRefused(w, refused)
		return
	}
	if archived {
		middleware.WriteArchived(w)
		return
	}

	if err := h.repo.UpdateStatus(r.Context(), id, string(req.Status)); err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to update suggestion")
		return
	}

	writeJSON(w, r, http.StatusOK, models.StatusResponse{Status: string(req.Status)})
}
