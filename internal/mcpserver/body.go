package mcpserver

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"github.com/splittingatom/hadron/internal/api/middleware"
	"github.com/splittingatom/hadron/internal/reqbody"
)

// withinLimits reads a request's body before the SDK does, and refuses one that
// is over the limits of reqbody. The SDK decodes the body more than once and
// keeps it while the tool runs.
func withinLimits(next http.Handler) http.Handler {
	return reqbody.Turns(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := reqbody.Read(w, r)
		r.Body.Close()
		if err != nil {
			status, message := http.StatusBadRequest, "the request body could not be read"
			if tooLarge := (*reqbody.LimitError)(nil); errors.As(err, &tooLarge) {
				status, message = http.StatusRequestEntityTooLarge, err.Error()
			}
			middleware.WriteMCPError(w, status, message)
			return
		}
		if err := reqbody.Take(r.Context(), data); err != nil {
			return // the client has gone
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
		next.ServeHTTP(w, r)
	}))
}
