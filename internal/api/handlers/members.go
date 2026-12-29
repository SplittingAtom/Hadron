package handlers

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/signin"
)

// MemberHandler serves who has which role in a project. Its routes are behind
// middleware.RequirePerson, so there is always a session.
type MemberHandler struct {
	svc *service.MemberService
}

func NewMemberHandler(svc *service.MemberService) *MemberHandler {
	return &MemberHandler{svc: svc}
}

func (h *MemberHandler) List(w http.ResponseWriter, r *http.Request) {
	members, err := h.svc.List(r.Context(), middleware.GetProject(r.Context()).ID)
	if err != nil {
		writeInternal(w, r, err, "failed to list members")
		return
	}
	writeJSON(w, r, http.StatusOK, members)
}

func (h *MemberHandler) Search(w http.ResponseWriter, r *http.Request) {
	found, err := h.svc.Search(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		writeMemberError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, found)
}

func (h *MemberHandler) Add(w http.ResponseWriter, r *http.Request) {
	var req models.AddMemberRequest
	if !decodeBody(w, r, &req) {
		return
	}
	m, err := h.svc.Add(r.Context(), middleware.GetProject(r.Context()), middleware.GetSession(r.Context()).User, req)
	if err != nil {
		writeMemberError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusCreated, m)
}

func (h *MemberHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := memberID(w, r)
	if !ok {
		return
	}
	var req models.UpdateMemberRequest
	if !decodeBody(w, r, &req) {
		return
	}
	m, err := h.svc.SetRole(r.Context(), middleware.GetProject(r.Context()), middleware.GetSession(r.Context()).User, id, req.Role)
	if err != nil {
		writeMemberError(w, r, err)
		return
	}
	writeJSON(w, r, http.StatusOK, m)
}

func (h *MemberHandler) Remove(w http.ResponseWriter, r *http.Request) {
	id, ok := memberID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Remove(r.Context(), middleware.GetProject(r.Context()), middleware.GetSession(r.Context()).User, id); err != nil {
		writeMemberError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func memberID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "memberID"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid member ID")
	}
	return id, err == nil
}

func writeMemberError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *service.InvalidFieldError
	switch {
	case errors.As(err, &invalid):
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "member not found")
	case errors.Is(err, repository.ErrDuplicateMember):
		writeError(w, r, http.StatusConflict, "DUPLICATE_MEMBER", err.Error())
	case errors.Is(err, signin.ErrNoDirectory):
		writeError(w, r, http.StatusServiceUnavailable, "DIRECTORY_UNAVAILABLE", err.Error())
	case errors.Is(err, signin.ErrUnavailable):
		slog.Error("Catalyst's directory gave no answer", "error", err)
		writeError(w, r, http.StatusServiceUnavailable, "DIRECTORY_UNAVAILABLE", "Catalyst cannot be asked about people and groups now; try again shortly")
	default:
		writeInternal(w, r, err, "failed to change the members")
	}
}
