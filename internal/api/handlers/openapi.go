package handlers

import (
	"net/http"
	"sync"
)

// OpenAPIHandler serves the OpenAPI document. The document describes the
// router that serves it, so it is built by the router's package and handed
// over as a function; it is built on the first request and kept.
type OpenAPIHandler struct {
	build func() ([]byte, error)
	once  sync.Once
	body  []byte
	err   error
}

func NewOpenAPIHandler(build func() ([]byte, error)) *OpenAPIHandler {
	return &OpenAPIHandler{build: build}
}

// Get writes the document as it is: an OpenAPI document has its own shape and
// is not wrapped in the {data, meta} envelope.
func (h *OpenAPIHandler) Get(w http.ResponseWriter, r *http.Request) {
	h.once.Do(func() { h.body, h.err = h.build() })
	if h.err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to build the OpenAPI document")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(h.body)
}
