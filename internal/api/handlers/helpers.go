package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/service"
)

func writeJSON(w http.ResponseWriter, r *http.Request, statusCode int, data any) {
	resp := models.APIResponse{
		Data: data,
		Meta: &models.ResponseMeta{
			RequestID: w.Header().Get("X-Request-ID"),
			Timestamp: time.Now().UTC(),
		},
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

func decodeJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

func parsePagination(r *http.Request) models.PaginationParams {
	p := models.DefaultPagination()
	if v := r.URL.Query().Get("page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			p.Page = n
		}
	}
	if v := r.URL.Query().Get("per_page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200 {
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
