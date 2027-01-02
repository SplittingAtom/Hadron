package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/policy"
	"github.com/splittingatom/hadron/internal/service"
)

// BenchmarkHandler serves benchmarks and the runs that measured them.
type BenchmarkHandler struct {
	svc *service.BenchmarkService
}

func NewBenchmarkHandler(svc *service.BenchmarkService) *BenchmarkHandler {
	return &BenchmarkHandler{svc: svc}
}

// writeBenchmarkError answers for an error of the benchmark service. what is
// the record a request names, and fallback words a fault of the server.
func writeBenchmarkError(w http.ResponseWriter, r *http.Request, err error, what, fallback string) {
	var approval *service.ApprovalRequiredError
	var duplicate *service.DuplicateBenchmarkError
	switch {
	case writeInvalidField(w, r, err):
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", what+" not found")
	case errors.As(err, &approval):
		writeError(w, r, http.StatusForbidden, "APPROVAL_REQUIRED", err.Error())
	case errors.As(err, &duplicate):
		writeError(w, r, http.StatusConflict, "DUPLICATE_BENCHMARK_KEY", err.Error())
	default:
		writeInternal(w, r, err, fallback)
	}
}

// mayApprove settles the approval a request carries, as the owner's actions are
// settled elsewhere. Somebody signed in gives it in their own name, and has to be
// a Project Admin. In a browser with nobody signed in it takes an owner key, as
// deciding a gate does. A personal key never does a Project Admin's work. A key
// of the project enters what its caller says, since the owner also decides by
// telling an agent: that cannot be proven, so who entered it is kept beside it.
func mayApprove(w http.ResponseWriter, r *http.Request, approvedBy *string) bool {
	if strings.TrimSpace(*approvedBy) == "" {
		return true
	}
	if err := approvalRefusal(r); err != nil {
		writeApprovalRefused(w, r, err)
		return false
	}
	if signedIn(r) != nil {
		*approvedBy = requestActor(r, "")
	}
	return true
}

var errOwnerKeyApproves = errors.New("with nobody signed in, an approval takes an owner API key for this project in the X-API-Key header")

// approvalRefusal is why whoever sent the request may not give an approval, or
// nil when they may.
func approvalRefusal(r *http.Request) error {
	key := middleware.GetAPIKey(r.Context())
	switch {
	case signedIn(r) != nil:
		return middleware.Allowed(r.Context(), policy.Decide)
	case key == nil:
		return errOwnerKeyApproves
	case key.Personal():
		return policy.ErrNoKey
	}
	return nil
}

func writeApprovalRefused(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errOwnerKeyApproves) {
		middleware.WriteOwnerRefused(w, r.Context(), err.Error())
		return
	}
	middleware.WriteRefused(w, err)
}

func (h *BenchmarkHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req models.CreateBenchmarkRequest
	if !decodeBody(w, r, &req) || !mayApprove(w, r, &req.ApprovedBy) {
		return
	}
	b, err := h.svc.Define(r.Context(), middleware.GetProject(r.Context()), req, requestActor(r, req.AgentID))
	if err != nil {
		writeBenchmarkError(w, r, err, "benchmark", "failed to define the benchmark")
		return
	}
	writeJSON(w, r, http.StatusCreated, b)
}

func (h *BenchmarkHandler) List(w http.ResponseWriter, r *http.Request) {
	page := parsePagination(r)
	trend, _ := strconv.Atoi(r.URL.Query().Get("trend")) // a number: query.go checked it
	list, total, err := h.svc.List(r.Context(), middleware.GetProject(r.Context()), r.URL.Query().Get("environment"), trend, page)
	if err != nil {
		writeBenchmarkError(w, r, err, "benchmark", "failed to list benchmarks")
		return
	}
	writePaginated(w, r, list, total, page)
}

// Summary says whether the project's benchmarks need somebody.
func (h *BenchmarkHandler) Summary(w http.ResponseWriter, r *http.Request) {
	summary, err := h.svc.Summary(r.Context(), middleware.GetProject(r.Context()))
	if err != nil {
		writeInternal(w, r, err, "failed to read the benchmarks")
		return
	}
	writeJSON(w, r, http.StatusOK, summary)
}

func (h *BenchmarkHandler) Get(w http.ResponseWriter, r *http.Request) {
	b, err := h.svc.Get(r.Context(), middleware.GetProject(r.Context()), chi.URLParam(r, "benchmarkRef"), r.URL.Query().Get("environment"))
	if err != nil {
		writeBenchmarkError(w, r, err, "benchmark", "failed to read the benchmark")
		return
	}
	writeJSON(w, r, http.StatusOK, b)
}

func (h *BenchmarkHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req models.UpdateBenchmarkRequest
	if !decodeBody(w, r, &req) || !mayApprove(w, r, &req.ApprovedBy) {
		return
	}
	b, err := h.svc.Update(r.Context(), middleware.GetProject(r.Context()), chi.URLParam(r, "benchmarkRef"), req, requestActor(r, req.AgentID))
	if err != nil {
		writeBenchmarkError(w, r, err, "benchmark", "failed to change the benchmark")
		return
	}
	writeJSON(w, r, http.StatusOK, b)
}

// The results GET /benchmarks/{ref}/history returns.
const (
	defaultHistoryLimit = 200
	maxHistoryLimit     = 1000
	maxTrend            = 100
)

// History returns what the benchmark's chart is drawn from.
func (h *BenchmarkHandler) History(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := defaultHistoryLimit
	if n, err := strconv.Atoi(q.Get("limit")); err == nil {
		limit = n // StrictQuery has checked it
	}
	history, err := h.svc.History(r.Context(), middleware.GetProject(r.Context()), chi.URLParam(r, "benchmarkRef"), q.Get("environment"), limit)
	if err != nil {
		writeBenchmarkError(w, r, err, "benchmark", "failed to read the benchmark's history")
		return
	}
	writeJSON(w, r, http.StatusOK, history)
}

func (h *BenchmarkHandler) SetBaseline(w http.ResponseWriter, r *http.Request) {
	var req models.SetBenchmarkBaselineRequest
	if !decodeBody(w, r, &req) || !mayApprove(w, r, &req.ApprovedBy) {
		return
	}
	b, err := h.svc.SetBaseline(r.Context(), middleware.GetProject(r.Context()), chi.URLParam(r, "benchmarkRef"), req, requestActor(r, req.AgentID))
	if err != nil {
		writeBenchmarkError(w, r, err, "benchmark", "failed to set the baseline")
		return
	}
	writeJSON(w, r, http.StatusOK, b)
}

// SendRun stores a run: 201, or 200 with the stored one when it was sent
// before.
func (h *BenchmarkHandler) SendRun(w http.ResponseWriter, r *http.Request) {
	var req models.SendBenchmarkRunRequest
	if !decodeBody(w, r, &req) {
		return
	}
	run, stored, err := h.svc.SendRun(r.Context(), middleware.GetProject(r.Context()), req, requestActor(r, req.AgentID))
	if err != nil {
		writeBenchmarkError(w, r, err, "run", "failed to store the run")
		return
	}
	status := http.StatusOK
	if stored {
		status = http.StatusCreated
	}
	writeJSONWarning(w, r, status, run, run.Warning)
}

func (h *BenchmarkHandler) ListRuns(w http.ResponseWriter, r *http.Request) {
	page := parsePagination(r)
	runs, total, err := h.svc.Runs(r.Context(), middleware.GetProject(r.Context()), r.URL.Query().Get("environment"), page)
	if err != nil {
		writeBenchmarkError(w, r, err, "run", "failed to list the runs")
		return
	}
	writePaginated(w, r, runs, total, page)
}

func benchmarkRunID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "benchmarkRunID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid run ID: expected a UUID")
	}
	return id, err == nil
}

func (h *BenchmarkHandler) GetRun(w http.ResponseWriter, r *http.Request) {
	id, ok := benchmarkRunID(w, r)
	if !ok {
		return
	}
	run, err := h.svc.GetRun(r.Context(), middleware.GetProject(r.Context()), id)
	if err != nil {
		writeBenchmarkError(w, r, err, "run", "failed to read the run")
		return
	}
	writeJSON(w, r, http.StatusOK, run)
}

func (h *BenchmarkHandler) VoidRun(w http.ResponseWriter, r *http.Request) {
	var req models.VoidBenchmarkRunRequest
	if !decodeBody(w, r, &req) || !mayApprove(w, r, &req.ApprovedBy) {
		return
	}
	id, ok := benchmarkRunID(w, r)
	if !ok {
		return
	}
	run, err := h.svc.VoidRun(r.Context(), middleware.GetProject(r.Context()), id, req, requestActor(r, req.AgentID))
	if err != nil {
		writeBenchmarkError(w, r, err, "run", "failed to void the run")
		return
	}
	writeJSON(w, r, http.StatusOK, run)
}
