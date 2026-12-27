package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

type TicketHandler struct {
	svc *service.TicketService
}

func NewTicketHandler(svc *service.TicketService) *TicketHandler {
	return &TicketHandler{svc: svc}
}

// resolveTicketID accepts either a UUID or a display_id (e.g. "CAT-19") and returns the ticket UUID.
func (h *TicketHandler) resolveTicketID(r *http.Request, projectID uuid.UUID) (uuid.UUID, error) {
	raw := chi.URLParam(r, "ticketID")
	if id, err := uuid.Parse(raw); err == nil {
		return id, nil
	}
	return h.svc.ResolveDisplayID(r.Context(), projectID, strings.ToUpper(raw))
}

// deferredCreateFields are the fields that would place a new ticket in a wave,
// which waits for lanes and waves. The v0.2 spec names wave placement for
// POST /tickets, and tickets have no wave yet. They are refused rather than
// ignored: a ticket created without the placement that was asked for reads as
// a ticket that was placed.
var deferredCreateFields = []string{"wave", "wave_id", "wave_position", "lane", "lane_id"}

func (h *TicketHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	// The body is decoded twice: once for its fields, once for their names,
	// so that a field which cannot be honoured yet is refused, not dropped.
	var raw json.RawMessage
	var req models.CreateTicketRequest
	var sent map[string]json.RawMessage
	if err := decodeJSON(r, &raw); err != nil || json.Unmarshal(raw, &sent) != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}
	for _, field := range deferredCreateFields {
		if _, present := sent[field]; present {
			writeError(w, r, http.StatusBadRequest, "BAD_REQUEST",
				field+": placing a ticket in a wave is not available yet; it arrives with lanes and waves. Leave the field out to create the ticket")
			return
		}
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	// The Idempotency-Key header takes precedence over the body field.
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		req.IdempotencyKey = key
	}

	ticket, created, err := h.svc.Create(r.Context(), project.ID, req)
	if err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	// A replayed idempotency key returns the original ticket with 200
	// rather than creating a duplicate.
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	writeJSON(w, r, status, ticket)
}

func (h *TicketHandler) List(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	filter, err := parseTicketFilter(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	params := parsePagination(r)

	tickets, total, err := h.svc.List(r.Context(), project.ID, filter, params)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list tickets")
		return
	}
	if tickets == nil {
		tickets = []models.Ticket{}
	}
	writePaginated(w, r, tickets, total, params)
}

// Count answers how many tickets match, taking the same filters as List.
func (h *TicketHandler) Count(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	filter, err := parseTicketFilter(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	count, err := h.svc.Count(r.Context(), project.ID, filter)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to count tickets")
		return
	}
	writeJSON(w, r, http.StatusOK, models.TicketCount{Count: count})
}

// Summary counts tickets by status and by label in one call. It takes the
// same filters as List, so it can summarise any slice of the project.
func (h *TicketHandler) Summary(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	filter, err := parseTicketFilter(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	summary, err := h.svc.Summary(r.Context(), project.ID, filter)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to summarise tickets")
		return
	}
	writeJSON(w, r, http.StatusOK, summary)
}

// resolveTicketRef resolves a UUID-or-display-ID string from a request body
// or URL segment (unlike resolveTicketID, which reads the ticketID URL param).
func (h *TicketHandler) resolveTicketRef(r *http.Request, projectID uuid.UUID, raw string) (uuid.UUID, error) {
	if id, err := uuid.Parse(raw); err == nil {
		return id, nil
	}
	return h.svc.ResolveDisplayID(r.Context(), projectID, strings.ToUpper(raw))
}

// AddLink creates a typed link (duplicates/supersedes/related) to another ticket.
func (h *TicketHandler) AddLink(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	sourceID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	var req models.LinkTicketRequest
	if err := decodeJSON(r, &req); err != nil || req.TicketID == "" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "ticket_id and link_type are required")
		return
	}

	targetID, err := h.resolveTicketRef(r, project.ID, req.TicketID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown target ticket ID")
		return
	}

	if err := h.svc.Link(r.Context(), project.ID, sourceID, targetID, req.LinkType); err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	ticket, err := h.svc.GetByID(r.Context(), project.ID, sourceID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, ticket)
}

// RemoveLink deletes a typed link.
func (h *TicketHandler) RemoveLink(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	sourceID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	targetID, err := h.resolveTicketRef(r, project.ID, chi.URLParam(r, "targetID"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown target ticket ID")
		return
	}

	linkType := models.TicketLinkType(chi.URLParam(r, "linkType"))
	if err := h.svc.Unlink(r.Context(), project.ID, sourceID, targetID, linkType); err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "link not found")
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Search ranks tickets by text similarity to the query so agents can check
// for near-duplicates before creating a new ticket.
func (h *TicketHandler) Search(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "query parameter 'q' is required")
		return
	}
	limit := 10
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}

	results, err := h.svc.Search(r.Context(), project.ID, q, limit)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to search tickets")
		return
	}
	if results == nil {
		results = []models.TicketSearchResult{}
	}
	writeJSON(w, r, http.StatusOK, models.TicketSearchResponse{Query: q, Results: results})
}

func (h *TicketHandler) Get(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	ticket, err := h.svc.GetByID(r.Context(), project.ID, ticketID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if err := h.svc.AttachReferences(r.Context(), project.ID, ticket); err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, ticket)
}

func (h *TicketHandler) Update(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	// Decode into a raw map first to check for disallowed fields
	var raw map[string]any
	if err := decodeJSON(r, &raw); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}
	if _, hasStatus := raw["status"]; hasStatus {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "status cannot be changed via PATCH — use POST /tickets/{id}/transition instead")
		return
	}

	detachSpec, err := checkSpecID(raw)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	// Re-marshal into the typed request
	rawBytes, _ := json.Marshal(raw)
	var req models.UpdateTicketRequest
	if err := json.Unmarshal(rawBytes, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}
	req.DetachSpec = detachSpec

	ticket, err := h.svc.Update(r.Context(), project.ID, ticketID, req)
	if err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		var invalid *service.InvalidFieldError
		if errors.As(err, &invalid) {
			writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, ticket)
}

// checkSpecID looks at the spec_id of a PATCH body before it is decoded. A
// spec has no id but its UUID. It reports true when the body carries
// "spec_id": null, which takes the ticket out of its spec; a body without
// spec_id leaves the spec alone.
func checkSpecID(raw map[string]any) (detach bool, err error) {
	value, present := raw["spec_id"]
	if !present {
		return false, nil
	}
	if value == nil {
		return true, nil
	}
	text, isString := value.(string)
	if _, parseErr := uuid.Parse(text); !isString || parseErr != nil {
		return false, fmt.Errorf("spec_id: expected the UUID of a spec, or null to take the ticket out of its spec, got %v", jsonText(value))
	}
	return false, nil
}

// jsonText renders a decoded JSON value the way it was sent.
func jsonText(value any) string {
	b, _ := json.Marshal(value)
	return string(b)
}

func (h *TicketHandler) Transition(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	var req models.TransitionTicketRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	actor := requestActor(r, req.AgentID)
	if err := h.svc.Transition(r.Context(), project.ID, ticketID, req, actor); err != nil {
		if writeDeleted(w, r, err) || writeBlocked(w, r, err) {
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	ticket, _ := h.svc.GetByID(r.Context(), project.ID, ticketID)
	writeJSON(w, r, http.StatusOK, ticket)
}

// requestActor names who is making a request, from what the request carries.
// An agent names itself in the body, as it does when it claims a ticket.
// Otherwise a keyed request is named by its key (the key's agent label, or
// its name when it has none), and a keyless one is the web UI.
func requestActor(r *http.Request, agentID string) string {
	if id := strings.TrimSpace(agentID); id != "" {
		return id
	}
	if key := middleware.GetAPIKey(r.Context()); key != nil {
		return key.Actor()
	}
	return "web_ui"
}

func (h *TicketHandler) Delete(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	// Who deleted it is kept on the record; a caller may name itself.
	actor := requestActor(r, r.URL.Query().Get("agent_id"))
	if len(actor) > 255 {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "agent_id must be 255 characters or fewer")
		return
	}

	if err := h.svc.Delete(r.Context(), project.ID, ticketID, actor); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Agent-specific endpoints

func (h *TicketHandler) GetNext(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var ticketType *models.TicketType
	if t := r.URL.Query().Get("type"); t != "" {
		tt := models.TicketType(t)
		ticketType = &tt
	}

	var priority *models.Priority
	if p := r.URL.Query().Get("priority"); p != "" {
		pp := models.Priority(p)
		priority = &pp
	}

	ticket, err := h.svc.GetNext(r.Context(), project.ID, ticketType, priority)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "no ready tickets found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, ticket)
}

func (h *TicketHandler) Claim(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	var req models.ClaimTicketRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	ticket, err := h.svc.Claim(r.Context(), project.ID, ticketID, req)
	if err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		var conflict *service.ClaimConflictError
		if errors.As(err, &conflict) {
			writeError(w, r, http.StatusConflict, "CONFLICT", err.Error())
			return
		}
		if writeBlocked(w, r, err) {
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, ticket)
}

func (h *TicketHandler) Complete(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	var req models.CompleteTicketRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	ticket, err := h.svc.Complete(r.Context(), project.ID, ticketID, req)
	if err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, ticket)
}

func (h *TicketHandler) ReportCost(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	var req models.ReportCostRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	cost, err := h.svc.ReportCost(r.Context(), project.ID, ticketID, req)
	if err != nil {
		var invalid *models.InvalidCostError
		if errors.As(err, &invalid) {
			writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	// "status" is what the endpoint has always returned; "cost" is the
	// ticket's total after this report.
	writeJSON(w, r, http.StatusOK, models.CostReportResponse{Status: "ok", Cost: cost})
}

func (h *TicketHandler) ReportCriterion(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	criterionID := chi.URLParam(r, "criterionID")

	var req models.ReportCriterionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	if err := h.svc.ReportCriterion(r.Context(), project.ID, ticketID, criterionID, req); err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, models.StatusResponse{Status: "ok"})
}

func (h *TicketHandler) PostNotes(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	var req models.PostNotesRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	if err := h.svc.PostNotes(r.Context(), project.ID, ticketID, req.Notes); err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, r, http.StatusOK, models.StatusResponse{Status: "ok"})
}

func (h *TicketHandler) AppendLog(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	var req models.AppendLogRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body")
		return
	}

	entry, err := h.svc.AppendLog(r.Context(), project.ID, ticketID, req)
	if err != nil {
		var invalidKind *models.InvalidLogKindError
		if errors.As(err, &invalidKind) {
			writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		if writeDeleted(w, r, err) {
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, r, http.StatusCreated, entry)
}

func (h *TicketHandler) GetLog(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	ticketID, err := h.resolveTicketID(r, project.ID)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "invalid or unknown ticket ID")
		return
	}

	// Verify ticket belongs to project
	if _, err := h.svc.GetByID(r.Context(), project.ID, ticketID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "ticket not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	kinds, err := models.ParseLogKindFilter(r.URL.Query().Get("kind"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	params := parsePagination(r)
	entries, total, err := h.svc.GetLog(r.Context(), ticketID, kinds, params)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if err := h.svc.AttachLogReferences(r.Context(), project.ID, entries); err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if entries == nil {
		entries = []models.ExecutionLogEntry{}
	}
	writePaginated(w, r, entries, total, params)
}
