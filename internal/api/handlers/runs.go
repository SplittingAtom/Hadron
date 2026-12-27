package handlers

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// RunHandler serves agent runs: one record per launch of a sub-agent.
type RunHandler struct {
	svc *service.AgentRunService
}

func NewRunHandler(svc *service.AgentRunService) *RunHandler {
	return &RunHandler{svc: svc}
}

// writeRunError answers a refusal from the run service: 400 for a field that
// cannot be used, 404 for a run the project does not have, 409 for a run that
// has ended, a ticket that was deleted, or a lane whose gate is submitted.
func writeRunError(w http.ResponseWriter, r *http.Request, err error, failure string) {
	var invalid *service.InvalidFieldError
	var usage *models.InvalidUsageError
	var ended *service.RunEndedError
	var gateSubmitted *service.LaneGateSubmittedError
	switch {
	case errors.As(err, &invalid), errors.As(err, &usage):
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	case errors.As(err, &ended):
		writeError(w, r, http.StatusConflict, "RUN_ENDED", err.Error())
	case errors.As(err, &gateSubmitted):
		writeError(w, r, http.StatusConflict, "GATE_SUBMITTED", err.Error())
	case writeDeleted(w, r, err):
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "run not found")
	default:
		// A value the database will not store (a label too long for its
		// column) is the request's fault and is answered in fixed words.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			writeRefusal(w, r, err)
			return
		}
		writeInternal(w, r, err, failure)
	}
}

// Start records the launch of a sub-agent.
func (h *RunHandler) Start(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	var req models.StartRunRequest
	if !decodeBody(w, r, &req) {
		return
	}
	run, err := h.svc.Start(r.Context(), project, req)
	if err != nil {
		writeRunError(w, r, err, "failed to start the run")
		return
	}
	// A run started over its lane's agent cap is recorded all the same, with
	// the warning beside the run and in meta.warnings.
	writeJSONWarning(w, r, http.StatusCreated, runHealth(project, run), run.Warning)
}

// Update changes a run's label, model, worktree, branch or figures.
func (h *RunHandler) Update(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	var req models.UpdateRunRequest
	if !decodeBody(w, r, &req) {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "runID"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "run not found: a run is named by its UUID")
		return
	}
	run, err := h.svc.Update(r.Context(), project.ID, id, req)
	if err != nil {
		writeRunError(w, r, err, "failed to update the run")
		return
	}
	writeJSON(w, r, http.StatusOK, runHealth(project, run))
}

// End ends a running run.
func (h *RunHandler) End(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	var req models.EndRunRequest
	if !decodeBody(w, r, &req) {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "runID"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "run not found: a run is named by its UUID")
		return
	}
	run, err := h.svc.End(r.Context(), project.ID, id, req)
	if err != nil {
		writeRunError(w, r, err, "failed to end the run")
		return
	}
	writeJSON(w, r, http.StatusOK, runHealth(project, run))
}

// List returns the project's runs, newest first.
func (h *RunHandler) List(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	q := r.URL.Query()
	filter := service.RunFilter{
		Status: models.RunStatus(q.Get("status")),
		Lane:   q.Get("lane"),
		Wave:   q.Get("wave"),
		Ticket: q.Get("ticket"),
	}
	params := parsePagination(r)
	runs, total, err := h.svc.List(r.Context(), project, filter, params)
	if err != nil {
		writeRunError(w, r, err, "failed to list runs")
		return
	}
	for i := range runs {
		runHealth(project, &runs[i])
	}
	writePaginated(w, r, runs, total, params)
}
