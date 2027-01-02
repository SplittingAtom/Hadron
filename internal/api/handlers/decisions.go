package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// DecisionHandler serves decision records: questions for the owner and their
// answers. The rules are in service.DecisionService.
type DecisionHandler struct {
	svc *service.DecisionService
}

func NewDecisionHandler(svc *service.DecisionService) *DecisionHandler {
	return &DecisionHandler{svc: svc}
}

// writeDecisionError answers for an error of the decision service.
func writeDecisionError(w http.ResponseWriter, r *http.Request, err error, message string) {
	var conflict *service.DecisionConflictError
	var invalid *service.InvalidFieldError
	var approval *service.ApprovalRefusedError
	switch {
	case writeDeleted(w, r, err):
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "decision not found")
	case errors.As(err, &invalid):
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	case errors.As(err, &approval):
		writeApprovalRefused(w, r, approval.Err)
	case errors.As(err, &conflict):
		switch conflict.Conflict {
		case service.DecisionKeyTaken:
			writeError(w, r, http.StatusConflict, "DUPLICATE_DECISION_KEY", err.Error())
		case service.DecisionAnswered:
			writeError(w, r, http.StatusConflict, "DECISION_ANSWERED", err.Error())
		case service.DecisionOutOfDate:
			writeError(w, r, http.StatusConflict, "ANSWER_OUT_OF_DATE", err.Error())
		case service.DecisionSettled:
			writeError(w, r, http.StatusConflict, "DECISION_SETTLED", err.Error())
		default:
			writeError(w, r, http.StatusConflict, "DECISION_SUPERSEDED", err.Error())
		}
	default:
		writeInternal(w, r, err, message)
	}
}

// Create asks a question, or records a decision together with its answer.
func (h *DecisionHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateDecisionRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if who := signedIn(r); who != nil && strings.TrimSpace(req.Chosen) != "" {
		req.DecidedBy = who.RecordName()
	}
	decision, err := h.svc.Create(r.Context(), project.ID, req, requestActor(r, req.AgentID))
	if err != nil {
		writeDecisionError(w, r, err, "failed to record the decision")
		return
	}
	writeJSON(w, r, http.StatusCreated, decision)
}

// List returns decisions, newest first. ?q= searches their keys and text.
func (h *DecisionHandler) List(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	values := r.URL.Query()
	query := service.DecisionQuery{
		Key:    values.Get("key"),
		Query:  values.Get("q"),
		Ticket: values.Get("ticket_id"),
		Lane:   values.Get("lane_id"),

		Benchmark: values.Get("benchmark_id"),
	}
	// StrictQuery has already refused a status that is not one.
	if v := values.Get("status"); v != "" {
		status := models.DecisionStatus(v)
		query.Status = &status
	}
	spec, err := shortRefParam(r, values, "spec_id", models.ShortRefSpec)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	query.SpecID = spec

	params := parsePagination(r)
	decisions, total, err := h.svc.List(r.Context(), project.ID, query, params)
	if err != nil {
		writeDecisionError(w, r, err, "failed to list decisions")
		return
	}
	writePaginated(w, r, decisions, total, params)
}

// Get returns one decision, named by UUID or by key, with its history.
func (h *DecisionHandler) Get(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	decision, err := h.svc.Get(r.Context(), project.ID, chi.URLParam(r, "decisionID"))
	if err != nil {
		writeDecisionError(w, r, err, "failed to get the decision")
		return
	}
	writeJSON(w, r, http.StatusOK, decision)
}

// Answer records the answer to a decision: 200 when it filled in an open
// question, 201 when it replaced an earlier answer with a new record.
func (h *DecisionHandler) Answer(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.AnswerDecisionRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if who := signedIn(r); who != nil {
		req.DecidedBy = who.RecordName()
	}
	decision, created, err := h.svc.Answer(r.Context(), project.ID, chi.URLParam(r, "decisionID"), req, requestActor(r, req.AgentID), approvalRefusal(r))
	if err != nil {
		writeDecisionError(w, r, err, "failed to record the answer")
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, r, status, decision)
}
