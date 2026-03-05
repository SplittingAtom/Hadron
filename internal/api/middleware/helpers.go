package middleware

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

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
