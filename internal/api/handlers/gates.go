package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// requiresGateField is the lane field that names the gate a lane waits on.
const requiresGateField = "requires_gate_id"

// GateHandler serves the gate endpoints. A gate is named in a path by its
// UUID or its display id (HDN-L2-G1), and a checklist item by its UUID.
//
// Like the lane handlers, each one that takes a body reads it before it looks
// the gate up, so a body that cannot be accepted is 400 whether or not the
// gate exists.
type GateHandler struct {
	svc   *service.GateService
	lanes *LaneHandler
	audit *service.AuditService
}

// WithAudit records what signed-in people decide.
func (h *GateHandler) WithAudit(audit *service.AuditService) *GateHandler {
	h.audit = audit
	return h
}

func NewGateHandler(svc *service.GateService, lanes *service.LaneService) *GateHandler {
	return &GateHandler{svc: svc, lanes: NewLaneHandler(lanes)}
}

// writeGateError answers for an error of the gate service: 409 with its own
// code when the gate or its lane is not in a state that allows the request,
// and otherwise what a lane error gets (404, 409 for a deleted ticket, 400
// with the reason).
func writeGateError(w http.ResponseWriter, r *http.Request, err error, missing string) {
	var state *service.GateStateError
	if !errors.As(err, &state) {
		writeLaneError(w, r, err, missing)
		return
	}
	switch state.Refusal {
	case service.GateRefusalLaneHasGate:
		writeError(w, r, http.StatusConflict, "LANE_HAS_GATE", err.Error())
	case service.GateRefusalNotSubmitted:
		writeError(w, r, http.StatusConflict, "GATE_NOT_SUBMITTED", err.Error())
	case service.GateRefusalSubmissionChanged:
		writeError(w, r, http.StatusConflict, "SUBMISSION_CHANGED", err.Error())
	case service.GateRefusalAcceptance:
		writeError(w, r, http.StatusConflict, "ACCEPTANCE_INCOMPLETE", err.Error())
	case service.GateRefusalBenchmarkFlagged:
		writeError(w, r, http.StatusConflict, "BENCHMARK_FLAGGED", err.Error())
	case service.GateRefusalBenchmarksMissing:
		writeError(w, r, http.StatusConflict, "BENCHMARK_RESULTS_MISSING", err.Error())
	default:
		writeError(w, r, http.StatusConflict, "GATE_NOT_EDITABLE", err.Error())
	}
}

// gate finds the gate the path names. It answers 404 and returns nil when
// the project has no such gate.
func (h *GateHandler) gate(w http.ResponseWriter, r *http.Request, project *models.Project) *models.Gate {
	gate, err := h.svc.ResolveGate(r.Context(), project.ID, chi.URLParam(r, "gateID"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "gate not found: expected a gate's display id, such as HDN-L2-G1, or its UUID")
			return nil
		}
		writeInternal(w, r, err, "failed to get the gate")
		return nil
	}
	return gate
}

// Create opens a gate on a lane.
func (h *GateHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateGateRequest
	if !decodeBody(w, r, &req) {
		return
	}

	lane := h.lanes.lane(w, r, project)
	if lane == nil {
		return
	}
	gate, err := h.svc.Create(r.Context(), lane, req, requestActor(r, req.AgentID))
	if err != nil {
		writeGateError(w, r, err, "lane not found")
		return
	}
	writeJSON(w, r, http.StatusCreated, gate)
}

// ListForLane returns a lane's gates in seq order, each with its checklist.
func (h *GateHandler) ListForLane(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	lane := h.lanes.lane(w, r, project)
	if lane == nil {
		return
	}
	gates, err := h.svc.LaneGates(r.Context(), lane)
	if err != nil {
		writeInternal(w, r, err, "failed to get the lane's gates")
		return
	}
	writeJSON(w, r, http.StatusOK, gates)
}

// Get returns a gate with its checklist and the lanes that wait on it.
func (h *GateHandler) Get(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	gate := h.gate(w, r, project)
	if gate == nil {
		return
	}
	detail, err := h.svc.Detail(r.Context(), gate)
	if err != nil {
		writeInternal(w, r, err, "failed to get the gate's checklist")
		return
	}
	writeJSON(w, r, http.StatusOK, detail)
}

// AddItem adds an item to a gate's checklist.
func (h *GateHandler) AddItem(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.AddGateItemRequest
	if !decodeBody(w, r, &req) {
		return
	}

	gate := h.gate(w, r, project)
	if gate == nil {
		return
	}
	item, err := h.svc.AddItem(r.Context(), gate, req, requestActor(r, req.AgentID))
	if err != nil {
		writeGateError(w, r, err, "gate not found")
		return
	}
	writeJSON(w, r, http.StatusCreated, item)
}

// UpdateItem marks a checklist item done, waives it, reopens it or corrects
// it.
func (h *GateHandler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.UpdateGateItemRequest
	if !decodeBody(w, r, &req) {
		return
	}

	const missing = "gate item not found: expected the item's UUID, as GET /gates/{id} lists it"
	itemID, err := uuid.Parse(chi.URLParam(r, "itemID"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", missing)
		return
	}
	item, err := h.svc.UpdateItem(r.Context(), project.ID, itemID, req, requestActor(r, req.AgentID))
	if err != nil {
		writeGateError(w, r, err, missing)
		return
	}
	writeJSON(w, r, http.StatusOK, item)
}

// Submit asks the owner to decide on a gate.
func (h *GateHandler) Submit(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.SubmitGateRequest
	if !decodeBody(w, r, &req) {
		return
	}

	gate := h.gate(w, r, project)
	if gate == nil {
		return
	}
	detail, err := h.svc.Submit(r.Context(), gate, req, requestActor(r, req.AgentID))
	if err != nil {
		writeGateError(w, r, err, "gate not found")
		return
	}
	writeJSON(w, r, http.StatusOK, detail)
}

// Withdraw takes a submission back before the owner has decided.
func (h *GateHandler) Withdraw(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.WithdrawGateRequest
	if !decodeBody(w, r, &req) {
		return
	}

	gate := h.gate(w, r, project)
	if gate == nil {
		return
	}
	detail, err := h.svc.Withdraw(r.Context(), gate, req, requestActor(r, req.AgentID))
	if err != nil {
		writeGateError(w, r, err, "gate not found")
		return
	}
	writeJSON(w, r, http.StatusOK, detail)
}

// Decide records the owner's decision. The route is mounted behind
// middleware.RequireOwnerKey, so whoever decided is the owner key, or the
// Project Admin who is signed in.
func (h *GateHandler) Decide(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.DecideGateRequest
	if !decodeBody(w, r, &req) {
		return
	}

	gate := h.gate(w, r, project)
	if gate == nil {
		return
	}
	var detail *models.GateDetail
	what := map[string]any{"gate": gate.DisplayID, "decision": req.Decision}
	err := h.audit.Do(r.Context(), signedIn(r), project, models.AuditGateDecided, what, func(ctx context.Context) (err error) {
		detail, err = h.svc.Decide(ctx, gate, req, requestActor(r, ""))
		return err
	})
	if err != nil {
		writeGateError(w, r, err, "gate not found")
		return
	}
	writeJSON(w, r, http.StatusOK, detail)
}
