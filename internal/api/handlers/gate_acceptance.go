package handlers

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
)

// A gate's user acceptance list. The two mark endpoints are mounted behind
// middleware.RequireTester, so whoever marks is somebody signed in, or the
// owner key.

const acceptanceMissing = "user acceptance item not found: expected the item's UUID, as GET /gates/{id} lists it"

// acceptanceTarget reads the project and the item's id of a request, or
// answers it.
func acceptanceTarget(w http.ResponseWriter, r *http.Request) (project *models.Project, itemID uuid.UUID, ok bool) {
	project = middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return nil, uuid.Nil, false
	}
	itemID, err := uuid.Parse(chi.URLParam(r, "acceptanceID"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", acceptanceMissing)
		return nil, uuid.Nil, false
	}
	return project, itemID, true
}

// answerAcceptance answers with the item as it now is, or with the refusal.
func answerAcceptance(w http.ResponseWriter, r *http.Request, item *models.AcceptanceItem, err error) {
	if err != nil {
		writeGateError(w, r, err, acceptanceMissing)
		return
	}
	writeJSON(w, r, http.StatusOK, item)
}

// AddAcceptance adds an item to a gate's user acceptance list.
func (h *GateHandler) AddAcceptance(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	var req models.AddAcceptanceItemRequest
	if !decodeBody(w, r, &req) {
		return
	}
	gate := h.gate(w, r, project)
	if gate == nil {
		return
	}
	item, err := h.svc.AddAcceptance(r.Context(), gate, req, requestActor(r, req.AgentID))
	if err != nil {
		writeGateError(w, r, err, "gate not found")
		return
	}
	writeJSON(w, r, http.StatusCreated, item)
}

// UpdateAcceptance corrects an item.
func (h *GateHandler) UpdateAcceptance(w http.ResponseWriter, r *http.Request) {
	project, itemID, ok := acceptanceTarget(w, r)
	var req models.UpdateAcceptanceItemRequest
	if !ok || !decodeBody(w, r, &req) {
		return
	}
	item, err := h.svc.UpdateAcceptance(r.Context(), project.ID, itemID, req)
	answerAcceptance(w, r, item, err)
}

// DeleteAcceptance takes an item off the list.
func (h *GateHandler) DeleteAcceptance(w http.ResponseWriter, r *http.Request) {
	project, itemID, ok := acceptanceTarget(w, r)
	if !ok {
		return
	}
	if err := h.svc.DeleteAcceptance(r.Context(), project.ID, itemID, requestActor(r, "")); err != nil {
		writeGateError(w, r, err, acceptanceMissing)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MarkAcceptance records what a person found when they tried an item.
// Skipping one is the owner's, as deciding the gate is.
func (h *GateHandler) MarkAcceptance(w http.ResponseWriter, r *http.Request) {
	project, itemID, ok := acceptanceTarget(w, r)
	var req models.MarkAcceptanceRequest
	if !ok || !decodeBody(w, r, &req) {
		return
	}
	if req.Result == models.AcceptanceSkipped && !middleware.IsOwner(r.Context()) {
		middleware.WriteOwnerRefused(w, r.Context(), "skipping an item takes a Project Admin or an owner API key")
		return
	}
	item, err := h.svc.MarkAcceptance(r.Context(), project.ID, itemID, req, requestActor(r, ""))
	answerAcceptance(w, r, item, err)
}

// ClearAcceptance takes back a mark.
func (h *GateHandler) ClearAcceptance(w http.ResponseWriter, r *http.Request) {
	project, itemID, ok := acceptanceTarget(w, r)
	if !ok {
		return
	}
	submission, err := strconv.Atoi(r.URL.Query().Get("submission"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "submission: expected the gate's submission the mark is for, as GET /gates/{id} gives it")
		return
	}
	item, err := h.svc.ClearAcceptance(r.Context(), project.ID, itemID, submission)
	answerAcceptance(w, r, item, err)
}
