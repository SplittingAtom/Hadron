package handlers

import (
	"net/http"

	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// IgniteHandler serves the session-orientation briefing for agents.
type IgniteHandler struct {
	svc *service.IgniteService
}

func NewIgniteHandler(svc *service.IgniteService) *IgniteHandler {
	return &IgniteHandler{svc: svc}
}

func (h *IgniteHandler) Get(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	agent := r.URL.Query().Get("agent")
	content, err := h.svc.Ignite(r.Context(), project, agent)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to build briefing")
		return
	}
	writeJSON(w, r, http.StatusOK, models.Briefing{Content: content})
}
