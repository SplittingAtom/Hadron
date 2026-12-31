package handlers

import (
	"net/http"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
	"github.com/splittingatom/hadron/internal/service"
	"github.com/splittingatom/hadron/internal/signin"
)

// UnsignedCallers is the report of requests with neither a session nor a key.
type UnsignedCallers struct {
	SignIn signin.Mode `json:"sign_in" doc:"The server's sign-in mode. Requests are counted while it is optional."`
	Days   int         `json:"days" doc:"A kind of request is in the report until this many days after the last one."`
	Total  int         `json:"total" doc:"How many there are. callers has the latest 500."`
	// Callers is never null.
	Callers []models.UnsignedCaller `json:"callers"`
}

// UnsignedCallerHandler reports who still calls without signing in.
type UnsignedCallerHandler struct {
	svc  *service.UnsignedCallerService
	mode signin.Mode
}

func NewUnsignedCallerHandler(svc *service.UnsignedCallerService, mode signin.Mode) *UnsignedCallerHandler {
	return &UnsignedCallerHandler{svc: svc, mode: mode}
}

func (h *UnsignedCallerHandler) List(w http.ResponseWriter, r *http.Request) {
	callers, total, err := h.svc.List(r.Context())
	if err != nil {
		writeInternal(w, r, err, "failed to list unsigned callers")
		return
	}
	if callers == nil {
		callers = []models.UnsignedCaller{}
	}
	writeJSON(w, r, http.StatusOK, UnsignedCallers{SignIn: h.mode, Days: repository.UnsignedDays, Total: total, Callers: callers})
}
