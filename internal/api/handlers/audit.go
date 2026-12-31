package handlers

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

// AuditHandler reads the audit log: all of it for Hadron Admins, and what is
// about a project for its Admins. Who may ask is the routes' to say.
type AuditHandler struct {
	svc *service.AuditService
}

func NewAuditHandler(svc *service.AuditService) *AuditHandler { return &AuditHandler{svc: svc} }

func (h *AuditHandler) List(w http.ResponseWriter, r *http.Request)   { h.list(w, r, nil) }
func (h *AuditHandler) Export(w http.ResponseWriter, r *http.Request) { h.export(w, r, nil) }

func (h *AuditHandler) ListForProject(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, &middleware.GetProject(r.Context()).ID)
}

func (h *AuditHandler) ExportForProject(w http.ResponseWriter, r *http.Request) {
	h.export(w, r, &middleware.GetProject(r.Context()).ID)
}

const maxAuditText = 200

// auditFilter reads the filters. only is the project whose entries may be
// read, and nil where all may.
func auditFilter(r *http.Request, only *uuid.UUID) (models.AuditFilter, error) {
	q := r.URL.Query()
	f := models.AuditFilter{ProjectID: only, Action: models.AuditAction(q.Get("action"))}
	for name, text := range map[string]*string{"person": &f.Person, "project": &f.Project} {
		*text = strings.TrimSpace(q.Get(name))
		if len(*text) > maxAuditText || !utf8.ValidString(*text) || strings.ContainsRune(*text, 0) {
			return f, fmt.Errorf("%s: expected an id or a name of at most %d characters", name, maxAuditText)
		}
	}
	var err error
	if f.After, err = timeParam(q, "after"); err != nil {
		return f, err
	}
	f.Before, err = timeParam(q, "before")
	return f, err
}

func (h *AuditHandler) list(w http.ResponseWriter, r *http.Request, only *uuid.UUID) {
	filter, err := auditFilter(r, only)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	page := parsePagination(r)
	entries, total, err := h.svc.List(r.Context(), filter, page)
	if err != nil {
		writeInternal(w, r, err, "failed to read the audit log")
		return
	}
	writePaginated(w, r, entries, total, page)
}

// exportPause is how long a client may take over one batch of an export. The
// server's limit on a whole answer would cut a long one off.
const exportPause = 30 * time.Second

func (h *AuditHandler) export(w http.ResponseWriter, r *http.Request, only *uuid.UUID) {
	filter, err := auditFilter(r, only)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}
	out, conn, started := csv.NewWriter(w), http.NewResponseController(w), false
	err = h.svc.Export(r.Context(), filter, func(entries []models.AuditEntry) error {
		if !started {
			started = true
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", "attachment; filename=audit-log.csv")
			w.Header().Set("Cache-Control", "no-store")
			_ = out.Write([]string{"id", "at", "action", "actor", "user_id", "project_slug", "project_id", "detail"})
		}
		if err := conn.SetWriteDeadline(time.Now().Add(exportPause)); err != nil {
			return err
		}
		for _, e := range entries {
			detail, err := json.Marshal(e.Detail)
			if err != nil {
				return err
			}
			// An error to write stays with out.
			_ = out.Write([]string{strconv.FormatInt(e.ID, 10), e.At.UTC().Format(time.RFC3339Nano), string(e.Action), csvText(e.Actor),
				idText(e.UserID), csvText(e.ProjectSlug), idText(e.ProjectID), csvText(string(detail))})
		}
		out.Flush()
		if err := out.Error(); err != nil {
			return err
		}
		return conn.Flush()
	})
	switch {
	case err == nil:
	case !started:
		writeInternal(w, r, err, "failed to export the audit log")
	default:
		// The answer has begun as a success. Cutting the connection is what
		// tells the client that the file is not whole.
		slog.Error("an export of the audit log was cut off", "error", err, "request_id", w.Header().Get("X-Request-ID"))
		panic(http.ErrAbortHandler)
	}
}

func idText(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

// csvText keeps a spreadsheet from taking a text for a formula: names are
// people's to choose, and whoever opens the export is an Admin.
func csvText(text string) string {
	if start := strings.TrimLeft(text, " \t\r\n"); start != "" && strings.ContainsAny(start[:1], "=+-@") ||
		strings.HasPrefix(start, "＝") || strings.HasPrefix(start, "＋") || strings.HasPrefix(start, "－") || strings.HasPrefix(start, "＠") {
		return "'" + text
	}
	return text
}
