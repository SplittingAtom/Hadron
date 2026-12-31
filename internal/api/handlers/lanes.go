package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// LaneHandler serves the lane endpoints. A lane is named in a path by its
// UUID or its display id (HDN-L3).
//
// Every handler that takes a body reads it before it looks the lane up, so a
// body that cannot be accepted is 400 whether or not the lane exists.
type LaneHandler struct {
	svc *service.LaneService
}

func NewLaneHandler(svc *service.LaneService) *LaneHandler {
	return &LaneHandler{svc: svc}
}

// laneCaller says who the request is from: its actor for the lane log, and
// whether they may do what is the owner's: with an owner key of the project,
// or as a signed-in Project Admin.
func laneCaller(r *http.Request) service.LaneCaller {
	return service.LaneCaller{Actor: requestActor(r, ""), Owner: middleware.IsOwner(r.Context())}
}

// coordinatorName is the coordinator a request names, as records name that
// agent: one that works for the key's person, unless it was there already.
func coordinatorName(r *http.Request, sent, now string) string {
	key := middleware.GetAPIKey(r.Context())
	if name := strings.TrimSpace(sent); key != nil && name != "" && name != now {
		return key.ActorFor(name)
	}
	return sent
}

// writeLaneError answers for an error of the lane service: 404 for a lane,
// wave or record that does not exist, 409 for a deleted ticket, 403 for a
// change only an owner key may make, and 400 with the service's reason
// otherwise.

func writeLaneError(w http.ResponseWriter, r *http.Request, err error, missing string) {
	if writeDeleted(w, r, err) {
		return
	}
	var ownerOnly *service.OwnerKeyRequiredError
	if errors.As(err, &ownerOnly) {
		middleware.WriteOwnerRefused(w, r.Context(), err.Error())
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", missing)
		return
	}
	writeRefusal(w, r, err)
}

// lane finds the lane the path names. It answers 404 and returns nil when
// the project has no such lane.
func (h *LaneHandler) lane(w http.ResponseWriter, r *http.Request, project *models.Project) *models.Lane {
	lane, err := h.svc.ResolveLane(r.Context(), project.ID, chi.URLParam(r, "laneID"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "lane not found: expected a lane's display id, such as HDN-L3, or its UUID")
			return nil
		}
		writeInternal(w, r, err, "failed to get the lane")
		return nil
	}
	return lane
}

// Create makes a planned lane. Its agent cap is the project's
// default_agent_cap unless an owner key names another.
func (h *LaneHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateLaneRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.Coordinator = coordinatorName(r, req.Coordinator, "")
	lane, err := h.svc.CreateLane(r.Context(), project, req, laneCaller(r))
	if err != nil {
		writeLaneError(w, r, err, "lane not found")
		return
	}
	writeJSON(w, r, http.StatusCreated, laneHealth(project, lane))
}

// List returns the project's lanes in number order, without their waves.
func (h *LaneHandler) List(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	statuses, err := enumList(r.URL.Query(), "status", models.LaneStatuses)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	params := parsePagination(r)
	lanes, total, err := h.svc.ListLanes(r.Context(), project.ID, statuses, nil, params)
	if err != nil {
		writeInternal(w, r, err, "failed to list lanes")
		return
	}
	for i := range lanes {
		laneHealth(project, &lanes[i])
	}
	writePaginated(w, r, lanes, total, params)
}

// Get returns a lane with its waves, each with its tickets in rank order.
func (h *LaneHandler) Get(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	lane := h.lane(w, r, project)
	if lane == nil {
		return
	}
	detail, err := h.svc.LaneDetail(r.Context(), lane)
	if err != nil {
		writeInternal(w, r, err, "failed to get the lane's waves")
		return
	}
	laneHealth(project, &detail.Lane)
	writeJSON(w, r, http.StatusOK, detail)
}

// Update changes a lane's name, goal, spec, agent cap or coordinator. A new
// agent cap takes an owner key; the other fields take any key.
func (h *LaneHandler) Update(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	// "spec_id": null takes the lane out of its spec; leaving spec_id out
	// leaves the spec alone. The same goes for requires_gate_id. The decoded request cannot tell the two apart,
	// so the fields the body carried are read as well.
	var req models.UpdateLaneRequest
	sent, ok := decodeBodyFields(w, r, &req, map[string]string{
		"status": "status cannot be changed via PATCH; use POST /lanes/{id}/transition instead",
		"next":   "next cannot be changed via PATCH; use POST /lanes/{id}/next instead, which keeps its history",
	})
	if !ok {
		return
	}
	if raw, carried := sent["spec_id"]; carried && string(raw) == "null" {
		req.DetachSpec = true
	}
	if raw, carried := sent[requiresGateField]; carried && string(raw) == "null" {
		req.ClearRequiredGate = true
	}

	lane := h.lane(w, r, project)
	if lane == nil {
		return
	}
	if req.Coordinator != nil {
		name := coordinatorName(r, *req.Coordinator, lane.Coordinator)
		req.Coordinator = &name
	}
	updated, err := h.svc.UpdateLane(r.Context(), lane, req, laneCaller(r))
	if err != nil {
		writeLaneError(w, r, err, "lane not found")
		return
	}
	writeJSON(w, r, http.StatusOK, laneHealth(project, updated))
}

// Transition moves a lane to another status.
func (h *LaneHandler) Transition(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.TransitionLaneRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Status == "" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "status: "+models.EnumMessage(req.Status, ""))
		return
	}

	lane := h.lane(w, r, project)
	if lane == nil {
		return
	}
	moved, err := h.svc.TransitionLane(r.Context(), lane, req, requestActor(r, req.AgentID))
	if err != nil {
		writeLaneError(w, r, err, "lane not found")
		return
	}
	writeJSON(w, r, http.StatusOK, laneHealth(project, moved))
}

// SetNext replaces what the lane's coordinator will do next.
func (h *LaneHandler) SetNext(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.SetLaneNextRequest
	if !decodeBody(w, r, &req) {
		return
	}

	lane := h.lane(w, r, project)
	if lane == nil {
		return
	}
	updated, err := h.svc.SetNext(r.Context(), lane, req, requestActor(r, req.AgentID))
	if err != nil {
		writeLaneError(w, r, err, "lane not found")
		return
	}
	writeJSON(w, r, http.StatusOK, laneHealth(project, updated))
}

// Heartbeat says the lane's coordinator is alive. It takes no body.
func (h *LaneHandler) Heartbeat(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	lane := h.lane(w, r, project)
	if lane == nil {
		return
	}
	touched, err := h.svc.Heartbeat(r.Context(), lane)
	if err != nil {
		writeLaneError(w, r, err, "lane not found")
		return
	}
	writeJSON(w, r, http.StatusOK, laneHealth(project, touched))
}

// AppendLog writes a note, a plan change or a decision to the lane's log.
func (h *LaneHandler) AppendLog(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.AppendLaneLogRequest
	if !decodeBody(w, r, &req) {
		return
	}

	lane := h.lane(w, r, project)
	if lane == nil {
		return
	}
	entry, err := h.svc.AppendLog(r.Context(), lane, req, requestActor(r, req.AgentID))
	if err != nil {
		writeLaneError(w, r, err, "lane not found")
		return
	}
	writeJSON(w, r, http.StatusCreated, entry)
}

// GetLog returns the lane's log, newest first.
func (h *LaneHandler) GetLog(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	kinds, err := enumList(r.URL.Query(), "kind", models.LaneLogKinds)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	lane := h.lane(w, r, project)
	if lane == nil {
		return
	}
	params := parsePagination(r)
	entries, total, err := h.svc.ListLog(r.Context(), lane, kinds, params)
	if err != nil {
		writeInternal(w, r, err, "failed to get the lane's log")
		return
	}
	if entries == nil {
		entries = []models.LaneLogEntry{}
	}
	writePaginated(w, r, entries, total, params)
}

// laneFilters reads the lane and wave filters of the ticket queries: a lane
// or a wave by display id or UUID. A value that is neither is refused; one
// that names no lane or wave of the project selects nothing.
func laneFilters(lane, wave string, filter *models.TicketFilter) error {
	if lane != "" {
		ref, ok := models.ParseLaneRef(lane)
		if !ok {
			return fmt.Errorf("lane: expected a lane's display id (HDN-L3) or UUID, got %q", lane)
		}
		filter.Lane = &ref
	}
	if wave != "" {
		ref, ok := models.ParseWaveRef(wave)
		if !ok {
			return fmt.Errorf("wave: expected a wave's display id (HDN-L3-W2) or UUID, got %q", wave)
		}
		filter.Wave = &ref
	}
	return nil
}
