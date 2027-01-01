package middleware

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

const unavailable = "the server could not look this up because of a fault, such as its database not answering; try again shortly"

// WriteFault answers 503 to a request whose key, project or ticket could not be
// looked up, and logs why. The request goes no further, and the caller is not
// told that what it named is wrong or missing.
func WriteFault(w http.ResponseWriter, r *http.Request, err error) {
	logFault(w, r, err)
	writeError(w, http.StatusServiceUnavailable, "UNAVAILABLE", unavailable)
}

func logFault(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("could not look up what a request names", "error", err, "method", r.Method, "path", r.URL.Path,
		"request_id", w.Header().Get("X-Request-ID"))
}

func writeError(w http.ResponseWriter, statusCode int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(models.APIResponse{
		Error: &models.APIError{
			Code:    code,
			Message: message,
		},
		Meta: &models.ResponseMeta{
			RequestID: w.Header().Get("X-Request-ID"),
			Timestamp: time.Now().UTC(),
		},
	})
}
