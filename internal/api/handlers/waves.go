package handlers

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// WaveHandler serves the wave endpoints. A wave is named in a path by its
// UUID or its display id (HDN-L3-W2). Every answer is the wave with its
// tickets in rank order.
type WaveHandler struct {
	svc   *service.LaneService
	lanes *LaneHandler
}

func NewWaveHandler(svc *service.LaneService) *WaveHandler {
	return &WaveHandler{svc: svc, lanes: NewLaneHandler(svc)}
}

// wave finds the wave the path names. It answers 404 and returns nil when
// the project has no such wave.
func (h *WaveHandler) wave(w http.ResponseWriter, r *http.Request, project *models.Project) *models.Wave {
	wave, err := h.svc.ResolveWave(r.Context(), project.ID, chi.URLParam(r, "waveID"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "wave not found: expected a wave's display id, such as HDN-L3-W2, or its UUID")
			return nil
		}
		writeInternal(w, r, err, "failed to get the wave")
		return nil
	}
	return wave
}

// answer writes a wave with its tickets.
func (h *WaveHandler) answer(w http.ResponseWriter, r *http.Request, status int, wave *models.Wave) {
	detail, err := h.svc.WaveDetail(r.Context(), wave)
	if err != nil {
		writeInternal(w, r, err, "failed to get the wave's tickets")
		return
	}
	writeJSON(w, r, status, detail)
}

// Create adds a planned, empty wave at the end of a lane.
func (h *WaveHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateWaveRequest
	if !decodeBody(w, r, &req) {
		return
	}

	lane := h.lanes.lane(w, r, project)
	if lane == nil {
		return
	}
	wave, err := h.svc.CreateWave(r.Context(), lane, req)
	if err != nil {
		writeLaneError(w, r, err, "lane not found")
		return
	}
	h.answer(w, r, http.StatusCreated, wave)
}

// Update renames a wave.
func (h *WaveHandler) Update(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.UpdateWaveRequest
	if _, ok := decodeBodyFields(w, r, &req, map[string]string{
		"status":  "status cannot be changed via PATCH; use POST /waves/{id}/transition instead",
		"tickets": "tickets cannot be changed via PATCH; use PUT /waves/{id}/tickets instead, which takes the reason",
	}); !ok {
		return
	}

	wave := h.wave(w, r, project)
	if wave == nil {
		return
	}
	updated, err := h.svc.UpdateWave(r.Context(), project.ID, wave, req)
	if err != nil {
		writeLaneError(w, r, err, "wave not found")
		return
	}
	h.answer(w, r, http.StatusOK, updated)
}

// Transition moves a wave to another status.
func (h *WaveHandler) Transition(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.TransitionWaveRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Status == "" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "status: "+models.EnumMessage(req.Status, ""))
		return
	}

	wave := h.wave(w, r, project)
	if wave == nil {
		return
	}
	moved, err := h.svc.TransitionWave(r.Context(), project.ID, wave, req, requestActor(r, req.AgentID))
	if err != nil {
		writeLaneError(w, r, err, "wave not found")
		return
	}
	h.answer(w, r, http.StatusOK, moved)
}

// SetTickets replaces the wave's tickets and their order.
func (h *WaveHandler) SetTickets(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	// An empty list empties the wave, so a list that was left out has to be
	// told from one that is empty: the fields the body carried are read too.
	var req models.SetWaveTicketsRequest
	sent, ok := decodeBodyFields(w, r, &req, nil)
	if !ok {
		return
	}
	if raw, carried := sent["tickets"]; !carried || string(raw) == "null" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST",
			"tickets: expected the wave's tickets in rank order, each by display id or UUID; send an empty list to empty the wave")
		return
	}

	wave := h.wave(w, r, project)
	if wave == nil {
		return
	}
	detail, err := h.svc.SetWaveTickets(r.Context(), project.ID, wave, req, requestActor(r, req.AgentID))
	if err != nil {
		writeLaneError(w, r, err, "wave not found")
		return
	}
	writeJSON(w, r, http.StatusOK, detail)
}
