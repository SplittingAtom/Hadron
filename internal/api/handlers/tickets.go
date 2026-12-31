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
	"github.com/splittingatom/hadron/internal/service"
)

type TicketHandler struct {
	svc       *service.TicketService
	decisions *service.DecisionService
	audit     *service.AuditService
}

// WithAudit records which tickets signed-in people reopen.
func (h *TicketHandler) WithAudit(audit *service.AuditService) *TicketHandler {
	h.audit = audit
	return h
}

func NewTicketHandler(svc *service.TicketService) *TicketHandler {
	return &TicketHandler{svc: svc}
}

// WithDecisions makes the read of one ticket carry the decisions that bear
// on it.
func (h *TicketHandler) WithDecisions(decisions *service.DecisionService) *TicketHandler {
	h.decisions = decisions
	return h
}

// resolveTicketID accepts either a UUID or a display_id (e.g. "CAT-19") and returns the ticket UUID.
func (h *TicketHandler) resolveTicketID(r *http.Request, projectID uuid.UUID) (uuid.UUID, error) {
	raw := chi.URLParam(r, "ticketID")
	if id, err := uuid.Parse(raw); err == nil {
		return id, nil
	}
	return h.svc.ResolveDisplayID(r.Context(), projectID, strings.ToUpper(raw))
}

// misnamedCreateFields are other names a client might give the wave of a new
// ticket. They are answered with the name the field has rather than as
// unknown fields: a ticket created without the placement that was asked for
// reads as a ticket that was placed.
var misnamedCreateFields = refuseFields(
	"a new ticket is placed in a wave with wave (the wave's display id, such as HDN-L3-W2, or its UUID) and, optionally, wave_position; a wave belongs to one lane, so the lane is not named",
	"wave_id", "lane", "lane_id")

// refusedUpdateFields are ticket fields PATCH does not change, with where to
// change them instead.
var refusedUpdateFields = map[string]string{
	"status": "status cannot be changed via PATCH — use POST /tickets/{id}/transition instead",
}

func refuseFields(reason string, names ...string) map[string]string {
	refused := make(map[string]string, len(names))
	for _, name := range names {
		refused[name] = reason
	}
	return refused
}

func (h *TicketHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateTicketRequest
	if _, ok := decodeBodyFields(w, r, &req, misnamedCreateFields); !ok {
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
		writeRefusal(w, r, err)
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
	if !decodeBody(w, r, &req) {
		return
	}
	if req.TicketID == "" {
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
		writeRefusal(w, r, err)
		return
	}

	ticket, err := h.svc.GetByID(r.Context(), project.ID, sourceID)
	if err != nil {
		writeInternal(w, r, err, "failed to get ticket")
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
		writeRefusal(w, r, err)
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
		writeInternal(w, r, err, "failed to get ticket")
		return
	}
	if err := h.svc.AttachReferences(r.Context(), project.ID, ticket); err != nil {
		writeInternal(w, r, err, "failed to resolve ticket references")
		return
	}
	if h.decisions != nil {
		if err := h.decisions.AttachToTicket(r.Context(), project.ID, ticket); err != nil {
			writeInternal(w, r, err, "failed to list the ticket's decisions")
			return
		}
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

	// "spec_id": null takes the ticket out of its spec; leaving spec_id out
	// leaves the spec alone. The decoded request cannot tell the two apart,
	// so the fields that were sent are read as well. sub_project_id works
	// the same way.
	var req models.UpdateTicketRequest
	sent, ok := decodeBodyFields(w, r, &req, refusedUpdateFields)
	if !ok {
		return
	}
	req.DetachSpec = string(sent["spec_id"]) == "null"
	req.DetachSubProject = string(sent["sub_project_id"]) == "null"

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
		writeInternal(w, r, err, "failed to update ticket")
		return
	}
	writeJSON(w, r, http.StatusOK, ticket)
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
	if !decodeBody(w, r, &req) {
		return
	}

	actor := requestActor(r, req.AgentID)
	if err := h.svc.Transition(r.Context(), project.ID, ticketID, req, actor); err != nil {
		if writeDeleted(w, r, err) || writeBlocked(w, r, err) {
			return
		}
		writeRefusal(w, r, err)
		return
	}

	ticket, _ := h.svc.GetByID(r.Context(), project.ID, ticketID)
	writeJSON(w, r, http.StatusOK, ticket)
}

// signedIn returns the person who made the request, or nil.
func signedIn(r *http.Request) *models.User {
	if s := middleware.GetSession(r.Context()); s != nil {
		return &s.User
	}
	return nil
}

// requestActor names who is making a request, from what the request carries.
// Somebody signed in is who they are, whatever the body says.
// An agent names itself in the body, as it does when it claims a ticket.
// Otherwise a keyed request is named by its key (the key's agent label, or
// its name when it has none), and a keyless one is the web UI. With a personal
// key the name says whose agent it is.
func requestActor(r *http.Request, agentID string) string {
	if who := signedIn(r); who != nil {
		return who.RecordName()
	}
	id, key := strings.TrimSpace(agentID), middleware.GetAPIKey(r.Context())
	switch {
	case key != nil && id != "":
		return key.ActorFor(id)
	case key != nil:
		return key.ActorFor(key.Actor())
	case id != "":
		return id
	}
	return "web_ui"
}

// knownAuthor is who wrote something whose author is free text: the person
// behind the request, whatever it says. Without one it is what was sent.
func knownAuthor(r *http.Request, sent string) string {
	if models.PersonID(r.Context()) == nil {
		return sent
	}
	return requestActor(r, sent)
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
		writeInternal(w, r, err, "failed to delete ticket")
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
		writeInternal(w, r, err, "failed to find the next ticket")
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
	if !decodeBody(w, r, &req) {
		return
	}
	// A claim always has a holder: the agent_id sent, or else the key's
	// agent label or name, as for every other write.
	req.AgentID = requestActor(r, req.AgentID)
	if len(req.AgentID) > 255 {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "agent_id must be 255 characters or fewer")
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
		writeRefusal(w, r, err)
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
	if !decodeBody(w, r, &req) {
		return
	}

	ticket, err := h.svc.Complete(r.Context(), project.ID, ticketID, req)
	if err != nil {
		if writeDeleted(w, r, err) {
			return
		}
		writeRefusal(w, r, err)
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
	if !decodeBody(w, r, &req) {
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
		writeInternal(w, r, err, "failed to record cost")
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
	if !decodeBody(w, r, &req) {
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
		writeInternal(w, r, err, "failed to record criterion")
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
	if !decodeBody(w, r, &req) {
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
		writeInternal(w, r, err, "failed to save notes")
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
	if !decodeBody(w, r, &req) {
		return
	}

	entry, err := h.svc.AppendLogAs(r.Context(), project.ID, ticketID, req, func(sent string) string { return knownAuthor(r, sent) })
	if err != nil {
		var invalidKind *models.InvalidLogKindError
		if errors.As(err, &invalidKind) || errors.Is(err, service.ErrEmptyLogEntry) {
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
		writeInternal(w, r, err, "failed to append to the log")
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
		writeInternal(w, r, err, "failed to read the log")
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
		writeInternal(w, r, err, "failed to read the log")
		return
	}
	if err := h.svc.AttachLogReferences(r.Context(), project.ID, entries); err != nil {
		writeInternal(w, r, err, "failed to resolve ticket references")
		return
	}
	if entries == nil {
		entries = []models.ExecutionLogEntry{}
	}
	writePaginated(w, r, entries, total, params)
}
