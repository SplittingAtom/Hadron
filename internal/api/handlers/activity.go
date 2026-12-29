package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
)

type ActivityHandler struct {
	repo *repository.ActivityRepo
	svc  *service.ActivityService
	// roles finds the projects of whoever is signed in.
	roles RolesOf
}

func NewActivityHandler(repo *repository.ActivityRepo, svc *service.ActivityService, roles RolesOf) *ActivityHandler {
	return &ActivityHandler{repo: repo, svc: svc, roles: roles}
}

// Get returns the cross-project agent activity feed: recent execution log
// events, recently updated tickets, currently active agents, the timeline
// (log entries, milestone events, runs and lane entries, bursts folded) and
// the stale lanes and overdue runs as they stand now.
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

	// Optional project filter. Absent `projects` param = all projects; present
	// (even empty) = restrict to the listed slugs, so filtering to a subset
	// draws each panel's window from those projects alone.
	q := r.URL.Query()
	only := repository.ProjectFilter{On: q.Has("projects")}
	if only.On {
		for _, s := range strings.Split(q.Get("projects"), ",") {
			if s = strings.TrimSpace(s); s != "" {
				only.Slugs = append(only.Slugs, s)
			}
		}
	}

	own, err := ownProjectsOf(r, h.roles)
	if err != nil {
		writeInternal(w, r, err, "failed to load activity")
		return
	}
	only = own.filter(only)

	events, err := h.repo.RecentEvents(r.Context(), limit, only.On, only.Slugs)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load activity events")
		return
	}

	tickets, err := h.repo.RecentTickets(r.Context(), limit, only.On, only.Slugs)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load recent tickets")
		return
	}

	agents, err := h.repo.ActiveAgents(r.Context(), only.On, only.Slugs)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load active agents")
		return
	}

	timeline, attention, err := h.svc.Timeline(r.Context(), limit, only)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load the activity timeline")
		return
	}

	writeJSON(w, r, http.StatusOK, models.ActivityFeed{
		Events:    events,
		Tickets:   tickets,
		Agents:    agents,
		Timeline:  timeline,
		Attention: *attention,
	})
}
