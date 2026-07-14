package handlers

import (
	"net/http"
	"strconv"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

type ActivityHandler struct {
	repo *repository.ActivityRepo
}

func NewActivityHandler(repo *repository.ActivityRepo) *ActivityHandler {
	return &ActivityHandler{repo: repo}
}

// Get returns the cross-project agent activity feed: recent execution log
// events, recently updated tickets, and currently active agents.
func (h *ActivityHandler) Get(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "limit must be between 1 and 200")
			return
		}
		limit = n
	}

	events, err := h.repo.RecentEvents(r.Context(), limit)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load activity events")
		return
	}

	tickets, err := h.repo.RecentTickets(r.Context(), limit)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load recent tickets")
		return
	}

	agents, err := h.repo.ActiveAgents(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load active agents")
		return
	}

	writeJSON(w, r, http.StatusOK, models.ActivityFeed{
		Events:  events,
		Tickets: tickets,
		Agents:  agents,
	})
}
