package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

func writeJSON(w http.ResponseWriter, r *http.Request, statusCode int, data any) {
	writeJSONWarning(w, r, statusCode, data, "")
}

// writeJSONWarning answers as writeJSON does, with the warning, when there is
// one, in meta.warnings: the request succeeded, and the caller should read it.
func writeJSONWarning(w http.ResponseWriter, r *http.Request, statusCode int, data any, warning string) {
	resp := models.APIResponse{
		Data: data,
		Meta: &models.ResponseMeta{
			RequestID: w.Header().Get("X-Request-ID"),
			Timestamp: time.Now().UTC(),
		},
	}
	if warning != "" {
		resp.Meta.Warnings = []string{warning}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(resp)
}

func writeError(w http.ResponseWriter, r *http.Request, statusCode int, code, message string) {
	resp := models.APIResponse{
		Error: &models.APIError{
			Code:    code,
			Message: message,
		},
		Meta: &models.ResponseMeta{
			RequestID: w.Header().Get("X-Request-ID"),
			Timestamp: time.Now().UTC(),
		},
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(resp)
}

func writePaginated(w http.ResponseWriter, r *http.Request, items any, total int, params models.PaginationParams) {
	pages := total / params.PerPage
	if total%params.PerPage > 0 {
		pages++
	}
	data := models.PaginatedResponse{
		Items: items,
		Pagination: &models.PaginationMeta{
			Total:   total,
			Page:    params.Page,
			PerPage: params.PerPage,
			Pages:   pages,
		},
	}
	writeJSON(w, r, http.StatusOK, data)
}

// parsePagination reads page and per_page. StrictQuery has already refused a
// value outside their range, so what is left is a valid number or nothing.
func parsePagination(r *http.Request) models.PaginationParams {
	p := models.DefaultPagination()
	if v := r.URL.Query().Get("page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			p.Page = n
		}
	}
	if v := r.URL.Query().Get("per_page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= MaxPerPage {
			p.PerPage = n
		}
	}
	return p
}

// writeDeleted answers 409 when err says the record was deleted, and reports
// whether it did. A deleted ticket or spec can be read by id but not changed.
func writeDeleted(w http.ResponseWriter, r *http.Request, err error) bool {
	var deleted *service.DeletedError
	if !errors.As(err, &deleted) {
		return false
	}
	writeError(w, r, http.StatusConflict, "DELETED", err.Error())
	return true
}

// writeInvalidField answers 400 when err refuses the value of a field, and
// reports whether it did.
func writeInvalidField(w http.ResponseWriter, r *http.Request, err error) bool {
	var invalid *service.InvalidFieldError
	if !errors.As(err, &invalid) {
		return false
	}
	writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
	return true
}

// writeTicketNotFound answers for a ticket that could not be found: 404 with
// message when the project has none of that name, and 503 when it could not be
// looked up.
func writeTicketNotFound(w http.ResponseWriter, r *http.Request, err error, message string) {
	if !service.NamesNothing(err) {
		middleware.WriteFault(w, r, err)
		return
	}
	writeError(w, r, http.StatusNotFound, "NOT_FOUND", message)
}

// writeInternal answers 500 with a fixed message and logs the cause. The
// cause is not sent: it can hold database text, which is no use to a client
// and says more about the server than it should.
func writeInternal(w http.ResponseWriter, r *http.Request, err error, message string) {
	logInternal(w, r, err, message)
	writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", message)
}

func logInternal(w http.ResponseWriter, r *http.Request, err error, message string) {
	slog.Error(message,
		"error", err,
		"method", r.Method,
		"path", r.URL.Path,
		"request_id", w.Header().Get("X-Request-ID"),
	)
}

// notCarriedOut is what is said of a request that failed and was not refused.
const notCarriedOut = "the request could not be carried out"

// logDatabaseRefusal logs what the database said of a request it refused, which
// the caller is told in other words.
func logDatabaseRefusal(r *http.Request, err error) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		slog.Warn("request refused by the database", "error", err, "method", r.Method, "path", r.URL.Path)
	}
}

// writeRefusal answers 400 with the reason a service gave for refusing a
// request, and 500 when the error is not a refusal; see RefusalText.
func writeRefusal(w http.ResponseWriter, r *http.Request, err error) {
	message, refused := RefusalText(err)
	if !refused {
		writeInternal(w, r, err, notCarriedOut)
		return
	}
	logDatabaseRefusal(r, err)
	writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", message)
}

// RefusalText says what to tell the caller of a request that a service
// refused. A service's own errors are written for the caller. An error that
// came up from the database is not: it is answered in fixed words when the
// request broke a rule the database holds, and is not a refusal otherwise. Nor is
// a connection that failed.
func RefusalText(err error) (message string, refused bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		if service.IsFault(err) {
			return "", false
		}
		return err.Error(), true
	}
	switch pgErr.Code {
	case "23503": // foreign_key_violation
		return "the request refers to a record that does not exist in this project", true
	case "23505": // unique_violation
		return "a record with the same unique value (a slug, code or name) already exists", true
	case "23502", "23514", "22P02", "22001": // not_null, check, invalid text, too long
		return "a field holds a value the server cannot store: it is missing, too long or not one of the allowed values", true
	}
	return "", false
}
