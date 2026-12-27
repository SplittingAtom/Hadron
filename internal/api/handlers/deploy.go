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

// DeployHandler serves deploy records: that a wave was deployed, where, what
// and how it went. A deploy has no display id. It is named by its UUID, and a
// finish may name the wave whose deploy is running.
type DeployHandler struct {
	svc   *service.DeployService
	lanes *LaneHandler
	waves *WaveHandler
}

func NewDeployHandler(svc *service.DeployService, lanes *service.LaneService) *DeployHandler {
	return &DeployHandler{svc: svc, lanes: NewLaneHandler(lanes), waves: NewWaveHandler(lanes)}
}

const deployNotFound = "deploy not found: expected a deploy's UUID"

// writeDeployError answers a refusal from the deploy service: 400 for a field
// that cannot be used, 404 for a deploy the project does not have, and 409
// with the refusal's code when the wave's or the deploy's state does not
// allow the write.
func writeDeployError(w http.ResponseWriter, r *http.Request, err error, missing, failure string) {
	var invalid *service.InvalidFieldError
	var conflict *service.DeployConflictError
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &invalid):
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	case errors.As(err, &conflict):
		// Each code is written out, so that the list of codes the API answers
		// with can be read from the source.
		switch conflict.Code {
		case service.DeployCodeWaveNotMerged:
			writeError(w, r, http.StatusConflict, "WAVE_NOT_MERGED", err.Error())
		case service.DeployCodeRunning:
			writeError(w, r, http.StatusConflict, "DEPLOY_RUNNING", err.Error())
		case service.DeployCodeNotRunning:
			writeError(w, r, http.StatusConflict, "DEPLOY_NOT_RUNNING", err.Error())
		default:
			writeError(w, r, http.StatusConflict, "DEPLOY_FINISHED", err.Error())
		}
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", missing)
	case errors.As(err, &pgErr):
		writeRefusal(w, r, err)
	default:
		writeInternal(w, r, err, failure)
	}
}

// Start records that a deploy of a wave has begun: 201 with the deploy,
// running.
func (h *DeployHandler) Start(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	var req models.StartDeployRequest
	if !decodeBody(w, r, &req) {
		return
	}
	wave := h.waves.wave(w, r, project)
	if wave == nil {
		return
	}
	deploy, err := h.svc.Start(r.Context(), project.ID, wave, req, requestActor(r, req.AgentID))
	if err != nil {
		writeDeployError(w, r, err, "wave not found", "failed to start the deploy")
		return
	}
	writeJSON(w, r, http.StatusCreated, deploy)
}

// Finish ends a deploy with its result.
func (h *DeployHandler) Finish(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	var req models.FinishDeployRequest
	if !decodeBody(w, r, &req) {
		return
	}
	deploy, err := h.svc.Finish(r.Context(), project.ID, chi.URLParam(r, "deployID"), req, requestActor(r, req.AgentID))
	if err != nil {
		writeDeployError(w, r, err,
			deployNotFound+", or the display id of the wave whose deploy is running, such as HDN-L3-W2", "failed to finish the deploy")
		return
	}
	writeJSON(w, r, http.StatusOK, deploy)
}

// Get returns one deploy.
func (h *DeployHandler) Get(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "deployID"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", deployNotFound+"; a wave's deploys are at GET /waves/{id}/deploys")
		return
	}
	deploy, err := h.svc.Get(r.Context(), project.ID, id)
	if err != nil {
		writeDeployError(w, r, err, deployNotFound, "failed to get the deploy")
		return
	}
	writeJSON(w, r, http.StatusOK, deploy)
}

// writeDeploys answers with one page of a deploy history. The histories are
// short, so the page is cut from the whole list.
func writeDeploys(w http.ResponseWriter, r *http.Request, deploys []models.Deploy) {
	params := parsePagination(r)
	total := len(deploys)
	from := min(params.Offset(), total)
	to := min(from+params.PerPage, total)
	writePaginated(w, r, deploys[from:to], total, params)
}

// ListByWave returns a wave's deploys, newest first.
func (h *DeployHandler) ListByWave(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	statuses, err := enumList(r.URL.Query(), "status", models.DeployStatuses)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	wave := h.waves.wave(w, r, project)
	if wave == nil {
		return
	}
	deploys, err := h.svc.ListByWave(r.Context(), wave, statuses)
	if err != nil {
		writeInternal(w, r, err, "failed to list the wave's deploys")
		return
	}
	writeDeploys(w, r, deploys)
}

// ListByLane returns the deploys of a lane's waves, newest first.
func (h *DeployHandler) ListByLane(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}
	statuses, err := enumList(r.URL.Query(), "status", models.DeployStatuses)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	lane := h.lanes.lane(w, r, project)
	if lane == nil {
		return
	}
	deploys, err := h.svc.ListByLane(r.Context(), lane, statuses)
	if err != nil {
		writeInternal(w, r, err, "failed to list the lane's deploys")
		return
	}
	writeDeploys(w, r, deploys)
}
