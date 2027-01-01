package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// MemoryHandler manages durable project memory records, which are notes in a
// project with coordinator's notes. In any other project the requests there
// were before notes answer as they did, and of the new ones only those work
// that a deleted memory needs: listing removed ones, restoring and erasing.
type MemoryHandler struct {
	svc   *service.MemoryService
	audit *service.AuditService
}

func NewMemoryHandler(svc *service.MemoryService, audit *service.AuditService) *MemoryHandler {
	return &MemoryHandler{svc: svc, audit: audit}
}

const notesOff = `this project does not use coordinator's notes; turn them on with PATCH /projects/{slug} {"settings":{"coordinator_notes":true}}`

// requireNotes returns the request's project when it has coordinator's notes,
// and otherwise answers.
func requireNotes(w http.ResponseWriter, r *http.Request) (*models.Project, bool) {
	project := middleware.GetProject(r.Context())
	if project.Settings.KeepsNotes() {
		return project, true
	}
	writeError(w, r, http.StatusConflict, "NOTES_OFF", notesOff)
	return nil, false
}

// pathMemory reads the memory a path names: its UUID or, in a project with
// notes, its reference. When it names none it answers and returns false.
func pathMemory(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	if middleware.GetProject(r.Context()).Settings.KeepsNotes() {
		return pathShortRef(w, r, "memoryID", models.ShortRefNote, http.StatusBadRequest)
	}
	id, err := uuid.Parse(chi.URLParam(r, "memoryID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid memory ID")
	}
	return id, err == nil
}

// writeMemoryError answers for an error of the memory service. fallback words a
// fault of the server.
func writeMemoryError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var invalid *service.InvalidMemoryError
	var field *service.InvalidFieldError
	var changed *service.NoteChangedError
	switch {
	case errors.As(err, &invalid), errors.As(err, &field):
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "memory not found")
	case errors.Is(err, service.ErrCoordinatorRequired):
		writeError(w, r, http.StatusForbidden, "COORDINATOR_REQUIRED", err.Error())
	case errors.As(err, &changed):
		writeError(w, r, http.StatusConflict, "NOTE_CHANGED", err.Error())
	case errors.Is(err, service.ErrNoteNotAccepted):
		writeError(w, r, http.StatusConflict, "NOTE_NOT_ACCEPTED", err.Error())
	case errors.Is(err, service.ErrTooManyPins):
		writeError(w, r, http.StatusConflict, "PIN_LIMIT_REACHED", err.Error())
	case writeDeleted(w, r, err):
	default:
		writeInternal(w, r, err, fallback)
	}
}

// noteActor is who changes a note, or an answer when their name is too long to
// keep.
func noteActor(w http.ResponseWriter, r *http.Request, agentID string, asCoordinator bool) (service.NoteActor, bool) {
	by := service.NoteActor{Name: requestActor(r, agentID), Person: middleware.GetAPIKey(r.Context()) == nil, Coordinator: asCoordinator}
	if len(by.Name) > 255 {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "agent_id: must be 255 characters or fewer")
		return by, false
	}
	return by, true
}

// plainMemory is the body of a create in a project without notes.
type plainMemory struct {
	Body   string `json:"body"`
	Author string `json:"author,omitempty"`
}

func (h *MemoryHandler) Create(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	var req models.CreateMemoryRequest
	if project.Settings.KeepsNotes() {
		if !decodeBody(w, r, &req) {
			return
		}
		by, ok := noteActor(w, r, req.Author, false)
		if !ok {
			return
		}
		req.Author = by.Name // a note always says who suggested it
	} else {
		var plain plainMemory
		if !decodeBody(w, r, &plain) {
			return
		}
		req.Body, req.Author = plain.Body, knownAuthor(r, plain.Author)
	}
	m, err := h.svc.Create(r.Context(), project, req)
	if err != nil {
		writeMemoryError(w, r, err, "failed to store memory")
		return
	}
	writeJSON(w, r, http.StatusCreated, m)
}

// outOfDateParam is the out_of_date parameter of the list.
type outOfDateParam string

func (outOfDateParam) EnumName() string     { return "out_of_date" }
func (outOfDateParam) EnumValues() []string { return []string{"true", "false"} }

func (h *MemoryHandler) List(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	q := r.URL.Query()
	filter := models.NoteFilter{Status: models.NoteStatus(q.Get("status"))}
	if v := q.Get("out_of_date"); v != "" {
		late := v == "true"
		filter.OutOfDate = &late
	}
	if filter.OutOfDate != nil || filter.Status != "" && filter.Status != models.NoteRemoved {
		if _, on := requireNotes(w, r); !on {
			return
		}
	}
	page := parsePagination(r)
	if n, err := strconv.Atoi(q.Get("limit")); err == nil {
		page.PerPage = n // StrictQuery has checked it
	}

	memories, err := h.svc.List(r.Context(), project, filter, page)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list memories")
		return
	}
	if memories == nil {
		memories = []models.ProjectMemory{}
	}
	writeJSON(w, r, http.StatusOK, memories)
}

// Counts says how many notes there are of each kind.
func (h *MemoryHandler) Counts(w http.ResponseWriter, r *http.Request) {
	project, on := requireNotes(w, r)
	if !on {
		return
	}
	counts, err := h.svc.Counts(r.Context(), project)
	if err != nil {
		writeInternal(w, r, err, "failed to count the notes")
		return
	}
	writeJSON(w, r, http.StatusOK, counts)
}

// Get returns one note, a removed one too.
func (h *MemoryHandler) Get(w http.ResponseWriter, r *http.Request) {
	project, on := requireNotes(w, r)
	if !on {
		return
	}
	id, ok := pathMemory(w, r)
	if !ok {
		return
	}
	m, err := h.svc.Get(r.Context(), project, id)
	if err != nil {
		writeMemoryError(w, r, err, "failed to read the note")
		return
	}
	writeJSON(w, r, http.StatusOK, m)
}

// History returns a note's versions, the newest first.
func (h *MemoryHandler) History(w http.ResponseWriter, r *http.Request) {
	project, on := requireNotes(w, r)
	if !on {
		return
	}
	id, ok := pathMemory(w, r)
	if !ok {
		return
	}
	versions, err := h.svc.History(r.Context(), project, id)
	if err != nil {
		writeMemoryError(w, r, err, "failed to read the note's history")
		return
	}
	writeJSON(w, r, http.StatusOK, versions)
}

// Update edits a note.
func (h *MemoryHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req models.UpdateMemoryRequest
	if !decodeBody(w, r, &req) {
		return
	}
	project, on := requireNotes(w, r)
	if !on {
		return
	}
	id, ok := pathMemory(w, r)
	if !ok {
		return
	}
	by, ok := noteActor(w, r, req.AgentID, req.AsCoordinator)
	if !ok {
		return
	}
	m, err := h.svc.Edit(r.Context(), project, id, req, by)
	if err != nil {
		writeMemoryError(w, r, err, "failed to edit the note")
		return
	}
	writeJSON(w, r, http.StatusOK, m)
}

// Accept marks a note as reviewed.
func (h *MemoryHandler) Accept(w http.ResponseWriter, r *http.Request) {
	h.act(w, r, requireNotes, h.svc.Accept)
}

// Pin pins an accepted note.
func (h *MemoryHandler) Pin(w http.ResponseWriter, r *http.Request) {
	h.act(w, r, requireNotes, h.svc.Pin)
}

// Unpin undoes Pin.
func (h *MemoryHandler) Unpin(w http.ResponseWriter, r *http.Request) {
	h.act(w, r, requireNotes, h.svc.Unpin)
}

// Restore undoes Delete, in every project.
func (h *MemoryHandler) Restore(w http.ResponseWriter, r *http.Request) {
	h.act(w, r, anyProject, h.svc.Restore)
}

// anyProject is requireNotes for what needs no notes.
func anyProject(_ http.ResponseWriter, r *http.Request) (*models.Project, bool) {
	return middleware.GetProject(r.Context()), true
}

type noteAction func(context.Context, *models.Project, uuid.UUID, *int, service.NoteActor) (*models.ProjectMemory, error)

func (h *MemoryHandler) act(w http.ResponseWriter, r *http.Request, in func(http.ResponseWriter, *http.Request) (*models.Project, bool), do noteAction) {
	var req models.NoteActionRequest
	if !decodeBody(w, r, &req) {
		return
	}
	project, ok := in(w, r)
	if !ok {
		return
	}
	id, ok := pathMemory(w, r)
	if !ok {
		return
	}
	by, ok := noteActor(w, r, req.AgentID, req.AsCoordinator)
	if !ok {
		return
	}
	m, err := do(r.Context(), project, id, req.Version, by)
	if err != nil {
		writeMemoryError(w, r, err, "failed to change the note")
		return
	}
	writeJSON(w, r, http.StatusOK, m)
}

// Delete removes a memory. It is kept, and Restore brings it back.
func (h *MemoryHandler) Delete(w http.ResponseWriter, r *http.Request) {
	project := middleware.GetProject(r.Context())
	if project == nil {
		writeError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "no project context")
		return
	}

	id, ok := pathMemory(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	reason, agent := models.NoteRemovalReason(q.Get("reason")), q.Get("agent_id")
	if reason != "" || agent != "" {
		if _, on := requireNotes(w, r); !on {
			return
		}
	}
	by, ok := noteActor(w, r, agent, false)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), project, id, reason, by); err != nil {
		writeMemoryError(w, r, err, "failed to delete memory")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Erase deletes a memory and its history for good, in every project. The audit
// log keeps which note it was and none of its text.
func (h *MemoryHandler) Erase(w http.ResponseWriter, r *http.Request) {
	id, ok := pathMemory(w, r)
	if !ok {
		return
	}
	project := middleware.GetProject(r.Context())
	detail := map[string]any{"note_id": id}
	err := h.audit.Do(r.Context(), signedIn(r), project, models.AuditNoteErased, detail, func(ctx context.Context) (err error) {
		detail["note"], err = h.svc.Erase(ctx, project, id)
		return err
	})
	if err != nil {
		writeMemoryError(w, r, err, "failed to erase the note")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
