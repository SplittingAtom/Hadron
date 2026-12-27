package handlers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// TelemetryHandler serves the telemetry of a lane and of the project.
type TelemetryHandler struct {
	svc   *service.TelemetryService
	lanes *LaneHandler
}

func NewTelemetryHandler(svc *service.TelemetryService, lanes *service.LaneService) *TelemetryHandler {
	return &TelemetryHandler{svc: svc, lanes: NewLaneHandler(lanes)}
}

// Lane returns one lane's telemetry, over the lane's whole life.
func (h *TelemetryHandler) Lane(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	lane := h.lanes.lane(w, r, project)
	if lane == nil {
		return
	}
	telemetry, err := h.svc.ForLane(r.Context(), project, lane)
	if err != nil {
		writeInternal(w, r, err, "failed to compute the lane's telemetry")
		return
	}
	writeJSON(w, r, http.StatusOK, telemetry)
}

// Project returns the project's telemetry over the last ?days= days. The
// range of days is checked before the handler runs (QueryParams).
func (h *TelemetryHandler) Project(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	days := service.DefaultTelemetryDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			days = n
		}
	}
	telemetry, err := h.svc.ForProject(r.Context(), project, days)
	if err != nil {
		writeInternal(w, r, err, "failed to compute the project's telemetry")
		return
	}
	writeJSON(w, r, http.StatusOK, telemetry)
}

// laneHealth fills the fields of a lane that are computed when it is read,
// stale and the age of its heartbeat, from the project's settings. Every
// lane the API answers with passes through it.
func laneHealth(project *models.Project, lane *models.Lane) *models.Lane {
	if lane != nil {
		lane.SetHealth(project.Settings.LaneStaleAfter(), time.Now())
	}
	return lane
}

// runHealth fills the fields of a run that are computed when it is read,
// overdue and its threshold, from the project's settings. Every run the API
// answers with passes through it.
func runHealth(project *models.Project, run *models.AgentRunView) *models.AgentRunView {
	if run != nil {
		run.SetHealth(project.Settings, time.Now())
	}
	return run
}
